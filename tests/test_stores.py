import asyncio

from app.requests_store import RequestStore, Status
from app.states import StateStore
from app.worker import WorkerPool
from tests.fakes import FakeBackend


class Clock:
    def __init__(self):
        self.now = 0.0

    def __call__(self):
        return self.now


def test_request_claimed_once():
    store = RequestStore(ttl_seconds=60)
    req = store.create("github", "alice")
    assert store.claim(req.id) is req
    assert store.claim(req.id) is None
    store.complete(req.id, "tok")
    store.fail(req.id, "late")  # ignored: already done
    assert req.status is Status.DONE and req.error is None


def test_finished_requests_expire():
    clock = Clock()
    store = RequestStore(ttl_seconds=10, clock=clock)
    req = store.create("github", "alice")
    store.claim(req.id)
    store.complete(req.id, "tok")
    clock.now = 11
    assert store.purge() == 1 and store.get(req.id) is None


def test_state_expires():
    clock = Clock()
    states = StateStore(ttl_seconds=5, clock=clock)
    state = states.issue("github", "alice")
    clock.now = 6
    assert states.consume(state) is None


def test_duplicate_submission_fulfilled_once():
    async def scenario():
        backend = FakeBackend()
        backend.creds["github_alice"] = "tok"
        store = RequestStore(ttl_seconds=60)
        pool = WorkerPool(store, backend, size=3, queue_size=10)
        pool.start()
        req = store.create("github", "alice")
        for _ in range(3):
            assert pool.submit(req.id)
        await asyncio.sleep(0.05)
        await pool.stop()
        return backend.read_calls, req.status

    calls, status = asyncio.run(scenario())
    assert calls == 1 and status is Status.DONE


def test_full_queue_rejects():
    async def scenario():
        pool = WorkerPool(RequestStore(60), FakeBackend(), size=1, queue_size=1)
        return pool.submit("a"), pool.submit("b")

    assert asyncio.run(scenario()) == (True, False)
