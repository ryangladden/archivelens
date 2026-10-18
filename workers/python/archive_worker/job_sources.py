"""Prepare artifact-job sources before accepting a worker attempt."""

import asyncio
from pathlib import Path

from .artifacts import InvalidSource, validate_source
from .backend import BackendClient
from .models import DispatchDetails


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
