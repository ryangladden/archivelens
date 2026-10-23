"""Turn spellcheck candidates into reviewable alternatives without changing text."""

from .models import NormalizedSpan, Suggestion, SuggestionOption, TextSpan
from .spellcheck import SpellingCandidate


def spellcheck_only(spans: list[TextSpan], candidates: dict[str, list[SpellingCandidate]]) -> list[NormalizedSpan]:
    results: list[NormalizedSpan] = []
    for span in spans:
        suggestions: list[Suggestion] = []
        for candidate in candidates.get(span.id, []):
            if span.content[candidate.offset:candidate.offset + len(candidate.original)] != candidate.original:
                continue
            options: list[SuggestionOption] = []
            seen: set[str] = set()
            for text in candidate.options:
                if not text.strip() or text == candidate.original or text in seen:
                    continue
                seen.add(text)
                options.append(SuggestionOption(text=text, source="spellcheck"))
                if len(options) == 8:
                    break
            if not options:
                continue
            suggestions.append(Suggestion(
                type="transcription_correction", source_offset=candidate.offset,
                source_length=len(candidate.original), content_offset=candidate.offset,
                content_length=len(candidate.original), original_text=candidate.original,
                suggested_text=options[0].text, confidence=0.0, options=options,
            ))
        results.append(NormalizedSpan(span_id=span.id, normalized_content=span.content, suggestions=suggestions))
    return results
