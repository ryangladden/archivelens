"""Choose and generate attempt-scoped document artifacts."""

import asyncio
import json
from pathlib import Path

from .artifacts import ArtifactFile, generate_document_artifacts, generate_pdf_artifacts
from .continuous_documents import generate_continuous_artifacts, is_continuous_document
from .pdf_text import PDFIUM_ARTIFACT_FORMAT, extract_pdf_text
from .typed_documents import convert_rtf_to_html, convert_to_pdf, is_typed_document


async def generate_artifact_files(
    source_paths: list[Path], source_keys: list[str], output_directory: Path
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
        spans = await asyncio.to_thread(extract_pdf_text, pdf_path)
        # Keep the exact page-aware transcript and its geometry together. The
        # extracted_text artifact is consumed only by the worker, not the viewer.
        extracted = json.dumps({"format": PDFIUM_ARTIFACT_FORMAT, "spans": [span.model_dump() for span in spans]}, ensure_ascii=False) if spans else None
        return await asyncio.to_thread(generate_pdf_artifacts, pdf_path, output_directory, normalized_pdf, extracted)
    return await asyncio.to_thread(generate_document_artifacts, source_paths, source_keys, output_directory)
