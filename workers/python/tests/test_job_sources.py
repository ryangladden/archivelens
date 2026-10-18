import asyncio
from types import SimpleNamespace
from unittest.mock import AsyncMock

from PIL import Image
import pytest

from archive_worker.artifacts import InvalidSource
from archive_worker.backend import BackendError
from archive_worker.job_sources import download_artifact_sources, download_transcription_sources
from archive_worker.models import DispatchDetails, SignedRequest


def _details(*sources: SignedRequest, source: SignedRequest | None = None) -> DispatchDetails:
    return DispatchDetails(
        job_id="job", attempt_id="attempt", document_id="document",
        job_type="artifacts", state="queued", sources=list(sources), source=source,
    )


def _source(page: int, method: str = "GET", kind: str = "original") -> SignedRequest:
    return SignedRequest(
        kind=kind, method=method, url=f"http://storage/page-{page}",
        object_key=f"documents/document/original/page-{page}.png", page_number=page,
    )


def test_artifact_sources_download_in_page_order_and_validate_contents(tmp_path) -> None:
    async def download(url, destination):
        color = "red" if url.endswith("page-1") else "blue"
        Image.new("RGB", (32, 32), color).save(destination)
        return "image/png"

    backend = SimpleNamespace(download=AsyncMock(side_effect=download))
    paths = asyncio.run(download_artifact_sources(_details(_source(1), _source(2)), backend, tmp_path, 1_000_000))

    assert [path.name for path in paths] == ["source-0000.png", "source-0001.png"]
    assert [Image.open(path).getpixel((0, 0)) for path in paths] == [(255, 0, 0), (0, 0, 255)]
    assert backend.download.await_count == 2


@pytest.mark.parametrize("sources", [(), (_source(2), _source(1)), (_source(1), _source(1)), (_source(1, method="PUT"),), (_source(1, kind="preview"),)])
def test_invalid_artifact_source_contract_is_rejected_before_download(tmp_path, sources) -> None:
    backend = SimpleNamespace(download=AsyncMock())
    with pytest.raises(InvalidSource):
        asyncio.run(download_artifact_sources(_details(*sources), backend, tmp_path, 1_000_000))
    backend.download.assert_not_awaited()


def test_artifact_source_fallback_and_size_limit(tmp_path) -> None:
    async def download(_, destination):
        Image.new("RGB", (32, 32), "white").save(destination)
        return "image/png"

    backend = SimpleNamespace(download=AsyncMock(side_effect=download))
    with pytest.raises(InvalidSource, match="size limit"):
        asyncio.run(download_artifact_sources(_details(source=_source(1)), backend, tmp_path, 1))
    backend.download.assert_awaited_once()


def test_artifact_source_download_failure_is_preserved(tmp_path) -> None:
    failure = BackendError("private storage detail", 503)
    backend = SimpleNamespace(download=AsyncMock(side_effect=failure))
    with pytest.raises(BackendError) as raised:
        asyncio.run(download_artifact_sources(_details(_source(1)), backend, tmp_path, 1_000_000))
    assert raised.value is failure


def _text_source(page: int = 1, method: str = "GET") -> SignedRequest:
    return SignedRequest(
        kind="extracted_text", method=method, url=f"http://storage/text-{page}",
        object_key=f"documents/document/extracted-text-{page}.txt", page_number=page,
    )


def test_transcription_text_source_is_checked_and_keeps_single_source_fallback(tmp_path) -> None:
    async def download(_, destination):
        destination.write_bytes(b"\xef\xbb\xbfDear\x00 Ada  ")
        return "text/plain"

    backend = SimpleNamespace(download=AsyncMock(side_effect=download))
    image_paths, text_path = asyncio.run(download_transcription_sources(_details(source=_text_source()), backend, tmp_path, 1_000_000))

    assert image_paths == []
    assert text_path == tmp_path / "source-0000.txt"
    backend.download.assert_awaited_once()


def test_transcription_visual_source_is_validated(tmp_path) -> None:
    async def download(_, destination):
        Image.new("RGB", (32, 32), "white").save(destination)
        return "image/png"

    backend = SimpleNamespace(download=AsyncMock(side_effect=download))
    image_paths, text_path = asyncio.run(download_transcription_sources(_details(_source(1, kind="transcription_source")), backend, tmp_path, 1_000_000))

    assert image_paths == [tmp_path / "source-0000.png"]
    assert text_path is None


def test_transcription_sources_reject_aggregate_size_over_limit(tmp_path) -> None:
    async def download(_, destination):
        Image.new("RGB", (32, 32), "white").save(destination)
        return "image/png"

    backend = SimpleNamespace(download=AsyncMock(side_effect=download))
    first = tmp_path / "sample.png"
    Image.new("RGB", (32, 32), "white").save(first)
    limit = first.stat().st_size + 1

    with pytest.raises(InvalidSource, match="size limit"):
        asyncio.run(download_transcription_sources(
            _details(_source(1, kind="transcription_source"), _source(2, kind="transcription_source")),
            backend, tmp_path, limit,
        ))

    assert backend.download.await_count == 2


def test_transcription_text_source_rejects_size_over_limit(tmp_path) -> None:
    async def download(_, destination):
        destination.write_text("Dear Ada")
        return "text/plain"

    backend = SimpleNamespace(download=AsyncMock(side_effect=download))
    with pytest.raises(InvalidSource, match="size limit"):
        asyncio.run(download_transcription_sources(_details(source=_text_source()), backend, tmp_path, 1))


@pytest.mark.parametrize("sources", [(), (_text_source(method="PUT"),), (_text_source(), _source(1, kind="transcription_source"))])
def test_transcription_source_contract_rejects_missing_mixed_or_wrong_method(tmp_path, sources) -> None:
    async def download(_, destination):
        if destination.suffix == ".txt":
            destination.write_text("Dear Ada")
            return "text/plain"
        Image.new("RGB", (32, 32), "white").save(destination)
        return "image/png"

    backend = SimpleNamespace(download=AsyncMock(side_effect=download))
    with pytest.raises(InvalidSource):
        asyncio.run(download_transcription_sources(_details(*sources), backend, tmp_path, 1_000_000))


@pytest.mark.parametrize("content_type,contents", [("text/html", b"Dear Ada"), ("text/plain", b"\xff"), ("text/plain", b"   ")])
def test_transcription_text_source_rejects_invalid_type_encoding_or_content(tmp_path, content_type, contents) -> None:
    async def download(_, destination):
        destination.write_bytes(contents)
        return content_type

    backend = SimpleNamespace(download=AsyncMock(side_effect=download))
    with pytest.raises(InvalidSource):
        asyncio.run(download_transcription_sources(_details(_text_source()), backend, tmp_path, 1_000_000))


def test_transcription_duplicate_extracted_text_is_rejected(tmp_path) -> None:
    async def download(_, destination):
        destination.write_text("Dear Ada")
        return "text/plain"

    backend = SimpleNamespace(download=AsyncMock(side_effect=download))
    with pytest.raises(InvalidSource, match="duplicates"):
        asyncio.run(download_transcription_sources(_details(_text_source(1), _text_source(2)), backend, tmp_path, 1_000_000))
    assert backend.download.await_count == 2
