from pathlib import Path
import shutil
import tempfile
import unittest

from archive_worker.continuous_documents import generate_continuous_artifacts
from archive_worker.errors import InvalidSource
from archive_worker.typed_documents import convert_rtf_to_html, validate_typed_document


class ContinuousDocumentTests(unittest.TestCase):
    def test_markdown_formats_content_without_executing_raw_html(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / "letter.md"
            source.write_text("# A letter\n\n**Dear sister**, hello.\n\n<script>alert(1)</script>\n\n![external](https://example.com/tracker)", encoding="utf-8")
            artifacts = generate_continuous_artifacts(source, "0001.md", root / "outputs")
            self.assertEqual({item.kind for item in artifacts}, {"thumbnail", "continuous_html", "extracted_text"})
            html = (root / "outputs/continuous.html").read_text()
            text = (root / "outputs/extracted-text.txt").read_text()
            self.assertIn("<h1>A letter</h1>", html)
            self.assertIn("<strong>Dear sister</strong>", html)
            self.assertNotIn("<script", html)
            self.assertNotIn("<img", html)
            self.assertNotIn("https://example.com", html)
            self.assertIn("Dear sister", text)
            self.assertTrue((root / "outputs/thumbnail.webp").is_file())

    def test_plain_text_is_escaped_and_line_breaks_preserved(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / "notes.txt"
            source.write_text("First line\n<script>alert(1)</script> & text", encoding="utf-8")
            generate_continuous_artifacts(source, "0001.txt", root / "outputs")
            html = (root / "outputs/continuous.html").read_text()
            self.assertIn("First line\n&lt;script&gt;", html)
            self.assertNotIn("<script", html)

    def test_rtf_html_drops_embedded_media_links_and_attributes(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / "letter.rtf"
            source.write_text(r"{\rtf1\ansi Test}")
            generated = generate_continuous_artifacts(source, "0001.rtf", root / "outputs", '<p onclick="alert(1)"><b>Dear brother</b><img src="https://example.com/tracker"><a href="javascript:alert(1)">read</a></p>')
            html = next(item.path for item in generated if item.kind == "continuous_html").read_text()
            self.assertIn("<b>Dear brother</b>", html)
            self.assertNotIn("onclick", html)
            self.assertNotIn("<img", html)
            self.assertNotIn("href", html)
            self.assertNotIn("https://example.com", html)

    def test_empty_text_is_rejected_without_artifacts(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / "empty.txt"
            source.write_text("   ")
            with self.assertRaises(InvalidSource):
                generate_continuous_artifacts(source, "0001.txt", root / "outputs")
            self.assertFalse((root / "outputs").exists())

    def test_oversized_continuous_source_is_rejected(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / "oversized.md"
            with source.open("wb") as output:
                output.truncate((16 << 20) + 1)
            with self.assertRaisesRegex(InvalidSource, "16 MiB"):
                validate_typed_document(source, "0001.md", "text/markdown")

    @unittest.skipUnless(shutil.which("soffice"), "LibreOffice is installed in the worker image")
    def test_rtf_conversion_preserves_emphasis_without_pdf(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / "letter.rtf"
            source.write_text(r"{\rtf1\ansi Dear \b brother\b0\par A second line.}")
            converted = convert_rtf_to_html(source, root / "conversion")
            generate_continuous_artifacts(source, "0001.rtf", root / "outputs", converted)
            html = (root / "outputs/continuous.html").read_text()
            self.assertIn("<b>brother</b>", html)
            self.assertIn("A second line.", (root / "outputs/extracted-text.txt").read_text())
            self.assertFalse((root / "conversion/normalized.pdf").exists())


if __name__ == "__main__":
    unittest.main()
