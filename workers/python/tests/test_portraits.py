from pathlib import Path
import tempfile
import unittest

from PIL import Image

from archive_worker.artifacts import InvalidSource
from archive_worker.portraits import validate_person_portrait


class PersonPortraitValidationTests(unittest.TestCase):
    def test_accepts_canonical_portrait(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            portrait = Path(directory) / "portrait.webp"
            Image.new("RGB", (512, 512), "#6d7f72").save(portrait, "WEBP")
            validate_person_portrait(portrait, "image/webp")

    def test_rejects_wrong_dimensions(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            portrait = Path(directory) / "portrait.webp"
            Image.new("RGB", (1024, 1024), "white").save(portrait, "WEBP")
            with self.assertRaises(InvalidSource):
                validate_person_portrait(portrait, "image/webp")

    def test_rejects_mismatched_format(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            portrait = Path(directory) / "portrait.webp"
            Image.new("RGB", (512, 512), "white").save(portrait, "PNG")
            with self.assertRaises(InvalidSource):
                validate_person_portrait(portrait, "image/webp")


if __name__ == "__main__":
    unittest.main()
