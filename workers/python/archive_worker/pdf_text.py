from __future__ import annotations

from pathlib import Path
import re

import pypdfium2 as pdfium

from .models import TranscriptionSpan


MINIMUM_ALPHANUMERIC_CHARACTERS = 20


def extract_pdf_text(pdf_path: Path) -> list[TranscriptionSpan]:
    document = pdfium.PdfDocument(pdf_path)
    spans: list[TranscriptionSpan] = []
    try:
        for page_number in range(1, len(document) + 1):
            page = document[page_number - 1]
            bitmap = page.render(scale=2.0)
            position_converter = bitmap.get_posconv(page)
            geometry_scale = min(1.0, 1600 / bitmap.width, 1600 / bitmap.height)
            text_page = page.get_textpage()
            try:
                for text, geometry in _page_lines(text_page, position_converter, geometry_scale):
                    spans.append(
                        TranscriptionSpan(
                            ordinal=len(spans),
                            original_transcription=text,
                            page_number=page_number,
                            source_geometry=geometry,
                        )
                    )
            finally:
                text_page.close()
                bitmap.close()
                page.close()
    finally:
        document.close()
    usable_characters = sum(character.isalnum() for span in spans for character in span.original_transcription)
    return spans if usable_characters >= MINIMUM_ALPHANUMERIC_CHARACTERS else []


def _page_lines(text_page, position_converter, geometry_scale: float = 1.0) -> list[tuple[str, list[list[float]]]]:
    lines: list[tuple[str, list[list[float]]]] = []
    text_parts: list[str] = []
    boxes: list[tuple[float, float, float, float]] = []
    previous_box: tuple[float, float, float, float] | None = None

    def flush() -> None:
        nonlocal text_parts, boxes, previous_box
        text = re.sub(r"[\t \u00a0]+", " ", "".join(text_parts)).strip()
        if text and boxes:
            left = min(box[0] for box in boxes)
            bottom = min(box[1] for box in boxes)
            right = max(box[2] for box in boxes)
            top = max(box[3] for box in boxes)
            corners = [
                position_converter.to_bitmap(left, top),
                position_converter.to_bitmap(right, top),
                position_converter.to_bitmap(right, bottom),
                position_converter.to_bitmap(left, bottom),
            ]
            xs = [point[0] for point in corners]
            ys = [point[1] for point in corners]
            geometry = [
                [float(min(xs) * geometry_scale), float(min(ys) * geometry_scale)],
                [float(max(xs) * geometry_scale), float(min(ys) * geometry_scale)],
                [float(max(xs) * geometry_scale), float(max(ys) * geometry_scale)],
                [float(min(xs) * geometry_scale), float(max(ys) * geometry_scale)],
            ]
            lines.append((text, geometry))
        text_parts = []
        boxes = []
        previous_box = None

    for index in range(text_page.count_chars()):
        character = text_page.get_text_range(index=index, count=1)
        if not character:
            continue
        if "\r" in character or "\n" in character:
            flush()
            continue
        try:
            box = text_page.get_charbox(index)
        except Exception:
            text_parts.append(character)
            continue
        if previous_box is not None and not character.isspace() and _starts_new_visual_line(previous_box, box):
            flush()
        text_parts.append(character)
        if not character.isspace():
            boxes.append(box)
            previous_box = box
    flush()
    return lines


def _starts_new_visual_line(previous: tuple[float, float, float, float], current: tuple[float, float, float, float]) -> bool:
    previous_center = (previous[1] + previous[3]) / 2
    current_center = (current[1] + current[3]) / 2
    previous_height = max(1.0, previous[3] - previous[1])
    current_height = max(1.0, current[3] - current[1])
    return abs(previous_center - current_center) > max(2.0, min(previous_height, current_height) * 0.65)
