import asyncio
from pathlib import Path

from archive_worker import artifact_generation
from archive_worker.models import TranscriptionSpan


def test_continuous_source_uses_continuous_generator(monkeypatch, tmp_path) -> None:
    source = tmp_path / "source.txt"
    source.write_text("Dear Ada")
    generated = object()
    calls = []

    def generate(*args):
        calls.append(args)
        return [generated]

    monkeypatch.setattr(artifact_generation, "generate_continuous_artifacts", generate)
    result = asyncio.run(artifact_generation.generate_artifact_files(
        [source], ["documents/document/original/source.txt"], tmp_path / "outputs",
    ))
    assert result == [generated]
    assert calls == [(source, "documents/document/original/source.txt", tmp_path / "outputs", None)]


def test_typed_source_converts_before_pdfium_and_pdf_generation(monkeypatch, tmp_path) -> None:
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
    monkeypatch.setattr(artifact_generation, "extract_pdf_text", lambda path: [TranscriptionSpan(ordinal=0, original_transcription="Readable text")])
    result = asyncio.run(artifact_generation.generate_artifact_files(
        [source], ["documents/document/original/source.docx"], tmp_path / "outputs",
    ))
    assert result == [generated]
    assert calls[0] == ("convert", source, tmp_path / "outputs" / "conversion")
    assert calls[1][:4] == ("generate", normalized_pdf, tmp_path / "outputs", normalized_pdf)
    assert '"format": "archive-pdfium-spans-v1"' in calls[1][4]


def test_pdf_without_extractable_text_uses_ocr_artifacts(monkeypatch, tmp_path) -> None:
    source = tmp_path / "source.pdf"
    monkeypatch.setattr(artifact_generation, "extract_pdf_text", lambda path: [])
    calls = []
    monkeypatch.setattr(artifact_generation, "generate_pdf_artifacts", lambda *args: calls.append(args) or [])
    asyncio.run(artifact_generation.generate_artifact_files(
        [source], ["documents/document/original/source.pdf"], tmp_path / "outputs",
    ))
    assert calls == [(source, tmp_path / "outputs", None, None)]
