from pathlib import Path
import resource
import shutil
import tempfile
import unittest
from unittest.mock import patch

from archive_worker.typed_documents import _conversion_limits, convert_rtf_to_html, convert_to_pdf


class ConversionLimitTests(unittest.TestCase):
    def test_conversion_keeps_cpu_file_size_and_fd_limits_without_host_uid_process_limit(self) -> None:
        with patch("archive_worker.typed_documents.resource.setrlimit") as set_limit:
            _conversion_limits()
        self.assertEqual(
            set_limit.call_args_list,
            [
                unittest.mock.call(resource.RLIMIT_CPU, (120, 120)),
                unittest.mock.call(resource.RLIMIT_FSIZE, (512 << 20, 512 << 20)),
                unittest.mock.call(resource.RLIMIT_NOFILE, (128, 128)),
            ],
        )

    @unittest.skipUnless(shutil.which("soffice"), "LibreOffice is not installed")
    def test_rtf_conversion_forks_and_preserves_text(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / "letter.rtf"
            source.write_text(r"{\rtf1\ansi Dear \b brother\b0\par A second line.}")
            html = convert_rtf_to_html(source, root / "rtf-output")
            self.assertIn("brother", html)
            self.assertIn("second line.", html)

    @unittest.skipUnless(shutil.which("soffice"), "LibreOffice is not installed")
    def test_paginated_conversion_produces_pdf(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / "letter.fodt"
            source.write_text('''<?xml version="1.0" encoding="UTF-8"?>
<office:document xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0"
 xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0"
 office:version="1.2" office:mimetype="application/vnd.oasis.opendocument.text">
 <office:body><office:text><text:p>Dear brother</text:p></office:text></office:body>
</office:document>''')
            self.assertTrue(convert_to_pdf(source, root / "pdf-output").read_bytes().startswith(b"%PDF-"))


if __name__ == "__main__":
    unittest.main()
