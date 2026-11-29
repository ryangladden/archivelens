import asyncio
import unittest
from unittest.mock import patch

import httpx

from archive_worker import discovery_decisions as decisions


class DiscoveryDecisionTests(unittest.TestCase):
    def _run_positive_intent_stub(self, query, *, assisted=False):
        calls = []

        async def decide(_client, _endpoint, request, _provider):
            calls.append(request)
            if "theme_intent" in request["questions"]:
                return {"theme_intent": 0.99, "emotion_intent": 0.99}, "jev-1.14.0"
            return {label: 0.94 for label in request["questions"]}, "jev-1.14.0"

        with patch.object(decisions, "_decide", side_effect=decide):
            result = asyncio.run(decisions.interpret_content(
                query, "https://provider", "jev-latest", 10, "test-key", "jev", assisted=assisted))
        return calls, result

    def _detail_call_kinds(self, calls):
        emotions, themes = decisions.load_taxonomies()
        emotion_labels = set(emotions["base_tags"]) | set(emotions["nuanced_emotions"])
        theme_labels = set(themes["theme_tags"])
        kinds = set()
        for call in calls[1:]:
            labels = set(call["questions"])
            if labels and labels <= emotion_labels:
                kinds.add("emotion")
            elif labels and labels <= theme_labels:
                kinds.add("theme")
            else:
                self.fail(f"detail call mixed or unknown taxonomy labels: {labels}")
        return kinds

    def test_hosted_jev_uses_direct_endpoint_without_ollama_options(self):
        sent = []
        class Client:
            async def post(self, url, json):
                sent.append((url, json))
                return httpx.Response(200, json={'model': 'jev-1.14.0', 'answers': {
                    'theme_intent': {'type': 'noul', 'noul': .97}}}, request=httpx.Request('POST', url))
        request = {'model': 'jev-latest', 'options': {'num_ctx': 8192},
                   'questions': {'theme_intent': {'type': 'noul', 'instructions': 'test'}}}
        scores = asyncio.run(decisions._decide(Client(), 'https://jev.example/v1/systemone', request, 'jev'))
        self.assertEqual(scores, ({'theme_intent': .97}, 'jev-1.14.0'))
        self.assertEqual(sent[0][0], 'https://jev.example/v1/systemone')
        self.assertNotIn('options', sent[0][1])

    def test_gate_blocks_metadata_only_without_detail_calls(self):
        calls = []
        async def decide(_client, _endpoint, request, _provider):
            calls.append(request)
            return {key: 0.02 for key in request['questions']}, ''
        with patch.object(decisions, '_decide', side_effect=decide):
            themes, emotions, _version = asyncio.run(decisions.interpret_content('Letters by Grandma Alice', 'http://provider', 'nimble-32k', 10))
        self.assertEqual((themes, emotions), ([], []))
        self.assertEqual(len(calls), 1)
        self.assertIn('theme_intent', calls[0]['questions'])
        self.assertNotIn('family_life', calls[0]['questions'])

    def test_legacy_positive_intent_without_any_recognized_phrase_skips_detail_calls(self):
        query = "Ryan excited travel narrative"
        self.assertEqual(decisions.requested_phrases(query), ([], []))

        calls, (emotions, themes, _version) = self._run_positive_intent_stub(query)

        self.assertEqual(len(calls), 1)  # The positive gate is not enough to justify detail requests.
        self.assertEqual((emotions, themes), ([], []))

    def test_assisted_positive_intent_without_any_recognized_phrase_evaluates_both_catalogs(self):
        query = "Ryan excited travel narrative"
        self.assertEqual(decisions.requested_phrases(query), ([], []))

        calls, (emotions, themes, _version) = self._run_positive_intent_stub(query, assisted=True)

        self.assertEqual(self._detail_call_kinds(calls), {"theme", "emotion"})
        self.assertTrue(emotions)
        self.assertTrue(themes)

    def test_legacy_detail_calls_require_a_recognized_phrase_for_that_kind(self):
        cases = [
            ("Letters about politics", (['politics'], []), {"theme"}),
            ("Angry letters", ([], ['Angry']), {"emotion"}),
        ]
        for query, expected_phrases, expected_kinds in cases:
            with self.subTest(query=query):
                self.assertEqual(decisions.requested_phrases(query), expected_phrases)
                calls, _result = self._run_positive_intent_stub(query)
                self.assertEqual(self._detail_call_kinds(calls), expected_kinds)

    def test_subject_gate_checks_all_deployed_themes_in_bounded_batches(self):
        calls = []
        async def decide(_client, _endpoint, request, _provider):
            calls.append(request)
            if 'theme_intent' in request['questions']:
                return {'theme_intent': .98, 'emotion_intent': .01}, ''
            return {label: {'political_civic_life': .96, 'activism_social_change': .68}.get(label, .02)
                    for label in request['questions']}, ''
        with patch.object(decisions, '_decide', side_effect=decide):
            emotions, themes, _version = asyncio.run(decisions.interpret_content('Written documents about politics', 'http://provider', 'nimble-32k', 10))
        self.assertEqual(emotions, [])
        self.assertEqual([(x['label'], x['match'], x['requested_term']) for x in themes],
                         [('political_civic_life', 'exact', 'politics'), ('activism_social_change', 'adjacent', 'politics')])
        self.assertEqual(sum(len(request['questions']) for request in calls[1:]), 114)
        self.assertEqual(len(calls[1:]), 5)
        self.assertTrue(all(1 <= len(request['questions']) <= 24 for request in calls))
        self.assertTrue(all(request['model'] == 'nimble-32k' for request in calls))

    def test_legacy_preview_subject_about_grief_is_not_author_tone(self):
        calls = []
        async def decide(_client, _endpoint, request, _provider):
            calls.append(request)
            if 'theme_intent' in request['questions']:
                return {'theme_intent': .99, 'emotion_intent': .99}, ''  # Even if the gate errs.
            return {label: .94 if label == 'bereavement' else .01 for label in request['questions']}, ''
        query = 'Letters about grieving'
        self.assertEqual(decisions.requested_phrases(query), (['grieving'], []))
        with patch.object(decisions, '_decide', side_effect=decide):
            emotions, themes, _version = asyncio.run(decisions.interpret_content(query, 'http://provider', 'nimble-32k', 10))
        self.assertEqual(emotions, [])  # No recognized tone phrase; no emotion-detail request.
        self.assertEqual(self._detail_call_kinds(calls), {'theme'})
        self.assertEqual(themes, [])  # Grieving does not establish a death.

    def test_jev_version_drift_between_batches_fails_closed(self):
        async def decide(_client, _endpoint, request, _provider):
            if 'theme_intent' in request['questions']:
                return {'theme_intent': .99, 'emotion_intent': .01}, 'jev-1.14.0'
            return {key: .01 for key in request['questions']}, 'jev-1.15.0'
        with patch.object(decisions, '_decide', side_effect=decide):
            with self.assertRaises(decisions.InvalidDecision):
                asyncio.run(decisions.interpret_content('Letters about politics', 'https://provider', 'jev-latest', 10, 'key', 'jev'))

    def test_decision_failure_does_not_become_empty_taxonomy(self):
        async def fail(_client, _endpoint, _request, _provider):
            raise RuntimeError('provider unavailable')
        with patch.object(decisions, '_decide', side_effect=fail):
            with self.assertRaises(RuntimeError):
                asyncio.run(decisions.interpret_content('Letters about politics', 'http://provider', 'nimble-32k', 10))

    def test_jev_intent_evaluates_full_query_and_suggests_exact_and_adjacent_labels(self):
        query = "Find documents by Ryan where he is excited and talking about travel"
        self.assertEqual(decisions.requested_phrases(query)[1], [])  # His feeling is not a legacy tone phrase.
        requests = []

        class FakeClient:
            def __init__(self, *args, **kwargs): pass
            async def __aenter__(self): return self
            async def __aexit__(self, *args): pass
            async def post(self, url, json):
                requests.append(json)
                if "theme_intent" in json["questions"]:
                    answers = {"theme_intent": {"type": "noul", "noul": 0.99},
                               "emotion_intent": {"type": "noul", "noul": 0.98}}
                else:
                    scores = {"excited": 0.96, "hopeful": 0.74,
                              "travel_journey": 0.97, "moving_relocation": 0.73}
                    answers = {key: {"type": "noul", "noul": scores.get(key, 0.01)}
                               for key in json["questions"]}
                return httpx.Response(200, json={"model": "jev-1.14.0", "answers": answers},
                                      request=httpx.Request("POST", url))

        inspection = []
        with patch.object(decisions.httpx, "AsyncClient", FakeClient), \
             patch.object(decisions, "requested_phrases", side_effect=AssertionError("assisted proposals must not parse phrases")):
            emotions, themes, version, complete = asyncio.run(decisions.interpret_content(
                query, "https://jev.example/v1/systemone", "jev-latest", 10, "test-key", "jev",
                inspection=inspection, assisted=True))

        self.assertTrue(complete)
        self.assertEqual(version, "jev-1.14.0")
        self.assertIn("excited", {label for call in requests[1:] for label in call["questions"]})
        self.assertIn("travel_journey", {label for call in requests[1:] for label in call["questions"]})
        self.assertEqual([(item["label"], item["match"], item["requested_term"]) for item in emotions],
                         [("excited", "exact", ""), ("hopeful", "adjacent", "")])
        self.assertEqual([(item["label"], item["match"]) for item in themes],
                         [("travel_journey", "exact"), ("moving_relocation", "adjacent")])
        self.assertTrue(all(call["state"].endswith(query) for call in requests))
        self.assertEqual(len(inspection), len(requests))

    def test_assisted_multibatch_missing_vote_is_explicit_and_never_negative(self):
        requests = []

        class FakeClient:
            def __init__(self, *args, **kwargs): pass
            async def __aenter__(self): return self
            async def __aexit__(self, *args): pass
            async def post(self, url, json):
                requests.append(json)
                if "theme_intent" in json["questions"]:
                    answers = {key: {"type": "noul", "noul": 0.99} for key in json["questions"]}
                else:
                    answers = {key: {"type": "noul", "noul": 0.95} for key in json["questions"]}
                    if len(requests) == 3:
                        answers.pop(next(iter(json["questions"])))
                return httpx.Response(200, json={"model": json["model"], "answers": answers},
                                      request=httpx.Request("POST", url))

        inspection = []
        with patch.object(decisions.httpx, "AsyncClient", FakeClient):
            emotions, themes, _version, complete = asyncio.run(decisions.interpret_content(
                "Letters about politics that sound angry", "http://ollama", "nimble-32k", 10,
                inspection=inspection, model_version="a" * 64, assisted=True))
        self.assertFalse(complete)
        self.assertEqual((emotions, themes), ([], []))
        detail_calls = [call for call in inspection if call["stage"] == "decision_labels"]
        self.assertEqual(len(detail_calls), 7)
        self.assertEqual({call["batch_count"] for call in detail_calls}, {7})
        self.assertTrue(all(1 <= len(call["input"]["questions"]) <= decisions.MAX_QUESTIONS for call in detail_calls))
        missing = [vote for call in detail_calls for vote in call["output"]["votes"] if vote["status"] == "omitted"]
        self.assertEqual(len(missing), 1)
        self.assertNotIn("signal", missing[0])
        self.assertEqual(len(requests), 8)

    def test_gate_is_binary_at_default_half_and_can_honor_configured_threshold(self):
        calls = []
        async def decide(_client, _endpoint, request, _provider):
            calls.append(request)
            if 'theme_intent' in request['questions']:
                return {'theme_intent': .53, 'emotion_intent': .02}, ''
            return {label: .96 if label == 'political_civic_life' else .01
                    for label in request['questions']}, ''
        with patch.object(decisions, '_decide', side_effect=decide):
            _, yes, _ = asyncio.run(decisions.interpret_content('Letters about politics', 'http://provider', 'nimble-32k', 10))
            first_count = len(calls)
            _, no, _ = asyncio.run(decisions.interpret_content('Letters about politics', 'http://provider', 'nimble-32k', 10, gate_threshold=.55))
        self.assertEqual([(item['label'], item['match']) for item in yes], [('political_civic_life', 'exact')])
        self.assertEqual(no, [])
        self.assertEqual(first_count, 6)  # Gate and five bounded theme batches.
        self.assertEqual(len(calls), first_count + 1)  # A No never evaluates labels.

    def test_passing_requires_explicit_death_context(self):
        async def decide(_client, _endpoint, request, _provider):
            if 'theme_intent' in request['questions']:
                return {'theme_intent': .99, 'emotion_intent': .01}, 'jev-1.14.0'
            return {label: .96 if label == 'bereavement' else .01 for label in request['questions']}, 'jev-1.14.0'
        with patch.object(decisions, '_decide', side_effect=decide):
            _, ambiguous, _version = asyncio.run(decisions.interpret_content('Letters about losing someone', 'https://provider', 'jev-latest', 10, 'key', 'jev'))
            _, explicit, version = asyncio.run(decisions.interpret_content('Letters about grieving a loved one’s passing', 'https://provider', 'jev-latest', 10, 'key', 'jev'))
        self.assertEqual(version, 'jev-1.14.0')
        self.assertEqual(ambiguous, [])
        self.assertEqual([(item['label'], item['match']) for item in explicit], [('bereavement', 'exact')])

    def test_quotes_subject_and_tone_without_invented_offsets(self):
        self.assertEqual(decisions.requested_phrases('Letters about politics, moving and expressing anger'),
                         (['politics', 'moving'], ['anger']))
        self.assertEqual(decisions.requested_phrases('Angry letters on politics'), (['politics'], ['Angry']))
        self.assertEqual(decisions.requested_phrases('Letters with an angry tone'), ([], ['angry']))
        self.assertEqual(decisions.requested_phrases('Letters about politics that sound angry'), (['politics that sound angry'], ['angry']))
        self.assertEqual(decisions.requested_phrases('Letters in which Ada grieves'), (['Ada grieves'], []))
        self.assertEqual(decisions.requested_phrases('Letters about Ada sounding angry'), (['Ada sounding angry'], []))


if __name__ == '__main__':
    unittest.main()
