"""Conservative Hunspell candidate extraction; never alters source text."""

from dataclasses import dataclass
import re
import subprocess


_WORD = re.compile(r"[A-Za-z]{4,32}(?:'[A-Za-z]{2,16})?")
_MAX_WORDS = 100
_MAX_OPTIONS = 3


@dataclass(frozen=True)
class SpellingCandidate:
    offset: int
    original: str
    options: tuple[str, ...]


def spelling_candidates(text: str) -> list[SpellingCandidate]:
    """Return bounded candidate choices, skipping names, non-English text and no-ops.

    The caller must still have the LLM or a reviewer vet these choices: a
    dictionary cannot reliably distinguish OCR errors from historical words.
    """
    words = list(_WORD.finditer(text))[:_MAX_WORDS]
    eligible = [match for match in words if match.group().islower()]
    if not eligible:
        return []
    try:
        result = subprocess.run(
            ["hunspell", "-a", "-d", "en_US"], input="".join(match.group() + "\n" for match in eligible),
            text=True, capture_output=True, timeout=15, check=False,
        )
    except (OSError, subprocess.TimeoutExpired) as error:
        raise RuntimeError("Spellcheck is unavailable") from error
    if result.returncode != 0:
        raise RuntimeError("Spellcheck is unavailable")
    responses = [line for line in result.stdout.splitlines()[1:] if line.strip()]
    if len(responses) != len(eligible):
        raise RuntimeError("Spellcheck returned an unexpected response")
    candidates: list[SpellingCandidate] = []
    for match, response in zip(eligible, responses):
        if not response.startswith("& ") or ": " not in response:
            if response.startswith(("*", "+", "-", "# ")):
                continue
            raise RuntimeError("Spellcheck returned an unexpected response")
        choices = response.split(": ", 1)[1].split(", ")
        distinct: dict[str, str] = {}
        for choice in choices:
            if choice.isalpha() and choice.isascii() and choice.casefold() != match.group().casefold():
                distinct.setdefault(choice.casefold(), choice)
        options = tuple(distinct.values())[:_MAX_OPTIONS]
        if options:
            candidates.append(SpellingCandidate(match.start(), match.group(), options))
    return candidates
