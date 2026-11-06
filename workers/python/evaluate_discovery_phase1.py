"""Opt-in synthetic Phase 1 probe. --output exports for separate Go validation.

Run with OPENAI_API_KEY and JEV_API_KEY set. Do not add archive queries to the
fixtures. Go uses a synthetic Person resolver, not PostgreSQL.
"""

import argparse
import asyncio
from datetime import date, datetime, timezone
import json
import math
import os
import re
import time
from pathlib import Path

from archive_worker.discovery_query import interpret

FIXTURE = Path(__file__).parent / "tests/fixtures/discovery_phase1_role_eval.json"
HOLDOUT = Path(__file__).parent / "tests/fixtures/discovery_phase1_holdout.json"
ADVERSARIAL = Path(__file__).parent / "tests/fixtures/discovery_phase1_adversarial.json"
DATE_EVAL = Path(__file__).parent / "tests/fixtures/discovery_phase1_date_eval.json"
ANNOTATABLE_FIELDS = ("author", "mentioned", "document_types", "date", "semantic_query",
                      "unsupported_medium_phrases", "unresolved_time_phrases", "self_authorship_phrase",
                      "emotion_labels", "theme_labels")
MAPPING_FIELDS = ("emotion_matches", "theme_matches")  # independent cases only
STABILITY_FIELDS = ("author", "mentioned", "document_types", "date", "semantic_query",
                    "unsupported_medium_phrases", "unresolved_time_phrases", "self_authorship_phrase",
                    "emotion_labels", "theme_labels", "emotion_matches", "theme_matches")
GO_ANNOTATABLE_FIELDS = frozenset(("required_clarifications", "forbidden_clarifications", "clarifications",
                                   "author_status", "mention_status", "mention_statuses", "author_to_user",
                                   "mention_to_user", "mention_to_author", "mention_to_user_all",
                                   "mention_to_author_all", "author_name", "mentioned_names",
                                   "document_types", "emotion_labels", "theme_labels", "resolved_periods",
                                   "date", "semantic_query", "unsupported_medium_phrases",
                                   "unresolved_time_phrases", "self_authorship_phrase",
                                   "emotion_matches", "theme_matches"))
# Independent cases must annotate the actual Go-visible dimensions, including
# explicit absence. The older fixtures may retain partial legacy Go checks.
INDEPENDENT_GO_FIELDS = frozenset(("author_name", "mentioned_names", "document_types", "date",
                                   "semantic_query", "unsupported_medium_phrases", "unresolved_time_phrases",
                                   "self_authorship_phrase", "emotion_labels", "theme_labels",
                                   "author_status", "mention_statuses", "author_to_user",
                                   "mention_to_user_all", "mention_to_author_all", "resolved_periods",
                                   "required_clarifications", "forbidden_clarifications", "clarifications",
                                   "emotion_matches", "theme_matches"))
GO_LIST_FIELDS = INDEPENDENT_GO_FIELDS - {"author_name", "date", "semantic_query",
                                          "self_authorship_phrase", "author_status"}
GO_STRING_LIST_FIELDS = GO_LIST_FIELDS - {"mentioned_names", "mention_to_user_all", "mention_to_author_all",
                                          "emotion_matches", "theme_matches"}
PERSON_STATUSES = {"absent", "unresolved", "ambiguous", "resolved"}
LIST_ANNOTATABLE_FIELDS = frozenset(("mentioned", "document_types", "unsupported_medium_phrases",
                                      "unresolved_time_phrases", "emotion_labels", "theme_labels"))


def projected(result: dict) -> dict:
    return dict(result,
                emotion_labels=[item["label"] for item in result["emotions"]],
                theme_labels=[item["label"] for item in result["themes"]],
                emotion_matches=[[item["requested_term"], item["label"], item["match"]]
                                 for item in result["emotions"]],
                theme_matches=[[item["requested_term"], item["label"], item["match"]]
                               for item in result["themes"]])


def mismatch_kind(expected: object, actual: object) -> str:
    empty = (None, "", [])
    if expected in empty and actual not in empty:
        return "unexpected_proposal"
    if expected not in empty and actual in empty:
        return "omitted_proposal"
    return "wrong_value"


def canonical_reference_date(value: str) -> bool:
    try:
        return date.fromisoformat(value).isoformat() == value and date.fromisoformat(value).year >= 3
    except (TypeError, ValueError):
        return False


async def main(output_path: str | None = None, *, fixture: Path = FIXTURE, repeats: int = 1,
               require_full_annotations: bool = False, reference_date: str | None = None,
               independent_fixture: Path | None = None) -> None:
    if not os.environ.get("OPENAI_API_KEY") or not os.environ.get("JEV_API_KEY"):
        raise SystemExit("OPENAI_API_KEY and JEV_API_KEY required for opt-in probe")
    if repeats < 1 or repeats > 5:
        raise SystemExit("repeats must be between 1 and 5")
    if independent_fixture is not None:
        if reference_date is not None:
            raise SystemExit("independent fixture must freeze UTC dates per case")
        fixture = independent_fixture
        require_full_annotations = True
    elif reference_date is None:
        reference_date = datetime.now(timezone.utc).date().isoformat()
    if reference_date is not None and not canonical_reference_date(reference_date):
        raise SystemExit("invalid UTC reference date")
    cases = json.loads(fixture.read_text(encoding="utf-8"))
    if not isinstance(cases, list) or len(cases) < 8 or any(
        not isinstance(case, dict) or not isinstance(case.get("expected"), dict)
        or not case["expected"] or not isinstance(case.get("go_expected"), dict)
        or not case["go_expected"] or not isinstance(case.get("query"), str) for case in cases
    ):
        raise SystemExit("incomplete synthetic evaluation fixture")
    allowed = set(ANNOTATABLE_FIELDS) | (set(MAPPING_FIELDS) if independent_fixture is not None else set())
    if any(set(case["expected"]) - allowed for case in cases):
        raise SystemExit("unknown evaluation annotation field")
    annotated = sum(len(case["expected"]) for case in cases)
    possible = len(cases) * len(allowed)
    if require_full_annotations and (annotated != possible or any(
        set(case["expected"]) != allowed for case in cases
    )):
        raise SystemExit("incomplete evaluation annotations; no model calls made")
    if independent_fixture is not None:
        ids = [case.get("case_id") for case in cases]
        if (any(not isinstance(item, str) or not re.fullmatch(r"[A-Za-z0-9_-]{1,32}", item)
                for item in ids) or len(set(ids)) != len(ids)
                or len({case["query"] for case in cases}) != len(cases)
                or any(not 0 < len(case["query"]) <= 200 or not canonical_reference_date(case.get("reference_date"))
                       for case in cases)):
            raise SystemExit("independent fixture requires unique opaque case IDs, queries and frozen UTC dates")
        if any(set(case["go_expected"]) != INDEPENDENT_GO_FIELDS or
               any(not isinstance(case["go_expected"][field], list) for field in GO_LIST_FIELDS) or
               not isinstance(case["go_expected"]["semantic_query"], str) or
               case["go_expected"]["author_status"] not in PERSON_STATUSES or
               any(not isinstance(value, str) for field in GO_STRING_LIST_FIELDS
                   for value in case["go_expected"][field]) or
               any(case["go_expected"][field] is not None and
                   not isinstance(case["go_expected"][field], str)
                   for field in ("author_name", "self_authorship_phrase")) or
               any(not isinstance(value, list) or any(not isinstance(item, str) for item in value)
                   for field in ("mention_to_user_all", "mention_to_author_all")
                   for value in case["go_expected"][field]) or
               any(not isinstance(case["expected"][field], list) for field in
                   LIST_ANNOTATABLE_FIELDS | frozenset(MAPPING_FIELDS)) or
               any(not isinstance(value, list) or len(value) != 3 or
                   any(not isinstance(item, str) for item in value) or
                   value[2] not in ("exact", "adjacent")
                   for source in (case["expected"], case["go_expected"])
                   for field in MAPPING_FIELDS for value in source[field]) or
               any(not (value is None or isinstance(value, str))
                   for value in case["go_expected"]["mentioned_names"]) or
               any(value not in PERSON_STATUSES for value in case["go_expected"]["mention_statuses"]) or
               len({len(case["go_expected"][field]) for field in
                    ("mentioned_names", "mention_statuses", "mention_to_user_all", "mention_to_author_all")}) != 1 or
               (case["go_expected"]["date"] is not None and
                not isinstance(case["go_expected"]["date"], dict)) or
               not isinstance(case["expected"]["semantic_query"], str) or
               not (case["expected"]["self_authorship_phrase"] is None or
                    isinstance(case["expected"]["self_authorship_phrase"], str)) or
               any(case["expected"][field] is not None and
                   not isinstance(case["expected"][field], dict) for field in ("author", "date"))
               for case in cases):
            raise SystemExit("independent fixture has invalid annotation types or unknown Go checks")
    coverage = {field: sum(field in case["expected"] for case in cases) for field in sorted(allowed)}
    checks = failures = unstable = 0
    mismatch_counts = {"unexpected_proposal": 0, "omitted_proposal": 0, "wrong_value": 0}
    failure_types: dict[str, int] = {}
    latencies: list[float] = []
    successful_attempts = 0
    baselines = {}
    observations = []
    for repeat in range(1, repeats + 1):
        for index, case in enumerate(cases, start=1):
            started = time.monotonic()
            try:
                case_date = case["reference_date"] if independent_fixture is not None else reference_date
                output = await interpret(
                    case["query"], "https://api.openai.com/v1", "gpt-6-luna", 35,
                    os.environ["OPENAI_API_KEY"], "jev-latest", provider="openai",
                    decision_provider="jev", decision_endpoint="https://api.typesafe.ai/v1/systemone",
                    decision_api_key=os.environ["JEV_API_KEY"], gate_threshold=0.5,
                    reference_date=case_date,
                )
                observed = projected(output["interpretation"])
                mismatches = [field for field, expected in case["expected"].items()
                              if observed.get(field) != expected]
                kinds = {field: mismatch_kind(case["expected"][field], observed.get(field))
                         for field in mismatches}
                for kind in kinds.values():
                    mismatch_counts[kind] += 1
                observations.append({"case_id": case.get("case_id"), "query": case["query"],
                                     "reference_date": case_date, "worker": output,
                                     "worker_mismatches": mismatches,
                                     "go_expected": case["go_expected"]})
                successful_attempts += 1
                elapsed = time.monotonic() - started
                latencies.append(elapsed)
                baseline = baselines.setdefault(index, observed)
                changes = ([field for field in STABILITY_FIELDS if observed.get(field) != baseline.get(field)]
                           if repeat > 1 else [])
                unstable += len(changes)
                checks += len(case["expected"])
                failures += len(mismatches)
                print(json.dumps({"case": index, "repeat": repeat,
                                  "latency_s": round(elapsed, 2),
                                  "mismatched_fields": mismatches, "mismatch_kinds": kinds,
                                  "unstable_fields": changes}), flush=True)
            except Exception as exc:
                failure_type = type(exc).__name__
                failure_types[failure_type] = failure_types.get(failure_type, 0) + 1
                elapsed = time.monotonic() - started
                latencies.append(elapsed)
                observations.append({"case_id": case.get("case_id"), "query": case["query"],
                                     "reference_date": case.get("reference_date", reference_date),
                                     "go_expected": case["go_expected"]})
                failures += len(case["expected"])
                checks += len(case["expected"])
                print(json.dumps({"case": index, "repeat": repeat,
                                  "latency_s": round(elapsed, 2),
                                  "failure_type": failure_type}), flush=True)
    ordered = sorted(latencies)
    def nearest_rank(quantile: float) -> float:
        return round(ordered[math.ceil(len(ordered) * quantile) - 1], 2)

    print(json.dumps({"cases": len(cases), "repeats": repeats, "field_checks": checks,
                      "failed_checks": failures, "unstable_fields": unstable,
                      "annotated_fields": annotated, "possible_fields": possible,
                      "coverage_by_field": coverage, "mismatch_kinds": mismatch_counts,
                      "attempts": len(latencies), "successful_attempts": successful_attempts,
                      "failure_types": failure_types,
                      "p50_attempt_s": nearest_rank(0.5), "p95_attempt_s": nearest_rank(0.95),
                      "scope": "synthetic worker output; Go validation requires separate test"}))
    if output_path:
        # Synthetic queries can still resemble private data. Do not overwrite
        # existing files, broaden permissions, or echo model output to logs.
        flags = os.O_CREAT | os.O_EXCL | os.O_WRONLY | getattr(os, "O_NOFOLLOW", 0)
        descriptor = os.open(output_path, flags, 0o600)
        with os.fdopen(descriptor, "w", encoding="utf-8") as destination:
            json.dump({"case_count": len(observations), "reference_date": reference_date,
                       "observations": observations},
                      destination, ensure_ascii=False)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", help="new mode-0600 JSON file for opt-in Go evaluation")
    parser.add_argument("--set", choices=("development", "holdout", "adversarial", "date"), default="development")
    parser.add_argument("--repeats", type=int, default=1, help="1-5 runs per query")
    parser.add_argument("--reference-date", help="frozen UTC YYYY-MM-DD (default: capture today once)")
    parser.add_argument("--require-full-annotations", action="store_true",
                        help="reject incomplete fixtures before any provider call")
    parser.add_argument("--independent-fixture", type=Path,
                        help="opt-in private annotated JSON; requires per-case IDs and frozen UTC dates")
    args = parser.parse_args()
    fixture = {"development": FIXTURE, "holdout": HOLDOUT, "adversarial": ADVERSARIAL,
               "date": DATE_EVAL}[args.set]
    asyncio.run(main(args.output, fixture=fixture, repeats=args.repeats,
                     require_full_annotations=args.require_full_annotations,
                     reference_date=args.reference_date, independent_fixture=args.independent_fixture))
