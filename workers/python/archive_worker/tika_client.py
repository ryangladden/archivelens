from __future__ import annotations

import asyncio
from pathlib import Path
from typing import Callable

import httpx


_REQUEST_CHUNK_BYTES = 1 << 20
_MAX_EXTRACTED_TEXT_BYTES = 64 << 20
_MINIMUM_ALPHANUMERIC_CHARACTERS = 20


class TikaTextExtractor:
    def __init__(
        self,
        endpoint: str,
        timeout_seconds: float,
        client_factory: Callable[..., httpx.AsyncClient] | None = None,
    ):
        self.endpoint = endpoint
        self.timeout_seconds = timeout_seconds
        self._client_factory = client_factory or httpx.AsyncClient

    async def extract_pdf_text(self, pdf_path: Path) -> str:
        if not self.endpoint:
            raise RuntimeError("TIKA_ENDPOINT is not configured")
        timeout = httpx.Timeout(self.timeout_seconds, connect=10.0)
        async with self._client_factory(timeout=timeout, follow_redirects=False) as client:
            async with client.stream(
                "PUT",
                self.endpoint,
                content=_read_chunks(pdf_path),
                headers={"Content-Type": "application/pdf", "Accept": "text/plain"},
            ) as response:
                response.raise_for_status()
                extracted = bytearray()
                async for chunk in response.aiter_bytes():
                    if len(extracted) + len(chunk) > _MAX_EXTRACTED_TEXT_BYTES:
                        raise RuntimeError("Tika extracted text exceeds the worker size limit")
                    extracted.extend(chunk)
        try:
            text = extracted.decode("utf-8-sig")
        except UnicodeDecodeError as error:
            raise RuntimeError("Tika returned text in an unsupported encoding") from error
        text = text.replace("\r\n", "\n").replace("\r", "\n").replace("\x00", "")
        text = "\n".join(line.rstrip() for line in text.split("\n")).strip()
        return text if sum(character.isalnum() for character in text) >= _MINIMUM_ALPHANUMERIC_CHARACTERS else ""


async def _read_chunks(path: Path):
    with path.open("rb") as source:
        while chunk := await asyncio.to_thread(source.read, _REQUEST_CHUNK_BYTES):
            yield chunk
