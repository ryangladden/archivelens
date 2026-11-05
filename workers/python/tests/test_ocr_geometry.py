from pathlib import Path
import logging
import sys
import tempfile
import types
import unittest
import warnings
from unittest.mock import patch

from PIL import Image

from archive_worker.ocr import ImageTranscriber, _MODEL_CACHE_NOTICE_FILTER


class OCRGeometryTests(unittest.TestCase):
    def test_only_routine_paddlex_cache_notices_are_filtered(self) -> None:
        def record(level, message):
            return logging.LogRecord("paddlex", level, __file__, 1, message, (), None)

        self.assertFalse(_MODEL_CACHE_NOTICE_FILTER.filter(record(logging.INFO, "Creating model: %s")))
        self.assertFalse(_MODEL_CACHE_NOTICE_FILTER.filter(record(
            logging.INFO, "Model files already exist. Using cached files. To redownload, please delete the directory manually: /cache")))
        self.assertTrue(_MODEL_CACHE_NOTICE_FILTER.filter(record(logging.INFO, "Model downloaded")))
        self.assertTrue(_MODEL_CACHE_NOTICE_FILTER.filter(record(logging.WARNING, "Model files already exist. Using cached files. To redownload,")))
        self.assertTrue(_MODEL_CACHE_NOTICE_FILTER.filter(record(logging.ERROR, "Model load failed")))

    def test_optional_ccache_warning_is_scoped_to_model_setup(self) -> None:
        class FakePaddleOCR:
            def __init__(self, **kwargs):
                warnings.warn_explicit("No ccache found. Optional cache is absent.", UserWarning,
                                       "extension_utils.py", 1,
                                       module="paddle.utils.cpp_extension.extension_utils")
                warnings.warn("Other operational warning", UserWarning)

        with patch.dict(sys.modules, {"paddleocr": types.SimpleNamespace(PaddleOCR=FakePaddleOCR)}):
            with warnings.catch_warnings(record=True) as caught:
                warnings.simplefilter("always")
                ImageTranscriber()
        self.assertEqual([str(item.message) for item in caught], ["Other operational warning"])

    def test_legacy_grayscale_profile_is_removed_before_paddle_reads_png(self) -> None:
        received = []
        class FakePaddleOCR:
            def __init__(self, **kwargs):
                pass

            def predict(self, input):
                with Image.open(input) as image:
                    received.append((image.mode, image.size, "icc_profile" in image.info))
                return [{"res": {"rec_texts": ["line"], "rec_scores": [0.9], "dt_polys": []}}]

        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / "legacy.png"
            Image.new("L", (80, 40), "white").save(source, icc_profile=b"inherited RGB profile")
            with patch.dict(sys.modules, {"paddleocr": types.SimpleNamespace(PaddleOCR=FakePaddleOCR)}):
                self.assertEqual(len(ImageTranscriber().transcribe(source)), 1)
        self.assertEqual(received, [("L", (80, 40), False)])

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
