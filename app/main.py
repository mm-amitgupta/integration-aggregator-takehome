"""Application factory and lifecycle (workers, housekeeping, token renewal)."""
from __future__ import annotations

import asyncio
import logging
import time
from contextlib import asynccontextmanager, suppress

from fastapi import FastAPI, Request
from fastapi.exceptions import RequestValidationError
from fastapi.responses import JSONResponse

from app.api import Services, router
from app.bao import BaoClient, BaoError, TokenBackend
from app.config import Settings
from app.providers import ProviderRegistry
from app.requests_store import RequestStore
from app.states import StateStore
from app.worker import WorkerPool

log = logging.getLogger("app")


async def _every(seconds: float, fn, name: str) -> None:
    while True:
        await asyncio.sleep(seconds)
        try:
            await fn()
        except BaoError as exc:
            log.warning("%s failed status=%s", name, exc.status)


async def _validation_error(_: Request, exc: RequestValidationError) -> JSONResponse:
    # FastAPI's default echoes the input back, which could include a client secret.
    detail = [{"loc": list(e.get("loc", ())), "msg": e.get("msg", "")} for e in exc.errors()]
    return JSONResponse(status_code=422, content={"detail": detail})


async def _access_log(request: Request, call_next):
    # Path only: query strings can carry authorization codes.
    start = time.perf_counter()
    response = await call_next(request)
    log.info("%s %s -> %s %.1fms", request.method, request.url.path,
             response.status_code, (time.perf_counter() - start) * 1000)
    return response


def create_app(settings: Settings | None = None,
               backend: TokenBackend | None = None) -> FastAPI:
    settings = settings or Settings.from_env()
    logging.basicConfig(level=settings.log_level,
                        format="%(asctime)s %(levelname)s %(name)s %(message)s")

    @asynccontextmanager
    async def lifespan(app: FastAPI):
        client = None
        if backend is None:
            client = BaoClient(settings.bao_addr, settings.bao_token,
                               settings.bao_mount, settings.bao_timeout_seconds)
        active: TokenBackend = backend or client
        requests = RequestStore(settings.result_ttl_seconds)
        states = StateStore(settings.state_ttl_seconds)
        workers = WorkerPool(requests, active, settings.workers, settings.queue_size)
        app.state.services = Services(settings, active, ProviderRegistry(), states,
                                      requests, workers)

        async def purge() -> None:
            requests.purge()
            states.purge()

        workers.start()
        tasks = [asyncio.create_task(_every(5, purge, "purge"))]
        if client is not None and settings.token_renew_seconds > 0:
            tasks.append(asyncio.create_task(
                _every(settings.token_renew_seconds, client.renew_self, "token renew")))
        log.info("started workers=%d openbao=%s", settings.workers, settings.bao_addr)
        try:
            yield
        finally:
            for task in tasks:
                task.cancel()
            for task in tasks:
                with suppress(asyncio.CancelledError):
                    await task
            await workers.stop()
            if client is not None:
                await client.close()

    app = FastAPI(title="Integration Aggregator", lifespan=lifespan)
    app.add_exception_handler(RequestValidationError, _validation_error)
    app.middleware("http")(_access_log)
    app.include_router(router)
    return app
