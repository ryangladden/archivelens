import json

import httpx
from pydantic import BaseModel, Field

from .models import NormalizedSpan, Suggestion, TextSpan


ALLOWED_SUGGESTIONS = {"transcription_correction", "person", "relationship", "location"}
PROMPT_VERSION = "archive-normalization-v1"
TIKA_PROMPT_VERSION = "archive-normalization-tika-v1"
CONFIGURATION_VERSION = "structured-span-batches-v1"


def retryable_provider_error(error: Exception) -> bool:
    if isinstance(error, httpx.HTTPStatusError):
        return error.response.status_code in (408, 429) or error.response.status_code >= 500
    return isinstance(error, httpx.RequestError)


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
            "Normalize archival OCR conservatively. Preserve meaning, names, dates, and line identity. "
            "Return exactly one result for every span_id. Fix spacing and obvious OCR errors in normalized_content. "
            "Suggest uncertain transcription corrections and identify persons, kinship relationships, and locations. "
            "Suggestion type must be transcription_correction, person, relationship, or location. "
            "original_text must be an exact, contiguous substring of the input span. Do not invent facts."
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
                suggestions.append(Suggestion(
                    type=proposed.type, source_offset=offset, source_length=len(proposed.original_text),
                    original_text=proposed.original_text, suggested_text=proposed.suggested_text,
                    confidence=proposed.confidence,
                ))
            normalized.append(NormalizedSpan(span_id=span.id, normalized_content=item.normalized_content, suggestions=suggestions))
        return normalized
