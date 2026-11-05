from dataclasses import dataclass
from pathlib import Path
import warnings

from PIL import Image, ImageOps, UnidentifiedImageError
from pillow_heif import register_heif_opener
import pypdfium2 as pdfium

from .errors import InvalidSource
from .typed_documents import is_typed_document, validate_typed_document


Image.MAX_IMAGE_PIXELS = 100_000_000
register_heif_opener()

THUMBNAIL_SIZE = (600, 370)
PREVIEW_SIZE = (1600, 1600)
SUPPORTED_FORMATS = {
    # Pillow reports some iPhone multi-picture JPEGs as MPO. The first image is
    # still a standards-compliant JPEG and is the frame used for our artifacts.
    ".jpg": (("JPEG", "MPO"), "image/jpeg"),
    ".jpeg": (("JPEG", "MPO"), "image/jpeg"),
    ".png": (("PNG",), "image/png"),
    ".webp": (("WEBP",), "image/webp"),
    ".tif": (("TIFF",), "image/tiff"),
    ".tiff": (("TIFF",), "image/tiff"),
    ".bmp": (("BMP",), "image/bmp"),
    ".heic": (("HEIF",), "image/heic"),
    ".heif": (("HEIF",), "image/heif"),
}


@dataclass(frozen=True)
class ArtifactFile:
    kind: str
    path: Path
    mime_type: str
    page_number: int = 1


def validate_source(path: Path, object_key: str, content_type: str) -> None:
    extension = Path(object_key).suffix.lower()
    if is_typed_document(object_key):
        validate_typed_document(path, object_key, content_type)
        return
    expected = SUPPORTED_FORMATS.get(extension)
    if expected is None:
        if extension == ".pdf" and content_type in ("application/pdf", "", "application/octet-stream"):
            try:
                document = pdfium.PdfDocument(path)
                if len(document) < 1 or len(document) > 100:
                    raise InvalidSource("a PDF must contain between 1 and 100 pages")
                document.close()
                return
            except InvalidSource:
                raise
            except Exception as error:
                raise InvalidSource("the source is not a readable PDF") from error
        raise InvalidSource(f"unsupported source extension: {extension or 'none'}")
    expected_formats, expected_mime = expected
    if content_type not in (expected_mime, "", "application/octet-stream"):
        raise InvalidSource("the stored content type does not match the file extension")
    try:
        with warnings.catch_warnings():
            warnings.simplefilter("error", Image.DecompressionBombWarning)
            with Image.open(path) as image:
                if image.format not in expected_formats:
                    raise InvalidSource("the detected image format does not match its extension")
                image.verify()
    except InvalidSource:
        raise
    except (Image.DecompressionBombError, Image.DecompressionBombWarning, UnidentifiedImageError, OSError) as error:
        raise InvalidSource("the source is not a safe, readable image") from error


def _normalize(image: Image.Image) -> Image.Image:
    image.load()
    oriented = ImageOps.exif_transpose(image)
    if oriented.mode in ("RGBA", "LA") or (oriented.mode == "P" and "transparency" in oriented.info):
        rgba = oriented.convert("RGBA")
        normalized = Image.new("RGB", rgba.size, "white")
        normalized.paste(rgba, mask=rgba.getchannel("A"))
        return normalized
    return oriented.convert("RGB")


def validate_image(path: Path, object_key: str, content_type: str) -> None:
    """Compatibility wrapper retained for portrait and existing callers."""
    validate_source(path, object_key, content_type)


def render_pages(sources: list[Path], object_keys: list[str]) -> list[Image.Image]:
    pages: list[Image.Image] = []
    for source, key in zip(sources, object_keys, strict=True):
        if Path(key).suffix.lower() == ".pdf":
            try:
                document = pdfium.PdfDocument(source)
                for page_index in range(len(document)):
                    page = document[page_index]
                    if page.get_width() * 2 * page.get_height() * 2 > Image.MAX_IMAGE_PIXELS:
                        raise InvalidSource("a rendered PDF page exceeds the pixel limit")
                    bitmap = page.render(scale=2.0)
                    pages.append(bitmap.to_pil().convert("RGB"))
                document.close()
            except Exception as error:
                raise InvalidSource("the PDF pages could not be rendered") from error
            continue
        try:
            with Image.open(source) as opened:
                frame_count = getattr(opened, "n_frames", 1) if opened.format == "TIFF" else 1
                for frame in range(frame_count):
                    opened.seek(frame)
                    pages.append(_normalize(opened.copy()))
        except (UnidentifiedImageError, OSError) as error:
            raise InvalidSource("the source image could not be decoded") from error
        if len(pages) > 100:
            raise InvalidSource("a document can contain at most 100 pages")
    return pages


def _save_transcription_source(image: Image.Image, destination: Path) -> None:
    # Full-resolution RGB PNGs can be many times larger than the uploaded JPEGs.
    # OCR needs a readable page, not the original color depth; matching preview
    # dimensions also bounds a 100-page grayscale source set below 250 MiB.
    source = image.copy()
    source.thumbnail(PREVIEW_SIZE, Image.Resampling.LANCZOS)
    # Pillow can carry an RGB ICC profile through grayscale conversion. Writing
    # that profile into an L-mode PNG makes libpng warn on the OCR input.
    ImageOps.grayscale(source).save(destination, "PNG", optimize=True, icc_profile=None)


def generate_document_artifacts(sources: list[Path], object_keys: list[str], destination: Path) -> list[ArtifactFile]:
    destination.mkdir(parents=True, exist_ok=True)
    pages = render_pages(sources, object_keys)
    if not pages:
        raise InvalidSource("the document did not contain any pages")
    artifacts: list[ArtifactFile] = []
    thumbnail_path = destination / "thumbnail.webp"
    ImageOps.fit(pages[0], THUMBNAIL_SIZE, method=Image.Resampling.LANCZOS).save(thumbnail_path, "WEBP", quality=82, method=6)
    artifacts.append(ArtifactFile("thumbnail", thumbnail_path, "image/webp", 1))
    for page_number, normalized in enumerate(pages, 1):
        preview_path = destination / f"preview-{page_number:04d}.webp"
        transcription_path = destination / f"transcription-{page_number:04d}.png"
        preview = normalized.copy(); preview.thumbnail(PREVIEW_SIZE, Image.Resampling.LANCZOS)
        preview.save(preview_path, "WEBP", quality=88, method=6)
        _save_transcription_source(normalized, transcription_path)
        artifacts.extend([ArtifactFile("preview", preview_path, "image/webp", page_number), ArtifactFile("transcription_source", transcription_path, "image/png", page_number)])
    return artifacts


def generate_pdf_artifacts(
    pdf_path: Path,
    destination: Path,
    normalized_pdf: Path | None = None,
    extracted_text: str | None = None,
) -> list[ArtifactFile]:
    destination.mkdir(parents=True, exist_ok=True)
    document = pdfium.PdfDocument(pdf_path)
    try:
        if len(document) < 1 or len(document) > 100:
            raise InvalidSource("a PDF must contain between 1 and 100 pages")
        page_numbers = range(len(document)) if extracted_text is None else range(1)
        pages: list[Image.Image] = []
        for page_index in page_numbers:
            page = document[page_index]
            if page.get_width() * 2 * page.get_height() * 2 > Image.MAX_IMAGE_PIXELS:
                raise InvalidSource("a rendered PDF page exceeds the pixel limit")
            bitmap = page.render(scale=2.0)
            pages.append(bitmap.to_pil().convert("RGB"))
            bitmap.close()
            page.close()
    except InvalidSource:
        raise
    except Exception as error:
        raise InvalidSource("the PDF pages could not be rendered") from error
    finally:
        document.close()
    if not pages:
        raise InvalidSource("the PDF did not contain any pages")

    artifacts: list[ArtifactFile] = []
    if normalized_pdf is not None:
        artifacts.append(ArtifactFile("normalized_pdf", normalized_pdf, "application/pdf", 1))
    thumbnail_path = destination / "thumbnail.webp"
    ImageOps.fit(pages[0], THUMBNAIL_SIZE, method=Image.Resampling.LANCZOS).save(thumbnail_path, "WEBP", quality=82, method=6)
    artifacts.append(ArtifactFile("thumbnail", thumbnail_path, "image/webp", 1))
    if extracted_text is not None:
        extracted_path = destination / "extracted-text.txt"
        extracted_path.write_text(extracted_text, encoding="utf-8")
        artifacts.append(ArtifactFile("extracted_text", extracted_path, "text/plain", 1))
        return artifacts

    for page_number, page in enumerate(pages, 1):
        preview_path = destination / f"preview-{page_number:04d}.webp"
        transcription_path = destination / f"transcription-{page_number:04d}.png"
        preview = page.copy()
        preview.thumbnail(PREVIEW_SIZE, Image.Resampling.LANCZOS)
        preview.save(preview_path, "WEBP", quality=88, method=6)
        _save_transcription_source(page, transcription_path)
        artifacts.extend([
            ArtifactFile("preview", preview_path, "image/webp", page_number),
            ArtifactFile("transcription_source", transcription_path, "image/png", page_number),
        ])
    return artifacts


def generate_image_artifacts(source: Path, destination: Path) -> list[ArtifactFile]:
    return generate_document_artifacts([source], [source.name], destination)
