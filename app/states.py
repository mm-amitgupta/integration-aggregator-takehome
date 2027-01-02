"""OAuth `state` values for in-flight consent flows (CSRF protection)."""
from __future__ import annotations

import secrets
import time
from dataclasses import dataclass
from typing import Callable


@dataclass(frozen=True)
class PendingConnection:
    provider: str
    user: str
    expires_at: float


class StateStore:
    def __init__(self, ttl_seconds: int, clock: Callable[[], float] = time.monotonic):
        self._ttl = ttl_seconds
        self._clock = clock
        self._items: dict[str, PendingConnection] = {}

    def issue(self, provider: str, user: str) -> str:
        state = secrets.token_urlsafe(32)
        self._items[state] = PendingConnection(provider, user, self._clock() + self._ttl)
        return state

    def consume(self, state: str) -> PendingConnection | None:
        """Single use: a state is removed on first lookup, valid or not."""
        pending = self._items.pop(state, None)
        if pending is None or pending.expires_at < self._clock():
            return None
        return pending

    def purge(self) -> int:
        now = self._clock()
        expired = [s for s, p in self._items.items() if p.expires_at < now]
        for state in expired:
            del self._items[state]
        return len(expired)
