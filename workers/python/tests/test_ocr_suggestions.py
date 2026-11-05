import json
import unittest
from types import SimpleNamespace
from unittest.mock import AsyncMock

import httpx
from pydantic import ValidationError

from archive_worker.models import TextSpan
from archive_worker.ocr_suggestions import Corrections, Mentions, review_ocr, windows
from archive_worker.normalization import IncompleteSpanSetError


class OCRReviewTests(unittest.IsolatedAsyncioTestCase):
    def normalizer(self, correction='{"corrections":[]}', mentions='{"person_mentions":[]}'):
        responses = [correction, mentions]
        async def post(url, json):
            result = responses.pop(0)
            return httpx.Response(200, json={"message": {"content": result}}, request=httpx.Request("POST", url))
        return SimpleNamespace(endpoint="http://ollama", model="test", ocr_num_ctx=4096,
                               ocr_num_predict=2048, client=SimpleNamespace(post=AsyncMock(side_effect=post)))

    def span(self, content, id="s", ordinal=0, page_number=None):
        return TextSpan(id=id, ordinal=ordinal, content=content, page_number=page_number)

    async def test_model_schemas_disallow_offsets_even_in_valid_response(self):
        for schema, item in ((Corrections, {"span_id": "s", "original": "J0hn", "replacement": "John"}),
                             (Mentions, {"span_id": "s", "text": "John"})):
            field = "corrections" if schema == Corrections else "person_mentions"
            definition = "Correction" if schema == Corrections else "Mention"
            self.assertNotIn("start", schema.model_json_schema()["$defs"][definition]["properties"])
            self.assertFalse(schema.model_json_schema()["$defs"][definition]["additionalProperties"])
            with self.assertRaises(ValidationError):
                schema.model_validate({field: [{**item, "start": 0}]})
        self.assertNotIn("start", Mentions.model_json_schema()["$defs"]["Relationship"]["properties"])
        with self.assertRaises(ValidationError):
            Mentions.model_validate({"person_mentions": [], "relationship_mentions": [
                {"span_id": "s", "text": "my sister", "relationship": "sister", "start": 0}]})

    async def test_unique_exact_quotes_code_point_offsets_context_and_unchanged_text(self):
        text = "☃ Dear Émile, I recieved a note"
        normalizer = self.normalizer(json.dumps({"corrections": [
            {"span_id": "s", "original": "recieved", "replacement": "received"},
            {"span_id": "context", "original": "J0hn", "replacement": "John"},
        ]}), json.dumps({"person_mentions": [
            {"span_id": "s", "text": "Émile"}, {"span_id": "context", "text": "John"},
        ]}))
        result = await review_ocr(normalizer, [self.span(text)], context=0)
        self.assertEqual(result[0].normalized_content, text)
        self.assertEqual([(s.type, s.source_offset) for s in result[0].suggestions],
                         [("transcription_correction", text.index("recieved")), ("person", text.index("Émile"))])
        payload = normalizer.client.post.call_args_list[0].kwargs["json"]
        self.assertEqual(payload["options"]["num_ctx"], 4096)
        self.assertFalse(payload["think"])

    async def test_repeated_or_absent_quotes_are_not_guessed_for_either_pass(self):
        normalizer = self.normalizer(json.dumps({"corrections": [
            {"span_id": "s", "original": "J0hn", "replacement": "John"},
            {"span_id": "s", "original": "Sm1th", "replacement": "Smith"},
        ]}), json.dumps({"person_mentions": [
            {"span_id": "s", "text": "Anna"}, {"span_id": "s", "text": "Unknown"},
        ]}))
        result = await review_ocr(normalizer, [self.span("Anna and Anna saw J0hn and J0hn")])
        self.assertEqual(result[0].suggestions, [])

    async def test_relationship_and_location_are_review_only_and_anchored_by_worker(self):
        text = "my sister Ada in Boston"
        normalizer = self.normalizer(mentions=json.dumps({
            "person_mentions": [{"span_id": "s", "text": "Ada"}],
            "relationship_mentions": [{"span_id": "s", "text": "my sister", "relationship": "sister"}],
            "location_mentions": [{"span_id": "s", "text": "Boston"}],
        }))
        result = await review_ocr(normalizer, [self.span(text)])
        self.assertEqual(result[0].normalized_content, text)
        self.assertEqual([(s.type, s.source_offset, s.suggested_text) for s in result[0].suggestions],
                         [("person", 10, "Ada"), ("relationship", 0, "sister"), ("location", 17, "Boston")])
        self.assertIsNone(getattr(result[0].suggestions[0], "person_id", None))

    async def test_conflicting_edits_deduplicate_and_person_can_overlap_correction(self):
        normalizer = self.normalizer(json.dumps({"corrections": [
            {"span_id": "s", "original": "J0hn", "replacement": "John"},
            {"span_id": "s", "original": "J0hn", "replacement": "Joan"},
            {"span_id": "s", "original": "l etter", "replacement": "letter"},
        ]}), '{"person_mentions":[{"span_id":"s","text":"J0hn"},{"span_id":"s","text":"J0hn"}]}')
        text = "J0hn wrote a l etter"
        result = await review_ocr(normalizer, [self.span(text)])
        self.assertEqual([(s.type, s.source_offset) for s in result[0].suggestions],
                         [("transcription_correction", 0), ("transcription_correction", 13), ("person", 0)])
        self.assertEqual(result[0].normalized_content, text)

    async def test_two_independent_edits_in_one_proposal_have_separate_review_ranges(self):
        text = "Weive been assigned to be page"
        normalizer = self.normalizer(json.dumps({"corrections": [
            {"span_id": "s", "original": text, "replacement": "We've been assigned to be pages"},
        ]}))
        result = await review_ocr(normalizer, [self.span(text)])
        self.assertEqual(result[0].normalized_content, text)
        self.assertEqual([(s.source_offset, s.original_text, s.suggested_text)
                          for s in result[0].suggestions],
                         [(0, "Weive", "We've"), (26, "page", "pages")])

    async def test_punctuation_change_anchors_to_word_pair_not_entire_line(self):
        text = "our efforts with our social media"
        normalizer = self.normalizer(json.dumps({"corrections": [
            {"span_id": "s", "original": text, "replacement": "our efforts with our social-media"},
        ]}))
        result = await review_ocr(normalizer, [self.span(text)])
        self.assertEqual([(s.source_offset, s.original_text, s.suggested_text)
                          for s in result[0].suggestions],
                         [(21, "social media", "social-media")])
        self.assertEqual(result[0].normalized_content, text)

    async def test_comma_dash_and_apostrophe_remain_reviewable_without_line_ranges(self):
        for text, replacement, expected in (
            ("We came home", "We, came home", (0, "We came", "We, came")),
            ("We came home", "We—came home", (0, "We came", "We—came")),
            ("Ive been there", "I've been there", (0, "Ive", "I've")),
        ):
            with self.subTest(text=text, replacement=replacement):
                normalizer = self.normalizer(json.dumps({"corrections": [
                    {"span_id": "s", "original": text, "replacement": replacement},
                ]}))
                result = await review_ocr(normalizer, [self.span(text)])
                self.assertEqual([(s.source_offset, s.original_text, s.suggested_text)
                                  for s in result[0].suggestions], [expected])

    async def test_grammatical_pronoun_swaps_are_rejected_but_supported_phrase_edits_survive(self):
        text = "I told her the social medi a story"
        normalizer = self.normalizer(json.dumps({"corrections": [
            {"span_id": "s", "original": "I", "replacement": "me"},
            {"span_id": "s", "original": "her", "replacement": "she"},
            {"span_id": "s", "original": "I told", "replacement": "me told"},
            {"span_id": "s", "original": "social medi a", "replacement": "social media"},
        ]}))
        result = await review_ocr(normalizer, [self.span(text)])
        self.assertEqual([(s.original_text, s.suggested_text) for s in result[0].suggestions],
                         [("medi a", "media")])
        self.assertEqual(result[0].normalized_content, text)

    async def test_joined_person_names_split_without_inventing_identity(self):
        text = "Elder Titrlay and Elden Mercado"
        normalizer = self.normalizer(mentions=json.dumps({"person_mentions": [
            {"span_id": "s", "text": text},
            {"span_id": "s", "text": "Elden Mercado"},
        ]}))
        result = await review_ocr(normalizer, [self.span(text)])
        self.assertEqual([(s.source_offset, s.original_text) for s in result[0].suggestions],
                         [(0, "Elder Titrlay"), (18, "Elden Mercado")])
        self.assertTrue(all(getattr(s, "person_id", None) is None for s in result[0].suggestions))

    async def test_unclear_coordinated_person_quote_is_not_guessed(self):
        normalizer = self.normalizer(mentions=json.dumps({"person_mentions": [
            {"span_id": "s", "text": "Trinidad and Tobago"},
            {"span_id": "s", "text": "Alice and Bob"},
        ]}))
        result = await review_ocr(normalizer, [self.span("Trinidad and Tobago met Alice and Bob")])
        self.assertEqual(result[0].suggestions, [])

    async def test_context_only_output_rejected_even_when_quote_exists_in_target(self):
        async def post(url, json):
            payload = __import__("json").loads(json["messages"][1]["content"])
            item = payload["context"][0] if payload["context"] else payload["target"][0]
            result = ({"corrections": [{"span_id": item["id"], "original": "J0hn", "replacement": "John"}]}
                      if "corrections" in json["format"]["properties"] else
                      {"person_mentions": [{"span_id": item["id"], "text": "J0hn"}]})
            if not payload["context"]:
                result = {"corrections": []} if "corrections" in result else {"person_mentions": []}
            return httpx.Response(200, json={"message": {"content": __import__("json").dumps(result)}},
                                  request=httpx.Request("POST", url))
        normalizer = self.normalizer()
        normalizer.client.post.side_effect = post
        spans = [self.span("J0hn", str(i), i) for i in range(4)]
        result = await review_ocr(normalizer, spans, targets=2, context=1)
        self.assertEqual([item.suggestions for item in result], [[], [], [], []])

    async def test_long_span_chunks_map_back_to_original_code_point_indices(self):
        text = "É" * 50 + " J0hn Sm1th"
        async def post(url, json):
            target = __import__("json").loads(json["messages"][1]["content"])["target"][0]
            correction = "corrections" in json["format"]["properties"]
            matches = ([{"span_id": target["id"], "original": "J0hn Sm1th", "replacement": "John Smith"}]
                       if correction and "J0hn Sm1th" in target["content"] else [])
            mentions = ([{"span_id": target["id"], "text": "J0hn Sm1th"}]
                        if not correction and "J0hn Sm1th" in target["content"] else [])
            return httpx.Response(200, json={"message": {"content": __import__("json").dumps(
                {"corrections": matches} if correction else {"person_mentions": mentions})}},
                request=httpx.Request("POST", url))
        normalizer = self.normalizer()
        normalizer.client.post.side_effect = post
        result = await review_ocr(normalizer, [self.span(text, "original")], budget=10, targets=1)
        self.assertEqual([(s.type, s.source_offset) for s in result[0].suggestions],
                         [("transcription_correction", 51), ("person", 51)])
        self.assertEqual(result[0].normalized_content, text)

    async def test_quote_in_another_chunk_of_same_span_is_not_reanchored(self):
        text = "Anna " + "x" * 50 + " Anna"
        async def post(url, json):
            target = __import__("json").loads(json["messages"][1]["content"])["target"][0]
            result = ({"corrections": [{"span_id": target["id"], "original": "Anna", "replacement": "Ana"}]}
                      if "corrections" in json["format"]["properties"] else
                      {"person_mentions": [{"span_id": target["id"], "text": "Anna"}]})
            return httpx.Response(200, json={"message": {"content": __import__("json").dumps(result)}},
                                  request=httpx.Request("POST", url))
        normalizer = self.normalizer()
        normalizer.client.post.side_effect = post
        result = await review_ocr(normalizer, [self.span(text)], budget=10, targets=1)
        self.assertEqual(result[0].suggestions, [])

    async def test_twenty_targets_five_neighbors_and_page_boundaries(self):
        spans = [self.span("line", str(i), i) for i in range(60)]
        parts = list(windows(spans))
        self.assertEqual([len(target) for target, _ in parts], [20, 20, 20])
        self.assertEqual([s.id for s in parts[1][1]],
                         [str(i) for i in [15, 16, 17, 18, 19, 40, 41, 42, 43, 44]])
        pages = [self.span("line", str(i), i, p) for i, p in enumerate([1, 1, 2, 2, 3])]
        self.assertEqual([[s.id for s in target] for target, _ in windows(pages, targets=3, context=2)],
                         [["0", "1"], ["2", "3"], ["4"]])
        self.assertTrue(all(not nearby for _, nearby in windows(pages, targets=3, context=2)))

    async def test_malformed_output_retries_before_person_pass_without_persisting(self):
        responses = ["not JSON", '{"corrections":[]}', '{"person_mentions":[]}']
        async def post(url, json):
            return httpx.Response(200, json={"message": {"content": responses.pop(0)}},
                                  request=httpx.Request("POST", url))
        normalizer = self.normalizer()
        normalizer.client.post.side_effect = post
        result = await review_ocr(normalizer, [self.span("Dear Ada")], retries=1)
        self.assertEqual(normalizer.client.post.await_count, 3)
        self.assertEqual(result[0].normalized_content, "Dear Ada")
        normalizer = self.normalizer("bad JSON")
        with self.assertRaises(IncompleteSpanSetError):
            await review_ocr(normalizer, [self.span("Dear Ada")], retries=0)
        self.assertEqual(normalizer.client.post.await_count, 1)

    async def test_malformed_mention_output_fails_without_partial_results(self):
        normalizer = self.normalizer('{"corrections":[{"span_id":"s","original":"J0hn","replacement":"John"}]}',
                                     '{"person_mentions":[{"span_id":"s","text":"John","start":0}]}')
        with self.assertRaises(IncompleteSpanSetError):
            await review_ocr(normalizer, [self.span("J0hn")], retries=0)
        self.assertEqual(normalizer.client.post.await_count, 2)

    async def test_duplicate_source_span_ids_rejected(self):
        with self.assertRaisesRegex(ValueError, "duplicate OCR span IDs"):
            await review_ocr(self.normalizer(), [self.span("first"), self.span("second")])

    async def test_distinct_models_finish_corrections_before_mentions(self):
        async def post(url, json):
            result = '{"corrections":[]}' if json["model"] == "correction" else '{"person_mentions":[]}'
            return httpx.Response(200, json={"message": {"content": result}}, request=httpx.Request("POST", url))
        normalizer = self.normalizer()
        normalizer.client.post.side_effect = post
        await review_ocr(normalizer, [self.span("Dear Ada", str(i), i) for i in range(3)], targets=1,
                         correction_model="correction", person_model="person")
        self.assertEqual([call.kwargs["json"]["model"] for call in normalizer.client.post.call_args_list],
                         ["correction"] * 3 + ["person"] * 3)


if __name__ == "__main__":
    unittest.main()
