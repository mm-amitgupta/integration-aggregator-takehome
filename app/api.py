"""HTTP routes. The token route is registered last: it is a catch-all."""
from __future__ import annotations

import logging
from dataclasses import dataclass

from fastapi import APIRouter, Depends, HTTPException, Path, Request, Response

from app.bao import BaoError, TokenBackend
from app.config import Settings
from app.providers import (PROVIDER_TYPES, RESERVED_NAMES, USER_ID_PATTERN,
                           Provider, ProviderRegistry, credential_name,
                           plugin_options)
from app.requests_store import RequestStore, Status
from app.schemas import ProviderIn
from app.states import StateStore
from app.worker import WorkerPool

log = logging.getLogger(__name__)
router = APIRouter()

UserId = Path(pattern=USER_ID_PATTERN)


@dataclass
class Services:
    settings: Settings
    backend: TokenBackend
    providers: ProviderRegistry
    states: StateStore
    requests: RequestStore
    workers: WorkerPool


def services(request: Request) -> Services:
    return request.app.state.services


def _provider_or_404(svc: Services, name: str) -> Provider:
    provider = svc.providers.get(name)
    if provider is None:
        raise HTTPException(404, "unknown provider")
    return provider


@router.get("/healthz")
async def healthz() -> dict[str, str]:
    return {"status": "ok"}


@router.get("/readyz")
async def readyz(response: Response, svc: Services = Depends(services)) -> dict[str, str]:
    if not await svc.backend.healthy():
        response.status_code = 503
        return {"status": "openbao unavailable"}
    return {"status": "ready"}


@router.post("/providers", status_code=201)
async def register_provider(body: ProviderIn, response: Response,
                            svc: Services = Depends(services)) -> dict:
    if body.name in RESERVED_NAMES:
        raise HTTPException(422, "provider name is reserved")
    try:
        options = plugin_options(body.type, body.issuer_url, body.auth_url, body.token_url)
    except ValueError as exc:
        raise HTTPException(422, str(exc)) from None
    try:
        await svc.backend.put_server(body.name, body.type, body.client_id,
                                     body.client_secret.get_secret_value(), options)
    except BaoError as exc:
        log.warning("register provider=%s failed status=%s", body.name, exc.status)
        raise HTTPException(502, "could not store provider in OpenBao") from None
    scopes = tuple(body.scopes) if body.scopes is not None else PROVIDER_TYPES[body.type]
    if not svc.providers.put(Provider(body.name, body.type, scopes)):
        response.status_code = 200
    log.info("registered provider=%s type=%s", body.name, body.type)
    return {"name": body.name, "type": body.type, "scopes": list(scopes)}


@router.get("/providers")
async def list_providers(svc: Services = Depends(services)) -> list[dict]:
    return [{"name": p.name, "type": p.type, "scopes": list(p.scopes)}
            for p in svc.providers.all()]


@router.post("/providers/{provider}/users/{user}/connect")
async def connect(provider: str, user: str = UserId,
                  svc: Services = Depends(services)) -> dict[str, str]:
    p = _provider_or_404(svc, provider)
    state = svc.states.issue(p.name, user)
    try:
        url = await svc.backend.auth_code_url(p.name, state, svc.settings.redirect_url,
                                              list(p.scopes))
    except BaoError as exc:
        svc.states.consume(state)
        log.warning("auth-code-url provider=%s failed status=%s", p.name, exc.status)
        raise HTTPException(502, "could not build authorization URL") from None
    return {"auth_url": url, "state": state}


@router.get("/callback")
async def callback(state: str = "", code: str = "", error: str = "",
                   svc: Services = Depends(services)) -> dict[str, str]:
    pending = svc.states.consume(state) if state else None
    if error:
        raise HTTPException(400, "provider denied or failed the authorization")
    if pending is None:
        raise HTTPException(400, "invalid or expired state")
    if not code:
        raise HTTPException(400, "missing code")
    cred = credential_name(pending.provider, pending.user)
    try:
        await svc.backend.exchange_code(cred, pending.provider, code,
                                        svc.settings.redirect_url)
    except BaoError as exc:
        log.warning("code exchange provider=%s user=%s failed status=%s",
                    pending.provider, pending.user, exc.status)
        raise HTTPException(502, "code exchange failed") from None
    log.info("connected provider=%s user=%s", pending.provider, pending.user)
    return {"status": "connected", "provider": pending.provider, "user": pending.user}


@router.get("/requests/{request_id}")
async def get_request(request_id: str, response: Response,
                      svc: Services = Depends(services)) -> dict:
    req = svc.requests.get(request_id)
    if req is None:
        raise HTTPException(404, "unknown or expired request")
    body: dict = {"id": req.id, "status": req.status.value,
                  "provider": req.provider, "user": req.user}
    if req.status is Status.DONE:
        body["access_token"] = req.access_token
        response.headers["Cache-Control"] = "no-store"
    elif req.status is Status.FAILED:
        body["error"] = req.error
    else:
        response.status_code = 202
        response.headers["Retry-After"] = "1"
    return body


@router.get("/{provider}/{user}", status_code=202)
async def request_token(provider: str, response: Response, user: str = UserId,
                        svc: Services = Depends(services)) -> dict[str, str]:
    _provider_or_404(svc, provider)
    req = svc.requests.create(provider, user)
    if not svc.workers.submit(req.id):
        svc.requests.discard(req.id)
        raise HTTPException(503, "busy, retry later", headers={"Retry-After": "1"})
    location = f"/requests/{req.id}"
    response.headers["Location"] = location
    return {"id": req.id, "status": Status.PENDING.value, "location": location}
