from pathlib import Path
import shutil
import tempfile
import unittest
import zipfile

from archive_worker.artifacts import InvalidSource, generate_document_artifacts, validate_source
from archive_worker.pdf_text import extract_pdf_text
from archive_worker.typed_documents import validate_typed_document


class TypedDocumentTests(unittest.TestCase):
    def test_validates_docx_container_and_rejects_macros(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "letter.docx"
            with zipfile.ZipFile(path, "w") as archive:
                archive.writestr("[Content_Types].xml", "<Types/>")
                archive.writestr("word/document.xml", "<document/>")
            validate_typed_document(path, "documents/id/original/0001.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
            with zipfile.ZipFile(path, "a") as archive:
                archive.writestr("word/vbaProject.bin", b"macro")
            with self.assertRaises(InvalidSource):
                validate_typed_document(path, "documents/id/original/0001.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")

    def test_validates_open_document_media_type(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "letter.odt"
            with zipfile.ZipFile(path, "w") as archive:
                archive.writestr("mimetype", "application/vnd.oasis.opendocument.text")
                archive.writestr("content.xml", "<document/>")
            validate_typed_document(path, "documents/id/original/0001.odt", "application/vnd.oasis.opendocument.text")

    def test_plain_text_must_be_utf8(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "notes.txt"
            path.write_bytes(b"valid text \xff")
            with self.assertRaises(InvalidSource):
                validate_source(path, "documents/id/original/0001.txt", "text/plain")

    @unittest.skipUnless(shutil.which("soffice"), "LibreOffice is installed in the worker image")
    def test_text_document_generates_normalized_pdf_and_pages(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / "notes.txt"
            source.write_text("Archive Lens typed document conversion.\nSecond line.", encoding="utf-8")
            validate_source(source, "documents/id/original/0001.txt", "text/plain")
            artifacts = generate_document_artifacts([source], ["documents/id/original/0001.txt"], root / "outputs")
            normalized_pdf = next(artifact.path for artifact in artifacts if artifact.kind == "normalized_pdf")
            self.assertEqual(sum(artifact.kind == "preview" for artifact in artifacts), 1)
            spans = extract_pdf_text(normalized_pdf)
            self.assertIn("Archive Lens typed document conversion.", [span.original_transcription for span in spans])
            self.assertTrue(all(span.source_geometry for span in spans))


if __name__ == "__main__":
    unittest.main()
