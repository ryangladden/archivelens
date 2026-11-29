"""Run an isolated, metadata-only OCR suggestion benchmark against configured providers.

This module is deliberately outside normal worker execution. Fixture text is sent
only when this command is explicitly run; ordinary processing never imports it.
"""

from __future__ import annotations

import argparse
import asyncio
import json
import logging
import os
import re
import time
from collections import Counter
from pathlib import Path

import httpx

from archive_worker.models import TextSpan
from archive_worker.normalization import IncompleteSpanSetError, OllamaNormalizer
from archive_worker.ocr_suggestions import (
    Corrections,
    Mentions,
    _split_long_spans,
    review_ocr,
    windows,
)
from archive_worker.provider_config import load_model_routing
from archive_worker.reasoning import REASONING_LEVELS

FIXTURE_PATH = Path(__file__).with_name("ocr_correction_fixtures.json")


def _parse_reasoning_level(value: str) -> str:
    level = value.strip().lower()
    if level not in REASONING_LEVELS:
        raise argparse.ArgumentTypeError("reasoning level must be none, low, medium, or high")
    return level


def _verified_metrics(cases: list[dict], predictions: dict[str, list[dict]]) -> dict[str, float | None]:
    """Score only explicitly verified gold labels; unverified excerpts are never truth."""
    verified = [case for case in cases if case.get("verified") is True]
    if not verified or any(not isinstance(case.get("verified_corrections"), list) for case in verified):
        return {"precision": None, "recall": None, "false_positive_rate": None}

    gold: Counter[tuple] = Counter()
    actual: Counter[tuple] = Counter()
    for case in verified:
        case_id = case["id"]
        for item in case["verified_corrections"]:
            gold[(case_id, item["line_index"], item["offset"], item["original"], item["replacement"])] += 1
        for item in predictions.get(case_id, []):
            actual[(case_id, item["line_index"], item["offset"], item["original"], item["replacement"])] += 1

    true_positives = sum((gold & actual).values())
    false_positives = sum((actual - gold).values())
    false_negatives = sum((gold - actual).values())
    precision = true_positives / (true_positives + false_positives) if true_positives + false_positives else None
    recall = true_positives / (true_positives + false_negatives) if true_positives + false_negatives else None

    negatives = [case.get("verified_negative_opportunities") for case in verified]
    complete = all(case.get("negative_opportunities_complete") is True and isinstance(items, list)
                   for case, items in zip(verified, negatives))
    false_positive_rate = None
    if complete:
        negative_count = 0
        false_positive_count = 0
        for case, opportunities in zip(verified, negatives):
            case_predictions = predictions.get(case["id"], [])
            for opportunity in opportunities:
                negative_count += 1
                start = opportunity["offset"]
                end = start + opportunity["length"]
                if any(item["line_index"] == opportunity["line_index"] and
                       item["offset"] < end and start < item["offset"] + len(item["original"])
                       for item in case_predictions):
                    false_positive_count += 1
        false_positive_rate = false_positive_count / negative_count if negative_count else None
    return {"precision": precision, "recall": recall, "false_positive_rate": false_positive_rate}


class _ResponseCapture:
    def __init__(self, client: httpx.AsyncClient):
        self.client = client
        self.metadata: list[dict] = []
        self.request_count = 0

    async def post(self, url: str, *, json: dict):
        self.request_count += 1
        response = await self.client.post(url, json=json)
        record = {"valid_schema": False, "finish_reason": "missing",
                  "prompt_tokens": None, "completion_tokens": None, "truncated": False}
        try:
            body = response.json()
            if isinstance(body, dict) and isinstance(body.get("choices"), list) and body["choices"]:
                choice = body["choices"][0]
                reason = choice.get("finish_reason") if isinstance(choice, dict) else None
                record["finish_reason"] = reason if isinstance(reason, str) else "missing"
                message = choice.get("message") if isinstance(choice, dict) else None
                content = message.get("content") if isinstance(message, dict) else None
                usage = body.get("usage")
                if isinstance(usage, dict):
                    record["prompt_tokens"] = usage.get("prompt_tokens")
                    record["completion_tokens"] = usage.get("completion_tokens")
            else:
                message = body.get("message") if isinstance(body, dict) else None
                content = message.get("content") if isinstance(message, dict) else None
                if isinstance(body, dict):
                    record["finish_reason"] = body.get("done_reason", "missing")
                    record["prompt_tokens"] = body.get("prompt_eval_count")
                    record["completion_tokens"] = body.get("eval_count")
            reason = record["finish_reason"]
            record["truncated"] = (isinstance(reason, str) and reason.strip().casefold() == "length" or
                                    isinstance(body, dict) and body.get("done") is False)
            properties = json.get("format", {}).get("properties", {})
            if not properties and isinstance(json.get("response_format"), dict):
                schema_spec = json["response_format"].get("json_schema", {}).get("schema", {})
                properties = schema_spec.get("properties", {}) if isinstance(schema_spec, dict) else {}
            prompt = json.get("messages", [{}])[0].get("content", "")
            schema = Corrections if "corrections" in properties or '"corrections"' in prompt else Mentions
            if isinstance(content, str):
                schema.model_validate_json(content)
                record["valid_schema"] = True
        except (ValueError, TypeError, KeyError, IndexError):
            pass
        self.metadata.append(record)
        return response

    async def aclose(self) -> None:
        await self.client.aclose()


class _LogCapture(logging.Handler):
    def __init__(self):
        super().__init__(logging.WARNING)
        self.messages: list[str] = []

    def emit(self, record: logging.LogRecord) -> None:
        self.messages.append(record.getMessage())


async def _run(args: argparse.Namespace) -> dict:
    config_path = args.provider_config or os.environ.get("WORKER_MODEL_CONFIG_PATH", "")
    if not config_path:
        raise SystemExit("provide --provider-config or WORKER_MODEL_CONFIG_PATH")
    routing = load_model_routing(config_path)
    correction_task = routing.resolve("ocr_correction")
    people_task = routing.resolve("ocr_person_suggestions")
    if correction_task.protocol != people_task.protocol or correction_task.provider_name != people_task.provider_name:
        raise SystemExit("OCR tasks must share the configured provider connection")

    fixtures = json.loads(Path(args.fixture).read_text(encoding="utf-8"))
    cases = fixtures.get("cases", [])
    if not isinstance(cases, list) or not cases:
        raise SystemExit("fixture file must contain at least one case")
    num_ctx = int(os.environ.get("OCR_OLLAMA_NUM_CTX", "8192"))
    num_predict = int(os.environ.get("OCR_OLLAMA_NUM_PREDICT", "2048"))
    retries = int(os.environ.get("OCR_OUTPUT_RETRIES", "1"))
    budget = args.budget if args.budget is not None else int(os.environ.get("OCR_INPUT_TOKEN_BUDGET", "3200"))
    reports = []

    for reasoning_level in args.reasoning_levels:
        for target_count in args.targets:
            predictions: dict[str, list[dict]] = {}
            response_records: list[dict] = []
            request_count = 0
            log_capture = _LogCapture()
            logger = logging.getLogger("archive-worker")
            logger.addHandler(log_capture)
            total_latency = 0.0
            correction_count = 0
            expected_window_count = 0
            completed_cases = 0
            error_categories: Counter[str] = Counter()
            try:
                for case in cases:
                    lines = case["text"].splitlines()
                    spans = [TextSpan(id=f"{case['id']}-line-{index}", ordinal=index,
                                      content=line, page_number=1)
                             for index, line in enumerate(lines) if line]
                    chunks, _ = _split_long_spans(spans, budget)
                    expected_window_count += len(list(windows(chunks, target_count, args.context, budget)))
                    normalizer = OllamaNormalizer(
                        correction_task.endpoint, correction_task.model, args.timeout,
                        provider=correction_task.protocol, api_key=correction_task.api_key,
                        ocr_backend=correction_task.ocr_backend, reasoning_level=reasoning_level,
                    )
                    response_capture = _ResponseCapture(normalizer.client)
                    normalizer.client = response_capture
                    normalizer.ocr_num_ctx = num_ctx
                    normalizer.ocr_num_predict = num_predict
                    started = time.perf_counter()
                    try:
                        result = await review_ocr(
                            normalizer, spans, targets=target_count, context=args.context, budget=budget,
                            retries=retries, correction_model=correction_task.model,
                            person_model=people_task.model,
                            correction_reasoning_level=reasoning_level,
                            person_reasoning_level=reasoning_level,
                            job_id="ocr-benchmark", attempt_id=case["id"],
                        )
                        completed_cases += 1
                        predictions[case["id"]] = [
                            {"line_index": index, "offset": suggestion.source_offset,
                             "original": suggestion.original_text, "replacement": suggestion.suggested_text}
                            for index, span in enumerate(result)
                            for suggestion in span.suggestions
                            if suggestion.type == "transcription_correction"
                        ]
                        correction_count += len(predictions[case["id"]])
                    except (IncompleteSpanSetError, httpx.HTTPError, ValueError, RuntimeError) as error:
                        error_categories[type(error).__name__] += 1
                    finally:
                        total_latency += time.perf_counter() - started
                        response_records.extend(response_capture.metadata)
                        request_count += response_capture.request_count
                        await normalizer.close()
            finally:
                logger.removeHandler(log_capture)

            records = response_records
            schema_valid = sum(bool(item["valid_schema"]) for item in records)
            truncated = sum(bool(item["truncated"]) for item in records)
            rejected_corrections = sum(
                int(match.group(1)) for line in log_capture.messages
                if (match := re.search(r"discarded (\d+) corrections and (\d+) mentions", line))
            )
            rejected_mentions = sum(
                int(match.group(2)) for line in log_capture.messages
                if (match := re.search(r"discarded (\d+) corrections and (\d+) mentions", line))
            )
            validation_failures = sum("OCR structured response rejected" in line for line in log_capture.messages)
            prompt_values = [item["prompt_tokens"] for item in records if type(item["prompt_tokens"]) is int]
            completion_values = [item["completion_tokens"] for item in records if type(item["completion_tokens"]) is int]
            scores = _verified_metrics(cases, predictions)
            reports.append({
                "reasoning_level": reasoning_level,
                "provider": correction_task.protocol,
                "backend": correction_task.ocr_backend if correction_task.protocol == "openai" else "ollama",
                "model": correction_task.model,
                "target_spans": target_count,
                "context_spans_each_side": args.context,
                "input_token_budget": budget,
                "expected_windows": expected_window_count,
                "cases": len(cases),
                "completed_cases": completed_cases,
                "latency_seconds": round(total_latency, 3),
                "requests_including_retries": request_count,
                "completion_tokens": sum(completion_values) if completion_values else None,
                "prompt_tokens": sum(prompt_values) if prompt_values else None,
                "structured_output_validity": schema_valid / len(records) if records else None,
                "truncation_count": truncated,
                "truncation_frequency": truncated / len(records) if records else None,
                "accepted_correction_suggestions": correction_count,
                "rejected_anchor_corrections": rejected_corrections,
                "rejected_anchor_mentions": rejected_mentions,
                "invalid_response_count": validation_failures,
                **scores,
                "error_categories": dict(error_categories),
            })

    return {
        "benchmark": "ocr-suggestion-configurations-v2",
        "fixture_source_note": fixtures.get("source_note", "not provided"),
        "ground_truth_policy": "Only cases marked verified=true are scored; unverified proposals are not accuracy labels.",
        "reports": reports,
    }


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--provider-config", help="worker-owned YAML routing file (credentials stay in environment)")
    parser.add_argument("--fixture", default=str(FIXTURE_PATH))
    parser.add_argument("--targets", default="20,10,5", help="comma-separated target TextSpan counts")
    parser.add_argument("--reasoning-levels", default="none,high",
                        help="comma-separated none, low, medium, or high levels")
    parser.add_argument("--context", type=int, default=5, help="context spans on each side")
    parser.add_argument("--budget", type=int, help="span-text token budget; defaults to OCR_INPUT_TOKEN_BUDGET")
    parser.add_argument("--timeout", type=float, default=120)
    args = parser.parse_args()
    args.targets = [int(item) for item in args.targets.split(",")]
    args.reasoning_levels = [_parse_reasoning_level(item) for item in args.reasoning_levels.split(",")]
    if not args.targets or min(args.targets) < 1 or args.context < 0 or args.timeout <= 0:
        parser.error("targets and timeout must be positive; context cannot be negative")
    print(json.dumps(asyncio.run(_run(args)), indent=2, ensure_ascii=False))


if __name__ == "__main__":
    main()
