from urllib.parse import parse_qs, urlparse

from tests.conftest import poll
from tests.fakes import GOOD_CODE

SECRET = "super-secret-value"


def register(client, name="github", **extra):
    body = {"name": name, "type": "github", "client_id": "cid", "client_secret": SECRET}
    body.update(extra)
    return client.post("/providers", json=body)


def connect(client, provider="github", user="alice"):
    resp = client.post(f"/providers/{provider}/users/{user}/connect")
    assert resp.status_code == 200
    return resp.json()


def test_register_stores_secret_only_in_backend(client, backend):
    resp = register(client)
    assert resp.status_code == 201
    assert SECRET not in resp.text
    assert backend.servers["github"]["client_secret"] == SECRET
    assert register(client).status_code == 200  # re-register updates


def test_validation_errors_do_not_echo_secret(client):
    resp = client.post("/providers", json={"name": "Bad Name", "type": "github",
                                           "client_id": "x", "client_secret": SECRET})
    assert resp.status_code == 422
    assert SECRET not in resp.text


def test_reserved_and_incomplete_providers_rejected(client):
    assert register(client, name="requests").status_code == 422
    assert register(client, name="corp", type="oidc").status_code == 422
    assert register(client, name="mock", type="custom").status_code == 422


def test_full_flow(client, backend):
    register(client)
    started = connect(client)
    assert parse_qs(urlparse(started["auth_url"]).query)["state"] == [started["state"]]

    cb = client.get("/callback", params={"code": GOOD_CODE, "state": started["state"]})
    assert cb.status_code == 200 and cb.json()["status"] == "connected"

    resp = client.get("/github/alice")
    assert resp.status_code == 202
    location = resp.headers["location"]
    done = poll(client, location)
    assert done.status_code == 200
    assert done.json()["status"] == "done"
    assert done.json()["access_token"] == "access-github_alice"
    assert done.headers["cache-control"] == "no-store"


def test_state_is_single_use_and_validated(client):
    register(client)
    started = connect(client)
    assert client.get("/callback", params={"code": GOOD_CODE, "state": "nope"}).status_code == 400
    ok = client.get("/callback", params={"code": GOOD_CODE, "state": started["state"]})
    assert ok.status_code == 200
    replay = client.get("/callback", params={"code": GOOD_CODE, "state": started["state"]})
    assert replay.status_code == 400


def test_failed_exchange_and_provider_error(client):
    register(client)
    bad = client.get("/callback", params={"code": "wrong", "state": connect(client)["state"]})
    assert bad.status_code == 502
    denied = client.get("/callback", params={"error": "access_denied",
                                             "state": connect(client)["state"]})
    assert denied.status_code == 400


def test_token_for_unconnected_user_fails(client):
    register(client)
    resp = client.get("/github/bob")
    result = poll(client, resp.headers["location"]).json()
    assert result["status"] == "failed" and result["error"] == "not_connected"
    assert "access_token" not in result


def test_unknown_provider_and_request(client):
    assert client.get("/nope/alice").status_code == 404
    assert client.get("/requests/doesnotexist").status_code == 404
    assert client.post("/providers/nope/users/alice/connect").status_code == 404


def test_health(client):
    assert client.get("/healthz").status_code == 200
    assert client.get("/readyz").status_code == 200
