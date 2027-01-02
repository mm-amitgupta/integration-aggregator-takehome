"""In-memory stand-in for OpenBao + the oauthapp plugin."""
from __future__ import annotations

from app.bao import BaoError, BaoNotFound

GOOD_CODE = "good-code"


class FakeBackend:
    def __init__(self) -> None:
        self.servers: dict[str, dict] = {}
        self.creds: dict[str, str] = {}
        self.read_calls = 0

    async def put_server(self, name, provider, client_id, client_secret, options):
        self.servers[name] = {"provider": provider, "client_id": client_id,
                              "client_secret": client_secret, "options": options}

    async def auth_code_url(self, server, state, redirect_url, scopes):
        if server not in self.servers:
            raise BaoNotFound(404, f"servers/{server}")
        cid = self.servers[server]["client_id"]
        return f"https://provider.example/authorize?client_id={cid}&state={state}"

    async def exchange_code(self, cred, server, code, redirect_url):
        if code != GOOD_CODE:
            raise BaoError(400, f"creds/{cred}")
        self.creds[cred] = f"access-{cred}"

    async def read_access_token(self, cred):
        self.read_calls += 1
        if cred not in self.creds:
            raise BaoNotFound(404, f"creds/{cred}")
        return self.creds[cred]

    async def healthy(self):
        return True
