import asyncio

import httpx
import pytest

from archive_worker import tika_client
from archive_worker.tika_client import TikaTextExtractor


def _extractor(handler) -> TikaTextExtractor:
    transport = httpx.MockTransport(handler)
    return TikaTextExtractor(
        "http://tika/tika", 30.0,
        client_factory=lambda **kwargs: httpx.AsyncClient(transport=transport, **kwargs),
    )


def test_extract_pdf_text_sends_pdf_and_normalizes_text(tmp_path) -> None:
    pdf = tmp_path / "source.pdf"
    pdf.write_bytes(b"%PDF-1.7 test")

    def respond(request: httpx.Request) -> httpx.Response:
        assert request.method == "PUT"
        assert request.headers["Content-Type"] == "application/pdf"
        assert request.headers["Accept"] == "text/plain"
        assert request.content == pdf.read_bytes()
        return httpx.Response(200, content=b"\xef\xbb\xbfThis is readable document text.\r\nNext line.\x00  ")

    assert asyncio.run(_extractor(respond).extract_pdf_text(pdf)) == "This is readable document text.\nNext line."


def test_extract_pdf_text_preserves_http_rejection(tmp_path) -> None:
    pdf = tmp_path / "source.pdf"
    pdf.write_bytes(b"%PDF-1.7 test")

    with pytest.raises(httpx.HTTPStatusError) as raised:
        asyncio.run(_extractor(lambda _: httpx.Response(400)).extract_pdf_text(pdf))

    assert raised.value.response.status_code == 400


def test_extract_pdf_text_preserves_timeout(tmp_path) -> None:
    pdf = tmp_path / "source.pdf"
    pdf.write_bytes(b"%PDF-1.7 test")

    def timeout(request: httpx.Request) -> httpx.Response:
        raise httpx.ReadTimeout("provider timeout", request=request)

    with pytest.raises(httpx.ReadTimeout):
        asyncio.run(_extractor(timeout).extract_pdf_text(pdf))


def test_extract_pdf_text_rejects_oversized_response(monkeypatch, tmp_path) -> None:
    monkeypatch.setattr(tika_client, "_MAX_EXTRACTED_TEXT_BYTES", 8)
    pdf = tmp_path / "source.pdf"
    pdf.write_bytes(b"%PDF-1.7 test")

    with pytest.raises(RuntimeError, match="size limit"):
        asyncio.run(_extractor(lambda _: httpx.Response(200, content=b"text larger than limit")).extract_pdf_text(pdf))


def test_extract_pdf_text_rejects_invalid_encoding(tmp_path) -> None:
    pdf = tmp_path / "source.pdf"
    pdf.write_bytes(b"%PDF-1.7 test")

    with pytest.raises(RuntimeError, match="unsupported encoding"):
        asyncio.run(_extractor(lambda _: httpx.Response(200, content=b"\xff\xfe\xff")).extract_pdf_text(pdf))
