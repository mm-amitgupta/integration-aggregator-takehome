"""Provider metadata held in memory. Secrets never live here."""
from __future__ import annotations

from dataclasses import dataclass

# Plugin provider type -> default scopes.
PROVIDER_TYPES: dict[str, tuple[str, ...]] = {
    "github": ("read:user",),
    "google": ("openid", "email"),
    "gitlab": ("read_user",),
    "oidc": ("openid",),
    "custom": (),
}

# Names that would collide with fixed routes under GET /{provider}/{user}.
RESERVED_NAMES = frozenset({"providers", "requests", "callback", "healthz", "readyz"})

# No underscores in either, so "<provider>_<user>" credential names are unambiguous.
PROVIDER_NAME_PATTERN = r"^[a-z0-9][a-z0-9-]{0,31}$"
USER_ID_PATTERN = r"^[A-Za-z0-9][A-Za-z0-9.-]{0,63}$"


@dataclass(frozen=True)
class Provider:
    name: str
    type: str
    scopes: tuple[str, ...]


def plugin_options(
    provider_type: str, issuer_url: str | None, auth_url: str | None,
    token_url: str | None,
) -> dict[str, str]:
    """Build oauthapp provider_options. Raises ValueError on missing input."""
    if provider_type == "oidc":
        if not issuer_url:
            raise ValueError("issuer_url is required for type 'oidc'")
        return {"issuer_url": issuer_url}
    if provider_type == "custom":
        if not (auth_url and token_url):
            raise ValueError("auth_url and token_url are required for type 'custom'")
        return {"auth_code_url": auth_url, "token_url": token_url}
    return {}


def credential_name(provider: str, user: str) -> str:
    return f"{provider}_{user}"


class ProviderRegistry:
    def __init__(self) -> None:
        self._items: dict[str, Provider] = {}

    def put(self, provider: Provider) -> bool:
        """Store or replace. Returns True when the name is new."""
        created = provider.name not in self._items
        self._items[provider.name] = provider
        return created

    def get(self, name: str) -> Provider | None:
        return self._items.get(name)

    def all(self) -> list[Provider]:
        return sorted(self._items.values(), key=lambda p: p.name)
