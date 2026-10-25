import math
import re

from .models import Segment, TextSpan


CONFIGURATION_VERSION = "whole-span-375-100-v2"
TARGET_TOKENS = 375
OVERLAP_TOKENS = 100


def estimate_tokens(text: str) -> int:
    return max(1, math.ceil(len(re.findall(r"\w+|[^\w\s]", text, re.UNICODE)) * 1.3))


def segment_spans(spans: list[TextSpan], target: int = TARGET_TOKENS, overlap: int = OVERLAP_TOKENS) -> list[Segment]:
    if not spans:
        return []
    result: list[Segment] = []
    start = 0
    while start < len(spans):
        end = start
        count = 0
        while end < len(spans):
            next_count = estimate_tokens(spans[end].content)
            if end > start and count + next_count > target:
                break
            count += next_count
            end += 1
        selected = spans[start:end]
        content = "\n".join(span.content for span in selected)
        result.append(Segment(
            ordinal=len(result), first_span_id=selected[0].id, last_span_id=selected[-1].id,
            content=content, estimated_token_count=estimate_tokens(content),
        ))
        if end >= len(spans):
            break
        new_start = end
        overlap_count = 0
        while new_start > start + 1 and overlap_count < overlap:
            new_start -= 1
            overlap_count += estimate_tokens(spans[new_start].content)
        start = new_start if new_start > start else end
    return result
