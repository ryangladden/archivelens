from __future__ import annotations

import json
import logging
import os
import tempfile
import warnings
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


class _ModelCacheNoticeFilter(logging.Filter):
    """Hide routine PaddleX cache/model-load INFO, not failures or other logs."""

    def filter(self, record: logging.LogRecord) -> bool:
        if record.levelno != logging.INFO:
            return True
        return not (record.msg == "Creating model: %s" or
                    isinstance(record.msg, str) and record.msg.startswith(
                        "Model files already exist. Using cached files. To redownload,"))


_MODEL_CACHE_NOTICE_FILTER = _ModelCacheNoticeFilter()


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
        paddle_logger = logging.getLogger("paddlex")
        if _MODEL_CACHE_NOTICE_FILTER not in paddle_logger.filters:
            paddle_logger.addFilter(_MODEL_CACHE_NOTICE_FILTER)
        # Paddle's optional JIT extension cache warning is irrelevant to our
        # prebuilt CPU inference wheels. Suppress only this warning during model
        # setup; other dependency warnings and model failures remain visible.
        with warnings.catch_warnings():
            warnings.filterwarnings("ignore", message=r"^No ccache found\.",
                                    category=UserWarning,
                                    module=r"^paddle\.utils\.cpp_extension\.extension_utils$")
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
            geometry_scale_x = geometry_scale_y = 1.0
            if geometry_scale < 1.0 or image.info.get("icc_profile"):
                # Bound large inputs; also sanitize legacy grayscale PNGs that
                # inherited an RGB ICC profile before libpng sees them in OCR.
                # Neither case changes coordinates relative to the preview.
                ocr_image = image.convert("RGB") if geometry_scale < 1.0 else image.copy()
                if geometry_scale < 1.0:
                    ocr_image.thumbnail((1600, 1600), Image.Resampling.LANCZOS)
                with tempfile.TemporaryDirectory(prefix="archivelens-ocr-") as temporary_directory:
                    reduced_source = Path(temporary_directory) / "page.png"
                    ocr_image.save(reduced_source, format="PNG", icc_profile=None)
                    results = self.engine.predict(input=str(reduced_source))
            else:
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
