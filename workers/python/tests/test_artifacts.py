from pathlib import Path
import tempfile
import unittest

from PIL import Image

from archive_worker.artifacts import (
    InvalidSource,
    PREVIEW_SIZE,
    THUMBNAIL_SIZE,
    generate_image_artifacts,
    generate_document_artifacts,
    _save_transcription_source,
    validate_image,
)


class ArtifactGenerationTests(unittest.TestCase):
    def test_generates_all_visual_artifacts(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / "source.jpg"
            Image.new("RGB", (2400, 1800), "#8d4d3d").save(source, "JPEG")

            validate_image(source, "documents/id/original/source.jpg", "image/jpeg")
            artifacts = generate_image_artifacts(source, root / "outputs")

            self.assertEqual(
                {artifact.kind for artifact in artifacts},
                {"thumbnail", "preview", "transcription_source"},
            )
            by_kind = {artifact.kind: artifact for artifact in artifacts}
            with Image.open(by_kind["thumbnail"].path) as thumbnail:
                self.assertEqual(thumbnail.size, THUMBNAIL_SIZE)
                self.assertEqual(thumbnail.format, "WEBP")
            with Image.open(by_kind["preview"].path) as preview:
                self.assertLessEqual(preview.width, PREVIEW_SIZE[0])
                self.assertLessEqual(preview.height, PREVIEW_SIZE[1])
                self.assertEqual(preview.format, "WEBP")
            with Image.open(by_kind["transcription_source"].path) as transcription:
                self.assertEqual(transcription.size, (1600, 1200))
                self.assertEqual(transcription.mode, "L")
                self.assertEqual(transcription.format, "PNG")

    def test_grayscale_ocr_source_does_not_inherit_rgb_icc_profile(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            destination = Path(directory) / "ocr.png"
            image = Image.new("RGB", (40, 30), "white")
            image.info["icc_profile"] = b"embedded RGB profile from original"
            _save_transcription_source(image, destination)
            with Image.open(destination) as result:
                self.assertEqual(result.mode, "L")
                self.assertNotIn("icc_profile", result.info)
            self.assertNotIn(b"iCCP", destination.read_bytes())

    def test_rejects_mismatched_extension_and_content_type(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / "source"
            Image.new("RGB", (20, 20), "white").save(source, "PNG")
            with self.assertRaises(InvalidSource):
                validate_image(source, "documents/id/original/source.jpg", "image/jpeg")
            with self.assertRaises(InvalidSource):
                validate_image(source, "documents/id/original/source.png", "image/jpeg")

    def test_accepts_generic_storage_content_type_after_inspecting_bytes(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / "source"
            Image.new("RGB", (20, 20), "white").save(source, "JPEG")

            validate_image(
                source,
                "documents/id/original/source.jpeg",
                "application/octet-stream",
            )

    def test_multiframe_tiff_becomes_ordered_pages(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root=Path(directory); source=root/"pages.tiff"
            first=Image.new("RGB",(30,20),"red"); second=Image.new("RGB",(30,20),"blue")
            first.save(source,"TIFF",save_all=True,append_images=[second])
            validate_image(source,"documents/id/original/0001.tiff","image/tiff")
            artifacts=generate_document_artifacts([source],["documents/id/original/0001.tiff"],root/"outputs")
            self.assertEqual([(item.kind,item.page_number) for item in artifacts],[("thumbnail",1),("preview",1),("transcription_source",1),("preview",2),("transcription_source",2)])

    def test_pdf_is_rendered_to_pages(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root=Path(directory); source=root/"scan.pdf"
            first=Image.new("RGB",(120,80),"white"); second=Image.new("RGB",(120,80),"gray")
            first.save(source,"PDF",save_all=True,append_images=[second])
            validate_image(source,"documents/id/original/0001.pdf","application/pdf")
            artifacts=generate_document_artifacts([source],["documents/id/original/0001.pdf"],root/"outputs")
            self.assertEqual(sum(item.kind=="preview" for item in artifacts),2)
            transcription = next(item for item in artifacts if item.kind == "transcription_source")
            with Image.open(transcription.path) as source_page:
                self.assertEqual(source_page.mode, "L")
                self.assertLessEqual(source_page.width, PREVIEW_SIZE[0])
                self.assertLessEqual(source_page.height, PREVIEW_SIZE[1])


if __name__ == "__main__":
    unittest.main()
