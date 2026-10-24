from __future__ import annotations

import json
import os
import tempfile
from pathlib import Path
from typing import Any

from PIL import Image

from .models import TranscriptionSpan


def _result_payload(result: Any) -> dict[str, Any]:
    payload = getattr(result, "json", result)
    if callable(payload):
        payload = payload()
    if isinstance(payload, str):
        payload = json.loads(payload)
    if not isinstance(payload, dict):
        raise ValueError("PaddleOCR returned an invalid result")
    return payload.get("res", payload)


def parse_paddle_result(result: Any) -> list[TranscriptionSpan]:
    payload = _result_payload(result)
    texts = payload.get("rec_texts", [])
    scores = payload.get("rec_scores", [])
    polygons = payload.get("dt_polys", payload.get("rec_polys", []))
    spans: list[TranscriptionSpan] = []
    for ordinal, text in enumerate(texts):
        normalized = str(text).strip()
        if not normalized:
            continue
        confidence = float(scores[ordinal]) if ordinal < len(scores) else None
        geometry = polygons[ordinal] if ordinal < len(polygons) else None
        if hasattr(geometry, "tolist"):
            geometry = geometry.tolist()
        spans.append(
            TranscriptionSpan(
                ordinal=len(spans),
                original_transcription=normalized,
                confidence=confidence,
                source_geometry=geometry,
            )
        )
    return spans


class ImageTranscriber:
    def __init__(self, language: str = "en", device: str = "cpu") -> None:
        # PaddleX reads these at import time. Keep its model and temporary
        # files in paths writable by the non-root worker user.
        os.environ.setdefault("PADDLEX_HOME", "/var/lib/archivelens/paddle-cache")
        os.environ.setdefault("PADDLEX_CACHE_DIR", "/tmp/paddlex/temp")
        os.environ.setdefault("PADDLE_PDX_CACHE_HOME", "/var/lib/archivelens/paddle-cache")
        os.environ.setdefault("PADDLE_HUB_HOME", "/var/lib/archivelens/paddle-cache/official_models")
        os.environ.setdefault("HUB_HOME", "/var/lib/archivelens/paddle-cache/official_models")
        os.environ.setdefault("TMPDIR", "/tmp")
        from paddleocr import PaddleOCR

        self.engine = PaddleOCR(
            lang=language,
            device=device,
            enable_mkldnn=False,
            use_doc_orientation_classify=False,
            use_doc_unwarping=False,
            use_textline_orientation=False,
        )

    def transcribe(self, source: Path) -> list[TranscriptionSpan]:
        with Image.open(source) as image:
            source_width, source_height = image.size
            geometry_scale = min(1.0, 1600 / source_width, 1600 / source_height)
            if geometry_scale < 1.0:
                # PaddleX was previously given the full-resolution source even
                # though geometry was scaled as if OCR saw a 1600px image.
                # Large camera scans could exhaust worker RAM before inference.
                resized = image.convert("RGB")
                resized.thumbnail((1600, 1600), Image.Resampling.LANCZOS)
                # The displayed preview is resized to the same 1600px bounds,
                # so OCR coordinates are already in preview-page coordinates.
                geometry_scale_x = geometry_scale_y = 1.0
                with tempfile.TemporaryDirectory(prefix="archivelens-ocr-") as temporary_directory:
                    reduced_source = Path(temporary_directory) / "page.png"
                    resized.save(reduced_source, format="PNG")
                    results = self.engine.predict(input=str(reduced_source))
            else:
                geometry_scale_x = geometry_scale_y = 1.0
                results = self.engine.predict(input=str(source))
        spans: list[TranscriptionSpan] = []
        for result in results:
            for span in parse_paddle_result(result):
                if span.source_geometry:
                    # Preview artifacts are capped at 1600px; geometry must
                    # use the exact OCR input dimensions, not original-source
                    # coordinates, so it aligns with the displayed page.
                    span.source_geometry = [[point[0] * geometry_scale_x, point[1] * geometry_scale_y] for point in span.source_geometry]
                span.ordinal = len(spans)
                spans.append(span)
        if not spans:
            raise ValueError("OCR returned no readable text")
        return spans
