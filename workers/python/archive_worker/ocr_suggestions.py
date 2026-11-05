"""Independent, conservative text-only OCR review passes.

Only target spans can produce suggestions. Context is read-only and never persisted.
The worker computes Unicode code-point offsets from unique exact source quotes.
"""

import json
import logging
import re
from difflib import SequenceMatcher

from pydantic import BaseModel, ConfigDict, Field

from .models import NormalizedSpan, Suggestion, SuggestionOption, TextSpan
from .normalization import IncompleteSpanSetError, minimal_word_change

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
    relationship_mentions: list[Relationship] = Field(default_factory=list)
    location_mentions: list[Mention] = Field(default_factory=list)


CORRECTION_PROMPT = (
    "You analyze OCR of written documents, not speech. Identify probable recognition errors supported by context. "
    "Examine EVERY target span, including ordinary words, names, organizations and document terminology. "
    "Look for supported OCR confusions such as 1/i/l, 0/o, rn/m, cl/d, and broken or merged words, "
    "but do not assume a plausible confusion is an actual error. Return minimal independently reviewable "
    "substring replacements, one per independent error even when two errors share a line. "
    "Never return an unchanged proposal or a whole sentence when smaller edits suffice. "
    "Preserve the writer's wording and grammar, including nonstandard grammar and pronoun choice: "
    "never change 'I' to 'me', 'we' to 'us', or other grammatical forms for fluency. "
    "Preserve historical spellings (connexion, honour, to-day), names, capitalization, spacing, "
    "and line-break conventions unless clearly misrecognized. "
    "Suggest missing or misrecognized commas, apostrophes, em dashes, and other punctuation only when "
    "the source clearly supports them; do not repunctuate for style. Never copyedit, modernize, or invent text. "
    "Use CONTEXT for evidence only: return proposals exclusively for TARGET spans. "
    "Quote the exact original substring and its target span_id; do not supply an offset. "
    "Prefer omission to speculative corrections. Output only schema-conforming JSON."
)
MENTION_PROMPT = (
    "Extract references to people from OCR of written documents, not speech. "
    "Examine EVERY TARGET span: report every explicit personal-name occurrence, including single names, "
    "OCR-distorted spellings, lists, greetings, signoffs, and signatures. Do not stop after the first name. "
    "Return one separate mention per person, never a joined phrase such as 'Alice Doe and Bob Roe'. "
    "Quote each name exactly as written with its target span_id; do not supply an offset. "
    "Uncertain identity is not a reason to omit a recognizable textual name, but omit ambiguous OCR text "
    "that is not recognizably a name. Do not infer identity, author, addressee, signatory, or missing name parts. "
    "Include complete names when present; exclude honorifics such as Mr., Mrs. or Dr. when the remaining name "
    "is independently identifiable. Do not mistake locations, organizations, or common nouns for names. "
    "Only report exact substrings in TARGET spans; CONTEXT spans are read-only. "
    "Also report explicit kinship phrases (such as 'my sister') in relationship_mentions; relationship is "
    "only the concise kinship term, not an inferred person's identity. Report explicit named places in "
    "location_mentions without inferring a location from context. "
    "For every mention quote the exact original substring and its target span_id, with no offset. "
    "If none are present return empty arrays. Output only schema-conforming JSON."
)


def windows(spans: list[TextSpan], targets: int = 20, context: int = 5, budget: int = 3200):
    """Bound per-request input with a conservative character-to-token estimate.

    Keep contexts on the same known page. The caller provides one document;
    when page membership is missing, use ordinal order only among unknown-page spans.
    """
    if targets < 1 or context < 0 or budget < 1:
        raise ValueError("invalid OCR window settings")
    index = 0
    while index < len(spans):
        end = index
        used = 0
        while end < len(spans) and end - index < targets and spans[end].page_number == spans[index].page_number:
            estimate = max(1, (len(spans[end].content) + 2) // 3)
            if end > index and used + estimate > budget:
                break
            used += estimate
            end += 1
        remaining = max(0, budget - used)
        before, after = [], []
        for candidate in reversed(spans[max(0, index - context):index]):
            if candidate.page_number != spans[index].page_number:
                break
            estimate = max(1, (len(candidate.content) + 2) // 3)
            if estimate > remaining:
                break
            before.insert(0, candidate)
            remaining -= estimate
        for candidate in spans[end:end + context]:
            if candidate.page_number != spans[index].page_number:
                break
            estimate = max(1, (len(candidate.content) + 2) // 3)
            if estimate > remaining:
                break
            after.append(candidate)
            remaining -= estimate
        yield spans[index:end], before + after
        index = end


def _unique_exact_position(content: str, chunk: str, base: int, text: str) -> int | None:
    """Recover only a unique exact source occurrence inside the model's target chunk."""
    if not text.strip():
        return None
    position = content.find(text)
    if (position < base or position + len(text) > base + len(chunk)
            or position < 0 or content.find(text, position + 1) >= 0):
        return None
    return position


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
                a -= 1; b += 1; c -= 1; d += 1
            elif left:
                a -= 1; c -= 1
            elif right:
                b += 1; d += 1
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
    maximum = max(1, budget * 2)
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
                     person_model: str = "", job_id: str = "", attempt_id: str = "") -> list[NormalizedSpan]:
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
    # Two distinct large models must not alternate on every window: finish one
    # model's requests before loading the next on a memory-constrained GPU.
    distinct_models = (correction_model or normalizer.model) != (person_model or normalizer.model)
    corrections = []
    seen: set[tuple[str, int, int, str]] = set()
    correction_ranges: dict[str, list[tuple[int, int]]] = {}
    if distinct_models:
        for _, _, payload in prepared:
            corrections.append(await _request(normalizer, CORRECTION_PROMPT, payload, Corrections, retries, correction_model))
    for index, (target, lookup, payload) in enumerate(prepared):
        correction = corrections[index] if distinct_models else await _request(normalizer, CORRECTION_PROMPT, payload, Corrections, retries, correction_model)
        mentions = await _request(normalizer, MENTION_PROMPT, payload, Mentions, retries, person_model)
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
            logger.warning("OCR review job %s attempt %s discarded %d corrections and %d mentions with invalid or conflicting anchors",
                           job_id, attempt_id, rejected_corrections, rejected_mentions)
    return [output[span.id] for span in spans]


async def _request(normalizer, prompt: str, payload: str, schema: type[BaseModel], retries: int, model: str):
    for attempt in range(retries + 1):
        response = await normalizer.client.post(f"{normalizer.endpoint}/api/chat", json={
            "model": model or normalizer.model, "stream": False, "think": False,
            "format": schema.model_json_schema(), "options": {
                "temperature": 0, "num_ctx": normalizer.ocr_num_ctx, "num_predict": normalizer.ocr_num_predict,
            }, "messages": [{"role": "system", "content": prompt}, {"role": "user", "content": payload}],
        })
        response.raise_for_status()
        body = None
        try:
            body = response.json()
            result = schema.model_validate_json(body["message"]["content"])
            return result
        except (ValueError, KeyError, TypeError):
            if attempt == retries:
                failure = IncompleteSpanSetError("OCR review returned invalid structured output")
                # Metadata only: never emit a provider response or OCR text.
                reason = body.get("done_reason", "unknown") if isinstance(body, dict) else "unknown"
                if reason not in ("stop", "length"):
                    reason = "other"
                failure.diagnostic_summary = f"ocr_pass={schema.__name__} done_reason={reason} retries={retries}"
                raise failure from None
    raise AssertionError("unreachable")
