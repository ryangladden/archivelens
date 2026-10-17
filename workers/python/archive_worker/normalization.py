import json
import re
from difflib import SequenceMatcher
from math import ceil

import httpx
from pydantic import BaseModel, Field

from .models import NormalizedSpan, Suggestion, TextSpan


ALLOWED_SUGGESTIONS = {"transcription_correction", "person", "relationship", "location"}
PROMPT_VERSION = "archive-normalization-v3"
TIKA_PROMPT_VERSION = "archive-normalization-tika-v1"
CONFIGURATION_VERSION = "structured-span-batches-v1"


def minimal_word_change(original: str, replacement: str) -> tuple[int, str, str] | None:
    """Remove identical whole-word/separator tokens without splitting changed words."""
    original_tokens = re.findall(r"\w+|\W+", original, flags=re.UNICODE)
    replacement_tokens = re.findall(r"\w+|\W+", replacement, flags=re.UNICODE)
    prefix = 0
    while (prefix < len(original_tokens) and prefix < len(replacement_tokens)
           and original_tokens[prefix] == replacement_tokens[prefix]):
        prefix += 1
    if prefix == len(original_tokens) and prefix == len(replacement_tokens):
        return None
    suffix = 0
    while (suffix < len(original_tokens) - prefix and suffix < len(replacement_tokens) - prefix
           and original_tokens[-1 - suffix] == replacement_tokens[-1 - suffix]):
        suffix += 1
    start = sum(map(len, original_tokens[:prefix]))
    original_end = len(original) - sum(map(len, original_tokens[len(original_tokens) - suffix:])) if suffix else len(original)
    replacement_start = sum(map(len, replacement_tokens[:prefix]))
    replacement_end = len(replacement) - sum(map(len, replacement_tokens[len(replacement_tokens) - suffix:])) if suffix else len(replacement)
    changed_original = original[start:original_end]
    changed_replacement = replacement[replacement_start:replacement_end]
    # The suggestion contract requires nonempty source and replacement ranges.
    if not changed_original.strip() or not changed_replacement.strip():
        return 0, original, replacement
    return start, changed_original, changed_replacement


def retryable_provider_error(error: Exception) -> bool:
    if isinstance(error, httpx.HTTPStatusError):
        return error.response.status_code in (408, 429) or error.response.status_code >= 500
    return isinstance(error, httpx.RequestError)


def map_source_range(
    source: str,
    normalized: str,
    start: int,
    length: int,
    opcodes: list[tuple[str, int, int, int, int]] | None = None,
) -> tuple[int, int] | None:
    """Map a source code-point range onto normalized text using aligned characters."""
    end = start + length
    if opcodes is None:
        opcodes = SequenceMatcher(a=source, b=normalized).get_opcodes()
    has_substantive_deletion = any(
        tag == "delete"
        and max(start, source_start) < min(end, source_end)
        and source[max(start, source_start):min(end, source_end)].strip()
        for tag, source_start, source_end, _, _ in opcodes
    )
    has_replacement = any(
        tag == "replace" and max(start, source_start) < min(end, source_end)
        for tag, source_start, source_end, _, _ in opcodes
    )
    if has_substantive_deletion and not has_replacement:
        return None

    def map_boundary(position: int, *, right_bias: bool) -> int:
        if right_bias:
            insertions = [target_end for tag, source_start, _, _, target_end in opcodes if tag == "insert" and source_start == position]
            if insertions:
                return max(insertions)
        for tag, source_start, source_end, target_start, target_end in opcodes:
            if tag == "insert":
                if position == source_start:
                    return target_end if right_bias else target_start
                continue
            if source_start <= position <= source_end:
                if tag == "equal":
                    return target_start + (position - source_start)
                if source_end == source_start:
                    return target_end if right_bias else target_start
                ratio = (position - source_start) / (source_end - source_start)
                mapped = target_start + ratio * (target_end - target_start)
                return ceil(mapped) if right_bias else int(mapped)
        return len(normalized)

    mapped_start = map_boundary(start, right_bias=True)
    mapped_end = map_boundary(end, right_bias=False)
    if mapped_start < mapped_end and mapped_end <= len(normalized):
        return mapped_start, mapped_end - mapped_start
    if mapped_start >= mapped_end:
        for tag, source_start, source_end, target_start, target_end in opcodes:
            if tag == "replace" and max(start, source_start) < min(end, source_end) and target_start < target_end:
                if not normalized[target_start:target_end].strip():
                    return None
                return target_start, target_end - target_start
    if mapped_end > len(normalized):
        return None
    return None


class ModelSuggestion(BaseModel):
    type: str
    original_text: str
    suggested_text: str
    confidence: float = Field(ge=0, le=1)


class ModelSpan(BaseModel):
    span_id: str
    normalized_content: str
    suggestions: list[ModelSuggestion] = Field(default_factory=list)


class ModelResult(BaseModel):
    spans: list[ModelSpan]


SCHEMA = ModelResult.model_json_schema()


class OllamaNormalizer:
    def __init__(self, endpoint: str, model: str, timeout: float):
        if not endpoint:
            raise RuntimeError("OLLAMA_ENDPOINT is not configured")
        self.endpoint = endpoint
        self.model = model
        self.client = httpx.AsyncClient(timeout=httpx.Timeout(timeout, connect=10.0))

    async def close(self) -> None:
        await self.client.aclose()

    async def model_version(self) -> str:
        response = await self.client.get(f"{self.endpoint}/api/tags")
        response.raise_for_status()
        for item in response.json().get("models", []):
            if item.get("name") == self.model or item.get("model") == self.model:
                return item.get("digest") or self.model
        return self.model

    async def normalize(self, spans: list[TextSpan], *, source_method: str = "paddleocr") -> list[NormalizedSpan]:
        source = {span.id: span.content for span in spans}
        tika_text = source_method == "tika"
        instructions = (
            "Normalize extracted typed text conservatively for search. Preserve meaning, names, dates, and span identity. "
            "Return exactly one result for every span_id. Fix extraction whitespace and broken word spacing in normalized_content. "
            "The source is not OCR: do not suggest transcription corrections. "
            "You may suggest persons, kinship relationships, and locations. "
            "Suggestion type must be person, relationship, or location. "
            "original_text must be an exact, contiguous substring of the input span. Do not invent facts."
        ) if tika_text else (
            "Normalize archival OCR conservatively for search. Return exactly one result for every span_id; "
            "preserve line identity, meaning, names, and dates. In normalized_content, fix only unambiguous "
            "spacing and OCR errors. Leave uncertain text unchanged there and propose a transcription_correction "
            "for human review instead. A correction may replace one word or a contiguous multi-word phrase "
            "within a single span; use the shortest complete phrase needed, including spaces between its words. "
            "For every suggestion, original_text must be an exact, contiguous substring of the input span; "
            "suggested_text must be the full replacement for that substring, not just one changed word. "
            "Do not split one phrase correction into overlapping suggestions, repeat unchanged text as a correction, "
            "or invent text or facts. You may also identify persons, kinship relationships, and locations. "
            "Suggestion type must be transcription_correction, person, relationship, or location."
        )
        response = await self.client.post(
            f"{self.endpoint}/api/chat",
            json={
                "model": self.model,
                "stream": False,
                "think": False,
                "format": SCHEMA,
                "options": {"temperature": 0},
                "messages": [
                    {"role": "system", "content": instructions},
                    {"role": "user", "content": json.dumps([span.model_dump() for span in spans], ensure_ascii=False)},
                ],
            },
        )
        response.raise_for_status()
        result = ModelResult.model_validate_json(response.json()["message"]["content"])
        by_id = {item.span_id: item for item in result.spans}
        if set(by_id) != set(source):
            raise RuntimeError("Ollama returned an incomplete or unexpected span set")
        normalized: list[NormalizedSpan] = []
        for span in spans:
            item = by_id[span.id]
            if not item.normalized_content.strip():
                raise RuntimeError("Ollama returned empty normalized content")
            suggestions: list[Suggestion] = []
            alignment = SequenceMatcher(a=span.content, b=item.normalized_content)
            alignment_opcodes = alignment.get_opcodes()
            search_from = 0
            for proposed in item.suggestions:
                if tika_text and proposed.type == "transcription_correction":
                    continue
                if proposed.type not in ALLOWED_SUGGESTIONS or not proposed.original_text or not proposed.suggested_text:
                    continue
                offset = span.content.find(proposed.original_text, search_from)
                if offset < 0:
                    offset = span.content.find(proposed.original_text)
                if offset < 0:
                    continue
                search_from = offset + len(proposed.original_text)
                original_text = proposed.original_text
                suggested_text = proposed.suggested_text
                if proposed.type == "transcription_correction":
                    change = minimal_word_change(original_text, suggested_text)
                    if change is None:
                        continue
                    prefix_length, original_text, suggested_text = change
                    offset += prefix_length
                content_range = map_source_range(
                    span.content,
                    item.normalized_content,
                    offset,
                    len(original_text),
                    alignment_opcodes,
                )
                if content_range is None:
                    continue
                content_offset, content_length = content_range
                suggestions.append(Suggestion(
                    type=proposed.type, source_offset=offset, source_length=len(original_text),
                    content_offset=content_offset, content_length=content_length,
                    original_text=original_text, suggested_text=suggested_text,
                    confidence=proposed.confidence,
                ))
            normalized.append(NormalizedSpan(span_id=span.id, normalized_content=item.normalized_content, suggestions=suggestions))
        return normalized
