"""Request bodies. Client secrets are SecretStr so they never print."""
from __future__ import annotations

from typing import Literal

from pydantic import BaseModel, ConfigDict, Field, SecretStr

from app.providers import PROVIDER_NAME_PATTERN


class ProviderIn(BaseModel):
    model_config = ConfigDict(extra="forbid")

    name: str = Field(pattern=PROVIDER_NAME_PATTERN)
    type: Literal["github", "google", "gitlab", "oidc", "custom"]
    client_id: str = Field(min_length=1, max_length=512)
    client_secret: SecretStr = Field(min_length=1, max_length=1024)
    scopes: list[str] | None = None
    issuer_url: str | None = None
    auth_url: str | None = None
    token_url: str | None = None
