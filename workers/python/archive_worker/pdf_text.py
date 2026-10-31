from __future__ import annotations

from pathlib import Path
import json
import re

import pypdfium2 as pdfium

from .models import TranscriptionSpan


MINIMUM_ALPHANUMERIC_CHARACTERS = 20
PDFIUM_ARTIFACT_FORMAT = "archive-pdfium-spans-v1"


def decode_pdfium_spans(text: str) -> list[TranscriptionSpan]:
    """Validate the attempt-scoped PDFium transcript before accepting it."""
    from .errors import InvalidSource

    try:
        payload = json.loads(text)
        if not isinstance(payload, dict) or payload.get("format") != PDFIUM_ARTIFACT_FORMAT or not isinstance(payload.get("spans"), list):
            raise ValueError("invalid PDFium transcript format")
        spans = [TranscriptionSpan.model_validate(item) for item in payload["spans"]]
        if (not spans or [span.ordinal for span in spans] != list(range(len(spans))) or
            any(span.page_number < 1 or span.page_number > 100 or not span.original_transcription.strip() for span in spans)):
            raise ValueError("invalid PDFium span set")
        return spans
    except (ValueError, TypeError, KeyError) as error:
        raise InvalidSource("the PDF text artifact is invalid") from error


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
                page_lines = _page_lines(text_page, position_converter, geometry_scale)
                # A partly scanned PDF must not silently lose pages. Until
                # mixed-mode transcription is supported, OCR the whole PDF.
                if not any(character.isalnum() for text, _ in page_lines for character in text):
                    return []
                for text, geometry in page_lines:
                    page_width = bitmap.width * geometry_scale
                    page_height = bitmap.height * geometry_scale
                    relative_geometry = [[min(1.0, max(0.0, x / page_width)), min(1.0, max(0.0, y / page_height))] for x, y in geometry]
                    spans.append(
                        TranscriptionSpan(
                            ordinal=len(spans),
                            span_type="text_block",
                            original_transcription=text,
                            page_number=page_number,
                            source_geometry=relative_geometry,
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
            _append_visual_line(lines, text, geometry)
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


def _append_visual_line(lines: list[tuple[str, list[list[float]]]], text: str, geometry: list[list[float]]) -> None:
    """Repair common PDFium fragments: punctuation rows and superscript ordinals."""
    text = re.sub(r"[\t \u00a0]+", " ", text).strip()
    text = re.sub(r"\s+([,.;:!?])", r"\1", text)
    if not text:
        return
    if lines:
        previous_text, previous_geometry = lines[-1]
        leading_punctuation = re.match(r"^([,.;:!?])\s*(.*)$", text)
        standalone_closer = re.fullmatch(r"[,.;:!?…”’\"')\]}]+", text)
        ordinal_suffix = re.match(r"^(st|nd|rd|th)\b\s*(.*)$", text, flags=re.IGNORECASE)
        if standalone_closer:
            lines[-1] = (previous_text.rstrip() + text, _merge_geometry(previous_geometry, geometry))
            return
        if leading_punctuation:
            text = leading_punctuation.group(1) + leading_punctuation.group(2)
            lines[-1] = (previous_text.rstrip() + text, _merge_geometry(previous_geometry, geometry))
            return
        if ordinal_suffix and re.search(r"\d\s*$", previous_text):
            suffix_tail = ordinal_suffix.group(2)
            separator = " " if suffix_tail else ""
            lines[-1] = (previous_text.rstrip() + ordinal_suffix.group(1) + separator + suffix_tail,
                         _merge_geometry(previous_geometry, geometry))
            return
    text = re.sub(r"(?<=\d)\s+(?=(?:st|nd|rd|th)\b)", "", text, flags=re.IGNORECASE)
    lines.append((text, geometry))


def _merge_geometry(first: list[list[float]], second: list[list[float]]) -> list[list[float]]:
    points = first + second
    left = min(point[0] for point in points)
    top = min(point[1] for point in points)
    right = max(point[0] for point in points)
    bottom = max(point[1] for point in points)
    return [[left, top], [right, top], [right, bottom], [left, bottom]]


def _starts_new_visual_line(previous: tuple[float, float, float, float], current: tuple[float, float, float, float]) -> bool:
    previous_center = (previous[1] + previous[3]) / 2
    current_center = (current[1] + current[3]) / 2
    previous_height = max(1.0, previous[3] - previous[1])
    current_height = max(1.0, current[3] - current[1])
    # Compare against the taller glyph. Using the shorter glyph makes raised
    # punctuation and superscript ordinal suffixes look like separate lines.
    return abs(previous_center - current_center) > max(2.0, max(previous_height, current_height) * 0.85)
