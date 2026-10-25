"""Worker-side admission protocol; only the Go API talks to Valkey."""

import asyncio
from contextlib import asynccontextmanager, suppress
from uuid import uuid4

from .backend import BackendClient

_RENEW_SECONDS = 10


class OllamaLeaseLost(RuntimeError):
    pass


class OllamaAdmission:
    def __init__(self, backend: BackendClient):
        self.backend = backend

    @asynccontextmanager
    async def hold(self):
        token = str(uuid4())
        # Admission errors fail closed; a busy lease is polled without making
        # an Ollama request. The job heartbeat continues in the caller.
        while not await self.backend.ollama_admission("acquire", token):
            await asyncio.sleep(1)
        owner = asyncio.current_task()
        lost = asyncio.Event()

        async def renew():
            while True:
                await asyncio.sleep(_RENEW_SECONDS)
                try:
                    if await self.backend.ollama_admission("renew", token):
                        continue
                except Exception:
                    pass
                lost.set()
                if owner is not None:
                    owner.cancel()
                return

        renewal = asyncio.create_task(renew())
        try:
            try:
                yield
            except asyncio.CancelledError:
                if lost.is_set():
                    raise OllamaLeaseLost("Ollama admission lease was lost") from None
                raise
        finally:
            renewal.cancel()
            with suppress(asyncio.CancelledError):
                await renewal
            try:
                await asyncio.shield(self.backend.ollama_admission("release", token))
            except Exception:
                # Go's Valkey lease expires if the release request fails.
                pass
