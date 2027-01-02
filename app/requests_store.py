"""In-memory state for async token requests.

Lifecycle: pending -> running -> done | failed. `claim` is the only way to
move out of pending, so a request is fulfilled at most once even if its id
is queued twice. All methods are synchronous and run on the event loop, so
no extra locking is needed.
"""
from __future__ import annotations

import time
import uuid
from dataclasses import dataclass
from enum import Enum
from typing import Callable


class Status(str, Enum):
    PENDING = "pending"
    RUNNING = "running"
    DONE = "done"
    FAILED = "failed"


@dataclass
class TokenRequest:
    id: str
    provider: str
    user: str
    status: Status = Status.PENDING
    access_token: str | None = None
    error: str | None = None
    finished_at: float | None = None


class RequestStore:
    def __init__(self, ttl_seconds: int, clock: Callable[[], float] = time.monotonic):
        self._ttl = ttl_seconds
        self._clock = clock
        self._items: dict[str, TokenRequest] = {}

    def create(self, provider: str, user: str) -> TokenRequest:
        req = TokenRequest(id=uuid.uuid4().hex, provider=provider, user=user)
        self._items[req.id] = req
        return req

    def get(self, request_id: str) -> TokenRequest | None:
        return self._items.get(request_id)

    def discard(self, request_id: str) -> None:
        self._items.pop(request_id, None)

    def claim(self, request_id: str) -> TokenRequest | None:
        req = self._items.get(request_id)
        if req is None or req.status is not Status.PENDING:
            return None
        req.status = Status.RUNNING
        return req

    def complete(self, request_id: str, access_token: str) -> None:
        req = self._items.get(request_id)
        if req is not None and req.status is Status.RUNNING:
            req.status, req.access_token = Status.DONE, access_token
            req.finished_at = self._clock()

    def fail(self, request_id: str, error: str) -> None:
        req = self._items.get(request_id)
        if req is not None and req.status is Status.RUNNING:
            req.status, req.error = Status.FAILED, error
            req.finished_at = self._clock()

    def purge(self) -> int:
        """Drop finished requests (and the tokens they hold) after the TTL."""
        cutoff = self._clock() - self._ttl
        old = [r.id for r in self._items.values()
               if r.finished_at is not None and r.finished_at < cutoff]
        for request_id in old:
            del self._items[request_id]
        return len(old)

    def __len__(self) -> int:
        return len(self._items)
