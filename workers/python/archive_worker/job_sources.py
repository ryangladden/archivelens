"""Prepare downloaded sources before accepting a worker attempt."""

import asyncio
from pathlib import Path

from .artifacts import InvalidSource, validate_source
from .backend import BackendClient
from .models import DispatchDetails
from .pdf_text import decode_pdfium_spans


async def download_artifact_sources(
    details: DispatchDetails, backend: BackendClient, directory: Path, maximum_source_bytes: int
) -> list[Path]:
    sources = details.sources or ([details.source] if details.source else [])
    if not sources:
        raise InvalidSource("the source request is missing")
    if any(source.method != "GET" or source.kind != "original" for source in sources):
        raise InvalidSource("a source request is invalid")
    if [source.page_number for source in sources] != list(range(1, len(sources) + 1)):
        raise InvalidSource("source pages are not contiguous")

    paths: list[Path] = []
    for index, source in enumerate(sources):
        path = directory / f"source-{index:04d}{Path(source.object_key).suffix}"
        content_type = await backend.download(source.url, path)
        await asyncio.to_thread(validate_source, path, source.object_key, content_type)
        paths.append(path)
    if sum(path.stat().st_size for path in paths) > maximum_source_bytes:
        raise InvalidSource("document sources exceed the worker size limit")
    return paths


async def download_transcription_sources(
    details: DispatchDetails, backend: BackendClient, directory: Path, maximum_source_bytes: int
) -> tuple[list[Path], Path | None]:
    source_paths: list[Path] = []
    extracted_text_path: Path | None = None
    total_source_bytes = 0
    for index, source in enumerate(details.sources or ([details.source] if details.source else [])):
        if source.method != "GET" or source.kind not in ("transcription_source", "extracted_text"):
            raise InvalidSource("the transcription source request is invalid")
        path = directory / f"source-{index:04d}{Path(source.object_key).suffix}"
        content_type = await backend.download(source.url, path)
        total_source_bytes += path.stat().st_size
        if total_source_bytes > maximum_source_bytes:
            raise InvalidSource("transcription sources exceed the worker size limit")
        if source.kind == "extracted_text":
            if extracted_text_path is not None:
                raise InvalidSource("the extracted text request contains duplicates")
            if content_type not in ("text/plain", "", "application/octet-stream"):
                raise InvalidSource("the extracted text content type is invalid")
            try:
                extracted_text_path = path
                text = path.read_text(encoding="utf-8-sig").replace("\x00", "").strip()
            except (OSError, UnicodeError) as error:
                raise InvalidSource("the extracted text artifact is unreadable") from error
            if not text or not any(character.isalnum() for character in text):
                raise InvalidSource("the extracted text artifact is empty")
            if text.startswith('{"format":'):
                await asyncio.to_thread(decode_pdfium_spans, text)
        else:
            await asyncio.to_thread(validate_source, path, source.object_key, content_type)
            source_paths.append(path)
    if bool(extracted_text_path) == bool(source_paths):
        raise InvalidSource("the transcription source request is invalid")
    return source_paths, extracted_text_path
