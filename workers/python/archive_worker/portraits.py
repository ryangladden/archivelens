from pathlib import Path
import warnings

from PIL import Image, UnidentifiedImageError

from .artifacts import InvalidSource


def validate_person_portrait(path: Path, content_type: str, expected_size: int = 512) -> None:
    if content_type not in ("image/webp", "", "application/octet-stream"):
        raise InvalidSource("the stored content type is not image/webp")
    try:
        with warnings.catch_warnings():
            warnings.simplefilter("error", Image.DecompressionBombWarning)
            with Image.open(path) as image:
                if image.format != "WEBP":
                    raise InvalidSource("the portrait is not a WebP image")
                if image.size != (expected_size, expected_size):
                    raise InvalidSource(f"the portrait must be exactly {expected_size} by {expected_size} pixels")
                if getattr(image, "n_frames", 1) != 1 or getattr(image, "is_animated", False):
                    raise InvalidSource("animated portraits are not supported")
                image.load()
    except InvalidSource:
        raise
    except (Image.DecompressionBombError, Image.DecompressionBombWarning, UnidentifiedImageError, OSError) as error:
        raise InvalidSource("the portrait is not a safe, readable WebP image") from error
