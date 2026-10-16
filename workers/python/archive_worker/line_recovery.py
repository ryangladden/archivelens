"""Perspective-crop a user-selected line from its orientation-corrected source."""

from math import hypot, isfinite
from pathlib import Path

from PIL import Image, UnidentifiedImageError


class InvalidLineSelection(ValueError):
    pass


class InvalidLineSource(ValueError):
    pass


def crop_line(source: Path, polygon: list[list[float]], destination: Path) -> None:
    if len(polygon) != 4 or any(len(point) != 2 for point in polygon):
        raise InvalidLineSelection("Choose four corners around one line")
    if any(not isfinite(value) or not 0 <= value <= 1 for point in polygon for value in point):
        raise InvalidLineSelection("The selected corners are outside the page")
    area = sum(
        polygon[index][0] * polygon[(index + 1) % 4][1]
        - polygon[(index + 1) % 4][0] * polygon[index][1]
        for index in range(4)
    ) / 2
    if not 0.00001 <= area <= 0.5:
        raise InvalidLineSelection("Choose a smaller, four-corner line area")
    cross_products = [
        (polygon[(index + 1) % 4][0] - polygon[index][0])
        * (polygon[(index + 2) % 4][1] - polygon[(index + 1) % 4][1])
        - (polygon[(index + 1) % 4][1] - polygon[index][1])
        * (polygon[(index + 2) % 4][0] - polygon[(index + 1) % 4][0])
        for index in range(4)
    ]
    if any(value <= 1e-8 for value in cross_products):
        raise InvalidLineSelection("The corners must go clockwise around the line")

    try:
        with Image.open(source) as opened:
            if opened.format != "PNG" or opened.width * opened.height > 80_000_000:
                raise InvalidLineSource("The transcription source is invalid")
            image = opened.convert("RGB")
    except (OSError, UnidentifiedImageError) as error:
        raise InvalidLineSource("The transcription source could not be opened") from error

    points = [(x * image.width, y * image.height) for x, y in polygon]
    width = round(max(hypot(points[1][0] - points[0][0], points[1][1] - points[0][1]),
                      hypot(points[2][0] - points[3][0], points[2][1] - points[3][1])))
    height = round(max(hypot(points[3][0] - points[0][0], points[3][1] - points[0][1]),
                       hypot(points[2][0] - points[1][0], points[2][1] - points[1][1])))
    if not 24 <= width <= 8192 or not 8 <= height <= 4096 or width * height > 20_000_000:
        raise InvalidLineSelection("The selected line is too small or too large")

    # Pillow's QUAD source order is upper-left, lower-left, lower-right, upper-right.
    quad = tuple(value for index in (0, 3, 2, 1) for value in points[index])
    image.transform((width, height), Image.Transform.QUAD, quad,
                    resample=Image.Resampling.BICUBIC).save(destination, "PNG")
