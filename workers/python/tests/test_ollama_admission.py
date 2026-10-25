import asyncio

import pytest

from archive_worker import ollama_admission
from archive_worker.ollama_admission import OllamaAdmission


class FakeBackend:
    def __init__(self):
        self.owner = None

    async def ollama_admission(self, action, owner):
        if action == "acquire":
            if self.owner is not None:
                return False
            self.owner = owner
            return True
        if action == "renew":
            return self.owner == owner
        if action == "release" and self.owner == owner:
            self.owner = None
        return False


def test_separate_worker_instances_share_go_owned_admission():
    async def run():
        backend = FakeBackend()
        first, second = OllamaAdmission(backend), OllamaAdmission(backend)
        entered = asyncio.Event()

        async def contender():
            async with second.hold():
                entered.set()

        async with first.hold():
            pending = asyncio.create_task(contender())
            await asyncio.sleep(0.05)
            assert not entered.is_set()
        await asyncio.wait_for(pending, 2)
        assert entered.is_set() and backend.owner is None

    asyncio.run(run())


def test_renewal_loss_cancels_model_work_and_fails_closed(monkeypatch):
    monkeypatch.setattr(ollama_admission, "_RENEW_SECONDS", 0.01)

    class LostLeaseBackend(FakeBackend):
        async def ollama_admission(self, action, owner):
            if action == "renew":
                return False
            return await super().ollama_admission(action, owner)

    async def run():
        backend = LostLeaseBackend()
        with pytest.raises(ollama_admission.OllamaLeaseLost):
            async with OllamaAdmission(backend).hold():
                await asyncio.sleep(1)
        assert backend.owner is None

    asyncio.run(run())
