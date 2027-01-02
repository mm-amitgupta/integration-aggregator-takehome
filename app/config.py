"""Runtime configuration, read once from the environment."""
from __future__ import annotations

import os
from dataclasses import dataclass
from pathlib import Path


def _int(name: str, default: int) -> int:
    raw = os.environ.get(name, "")
    if raw == "":
        return default
    try:
        value = int(raw)
    except ValueError as exc:
        raise ValueError(f"{name} must be an integer") from exc
    if value < 0:
        raise ValueError(f"{name} must not be negative")
    return value


def _bao_token() -> str:
    """Prefer a mounted file (Kubernetes Secret volume) over an env var."""
    path = os.environ.get("BAO_TOKEN_FILE", "")
    if path:
        return Path(path).read_text(encoding="utf-8").strip()
    return os.environ.get("BAO_TOKEN", "")


@dataclass(frozen=True)
class Settings:
    bao_addr: str = "http://127.0.0.1:8200"
    bao_token: str = ""
    bao_mount: str = "oauth2"
    redirect_url: str = "http://localhost:8080/callback"
    workers: int = 4
    queue_size: int = 1000
    state_ttl_seconds: int = 600
    result_ttl_seconds: int = 60
    token_renew_seconds: int = 3600
    bao_timeout_seconds: float = 10.0
    log_level: str = "INFO"

    @classmethod
    def from_env(cls) -> "Settings":
        return cls(
            bao_addr=os.environ.get("BAO_ADDR", cls.bao_addr),
            bao_token=_bao_token(),
            bao_mount=os.environ.get("BAO_MOUNT", cls.bao_mount),
            redirect_url=os.environ.get("REDIRECT_URL", cls.redirect_url),
            workers=max(1, _int("WORKERS", cls.workers)),
            queue_size=max(1, _int("QUEUE_SIZE", cls.queue_size)),
            state_ttl_seconds=_int("STATE_TTL_SECONDS", cls.state_ttl_seconds),
            result_ttl_seconds=_int("RESULT_TTL_SECONDS", cls.result_ttl_seconds),
            token_renew_seconds=_int("TOKEN_RENEW_SECONDS", cls.token_renew_seconds),
            log_level=os.environ.get("LOG_LEVEL", cls.log_level).upper(),
        )
