import json
import unittest
from types import SimpleNamespace
from unittest.mock import AsyncMock

import httpx

from archive_worker.models import TextSpan
from archive_worker.ocr_suggestions import Corrections, Mentions, review_ocr, windows
from archive_worker.normalization import IncompleteSpanSetError


class OCRReviewTests(unittest.IsolatedAsyncioTestCase):
    async def test_provider_schemas_forbid_unknown_fields(self):
        self.assertFalse(Corrections.model_json_schema()["additionalProperties"])
        self.assertFalse(Mentions.model_json_schema()["additionalProperties"])
        self.assertFalse(Corrections.model_json_schema()["$defs"]["Correction"]["additionalProperties"])
        self.assertFalse(Mentions.model_json_schema()["$defs"]["Mention"]["additionalProperties"])

    def normalizer(self, correction, mentions):
        responses = [correction, mentions]
        async def post(url, json):
            result = responses.pop(0)
            return httpx.Response(200, json={"message": {"content": result}}, request=httpx.Request("POST", url))
        return SimpleNamespace(endpoint="http://ollama", model="test", ocr_num_ctx=4096,
                               ocr_num_predict=2048, client=SimpleNamespace(post=AsyncMock(side_effect=post)))

    async def test_exact_unicode_offsets_context_is_read_only_and_text_unchanged(self):
        spans = [TextSpan(id="context", ordinal=0, content="John Smith"),
                 TextSpan(id="target", ordinal=1, content="Dear J0hn Sm1th, meet Émile and Émile")]
        normalizer = self.normalizer(json.dumps({"corrections": [
            {"span_id": "target", "original": "J0hn Sm1th", "replacement": "John Smith", "start": 5},
            {"span_id": "context", "original": "John Smith", "replacement": "J0hn", "start": 0},
            {"span_id": "target", "original": "Émile", "replacement": "Emile", "start": 99},
        ]}), json.dumps({"person_mentions": [
            {"span_id": "target", "text": "Émile", "start": 23},
            {"span_id": "context", "text": "John Smith", "start": 0},
        ]}))
        result = await review_ocr(normalizer, spans[1:], context=0)
        self.assertEqual(result[0].normalized_content, spans[1].content)
        self.assertEqual([(s.type, s.source_offset) for s in result[0].suggestions],
                         [("transcription_correction", 5)])
        payload = normalizer.client.post.call_args_list[0].kwargs["json"]
        self.assertEqual(payload["options"]["num_ctx"], 4096)
        self.assertFalse(payload["think"])

    async def test_twenty_targets_with_five_context_spans_each_side(self):
        spans = [TextSpan(id=str(i), ordinal=i, content="Dear Ada") for i in range(60)]
        parts = list(windows(spans))
        self.assertEqual([len(target) for target, _ in parts], [20, 20, 20])
        self.assertEqual([s.id for s in parts[1][1]], [str(i) for i in [15, 16, 17, 18, 19, 40, 41, 42, 43, 44]])
        self.assertEqual([s.id for target, _ in parts for s in target], [s.id for s in spans])

    async def test_context_only_model_output_is_never_persisted(self):
        async def post(url, json):
            payload = __import__("json").loads(json["messages"][1]["content"])
            context = payload["context"]
            item = context[0] if context else payload["target"][0]
            if "corrections" in json["format"]["properties"]:
                content = __import__("json").dumps({"corrections": [
                    {"span_id": item["id"], "original": "J0hn", "replacement": "John", "start": 0}
                ]}) if context else '{"corrections":[]}'
            else:
                content = __import__("json").dumps({"person_mentions": [
                    {"span_id": item["id"], "text": "J0hn", "start": 0}
                ]}) if context else '{"person_mentions":[]}'
            return httpx.Response(200, json={"message": {"content": content}}, request=httpx.Request("POST", url))
        normalizer = self.normalizer("", "")
        normalizer.client.post.side_effect = post
        spans = [TextSpan(id=str(i), ordinal=i, content="J0hn") for i in range(4)]
        result = await review_ocr(normalizer, spans, targets=2, context=1)
        self.assertEqual([item.suggestions for item in result], [[], [], [], []])

    async def test_long_span_chunks_keep_original_id_and_code_point_offsets(self):
        text = "É" * 50 + " J0hn Sm1th"
        async def post(url, json):
            targets = json["messages"][1]["content"]
            chunk = __import__("json").loads(targets)["target"][0]
            if "corrections" in json["format"]["properties"]:
                matches = [{"span_id": chunk["id"], "original": "J0hn Sm1th", "replacement": "John Smith",
                            "start": chunk["content"].index("J0hn Sm1th")} ] if "J0hn Sm1th" in chunk["content"] else []
                content = __import__("json").dumps({"corrections": matches})
            else:
                content = '{"person_mentions":[]}'
            return httpx.Response(200, json={"message": {"content": content}}, request=httpx.Request("POST", url))
        normalizer = self.normalizer("", "")
        normalizer.client.post.side_effect = post
        result = await review_ocr(normalizer, [TextSpan(id="source-span", ordinal=0, content=text)], budget=10, targets=1)
        self.assertEqual(len(result), 1)
        self.assertEqual(result[0].normalized_content, text)
        self.assertEqual([(s.source_offset, s.original_text) for s in result[0].suggestions], [(51, "J0hn Sm1th")])

    async def test_two_independent_edits_and_overlapping_person_range(self):
        text = "J0hn wrote a l etter to Sarah"
        normalizer = self.normalizer(__import__("json").dumps({"corrections": [
            {"span_id": "s", "original": "J0hn", "replacement": "John", "start": 0},
            {"span_id": "s", "original": "l etter", "replacement": "letter", "start": 13},
        ]}), '{"person_mentions":[{"span_id":"s","text":"J0hn","start":0}]}')
        result = await review_ocr(normalizer, [TextSpan(id="s", ordinal=0, content=text)])
        self.assertEqual(result[0].normalized_content, text)
        self.assertEqual([(s.type, s.source_offset) for s in result[0].suggestions],
                         [("transcription_correction", 0), ("transcription_correction", 13), ("person", 0)])

    async def test_honorific_is_not_part_of_exact_person_highlight(self):
        normalizer = self.normalizer('{"corrections":[]}', '{"person_mentions":[{"span_id":"s","text":"Ada Lovelace","start":4}]}')
        result = await review_ocr(normalizer, [TextSpan(id="s", ordinal=0, content="Dr. Ada Lovelace")])
        self.assertEqual(result[0].suggestions[0].original_text, "Ada Lovelace")
        self.assertEqual(result[0].suggestions[0].source_offset, 4)
        self.assertIsNone(getattr(result[0].suggestions[0], "person_id", None))

    async def test_window_targets_once_and_context_never_targeted_twice(self):
        spans = [TextSpan(id=str(i), ordinal=i, content="line") for i in range(7)]
        parts = list(windows(spans, targets=2, context=1, budget=20))
        self.assertEqual([s.id for group, _ in parts for s in group], [s.id for s in spans])
        self.assertEqual([s.id for s in parts[1][1]], ["1", "4"])

    async def test_context_never_crosses_a_known_page_boundary(self):
        spans = [TextSpan(id=str(i), ordinal=i, content="line", page_number=page)
                 for i, page in enumerate([1, 1, 2, 2, 3])]
        parts = list(windows(spans, targets=3, context=2))
        self.assertEqual([[s.id for s in target] for target, _ in parts], [["0", "1"], ["2", "3"], ["4"]])
        self.assertTrue(all(not nearby for _, nearby in parts))

    async def test_malformed_output_is_bounded_and_does_not_persist(self):
        normalizer = self.normalizer("not JSON", "{}")
        with self.assertRaises(IncompleteSpanSetError) as raised:
            await review_ocr(normalizer, [TextSpan(id="s", ordinal=0, content="text")], retries=0)
        self.assertEqual(raised.exception.diagnostic_summary, "ocr_pass=Corrections done_reason=other retries=0")
        self.assertEqual(normalizer.client.post.await_count, 1)

    async def test_invalid_context_only_targets_and_overlapping_edits_are_ignored(self):
        normalizer = self.normalizer(json.dumps({"corrections": [
            {"span_id": "s", "original": "J0hn", "replacement": "John", "start": 0},
            {"span_id": "s", "original": "J0hn", "replacement": "Jane", "start": 0},
            {"span_id": "wrong", "original": "John", "replacement": "J0hn", "start": 0},
        ]}), '{"person_mentions":[]}')
        output = await review_ocr(normalizer, [TextSpan(id="s", ordinal=0, content="J0hn")])
        self.assertEqual(len(output[0].suggestions), 1)
        self.assertEqual(output[0].suggestions[0].suggested_text, "John")
        self.assertEqual(output[0].normalized_content, "J0hn")

    async def test_independent_models_are_sent_sequentially(self):
        normalizer = self.normalizer('{"corrections":[]}', '{"person_mentions":[]}')
        await review_ocr(normalizer, [TextSpan(id="s", ordinal=0, content="Dear Ada")],
                         correction_model="correction-model", person_model="person-model")
        self.assertEqual([call.kwargs["json"]["model"] for call in normalizer.client.post.call_args_list],
                         ["correction-model", "person-model"])

    async def test_existing_relationship_and_location_suggestions_remain_reviewable(self):
        normalizer = self.normalizer('{"corrections":[]}', json.dumps({
            "person_mentions": [{"span_id": "s", "text": "Ada", "start": 10}],
            "relationship_mentions": [{"span_id": "s", "text": "my sister", "start": 0, "relationship": "sister"}],
            "location_mentions": [{"span_id": "s", "text": "Boston", "start": 17}],
        }))
        text = "my sister Ada in Boston"
        result = await review_ocr(normalizer, [TextSpan(id="s", ordinal=0, content=text)])
        self.assertEqual(result[0].normalized_content, text)
        self.assertEqual([(s.type, s.source_offset, s.suggested_text) for s in result[0].suggestions],
                         [("person", 10, "Ada"), ("relationship", 0, "sister"), ("location", 17, "Boston")])

    async def test_distinct_models_complete_all_corrections_before_mentions(self):
        async def post(url, json):
            key = "corrections" if json["model"] == "correction-model" else "person_mentions"
            content = '{"corrections":[]}' if key == "corrections" else '{"person_mentions":[]}'
            return httpx.Response(200, json={"message": {"content": content}},
                                  request=httpx.Request("POST", url))
        normalizer = self.normalizer("", "")
        normalizer.client.post.side_effect = post
        spans = [TextSpan(id=str(i), ordinal=i, content="Dear Ada") for i in range(3)]
        await review_ocr(normalizer, spans, targets=1,
                         correction_model="correction-model", person_model="person-model")
        self.assertEqual([call.kwargs["json"]["model"] for call in normalizer.client.post.call_args_list],
                         ["correction-model"] * 3 + ["person-model"] * 3)

    async def test_malformed_correction_response_retries_before_person_pass(self):
        normalizer = self.normalizer("bad JSON", '{"corrections":[]}')
        async def post(url, json):
            post.count += 1
            content = ["not JSON", '{"corrections":[]}', '{"person_mentions":[]}'][post.count - 1]
            return httpx.Response(200, json={"message": {"content": content}}, request=httpx.Request("POST", url))
        post.count = 0
        normalizer.client.post.side_effect = post
        result = await review_ocr(normalizer, [TextSpan(id="s", ordinal=0, content="Dear Ada")], retries=1)
        self.assertEqual(normalizer.client.post.await_count, 3)
        self.assertEqual(result[0].normalized_content, "Dear Ada")

    async def test_unique_correction_recovers_wrong_offset_without_applying_it(self):
        text = "Dear Émile, I recieved the note"
        normalizer = self.normalizer(json.dumps({"corrections": [
            {"span_id": "s", "original": "recieved", "replacement": "received", "start": 0},
        ]}), '{"person_mentions":[]}')
        with self.assertLogs("archive-worker", level="INFO") as logs:
            result = await review_ocr(normalizer, [TextSpan(id="s", ordinal=0, content=text)], job_id="test-job", attempt_id="test-attempt")
        self.assertEqual(result[0].normalized_content, text)
        suggestion = result[0].suggestions[0]
        self.assertEqual((suggestion.source_offset, suggestion.content_offset, suggestion.original_text,
                          suggestion.suggested_text), (14, 14, "recieved", "received"))
        self.assertIn("recovered 1 uniquely anchored correction offsets", " ".join(logs.output))
        self.assertNotIn(text, " ".join(logs.output))

    async def test_multiple_unique_corrections_recover_independent_offsets(self):
        text = "J0hn sent a l etter"
        normalizer = self.normalizer(json.dumps({"corrections": [
            {"span_id": "s", "original": "J0hn", "replacement": "John", "start": 99},
            {"span_id": "s", "original": "l etter", "replacement": "letter", "start": 99},
        ]}), '{"person_mentions":[]}')
        result = await review_ocr(normalizer, [TextSpan(id="s", ordinal=0, content=text)])
        self.assertEqual(result[0].normalized_content, text)
        self.assertEqual([(s.source_offset, s.suggested_text) for s in result[0].suggestions],
                         [(0, "John"), (12, "letter")])

    async def test_repeated_or_absent_correction_text_with_bad_offset_is_rejected(self):
        normalizer = self.normalizer(json.dumps({"corrections": [
            {"span_id": "s", "original": "J0hn", "replacement": "John", "start": 3},
            {"span_id": "s", "original": "Sm1th", "replacement": "Smith", "start": 0},
        ]}), '{"person_mentions":[]}')
        result = await review_ocr(normalizer, [TextSpan(id="s", ordinal=0, content="J0hn and J0hn")])
        self.assertEqual(result[0].suggestions, [])

    async def test_unique_correction_conflicts_still_keep_only_one_reviewable_edit(self):
        normalizer = self.normalizer(json.dumps({"corrections": [
            {"span_id": "s", "original": "J0hn", "replacement": "John", "start": 99},
            {"span_id": "s", "original": "J0hn", "replacement": "Joan", "start": 0},
        ]}), '{"person_mentions":[]}')
        result = await review_ocr(normalizer, [TextSpan(id="s", ordinal=0, content="Dear J0hn")])
        self.assertEqual([(s.source_offset, s.suggested_text) for s in result[0].suggestions], [(5, "John")])

    async def test_unique_person_name_recovers_wrong_offset_without_changing_source(self):
        text = "Dear Émile, your letter arrived"
        normalizer = self.normalizer('{"corrections":[]}', json.dumps({"person_mentions": [
            {"span_id": "s", "text": "Émile", "start": 0},
            {"span_id": "s", "text": "Émile", "start": 99},
        ]}))
        with self.assertLogs("archive-worker", level="INFO") as logs:
            result = await review_ocr(normalizer, [TextSpan(id="s", ordinal=0, content=text)], job_id="test-job", attempt_id="test-attempt")
        self.assertEqual(result[0].normalized_content, text)
        self.assertEqual([(s.type, s.source_offset, s.content_offset, s.original_text) for s in result[0].suggestions],
                         [("person", 5, 5, "Émile")])
        self.assertIn("1 Person mention offsets", " ".join(logs.output))
        self.assertNotIn(text, " ".join(logs.output))

    async def test_repeated_person_name_with_bad_offset_is_not_guessed(self):
        normalizer = self.normalizer('{"corrections":[]}', json.dumps({"person_mentions": [
            {"span_id": "s", "text": "Anna", "start": 3},
            {"span_id": "s", "text": "Unknown", "start": 0},
        ]}))
        result = await review_ocr(normalizer, [TextSpan(id="s", ordinal=0, content="Anna and Anna")])
        self.assertEqual(result[0].suggestions, [])

    async def test_person_offset_recovery_never_anchors_in_another_chunk(self):
        text = "Anna " + "x" * 50 + " Anna"
        async def post(url, json):
            payload = __import__("json").loads(json["messages"][1]["content"])
            item = payload["target"][0]
            content = (__import__("json").dumps({"person_mentions": [
                {"span_id": item["id"], "text": "Anna", "start": 99}
            ]}) if "person_mentions" in json["format"]["properties"] else '{"corrections":[]}')
            return httpx.Response(200, json={"message": {"content": content}}, request=httpx.Request("POST", url))
        normalizer = self.normalizer("", "")
        normalizer.client.post.side_effect = post
        result = await review_ocr(normalizer, [TextSpan(id="s", ordinal=0, content=text)], budget=10, targets=1)
        self.assertEqual(result[0].suggestions, [])

    async def test_repeated_name_uses_explicit_offsets_and_deduplicates(self):
        normalizer = self.normalizer('{"corrections":[]}', json.dumps({"person_mentions": [
            {"span_id": "s", "text": "Anna", "start": 0},
            {"span_id": "s", "text": "Anna", "start": 0},
            {"span_id": "s", "text": "Anna", "start": 9},
        ]}))
        result = await review_ocr(normalizer, [TextSpan(id="s", ordinal=0, content="Anna and Anna")])
        self.assertEqual([s.source_offset for s in result[0].suggestions], [0, 9])


if __name__ == "__main__":
    unittest.main()
