"""Choose and generate attempt-scoped document artifacts."""

import asyncio
from pathlib import Path

from .artifacts import ArtifactFile, generate_document_artifacts, generate_pdf_artifacts
from .continuous_documents import generate_continuous_artifacts, is_continuous_document
from .tika_client import TikaTextExtractor
from .typed_documents import convert_rtf_to_html, convert_to_pdf, is_typed_document


async def generate_artifact_files(
    source_paths: list[Path], source_keys: list[str], output_directory: Path, tika_extractor: TikaTextExtractor
) -> list[ArtifactFile]:
    if len(source_paths) == 1 and is_continuous_document(source_keys[0]):
        rtf_html = await asyncio.to_thread(convert_rtf_to_html, source_paths[0], output_directory / "conversion") if Path(source_keys[0]).suffix.lower() == ".rtf" else None
        return await asyncio.to_thread(generate_continuous_artifacts, source_paths[0], source_keys[0], output_directory, rtf_html)
    if len(source_paths) == 1 and (Path(source_keys[0]).suffix.lower() == ".pdf" or is_typed_document(source_keys[0])):
        normalized_pdf: Path | None = None
        pdf_path = source_paths[0]
        if is_typed_document(source_keys[0]):
            normalized_pdf = await asyncio.to_thread(convert_to_pdf, source_paths[0], output_directory / "conversion")
            pdf_path = normalized_pdf
        tika_text = await tika_extractor.extract_pdf_text(pdf_path)
        return await asyncio.to_thread(
            generate_pdf_artifacts, pdf_path, output_directory, normalized_pdf, tika_text or None
        )
    return await asyncio.to_thread(generate_document_artifacts, source_paths, source_keys, output_directory)
