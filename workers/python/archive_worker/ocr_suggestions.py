"""Independent, conservative text-only OCR review passes.

Only target spans can produce suggestions. Context is read-only and never persisted.
The worker computes Unicode code-point offsets from unique exact source quotes.
"""

import json
import logging
import re
from difflib import SequenceMatcher

import httpx
from pydantic import BaseModel, ConfigDict, ValidationError

from .models import NormalizedSpan, Suggestion, SuggestionOption, TextSpan
from .normalization import IncompleteSpanSetError, minimal_word_change
from .reasoning import REASONING_LEVELS, ollama_think_value, openai_chat_reasoning_fields

logger = logging.getLogger("archive-worker")


class Correction(BaseModel):
    model_config = ConfigDict(extra="forbid")
    span_id: str
    original: str
    replacement: str


class Corrections(BaseModel):
    model_config = ConfigDict(extra="forbid")
    corrections: list[Correction]


class Mention(BaseModel):
    model_config = ConfigDict(extra="forbid")
    span_id: str
    text: str


class Relationship(BaseModel):
    model_config = ConfigDict(extra="forbid")
    span_id: str
    text: str
    relationship: str


class Mentions(BaseModel):
    model_config = ConfigDict(extra="forbid")
    person_mentions: list[Mention]
    relationship_mentions: list[Relationship]
    location_mentions: list[Mention]


CORRECTION_PROMPT = (
    "Review OCR of written documents for probable character-recognition errors, not copyediting. Examine every TARGET "
    "span completely, including ordinary words, names, and terminology. Use CONTEXT and repeated words or names as "
    "evidence, but do not automatically normalize inconsistent names. A spelling that differs from modern standard "
    "English is not by itself an OCR error: preserve plausible original misspellings, historical spelling (connexion, "
    "honour, to-day), grammar, unusual wording, punctuation, capitalization, and line breaks unless character "
    "misrecognition is supported. Do not invent missing words or repair grammar. Look for possible OCR confusions "
    "(1/i/l, 0/o, rn/m, cl/d, broken or merged words) without assuming they are errors. Return minimal exact-source "
    "substring replacements, one per independent error; preserve the writer's wording and pronoun case. Use CONTEXT "
    "for evidence only; corrections may target TARGET spans only. Do not provide offsets. Prefer omission when the "
    "source is ambiguous. Do not loop or repeatedly reconsider candidates; evaluate each target once, then return "
    "the final JSON immediately.\n\n"
    "Return exactly this JSON object, with no other text:\n"
    '{"corrections":[{"span_id":"example-span","original":"rnission","replacement":"mission"}]}\n'
    "Each correction must contain exactly the three string fields span_id, original, and replacement. Quote original "
    "exactly as it appears in that target span. If no correction is justified, return {\"corrections\":[]}."
)
MENTION_PROMPT = (
    "Extract explicit textual mentions from OCR of written documents. Examine every TARGET span completely. Return "
    "each explicit personal-name occurrence separately, including single names, OCR-distorted spellings, lists, "
    "greetings, signoffs, and signatures; do not join people into one mention. Quote exact substrings and target "
    "span IDs. Do not infer identity, author, addressee, signatory, missing name parts, or a name from context. "
    "Omit ambiguous OCR text that is not recognizably a name; exclude honorifics when the name is independently "
    "identifiable, and do not treat locations, organizations, or common nouns as people. Report explicit kinship "
    "phrases in relationship_mentions, with relationship as only the concise kinship term, not an inferred identity. "
    "Report explicit named places in location_mentions without inferring a location. CONTEXT is read-only; all quotes "
    "must be exact substrings in TARGET spans. Do not provide offsets.\n\n"
    "Return exactly this JSON object, with no other text:\n"
    '{"person_mentions":[{"span_id":"example-span","text":"William Smith"}],'
    '"relationship_mentions":[{"span_id":"example-span","text":"my brother","relationship":"brother"}],'
    '"location_mentions":[{"span_id":"example-span","text":"Brazil"}]}\n'
    "Each field in each mention must be a string. If nothing is found, return {\"person_mentions\":[],"
    "\"relationship_mentions\":[],\"location_mentions\":[]}."
)


def _estimated_tokens(span: TextSpan) -> int:
    return max(1, (len(span.content) + 2) // 3)


def windows(spans: list[TextSpan], targets: int = 20, context: int = 5, budget: int = 3200):
    """Bound target/context text using the shared conservative 3-char token estimate.

    ``budget`` is reserved for span text; Settings separately reserves prompt/schema
    overhead and the completion allowance in the model context. Keep context on the
    same page. If page membership is absent, use ordinal order only among unknowns.
    """
    if targets < 1 or context < 0 or budget < 1:
        raise ValueError("invalid OCR window settings")
    index = 0
    while index < len(spans):
        end = index
        used = 0
        while end < len(spans) and end - index < targets and spans[end].page_number == spans[index].page_number:
            estimate = _estimated_tokens(spans[end])
            if estimate > budget:
                raise ValueError("OCR target exceeds window budget; split long spans first")
            if end > index and used + estimate > budget:
                break
            used += estimate
            end += 1
        remaining = max(0, budget - used)
        before, after = [], []
        for candidate in reversed(spans[max(0, index - context):index]):
            if candidate.page_number != spans[index].page_number:
                break
            estimate = _estimated_tokens(candidate)
            if estimate > remaining:
                break
            before.insert(0, candidate)
            remaining -= estimate
        for candidate in spans[end:end + context]:
            if candidate.page_number != spans[index].page_number:
                break
            estimate = _estimated_tokens(candidate)
            if estimate > remaining:
                break
            after.append(candidate)
            remaining -= estimate
        yield spans[index:end], before + after
        index = end


def _unique_exact_position(content: str, chunk: str, base: int, text: str) -> int | None:
    """Map a unique exact quote in this identified target chunk to source code points."""
    if not text.strip() or base < 0 or content[base:base + len(chunk)] != chunk:
        return None
    position = chunk.find(text)
    if position < 0 or chunk.find(text, position + 1) >= 0:
        return None
    absolute = base + position
    if content[absolute:absolute + len(text)] != text:
        return None
    return absolute


def _independent_edits(original: str, replacement: str) -> list[tuple[int, str, str]]:
    """Split only at identical, nonempty *word* context between changed ranges.

    A whitespace/punctuation-only gap is not evidence of separate edits.
    Punctuation-only changes borrow unchanged adjacent words for a nonempty,
    reviewable range; an unanchorable change is omitted, never expanded to a line.
    """
    source_tokens = re.findall(r"\w+|\W+", original, flags=re.UNICODE)
    target_tokens = re.findall(r"\w+|\W+", replacement, flags=re.UNICODE)
    offsets = [0]
    for token in source_tokens:
        offsets.append(offsets[-1] + len(token))
    changes: list[tuple[int, str, str]] = []
    for tag, a, b, c, d in SequenceMatcher(None, source_tokens, target_tokens, autojunk=False).get_opcodes():
        if tag == "equal":
            continue
        before, after = "".join(source_tokens[a:b]), "".join(target_tokens[c:d])
        if not before.strip() or not after.strip():
            # The review API requires nonempty source AND replacement. A
            # delimiter change between words needs both words (social media),
            # while a comma inserted after one word needs only that word.
            left = (a > 0 and c > 0 and source_tokens[a - 1] == target_tokens[c - 1]
                    and bool(re.fullmatch(r"\w+", source_tokens[a - 1])))
            right = (b < len(source_tokens) and d < len(target_tokens)
                     and source_tokens[b] == target_tokens[d]
                     and bool(re.fullmatch(r"\w+", source_tokens[b])))
            if before and not before.strip() and left and right:
                a -= 1
                b += 1
                c -= 1
                d += 1
            elif left:
                a -= 1
                c -= 1
            elif right:
                b += 1
                d += 1
            else:
                return []
            before, after = "".join(source_tokens[a:b]), "".join(target_tokens[c:d])
        if not before.strip() or not after.strip() or before == after:
            return []
        changes.append((offsets[a], before, after))
    if any(left[0] + len(left[1]) > right[0] for left, right in zip(changes, changes[1:])):
        return []
    # A split is safe only with unchanged whole words between each edit.
    if len(changes) == 1 or all(re.search(r"\w", original[left[0] + len(left[1]):right[0]])
                                    for left, right in zip(changes, changes[1:])):
        return changes
    single = minimal_word_change(original, replacement)
    # Do not resurrect a line-wide quote solely because punctuation had no
    # substantive source characters to anchor it.
    return [single] if single and single[1].strip() and single[2].strip() else []


def _grammatical_pronoun_swap(original: str, replacement: str) -> bool:
    # These are case changes, not plausible OCR-glyph repairs. Do not classify
    # punctuation or contractions as pronoun swaps.
    pairs = ({"i", "me"}, {"we", "us"}, {"he", "him"}, {"she", "her"},
             {"they", "them"}, {"who", "whom"})
    source_words = re.findall(r"\w+", original.casefold())
    target_words = re.findall(r"\w+", replacement.casefold())
    return (len(source_words) == len(target_words) and
            any(a != b and {a, b} in pairs for a, b in zip(source_words, target_words)))


def _person_ranges(text: str) -> list[tuple[int, str]]:
    """Split two clearly delimited full names; reject other coordinated quotes."""
    match = re.fullmatch(r"(.+?)\s+and\s+(.+)", text, flags=re.IGNORECASE)
    if not match:
        return [(0, text)] if not re.search(r"\band\b", text, flags=re.IGNORECASE) else []
    parts = [match.group(1), match.group(2)]
    for part in parts:
        words = part.split()
        if not (2 <= len(words) <= 4 and all(word[0].isupper() and word.isalpha() for word in words)):
            return []
    return [(match.start(i), match.group(i)) for i in (1, 2)]


def _split_long_spans(spans: list[TextSpan], budget: int) -> tuple[list[TextSpan], dict[str, tuple[str, int]]]:
    """Keep model input bounded without changing persistent span IDs or text.

    Prefer whitespace boundaries. A chunk's temporary ID and local offset are mapped
    back to the original span before it can be persisted.
    """
    # Match windows()' conservative ceil(chars / 3) estimate: each chunk fits
    # within the span-text token budget before prompt/schema overhead is added.
    maximum = max(1, budget * 3)
    chunks: list[TextSpan] = []
    origins: dict[str, tuple[str, int]] = {}
    for span in spans:
        if len(span.content) <= maximum:
            chunks.append(span)
            origins[span.id] = (span.id, 0)
            continue
        position = 0
        while position < len(span.content):
            end = min(len(span.content), position + maximum)
            if end < len(span.content):
                boundaries = [point for point in (span.content.find(" ", position + maximum // 2, end),
                                                   span.content.find("\n", position + maximum // 2, end)) if point >= 0]
                if boundaries:
                    end = min(boundaries) + 1
            chunk_id = f"{span.id}:ocr-part-{position}"
            chunks.append(TextSpan(id=chunk_id, ordinal=span.ordinal,
                                   content=span.content[position:end], page_number=span.page_number))
            origins[chunk_id] = (span.id, position)
            position = end
    return chunks, origins


async def review_ocr(normalizer, spans: list[TextSpan], *, targets: int = 20, context: int = 5,
                     budget: int = 3200, retries: int = 1, correction_model: str = "",
                     person_model: str = "", correction_timeout_seconds: float | None = None,
                     person_timeout_seconds: float | None = None,
                     correction_reasoning_level: str | None = None,
                     person_reasoning_level: str | None = None,
                     job_id: str = "", attempt_id: str = "") -> list[NormalizedSpan]:
    correction_reasoning_level = correction_reasoning_level or getattr(normalizer, "reasoning_level", "none")
    person_reasoning_level = person_reasoning_level or getattr(normalizer, "reasoning_level", "none")
    if (not isinstance(correction_reasoning_level, str) or correction_reasoning_level not in REASONING_LEVELS or
            not isinstance(person_reasoning_level, str) or person_reasoning_level not in REASONING_LEVELS):
        raise ValueError("unsupported OCR reasoning level")
    output = {span.id: NormalizedSpan(span_id=span.id, normalized_content=span.content) for span in spans}
    if len(output) != len(spans):
        raise ValueError("duplicate OCR span IDs")
    chunks, origins = _split_long_spans(spans, budget)
    prepared = []
    seen_ids: set[str] = set()
    for target, nearby in windows(chunks, targets, context, budget):
        lookup = {span.id: span for span in target}
        if len(lookup) != len(target) or seen_ids.intersection(lookup):
            raise ValueError("duplicate OCR span IDs")
        seen_ids.update(lookup)
        payload = json.dumps({"target": [s.model_dump() for s in target],
                              "context": [s.model_dump() for s in nearby]}, ensure_ascii=False)
        prepared.append((target, lookup, payload))
    if seen_ids != {span.id for span in chunks}:
        raise ValueError("OCR windowing omitted a target span")
    # Two distinct large models must not alternate on every window: finish one
    # model's requests before loading the next on a memory-constrained GPU.
    distinct_models = (correction_model or normalizer.model) != (person_model or normalizer.model)
    corrections = []
    seen: set[tuple[str, int, int, str]] = set()
    correction_ranges: dict[str, list[tuple[int, int]]] = {}
    if distinct_models:
        for _, _, payload in prepared:
            corrections.append(await _request(
                normalizer, CORRECTION_PROMPT, payload, Corrections, retries, correction_model,
                correction_timeout_seconds, correction_reasoning_level))
    for index, (target, lookup, payload) in enumerate(prepared):
        correction = corrections[index] if distinct_models else await _request(
            normalizer, CORRECTION_PROMPT, payload, Corrections, retries, correction_model,
            correction_timeout_seconds, correction_reasoning_level)
        mentions = await _request(normalizer, MENTION_PROMPT, payload, Mentions, retries, person_model,
                                  person_timeout_seconds, person_reasoning_level)
        rejected_corrections = 0
        rejected_mentions = 0
        for item in correction.corrections:
            source = lookup.get(item.span_id)
            if source is None:
                rejected_corrections += 1
                continue
            original_id, base = origins[item.span_id]
            position = _unique_exact_position(output[original_id].normalized_content,
                                              source.content, base, item.original)
            if position is None:
                rejected_corrections += 1
                continue
            changes = _independent_edits(item.original, item.replacement)
            if not changes:
                rejected_corrections += 1
                continue
            ranges = correction_ranges.setdefault(original_id, [])
            for shift, original, replacement in changes:
                offset = position + shift
                if (not original.strip() or not replacement.strip() or len(replacement) > 2000
                        or _grammatical_pronoun_swap(original, replacement)):
                    rejected_corrections += 1
                    continue
                end = offset + len(original)
                if any(offset < right and left < end for left, right in ranges):
                    rejected_corrections += 1
                    continue
                key = (original_id, offset, len(original), "transcription_correction")
                if key in seen:
                    continue
                seen.add(key)
                ranges.append((offset, end))
                output[original_id].suggestions.append(Suggestion(
                    type="transcription_correction", source_offset=offset, source_length=len(original),
                    content_offset=offset, content_length=len(original), original_text=original,
                    suggested_text=replacement, confidence=0.5,
                    options=[SuggestionOption(text=replacement, source="llm")]))
        for kind, items in (("person", mentions.person_mentions),
                            ("relationship", mentions.relationship_mentions),
                            ("location", mentions.location_mentions)):
            for item in items:
                source = lookup.get(item.span_id)
                if source is None:
                    rejected_mentions += 1
                    continue
                original_id, base = origins[item.span_id]
                # Never guess among repeated quotes, including occurrences outside
                # this chunk of the same original span. Context cannot be targeted.
                position = _unique_exact_position(output[original_id].normalized_content,
                                                  source.content, base, item.text)
                if position is None:
                    rejected_mentions += 1
                    continue
                parts = _person_ranges(item.text) if kind == "person" else [(0, item.text)]
                if not parts:
                    rejected_mentions += 1
                    continue
                for shift, text in parts:
                    proposed = item.relationship.strip() if kind == "relationship" else text
                    if not proposed or len(proposed) > 200:
                        rejected_mentions += 1
                        continue
                    offset = position + shift
                    key = (original_id, offset, len(text), kind)
                    if key in seen:
                        continue
                    seen.add(key)
                    output[original_id].suggestions.append(Suggestion(
                        type=kind, source_offset=offset, source_length=len(text),
                        content_offset=offset, content_length=len(text), original_text=text,
                        suggested_text=proposed, confidence=0.5))
        if rejected_corrections or rejected_mentions:
            logger.warning(
                "OCR review job %s attempt %s provider=%s backend=%s correction_model=%s person_model=%s discarded %d corrections and %d mentions validation_failure=invalid_or_conflicting_anchor",
                job_id, attempt_id, getattr(normalizer, "provider", "ollama"),
                getattr(normalizer, "ocr_backend", "generic"),
                _safe_metadata_value(correction_model or normalizer.model),
                _safe_metadata_value(person_model or normalizer.model),
                rejected_corrections, rejected_mentions,
            )
    return [output[span.id] for span in spans]


def _safe_metadata_value(value, *, maximum: int = 80) -> str:
    if not isinstance(value, str):
        return "missing" if value is None else "other"
    return re.sub(r"[^A-Za-z0-9_.:-]", "_", value[:maximum]) or "missing"


def _token_count(value) -> int | str:
    return value if type(value) is int and value >= 0 else "unknown"


async def _request(normalizer, prompt: str, payload: str, schema: type[BaseModel], retries: int, model: str,
                   timeout_seconds: float | None = None, reasoning_level: str = "none"):
    provider = getattr(normalizer, "provider", "ollama")
    backend = getattr(normalizer, "ocr_backend", "generic") if provider == "openai" else "ollama"
    if not isinstance(reasoning_level, str) or reasoning_level not in REASONING_LEVELS:
        raise ValueError("unsupported OCR reasoning level")
    if provider not in {"ollama", "openai"}:
        raise ValueError("unsupported OCR suggestion provider")
    model_name = model or normalizer.model
    pass_name = schema.__name__
    messages = [{"role": "system", "content": prompt}, {"role": "user", "content": payload}]
    for attempt in range(retries + 1):
        if provider == "openai":
            request_url = f"{normalizer.endpoint}/chat/completions"
            request_body = {
                "model": model_name,
                "messages": messages,
                "temperature": 0,
                "max_completion_tokens": normalizer.ocr_num_predict,
                "response_format": {"type": "json_object"},
            }
            request_body.update(openai_chat_reasoning_fields(reasoning_level, llama_cpp=backend == "llama_cpp"))
            if backend == "llama_cpp":
                request_body["response_format"] = {"type": "json_schema", "json_schema": {
                    "name": schema.__name__, "strict": True, "schema": schema.model_json_schema(),
                }}
        else:
            request_url = f"{normalizer.endpoint}/api/chat"
            request_body = {
                "model": model_name, "stream": False, "think": ollama_think_value(reasoning_level),
                "format": schema.model_json_schema(), "options": {
                    "temperature": 0, "num_ctx": normalizer.ocr_num_ctx, "num_predict": normalizer.ocr_num_predict,
                }, "messages": messages,
            }
        try:
            if timeout_seconds is None:
                response = await normalizer.client.post(request_url, json=request_body)
            else:
                timeout = httpx.Timeout(timeout_seconds, connect=min(timeout_seconds, 10.0))
                response = await normalizer.client.post(request_url, json=request_body, timeout=timeout)
            response.raise_for_status()
        except httpx.HTTPStatusError as error:
            logger.warning(
                "OCR provider request failed provider=%s backend=%s model=%s pass=%s status=%d retry_attempt=%d category=http_error",
                provider, backend, _safe_metadata_value(model_name), pass_name,
                error.response.status_code, attempt + 1,
            )
            raise
        except httpx.RequestError:
            logger.warning(
                "OCR provider request failed provider=%s backend=%s model=%s pass=%s retry_attempt=%d category=transport_error",
                provider, backend, _safe_metadata_value(model_name), pass_name, attempt + 1,
            )
            raise

        body = None
        reason: str = "missing"
        prompt_tokens: int | str = "unknown"
        completion_tokens: int | str = "unknown"
        failure_category = "invalid_provider_response"
        try:
            body = response.json()
            if provider == "openai":
                usage = body.get("usage") if isinstance(body, dict) else None
                prompt_tokens = _token_count(usage.get("prompt_tokens")) if isinstance(usage, dict) else "unknown"
                completion_tokens = _token_count(usage.get("completion_tokens")) if isinstance(usage, dict) else "unknown"
                choices = body.get("choices") if isinstance(body, dict) else None
                if not isinstance(choices, list) or not choices or not isinstance(choices[0], dict):
                    failure_category = "missing_completion_choice"
                    raise ValueError("missing completion choice")
                choice = choices[0]
                reason_value = choice.get("finish_reason")
                reason = _safe_metadata_value(reason_value, maximum=40)
                if isinstance(reason_value, str) and reason_value.strip().casefold() == "length":
                    failure_category = "truncated_generation"
                    raise ValueError("incomplete generation")
                message = choice.get("message")
                content = message.get("content") if isinstance(message, dict) else None
            else:
                message = body.get("message") if isinstance(body, dict) else None
                content = message.get("content") if isinstance(message, dict) else None
                reason_value = body.get("done_reason") if isinstance(body, dict) else None
                reason = _safe_metadata_value(reason_value, maximum=40)
                prompt_tokens = _token_count(body.get("prompt_eval_count")) if isinstance(body, dict) else "unknown"
                completion_tokens = _token_count(body.get("eval_count")) if isinstance(body, dict) else "unknown"
                if ((isinstance(reason_value, str) and reason_value.strip().casefold() == "length") or
                        (isinstance(body, dict) and body.get("done") is False)):
                    failure_category = "truncated_generation"
                    raise ValueError("incomplete generation")
            if not isinstance(content, str) or not content.strip():
                failure_category = "empty_content"
                raise ValueError("missing structured content")
            try:
                parsed = json.loads(content)
            except (json.JSONDecodeError, TypeError):
                failure_category = "malformed_json"
                raise ValueError("malformed JSON") from None
            try:
                return schema.model_validate(parsed)
            except ValidationError:
                failure_category = "schema_validation"
                raise
        except (ValueError, KeyError, TypeError, IndexError, ValidationError):
            logger.warning(
                "OCR structured response rejected provider=%s backend=%s model=%s pass=%s finish_reason=%s prompt_tokens=%s completion_tokens=%s retry_attempt=%d validation_failure=%s",
                provider, backend, _safe_metadata_value(model_name), pass_name, reason,
                prompt_tokens, completion_tokens, attempt + 1, failure_category,
            )
            if attempt == retries:
                failure = IncompleteSpanSetError("OCR review returned invalid structured output")
                failure.diagnostic_summary = (
                    f"ocr_pass={pass_name} provider={provider} backend={backend} "
                    f"model={_safe_metadata_value(model_name)} finish_reason={reason} "
                    f"prompt_tokens={prompt_tokens} completion_tokens={completion_tokens} "
                    f"retry_attempt={attempt + 1} validation_failure={failure_category}"
                )
                raise failure from None
    raise AssertionError("unreachable")
