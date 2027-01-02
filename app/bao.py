"""Thin async client for the OpenBao endpoints this service uses.

Only the oauthapp secrets engine and token self-renewal are touched. Errors
never carry request or response bodies: those can contain client secrets,
authorization codes or tokens.
"""
from __future__ import annotations

from typing import Any, Protocol

import httpx


class BaoError(Exception):
    """OpenBao could not complete a call. Safe to log: no payloads inside."""

    def __init__(self, status: int, path: str) -> None:
        super().__init__(f"openbao returned {status} for {path}")
        self.status = status
        self.path = path


class BaoNotFound(BaoError):
    """The requested path (for example a credential) does not exist."""


class TokenBackend(Protocol):
    """What the API and workers need from OpenBao. Faked in tests."""

    async def put_server(
        self, name: str, provider: str, client_id: str, client_secret: str,
        options: dict[str, str],
    ) -> None: ...

    async def auth_code_url(
        self, server: str, state: str, redirect_url: str, scopes: list[str],
    ) -> str: ...

    async def exchange_code(
        self, cred: str, server: str, code: str, redirect_url: str,
    ) -> None: ...

    async def read_access_token(self, cred: str) -> str: ...

    async def healthy(self) -> bool: ...


class BaoClient:
    """TokenBackend backed by the openbao-plugin-secrets-oauthapp engine."""

    def __init__(
        self, addr: str, token: str, mount: str, timeout: float = 10.0,
        transport: httpx.AsyncBaseTransport | None = None,
    ) -> None:
        self._mount = mount.strip("/")
        self._http = httpx.AsyncClient(
            base_url=addr.rstrip("/"),
            timeout=timeout,
            headers={"X-Vault-Token": token},
            transport=transport,
        )

    async def close(self) -> None:
        await self._http.aclose()

    async def _call(
        self, method: str, path: str, body: dict[str, Any] | None = None,
    ) -> dict[str, Any]:
        try:
            resp = await self._http.request(method, f"/v1/{path}", json=body)
        except httpx.HTTPError:
            raise BaoError(0, path) from None
        if resp.status_code == 404:
            raise BaoNotFound(404, path)
        if resp.status_code >= 400:
            raise BaoError(resp.status_code, path)
        return resp.json() if resp.content else {}

    async def put_server(
        self, name: str, provider: str, client_id: str, client_secret: str,
        options: dict[str, str],
    ) -> None:
        body: dict[str, Any] = {
            "provider": provider,
            "client_id": client_id,
            "client_secret": client_secret,
        }
        if options:
            body["provider_options"] = options
        await self._call("PUT", f"{self._mount}/servers/{name}", body)

    async def auth_code_url(
        self, server: str, state: str, redirect_url: str, scopes: list[str],
    ) -> str:
        path = f"{self._mount}/auth-code-url"
        body = {"server": server, "state": state, "redirect_url": redirect_url,
                "scopes": scopes}
        url = (await self._call("PUT", path, body)).get("data", {}).get("url")
        if not url:
            raise BaoError(502, path)
        return url

    async def exchange_code(
        self, cred: str, server: str, code: str, redirect_url: str,
    ) -> None:
        body = {"server": server, "code": code, "redirect_url": redirect_url}
        await self._call("PUT", f"{self._mount}/creds/{cred}", body)

    async def read_access_token(self, cred: str) -> str:
        path = f"{self._mount}/creds/{cred}"
        token = (await self._call("GET", path)).get("data", {}).get("access_token")
        if not token:
            raise BaoError(502, path)
        return token

    async def renew_self(self) -> None:
        await self._call("POST", "auth/token/renew-self", {})

    async def healthy(self) -> bool:
        try:
            resp = await self._http.get("/v1/sys/health")
        except httpx.HTTPError:
            return False
        return resp.status_code == 200
