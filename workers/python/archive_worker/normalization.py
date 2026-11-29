import json
import re
from difflib import SequenceMatcher
from math import ceil

import httpx
from pydantic import BaseModel, Field, ValidationError

from .models import NormalizedSpan, Suggestion, SuggestionOption, TextSpan
from .reasoning import REASONING_LEVELS, ollama_think_value, openai_chat_reasoning_fields

ALLOWED_SUGGESTIONS = {"transcription_correction", "person", "relationship", "location"}
PROMPT_VERSION = "archive-normalization-v7-contextual-ocr"
TYPED_PROMPT_VERSION = "archive-normalization-typed-v5-conservative-extracted"
TIKA_PROMPT_VERSION = TYPED_PROMPT_VERSION  # legacy import for historical integrations
CONFIGURATION_VERSION = "structured-span-batches-v1"


class IncompleteSpanSetError(RuntimeError):
    """The model omitted or invented a span; retry the request in smaller batches."""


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
    if isinstance(error, IncompleteSpanSetError):
        return True
    if isinstance(error, httpx.HTTPStatusError):
        if getattr(error, "retryable", True) is False:
            return False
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
    alternatives: list[str] = Field(default_factory=list, max_length=8)
    confidence: float = Field(ge=0, le=1)


class ModelSpan(BaseModel):
    span_id: str
    normalized_content: str
    suggestions: list[ModelSuggestion] = Field(default_factory=list)


class ModelResult(BaseModel):
    spans: list[ModelSpan]


SCHEMA = ModelResult.model_json_schema()


class OllamaNormalizer:
    def __init__(self, endpoint: str, model: str, timeout: float, *, provider: str = "ollama", api_key: str = "",
                 ocr_backend: str = "generic", reasoning_level: str = "none"):
        if not endpoint:
            raise RuntimeError(f"{provider.upper()} endpoint is not configured")
        if provider not in {"ollama", "openai"}:
            raise ValueError("unsupported normalization provider")
        if provider == "openai" and not api_key:
            raise RuntimeError("OPENAI_API_KEY is required for OpenAI normalization")
        if (not isinstance(ocr_backend, str) or ocr_backend not in {"generic", "llama_cpp"}
                or (ocr_backend != "generic" and provider != "openai")):
            raise ValueError("unsupported OCR provider backend")
        if not isinstance(reasoning_level, str) or reasoning_level not in REASONING_LEVELS:
            raise ValueError("unsupported reasoning level")
        self.endpoint = endpoint.rstrip("/")
        self.model = model
        self.provider = provider
        self.ocr_backend = ocr_backend
        self.reasoning_level = reasoning_level
        headers = {"Authorization": f"Bearer {api_key}"} if api_key else {}
        self.client = httpx.AsyncClient(timeout=httpx.Timeout(timeout, connect=min(timeout, 10.0)), headers=headers)

    async def close(self) -> None:
        await self.client.aclose()

    async def normalize_resilient(self, spans: list[TextSpan], **kwargs) -> list[NormalizedSpan]:
        try:
            return await self.normalize(spans, **kwargs)
        except IncompleteSpanSetError:
            if len(spans) <= 1:
                raise
            midpoint = len(spans) // 2
            left = await self.normalize_resilient(spans[:midpoint], **kwargs)
            right = await self.normalize_resilient(spans[midpoint:], **kwargs)
            return left + right

    async def model_version(self) -> str:
        if self.provider == "openai":
            return self.model
        response = await self.client.get(f"{self.endpoint}/api/tags")
        response.raise_for_status()
        for item in response.json().get("models", []):
            if item.get("name") == self.model or item.get("model") == self.model:
                return item.get("digest") or self.model
        return self.model

    async def normalize(self, spans: list[TextSpan], *, source_method: str = "paddleocr",
                        transcription_suggestions: bool = True) -> list[NormalizedSpan]:
        source = {span.id: span.content for span in spans}
        typed_text = source_method in ("tika", "pdfium")
        instructions = (
            "Normalize extracted typed text conservatively for search. Preserve meaning, names, dates, and span identity. "
            "Return exactly one result for every span_id. Fix extraction whitespace and broken word spacing in normalized_content. "
            "The source is not OCR: do not suggest transcription corrections, spelling changes, or stylistic rewrites. "
            "Exhaustively inventory the entire provided batch: do not stop after the first name or relationship. Return a separate suggestion for every explicit person's name and every kinship-reference occurrence, across all spans, including names in lists and signatures. "
            "Suggest people and family relationships for human review. For every explicit person's name, emit a person suggestion "
            "whose original_text is the exact name in the source and whose suggested_text is the full name as written; "
            "do not infer missing name parts or suggest common nouns as people. For each explicit kinship reference such as "
            "'my wife' or 'my sister', emit a relationship suggestion: original_text is the exact phrase and suggested_text "
            "is only the concise relationship term (for example wife or sister). Do not infer who the person is. "
            "You may also suggest locations. Suggestion type must be person, relationship, or location. "
            "All original_text values must be exact, contiguous substrings of the input span. Do not invent facts."
        ) if typed_text else (
            "Return exactly one result for every span_id. Copy the original OCR text exactly into normalized_content: "
            "do not correct or rewrite any text directly. "
            + ("Propose transcription_correction only for a likely OCR recognition error when the surrounding text supports a specific reading. "
               "Do not flag valid words merely because another word is more common. Preserve unusual names, historical spelling, dialect, punctuation and capitalization unless clearly misread. "
               "If uncertain, omit the correction rather than guess; alternatives must each be plausible in context, not dictionary neighbors. "
               "A correction may have additional replacement options in alternatives. "
               if transcription_suggestions else "Do not propose transcription_correction suggestions. ") +
            "A correction may replace one word or a contiguous multi-word phrase "
            "within a single span; use the shortest complete phrase needed, including spaces between its words. "
            "For every suggestion, original_text must be an exact, contiguous substring of the input span; "
            "suggested_text must be the full replacement for that substring, not just one changed word. "
            "Do not split one phrase correction into overlapping suggestions, repeat unchanged text as a correction, "
            "or invent text or facts. Use confidence to reflect uncertainty; omit speculative entities. Exhaustively inventory the entire provided batch: do not stop after the first name or relationship. Return a separate suggestion for every explicit person's name and every kinship-reference occurrence, across all spans, including names in lists and signatures. Also identify every explicit person's name as a person suggestion: original_text must be "
            "the exact name in the source and suggested_text the full name as written, without inferring missing name parts. "
            "Identify every explicit kinship reference (for example 'my wife' or 'my sister') as a relationship suggestion: "
            "original_text is the exact phrase and suggested_text is only the concise relationship term (for example wife or sister). "
            "Do not infer the identity of the relative or mark common nouns as people. You may also identify locations. "
            "Suggestion type must be transcription_correction, person, relationship, or location."
        )
        if self.provider == "openai":
            instructions = ("Return a JSON object with a top-level spans array; each item must contain span_id, normalized_content, and suggestions. Use valid JSON only. " + instructions)
        messages = [
            {"role": "system", "content": instructions},
            {"role": "user", "content": json.dumps([span.model_dump() for span in spans], ensure_ascii=False)},
        ]
        if self.provider == "openai":
            request_body = {
                "model": self.model, "messages": messages, "temperature": 0,
                "max_completion_tokens": 4096, "response_format": {"type": "json_object"},
            }
            request_body.update(openai_chat_reasoning_fields(
                self.reasoning_level, llama_cpp=self.ocr_backend == "llama_cpp"))
            response = await self.client.post(f"{self.endpoint}/chat/completions", json=request_body)
        else:
            response = await self.client.post(f"{self.endpoint}/api/chat", json={
                "model": self.model, "stream": False, "think": ollama_think_value(self.reasoning_level),
                "format": SCHEMA, "options": {"temperature": 0, "num_predict": 4096}, "messages": messages,
            })
        response.raise_for_status()
        try:
            body = response.json()
            content = body["choices"][0]["message"]["content"] if self.provider == "openai" else body["message"]["content"]
            result = ModelResult.model_validate_json(content)
        except ValidationError as error:
            raise IncompleteSpanSetError("model provider returned an incomplete normalization response") from error
        by_id = {item.span_id: item for item in result.spans}
        if len(result.spans) != len(source) or set(by_id) != set(source):
            raise IncompleteSpanSetError("model provider returned an incomplete or unexpected span set")
        normalized: list[NormalizedSpan] = []
        for span in spans:
            item = by_id[span.id]
            effective_content = item.normalized_content if typed_text else span.content
            if not effective_content.strip():
                raise RuntimeError("model provider returned empty normalized content")
            suggestions: list[Suggestion] = []
            alignment = SequenceMatcher(a=span.content, b=effective_content)
            alignment_opcodes = alignment.get_opcodes()
            search_from = 0
            for proposed in item.suggestions:
                if proposed.type == "transcription_correction" and (typed_text or not transcription_suggestions):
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
                if proposed.type == "transcription_correction" and not proposed.alternatives:
                    change = minimal_word_change(original_text, suggested_text)
                    if change is None:
                        continue
                    prefix_length, original_text, suggested_text = change
                    offset += prefix_length
                content_range = map_source_range(
                    span.content,
                    effective_content,
                    offset,
                    len(original_text),
                    alignment_opcodes,
                )
                if content_range is None:
                    continue
                content_offset, content_length = content_range
                options: list[SuggestionOption] = []
                if proposed.type == "transcription_correction":
                    seen: set[str] = set()
                    for choice in [suggested_text, *proposed.alternatives]:
                        if (not choice.strip() or len(choice) > 2000 or choice == original_text or
                                choice in seen):
                            continue
                        seen.add(choice)
                        options.append(SuggestionOption(text=choice, source="llm"))
                        if len(options) == 8:
                            break
                    if not options:
                        continue
                    key = (offset, original_text)
                    existing = next((entry for entry in suggestions
                                     if entry.type == "transcription_correction" and
                                     (entry.source_offset, entry.original_text) == key), None)
                    if existing is not None:
                        for option in options:
                            if all(previous.text != option.text for previous in existing.options) and len(existing.options) < 8:
                                existing.options.append(option)
                        continue
                    suggested_text = options[0].text
                suggestions.append(Suggestion(
                    type=proposed.type, source_offset=offset, source_length=len(original_text),
                    content_offset=content_offset, content_length=content_length,
                    original_text=original_text, suggested_text=suggested_text,
                    confidence=proposed.confidence, options=options,
                ))
            normalized.append(NormalizedSpan(span_id=span.id, normalized_content=effective_content, suggestions=suggestions))
        return normalized
