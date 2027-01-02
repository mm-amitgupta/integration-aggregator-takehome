"""Background workers that fulfil token requests against OpenBao."""
from __future__ import annotations

import asyncio
import logging

from app.bao import BaoError, BaoNotFound, TokenBackend
from app.providers import credential_name
from app.requests_store import RequestStore

log = logging.getLogger(__name__)


class WorkerPool:
    def __init__(self, store: RequestStore, backend: TokenBackend, size: int,
                 queue_size: int) -> None:
        self._store = store
        self._backend = backend
        self._size = size
        self._queue: asyncio.Queue[str] = asyncio.Queue(maxsize=queue_size)
        self._tasks: list[asyncio.Task[None]] = []

    def start(self) -> None:
        self._tasks = [asyncio.create_task(self._run(), name=f"worker-{i}")
                       for i in range(self._size)]

    async def stop(self) -> None:
        for task in self._tasks:
            task.cancel()
        await asyncio.gather(*self._tasks, return_exceptions=True)
        self._tasks = []

    def submit(self, request_id: str) -> bool:
        """Queue a request. False means the queue is full (caller returns 503)."""
        try:
            self._queue.put_nowait(request_id)
        except asyncio.QueueFull:
            return False
        return True

    async def _run(self) -> None:
        while True:
            request_id = await self._queue.get()
            try:
                await self.fulfil(request_id)
            finally:
                self._queue.task_done()

    async def fulfil(self, request_id: str) -> None:
        req = self._store.claim(request_id)
        if req is None:
            return  # unknown, expired, or already handled: never fulfil twice
        cred = credential_name(req.provider, req.user)
        try:
            token = await self._backend.read_access_token(cred)
        except BaoNotFound:
            self._store.fail(request_id, "not_connected")
        except BaoError as exc:
            log.warning("token read failed request=%s status=%s", request_id, exc.status)
            self._store.fail(request_id, "upstream_error")
        except Exception as exc:  # keep the worker alive, never log payloads
            log.error("token read crashed request=%s error=%s", request_id,
                      type(exc).__name__)
            self._store.fail(request_id, "internal_error")
        else:
            self._store.complete(request_id, token)
