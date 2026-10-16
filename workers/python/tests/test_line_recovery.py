import tempfile
import unittest
from pathlib import Path

from PIL import Image, ImageDraw

from archive_worker.line_recovery import InvalidLineSelection, InvalidLineSource, crop_line


class LineRecoveryTests(unittest.TestCase):
    def test_skewed_four_corner_crop_contains_selected_line(self) -> None:
        with tempfile.TemporaryDirectory() as temporary:
            source, result = Path(temporary) / "source.png", Path(temporary) / "line.png"
            image = Image.new("RGB", (400, 200), "white")
            ImageDraw.Draw(image).line((40, 70, 320, 95), fill="black", width=5)
            image.save(source)
            crop_line(source, [[0.08, 0.27], [0.82, 0.39], [0.81, 0.56], [0.07, 0.44]], result)
            with Image.open(result) as cropped:
                self.assertGreater(cropped.width, 250)
                self.assertGreater(cropped.height, 20)
                self.assertLess(cropped.convert("L").getextrema()[0], 100)

    def test_invalid_crossed_or_outside_selection_does_not_create_crop(self) -> None:
        with tempfile.TemporaryDirectory() as temporary:
            source, result = Path(temporary) / "source.png", Path(temporary) / "line.png"
            Image.new("RGB", (400, 200), "white").save(source)
            for points in (
                [[0.1, 0.1], [0.8, 0.2], [0.1, 0.2], [0.8, 0.1]],
                [[-0.1, 0.1], [0.8, 0.1], [0.8, 0.2], [0.1, 0.2]],
            ):
                with self.assertRaises(InvalidLineSelection):
                    crop_line(source, points, result)
                self.assertFalse(result.exists())

    def test_non_png_source_is_rejected(self) -> None:
        with tempfile.TemporaryDirectory() as temporary:
            source, result = Path(temporary) / "source.jpg", Path(temporary) / "line.png"
            Image.new("RGB", (400, 200), "white").save(source)
            with self.assertRaises(InvalidLineSource):
                crop_line(source, [[0.1, 0.1], [0.8, 0.1], [0.8, 0.2], [0.1, 0.2]], result)
            self.assertFalse(result.exists())
