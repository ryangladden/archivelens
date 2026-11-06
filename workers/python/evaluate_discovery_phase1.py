"""Opt-in synthetic Phase 1 probe. --output exports for separate Go validation.

Run with OPENAI_API_KEY and JEV_API_KEY set. Do not add archive queries to the
fixtures. Go uses a synthetic Person resolver, not PostgreSQL.
"""

import argparse
import asyncio
from datetime import date, datetime, timezone
import json
import os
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
STABILITY_FIELDS = ("author", "mentioned", "document_types", "date", "semantic_query",
                    "unsupported_medium_phrases", "unresolved_time_phrases", "self_authorship_phrase",
                    "emotion_labels", "theme_labels", "emotion_matches", "theme_matches")


def projected(result: dict) -> dict:
    return dict(result,
                emotion_labels=[item["label"] for item in result["emotions"]],
                theme_labels=[item["label"] for item in result["themes"]],
                emotion_matches=[(item["requested_term"], item["label"], item["match"])
                                 for item in result["emotions"]],
                theme_matches=[(item["requested_term"], item["label"], item["match"])
                               for item in result["themes"]])


def mismatch_kind(expected: object, actual: object) -> str:
    empty = (None, "", [])
    if expected in empty and actual not in empty:
        return "unexpected_proposal"
    if expected not in empty and actual in empty:
        return "omitted_proposal"
    return "wrong_value"


async def main(output_path: str | None = None, *, fixture: Path = FIXTURE, repeats: int = 1,
               require_full_annotations: bool = False, reference_date: str | None = None) -> None:
    if not os.environ.get("OPENAI_API_KEY") or not os.environ.get("JEV_API_KEY"):
        raise SystemExit("OPENAI_API_KEY and JEV_API_KEY required for opt-in probe")
    if repeats < 1 or repeats > 5:
        raise SystemExit("repeats must be between 1 and 5")
    if reference_date is None:
        reference_date = datetime.now(timezone.utc).date().isoformat()
    try:
        if date.fromisoformat(reference_date).isoformat() != reference_date:
            raise ValueError("noncanonical date")
    except ValueError as error:
        raise SystemExit("invalid UTC reference date") from error
    cases = json.loads(fixture.read_text(encoding="utf-8"))
    if not isinstance(cases, list) or len(cases) < 8 or any(
        not isinstance(case, dict) or not case.get("expected") or not case.get("go_expected")
        or not isinstance(case.get("query"), str) for case in cases
    ):
        raise SystemExit("incomplete synthetic evaluation fixture")
    allowed = set(ANNOTATABLE_FIELDS)
    if any(set(case["expected"]) - allowed for case in cases):
        raise SystemExit("unknown evaluation annotation field")
    annotated = sum(len(case["expected"]) for case in cases)
    possible = len(cases) * len(ANNOTATABLE_FIELDS)
    if require_full_annotations and annotated != possible:
        raise SystemExit("incomplete evaluation annotations; no model calls made")
    coverage = {field: sum(field in case["expected"] for case in cases) for field in ANNOTATABLE_FIELDS}
    checks = failures = unstable = 0
    mismatch_counts = {"unexpected_proposal": 0, "omitted_proposal": 0, "wrong_value": 0}
    baselines = {}
    observations = []
    for repeat in range(1, repeats + 1):
        for index, case in enumerate(cases, start=1):
            started = time.monotonic()
            try:
                output = await interpret(
                    case["query"], "https://api.openai.com/v1", "gpt-6-luna", 35,
                    os.environ["OPENAI_API_KEY"], "jev-latest", provider="openai",
                    decision_provider="jev", decision_endpoint="https://api.typesafe.ai/v1/systemone",
                    decision_api_key=os.environ["JEV_API_KEY"], gate_threshold=0.5,
                    reference_date=reference_date,
                )
                observed = projected(output["interpretation"])
                mismatches = [field for field, expected in case["expected"].items()
                              if observed.get(field) != expected]
                kinds = {field: mismatch_kind(case["expected"][field], observed.get(field))
                         for field in mismatches}
                for kind in kinds.values():
                    mismatch_counts[kind] += 1
                observations.append({"query": case["query"], "worker": output,
                                     "worker_mismatches": mismatches,
                                     "go_expected": case["go_expected"]})
                baseline = baselines.setdefault(index, observed)
                changes = ([field for field in STABILITY_FIELDS if observed.get(field) != baseline.get(field)]
                           if repeat > 1 else [])
                unstable += len(changes)
                checks += len(case["expected"])
                failures += len(mismatches)
                print(json.dumps({"case": index, "repeat": repeat,
                                  "latency_s": round(time.monotonic()-started, 2),
                                  "mismatched_fields": mismatches, "mismatch_kinds": kinds,
                                  "unstable_fields": changes}), flush=True)
            except Exception as exc:
                observations.append({"query": case["query"], "go_expected": case["go_expected"]})
                failures += len(case["expected"])
                checks += len(case["expected"])
                print(json.dumps({"case": index, "repeat": repeat,
                                  "failure_type": type(exc).__name__}), flush=True)
    print(json.dumps({"cases": len(cases), "repeats": repeats, "field_checks": checks,
                      "failed_checks": failures, "unstable_fields": unstable,
                      "annotated_fields": annotated, "possible_fields": possible,
                      "coverage_by_field": coverage, "mismatch_kinds": mismatch_counts,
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
    args = parser.parse_args()
    fixture = {"development": FIXTURE, "holdout": HOLDOUT, "adversarial": ADVERSARIAL,
               "date": DATE_EVAL}[args.set]
    asyncio.run(main(args.output, fixture=fixture, repeats=args.repeats,
                     require_full_annotations=args.require_full_annotations,
                     reference_date=args.reference_date))
