from pathlib import Path
import sys
import tempfile
import types
import unittest
from unittest.mock import patch

from PIL import Image

from archive_worker.ocr import ImageTranscriber


class OCRGeometryTests(unittest.TestCase):
    def test_paddle_geometry_is_scaled_to_preview_dimensions(self) -> None:
        observed_dimensions = []
        class FakePaddleOCR:
            def __init__(self, **kwargs):
                pass

            def predict(self, input):
                with Image.open(input) as image:
                    observed_dimensions.append(image.size)
                return [{"res": {
                    "rec_texts": ["line"],
                    "rec_scores": [0.9],
                    "dt_polys": [[[320, 160], [640, 160], [640, 240], [320, 240]]],
                }}]

        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / "page.png"
            Image.new("RGB", (3200, 1600)).save(source)
            with patch.dict(sys.modules, {"paddleocr": types.SimpleNamespace(PaddleOCR=FakePaddleOCR)}):
                span = ImageTranscriber().transcribe(source)[0]
        self.assertEqual(span.source_geometry, [[320.0, 160.0], [640.0, 160.0], [640.0, 240.0], [320.0, 240.0]])
        self.assertEqual(observed_dimensions, [(1600, 800)])


if __name__ == "__main__":
    unittest.main()
