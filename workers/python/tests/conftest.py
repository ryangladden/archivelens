from contextlib import asynccontextmanager

import pytest

from archive_worker.ollama_admission import OllamaAdmission


@pytest.fixture(autouse=True)
def isolate_ollama_admission(monkeypatch, request):
    # Unit tests must not depend on the Go API; admission protocol tests use
    # an isolated fake backend, while Go tests exercise the real Valkey lease.
    if request.module.__name__.endswith("test_ollama_admission"):
        return

    @asynccontextmanager
    async def hold(_self):
        yield

    monkeypatch.setattr(OllamaAdmission, "hold", hold)
