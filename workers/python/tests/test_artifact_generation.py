import asyncio
from pathlib import Path
from unittest.mock import AsyncMock

from archive_worker import artifact_generation


def test_continuous_source_uses_continuous_generator(monkeypatch, tmp_path) -> None:
    source = tmp_path / "source.txt"
    source.write_text("Dear Ada")
    generated = object()
    calls = []

    def generate(*args):
        calls.append(args)
        return [generated]

    monkeypatch.setattr(artifact_generation, "generate_continuous_artifacts", generate)
    tika = type("TikaStub", (), {"extract_pdf_text": AsyncMock()})()

    result = asyncio.run(artifact_generation.generate_artifact_files(
        [source], ["documents/document/original/source.txt"], tmp_path / "outputs", tika,
    ))

    assert result == [generated]
    assert calls == [(source, "documents/document/original/source.txt", tmp_path / "outputs", None)]
    tika.extract_pdf_text.assert_not_awaited()


def test_typed_source_converts_before_tika_and_pdf_generation(monkeypatch, tmp_path) -> None:
    source = tmp_path / "source.docx"
    normalized_pdf = tmp_path / "normalized.pdf"
    generated = object()
    calls = []

    def convert(path: Path, destination: Path) -> Path:
        calls.append(("convert", path, destination))
        return normalized_pdf

    def generate(*args):
        calls.append(("generate", *args))
        return [generated]

    monkeypatch.setattr(artifact_generation, "convert_to_pdf", convert)
    monkeypatch.setattr(artifact_generation, "generate_pdf_artifacts", generate)
    tika = type("TikaStub", (), {"extract_pdf_text": AsyncMock(return_value="Readable text")})()

    result = asyncio.run(artifact_generation.generate_artifact_files(
        [source], ["documents/document/original/source.docx"], tmp_path / "outputs", tika,
    ))

    assert result == [generated]
    tika.extract_pdf_text.assert_awaited_once_with(normalized_pdf)
    assert calls == [
        ("convert", source, tmp_path / "outputs" / "conversion"),
        ("generate", normalized_pdf, tmp_path / "outputs", normalized_pdf, "Readable text"),
    ]
