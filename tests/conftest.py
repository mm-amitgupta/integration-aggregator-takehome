import time

import pytest
from fastapi.testclient import TestClient

from app.config import Settings
from app.main import create_app
from tests.fakes import FakeBackend


@pytest.fixture
def backend():
    return FakeBackend()


@pytest.fixture
def client(backend):
    app = create_app(Settings(workers=2, token_renew_seconds=0), backend=backend)
    with TestClient(app) as c:
        yield c


def poll(client, location, timeout=3.0):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        resp = client.get(location)
        if resp.status_code != 202:
            return resp
        time.sleep(0.02)
    raise AssertionError("request never finished")
