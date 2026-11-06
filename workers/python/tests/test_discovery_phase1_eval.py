import asyncio
import contextlib
import io
import json
import os
import stat
import tempfile
import unittest
from unittest.mock import AsyncMock, patch

import evaluate_discovery_phase1 as evaluator


class DiscoveryPhase1EvaluationTests(unittest.TestCase):
    def test_fixture_has_bounded_distinct_queries_and_quoted_warnings(self):
        cases = json.loads(evaluator.FIXTURE.read_text(encoding="utf-8"))
        holdout = json.loads(evaluator.HOLDOUT.read_text(encoding="utf-8"))
        adversarial = json.loads(evaluator.ADVERSARIAL.read_text(encoding="utf-8"))
        dates = json.loads(evaluator.DATE_EVAL.read_text(encoding="utf-8"))
        self.assertEqual((len(cases), len(holdout), len(adversarial), len(dates)), (12, 9, 8, 8))
        all_cases = cases + holdout + adversarial + dates
        self.assertTrue(all(set(item["expected"]) == set(evaluator.ANNOTATABLE_FIELDS)
                            for item in dates))
        self.assertEqual(len({case["query"] for case in all_cases}), len(all_cases))
        for case in all_cases:
            self.assertLessEqual(len(case["query"]), 200)
            self.assertTrue(case["expected"])
            self.assertTrue(case["go_expected"])
            for field in ("unsupported_medium_phrases", "unresolved_time_phrases"):
                for phrase in case["expected"].get(field, []):
                    self.assertIn(phrase.casefold(), case["query"].casefold())
            phrase = case["expected"].get("self_authorship_phrase")
            if phrase:
                self.assertIn(phrase.casefold(), case["query"].casefold())

    def test_partial_annotations_are_reported_and_strict_gate_blocks_model_calls(self):
        cases = json.loads(evaluator.FIXTURE.read_text(encoding="utf-8"))
        annotated = sum(len(case["expected"]) for case in cases)
        self.assertEqual(annotated, 42)
        self.assertEqual(len(cases) * len(evaluator.ANNOTATABLE_FIELDS), 120)
        self.assertEqual(evaluator.mismatch_kind([], ["letter"]), "unexpected_proposal")
        self.assertEqual(evaluator.mismatch_kind(["letter"], []), "omitted_proposal")
        self.assertEqual(evaluator.mismatch_kind(["letter"], ["journal"]), "wrong_value")
        mapped = evaluator.projected({"emotions": [], "themes": [
            {"requested_term": "politics", "label": "political_civic_life", "match": "adjacent"}]})
        self.assertEqual(mapped["theme_matches"], [["politics", "political_civic_life", "adjacent"]])
        self.assertEqual(evaluator.mismatch_kind([["politics", "political_civic_life", "exact"]],
                                                  mapped["theme_matches"]), "wrong_value")
        mock = AsyncMock()
        with patch.dict(os.environ, {"OPENAI_API_KEY": "test", "JEV_API_KEY": "test"}), \
             patch.object(evaluator, "interpret", mock):
            with self.assertRaisesRegex(SystemExit, "incomplete evaluation annotations"):
                asyncio.run(evaluator.main(require_full_annotations=True))
        mock.assert_not_awaited()
        with patch.dict(os.environ, {"OPENAI_API_KEY": "test", "JEV_API_KEY": "test"}), \
             patch.object(evaluator, "interpret", mock):
            with self.assertRaisesRegex(SystemExit, "invalid UTC reference date"):
                asyncio.run(evaluator.main(reference_date="not-a-date"))
        mock.assert_not_awaited()

    def test_independent_fixture_freezes_each_date_and_preflights_before_provider(self):
        cases = json.loads(evaluator.DATE_EVAL.read_text(encoding="utf-8"))
        for index, case in enumerate(cases):
            case["case_id"] = f"opaque-{index:03d}"
            case["reference_date"] = "2026-11-06" if index % 2 == 0 else "2026-12-01"
            case["expected"]["emotion_matches"] = []
            case["expected"]["theme_matches"] = []
            # Mocked responses below do not use these Go expectations. The
            # independent preflight requires explicit positive *and* absent
            # annotations for every Go-observable category.
            case["go_expected"] = {
                "author_name": None, "mentioned_names": [], "document_types": [],
                "date": None, "semantic_query": "", "unsupported_medium_phrases": [],
                "unresolved_time_phrases": [], "self_authorship_phrase": None,
                "emotion_labels": [], "theme_labels": [], "emotion_matches": [],
                "theme_matches": [], "author_status": "absent",
                "mention_statuses": [], "author_to_user": [], "mention_to_user_all": [],
                "mention_to_author_all": [], "resolved_periods": [],
                "required_clarifications": [], "forbidden_clarifications": [],
                "clarifications": [],
            }
        with tempfile.TemporaryDirectory() as directory:
            fixture = os.path.join(directory, "independent.json")
            output = os.path.join(directory, "export.json")
            with open(fixture, "w", encoding="utf-8") as target:
                json.dump(cases, target)
            responses = [{"interpretation": dict(case["expected"], emotions=[], themes=[])}
                         for case in cases]
            provider = AsyncMock(side_effect=responses)
            with patch.dict(os.environ, {"OPENAI_API_KEY": "test", "JEV_API_KEY": "test"}), \
                 patch.object(evaluator, "interpret", provider), \
                 contextlib.redirect_stdout(io.StringIO()) as logs:
                asyncio.run(evaluator.main(output, independent_fixture=evaluator.Path(fixture)))
            self.assertEqual(provider.await_count, len(cases))
            self.assertEqual([call.kwargs["reference_date"] for call in provider.await_args_list],
                             [case["reference_date"] for case in cases])
            with open(output, encoding="utf-8") as source:
                observations = json.load(source)["observations"]
            self.assertEqual([item["reference_date"] for item in observations],
                             [case["reference_date"] for case in cases])
            self.assertEqual([item["case_id"] for item in observations],
                             [case["case_id"] for case in cases])
            self.assertTrue(all(case["query"] not in logs.getvalue() for case in cases))
            for invalid in ("case_id", "reference_date", "expected", "query", "go_expected", "annotation_type", "missing_go_field", "mention_shape", "invalid_go_status", "invalid_go_list", "missing_mapping", "invalid_mapping"):
                broken = json.loads(json.dumps(cases))
                if invalid == "expected":
                    del broken[0]["expected"]["date"]
                elif invalid == "query":
                    broken[0]["query"] = broken[1]["query"]
                elif invalid == "go_expected":
                    broken[0]["go_expected"]["unrecognized_check"] = True
                elif invalid == "missing_go_field":
                    del broken[0]["go_expected"]["theme_labels"]
                elif invalid == "mention_shape":
                    broken[0]["go_expected"]["mention_statuses"] = ["resolved"]
                elif invalid == "invalid_go_status":
                    broken[0]["go_expected"]["author_status"] = "made-up"
                elif invalid == "invalid_go_list":
                    broken[0]["go_expected"]["theme_labels"] = [0.9]
                elif invalid == "missing_mapping":
                    del broken[0]["expected"]["theme_matches"]
                elif invalid == "invalid_mapping":
                    broken[0]["go_expected"]["emotion_matches"] = [["angry", "angry", "probability"]]
                elif invalid == "annotation_type":
                    broken[0]["expected"]["mentioned"] = "not an annotated list"
                else:
                    del broken[0][invalid]
                with open(fixture, "w", encoding="utf-8") as target:
                    json.dump(broken, target)
                provider = AsyncMock()
                with patch.dict(os.environ, {"OPENAI_API_KEY": "test", "JEV_API_KEY": "test"}), \
                     patch.object(evaluator, "interpret", provider), \
                     contextlib.redirect_stdout(io.StringIO()):
                    with self.assertRaises(SystemExit):
                        asyncio.run(evaluator.main(independent_fixture=evaluator.Path(fixture)))
                provider.assert_not_awaited()
            provider = AsyncMock()
            with patch.dict(os.environ, {"OPENAI_API_KEY": "test", "JEV_API_KEY": "test"}), \
                 patch.object(evaluator, "interpret", provider):
                with self.assertRaisesRegex(SystemExit, "must freeze UTC dates per case"):
                    asyncio.run(evaluator.main(independent_fixture=evaluator.Path(fixture),
                                               reference_date="2026-11-06"))
            provider.assert_not_awaited()

    def test_export_is_private_and_logs_only_case_numbers_not_queries(self):
        cases = json.loads(evaluator.FIXTURE.read_text(encoding="utf-8"))
        outputs = [{"interpretation": dict(case["expected"], emotions=[], themes=[])}
                   for case in cases]
        with tempfile.TemporaryDirectory() as directory:
            path = os.path.join(directory, "observations.json")
            with patch.dict(os.environ, {"OPENAI_API_KEY": "test", "JEV_API_KEY": "test"}), \
                 patch.object(evaluator, "interpret", AsyncMock(side_effect=outputs)), \
                 contextlib.redirect_stdout(io.StringIO()) as logs:
                asyncio.run(evaluator.main(path, reference_date="2026-11-06"))
            self.assertEqual(stat.S_IMODE(os.stat(path).st_mode), 0o600)
            with open(path, encoding="utf-8") as source:
                exported = json.load(source)
            self.assertEqual(exported["case_count"], 12)
            self.assertEqual(exported["reference_date"], "2026-11-06")
            self.assertEqual(len(exported["observations"]), 12)
            self.assertEqual(exported["observations"][0]["go_expected"], cases[0]["go_expected"])
            for case in cases:
                self.assertNotIn(case["query"], logs.getvalue())
            self.assertIn('"failed_checks": 0', logs.getvalue())
            self.assertIn('"attempts": 12, "successful_attempts": 12', logs.getvalue())
            self.assertIn('"p95_attempt_s":', logs.getvalue())
            self.assertIn('"annotated_fields": 42', logs.getvalue())
            self.assertIn('"possible_fields": 120', logs.getvalue())
            with patch.dict(os.environ, {"OPENAI_API_KEY": "test", "JEV_API_KEY": "test"}), \
                 patch.object(evaluator, "interpret", AsyncMock(side_effect=outputs)), \
                 contextlib.redirect_stdout(io.StringIO()):
                with self.assertRaises(FileExistsError):
                    asyncio.run(evaluator.main(path))

    def test_worker_mismatch_is_preserved_for_go_and_not_silently_approved(self):
        cases = json.loads(evaluator.FIXTURE.read_text(encoding="utf-8"))
        outputs = [{"interpretation": dict(case["expected"], emotions=[], themes=[])}
                   for case in cases]
        outputs[0]["interpretation"]["document_types"] = []
        with tempfile.TemporaryDirectory() as directory:
            path = os.path.join(directory, "mismatch.json")
            with patch.dict(os.environ, {"OPENAI_API_KEY": "test", "JEV_API_KEY": "test"}), \
                 patch.object(evaluator, "interpret", AsyncMock(side_effect=outputs)), \
                 contextlib.redirect_stdout(io.StringIO()) as logs:
                asyncio.run(evaluator.main(path))
            with open(path, encoding="utf-8") as source:
                exported = json.load(source)
            self.assertEqual(exported["observations"][0]["worker_mismatches"], ["document_types"])
            self.assertIn('"failed_checks": 1', logs.getvalue())
            self.assertIn('"omitted_proposal": 1', logs.getvalue())

    def test_repeats_count_drift_even_when_annotated_fields_match(self):
        cases = json.loads(evaluator.FIXTURE.read_text(encoding="utf-8"))
        outputs = [{"interpretation": dict(case["expected"], emotions=[], themes=[], semantic_query="same")}
                   for case in cases]
        repeated = [{"interpretation": dict(case["expected"], emotions=[], themes=[],
                                             semantic_query="changed" if index == 0 else "same")}
                    for index, case in enumerate(cases)]
        with patch.dict(os.environ, {"OPENAI_API_KEY": "test", "JEV_API_KEY": "test"}), \
             patch.object(evaluator, "interpret", AsyncMock(side_effect=outputs + repeated)), \
             contextlib.redirect_stdout(io.StringIO()) as logs:
            asyncio.run(evaluator.main(repeats=2))
        self.assertIn('"field_checks": 84', logs.getvalue())
        self.assertIn('"failed_checks": 0', logs.getvalue())
        self.assertIn('"unstable_fields": 1', logs.getvalue())
        self.assertNotIn(cases[0]["query"], logs.getvalue())

    def test_provider_failures_are_counted_without_leaking_exception_or_query(self):
        with tempfile.TemporaryDirectory() as directory:
            path = os.path.join(directory, "failures.json")
            with patch.dict(os.environ, {"OPENAI_API_KEY": "test", "JEV_API_KEY": "test"}), \
                 patch.object(evaluator, "interpret", AsyncMock(side_effect=RuntimeError("private query text"))), \
                 contextlib.redirect_stdout(io.StringIO()) as logs:
                asyncio.run(evaluator.main(path))
            with open(path, encoding="utf-8") as source:
                exported = json.load(source)
            self.assertEqual(exported["case_count"], 12)
            self.assertTrue(all("worker" not in case for case in exported["observations"]))
            self.assertEqual(logs.getvalue().count('"failure_type": "RuntimeError"'), 12)
            self.assertIn('"attempts": 12, "successful_attempts": 0', logs.getvalue())
            self.assertIn('"failure_types": {"RuntimeError": 12}', logs.getvalue())
            self.assertIn('"p95_attempt_s":', logs.getvalue())
            self.assertNotIn("private query text", logs.getvalue())
            self.assertNotIn('"failed_checks": 0', logs.getvalue())


if __name__ == "__main__":
    unittest.main()
