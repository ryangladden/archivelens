import json
import unittest
from types import SimpleNamespace
from unittest.mock import AsyncMock

import httpx
from pydantic import ValidationError

from archive_worker.models import TextSpan
from archive_worker.normalization import IncompleteSpanSetError
from archive_worker.ocr_suggestions import (
    CORRECTION_PROMPT,
    MENTION_PROMPT,
    Corrections,
    Mentions,
    review_ocr,
    windows,
)


class OCRReviewTests(unittest.IsolatedAsyncioTestCase):
    def normalizer(self, correction='{"corrections":[]}', mentions='{"person_mentions":[],"relationship_mentions":[],"location_mentions":[]}'):
        responses = [correction, mentions]
        async def post(url, json):
            result = responses.pop(0)
            return httpx.Response(200, json={"message": {"content": result}}, request=httpx.Request("POST", url))
        return SimpleNamespace(endpoint="http://ollama", model="test", ocr_num_ctx=4096,
                               ocr_num_predict=2048, client=SimpleNamespace(post=AsyncMock(side_effect=post)))

    def span(self, content, id="s", ordinal=0, page_number=None):
        return TextSpan(id=id, ordinal=ordinal, content=content, page_number=page_number)

    async def test_openai_compatible_ocr_passes_use_chat_completions_and_json_output(self):
        async def post(url, json):
            if json["model"] == "correction-model":
                content = {"corrections": [{"span_id": "s", "original": "J0hn", "replacement": "John"}]}
            else:
                content = {"person_mentions": [{"span_id": "s", "text": "J0hn Smith"}],
                           "relationship_mentions": [], "location_mentions": []}
            return httpx.Response(200, json={"choices": [{"message": {"content": __import__("json").dumps(content)}}]},
                                  request=httpx.Request("POST", url))

        client = SimpleNamespace(post=AsyncMock(side_effect=post))
        normalizer = SimpleNamespace(provider="openai", endpoint="https://models.example/v1",
            model="correction-model", ocr_num_ctx=4096, ocr_num_predict=1024, client=client)
        result = await review_ocr(normalizer, [self.span("J0hn Smith")],
                                  correction_model="correction-model", person_model="person-model")

        self.assertEqual([(item.type, item.original_text, item.suggested_text) for item in result[0].suggestions],
                         [("transcription_correction", "J0hn", "John"), ("person", "J0hn Smith", "J0hn Smith")])
        calls = client.post.call_args_list
        self.assertEqual([call.args[0] for call in calls], ["https://models.example/v1/chat/completions"] * 2)
        for call, model in zip(calls, ["correction-model", "person-model"]):
            request = call.kwargs["json"]
            self.assertEqual(request["model"], model)
            self.assertEqual(request["response_format"], {"type": "json_object"})
            self.assertEqual(request["reasoning_effort"], "none")
            self.assertEqual(request["max_completion_tokens"], 1024)
            self.assertEqual(request["temperature"], 0)
            self.assertNotIn("options", request)
            self.assertNotIn("chat_template_kwargs", request)

    async def test_correction_and_person_requests_use_their_own_timeouts(self):
        async def post(url, json, **kwargs):
            content = ('{"corrections":[]}' if json["model"] == "correction-model" else
                       '{"person_mentions":[],"relationship_mentions":[],"location_mentions":[]}')
            return httpx.Response(200, json={"choices": [{"message": {"content": content}}]},
                                  request=httpx.Request("POST", url))

        client = SimpleNamespace(post=AsyncMock(side_effect=post))
        normalizer = SimpleNamespace(provider="openai", endpoint="https://models.example/v1",
            model="correction-model", ocr_num_ctx=4096, ocr_num_predict=1024, client=client)
        await review_ocr(normalizer, [self.span("Dear Ada")], correction_model="correction-model",
                         person_model="person-model", correction_timeout_seconds=45,
                         person_timeout_seconds=15, correction_reasoning_level="low",
                         person_reasoning_level="high")
        correction_timeout, person_timeout = [call.kwargs["timeout"] for call in client.post.call_args_list]
        self.assertEqual([call.kwargs["json"]["reasoning_effort"] for call in client.post.call_args_list],
                         ["low", "high"])
        self.assertEqual(correction_timeout.read, 45)
        self.assertEqual(correction_timeout.connect, 10)
        self.assertEqual(person_timeout.read, 15)
        self.assertEqual(person_timeout.connect, 10)

    async def test_generic_openai_uses_effort_without_llama_cpp_parameters(self):
        async def post(url, json):
            content = ('{"corrections":[]}' if json["messages"][0]["content"] == CORRECTION_PROMPT else
                       '{"person_mentions":[],"relationship_mentions":[],"location_mentions":[]}')
            return httpx.Response(200, json={"choices": [{"message": {"content": content}}]},
                                  request=httpx.Request("POST", url))
        client = SimpleNamespace(post=AsyncMock(side_effect=post))
        normalizer = SimpleNamespace(provider="openai", ocr_backend="generic", reasoning_level="high",
            endpoint="https://models.example/v1", model="test", ocr_num_ctx=4096,
            ocr_num_predict=1024, client=client)
        await review_ocr(normalizer, [self.span("Dear Ada")])
        for call in client.post.call_args_list:
            request = call.kwargs["json"]
            self.assertEqual(request["response_format"], {"type": "json_object"})
            self.assertEqual(request["reasoning_effort"], "high")
            self.assertNotIn("chat_template_kwargs", request)

    async def test_llama_cpp_uses_explicit_schemas_and_disables_thinking_for_both_passes(self):
        async def post(url, json):
            data = ({"corrections": []} if json["model"] == "correction" else {
                "person_mentions": [], "relationship_mentions": [], "location_mentions": []})
            return httpx.Response(200, json={"choices": [{"finish_reason": "stop",
                "message": {"content": __import__("json").dumps(data)}}]},
                request=httpx.Request("POST", url))

        client = SimpleNamespace(post=AsyncMock(side_effect=post))
        normalizer = SimpleNamespace(provider="openai", ocr_backend="llama_cpp", reasoning_level="none",
            endpoint="https://models.example/v1", model="correction", ocr_num_ctx=4096,
            ocr_num_predict=1024, client=client)
        await review_ocr(normalizer, [self.span("Dear Ada")], correction_model="correction", person_model="person")
        self.assertEqual(len(client.post.call_args_list), 2)
        for call, schema in zip(client.post.call_args_list, (Corrections, Mentions)):
            request = call.kwargs["json"]
            self.assertEqual(request["chat_template_kwargs"], {"enable_thinking": False})
            self.assertEqual(request["reasoning_effort"], "none")
            self.assertEqual(request["response_format"], {"type": "json_schema", "json_schema": {
                "name": schema.__name__, "strict": True, "schema": schema.model_json_schema()}})

    async def test_llama_cpp_thinking_can_be_enabled_for_both_passes(self):
        async def post(url, json):
            content = ('{"corrections":[]}' if json["model"] == "correction" else
                       '{"person_mentions":[],"relationship_mentions":[],"location_mentions":[]}')
            return httpx.Response(200, json={"choices": [{"message": {"content": content}}]},
                                  request=httpx.Request("POST", url))

        client = SimpleNamespace(post=AsyncMock(side_effect=post))
        normalizer = SimpleNamespace(provider="openai", ocr_backend="llama_cpp", reasoning_level="high",
            endpoint="https://models.example/v1", model="correction", ocr_num_ctx=4096,
            ocr_num_predict=1024, client=client)
        await review_ocr(normalizer, [self.span("Dear Ada")], correction_model="correction", person_model="person")
        self.assertEqual([call.kwargs["json"]["chat_template_kwargs"] for call in client.post.call_args_list],
                         [{"enable_thinking": True}, {"enable_thinking": True}])
        self.assertEqual([call.kwargs["json"]["reasoning_effort"] for call in client.post.call_args_list],
                         ["high", "high"])

    async def test_ollama_reasoning_level_uses_native_think_parameter(self):
        normalizer = self.normalizer()
        normalizer.reasoning_level = "high"
        await review_ocr(normalizer, [self.span("Dear Ada")])
        for call in normalizer.client.post.call_args_list:
            request = call.kwargs["json"]
            self.assertTrue(request["think"])
            self.assertIn("properties", request["format"])
            self.assertNotIn("chat_template_kwargs", request)

    async def test_model_schemas_disallow_offsets_even_in_valid_response(self):
        for schema, item in ((Corrections, {"span_id": "s", "original": "J0hn", "replacement": "John"}),
                             (Mentions, {"span_id": "s", "text": "John"})):
            field = "corrections" if schema == Corrections else "person_mentions"
            definition = "Correction" if schema == Corrections else "Mention"
            self.assertNotIn("start", schema.model_json_schema()["$defs"][definition]["properties"])
            self.assertFalse(schema.model_json_schema()["$defs"][definition]["additionalProperties"])
            with self.assertRaises(ValidationError):
                schema.model_validate({field: [{**item, "start": 0}]})
        mention_schema = Mentions.model_json_schema()
        self.assertEqual(set(mention_schema["required"]),
                         {"person_mentions", "relationship_mentions", "location_mentions"})
        self.assertNotIn("start", mention_schema["$defs"]["Relationship"]["properties"])
        with self.assertRaises(ValidationError):
            Mentions.model_validate({"person_mentions": [], "relationship_mentions": [
                {"span_id": "s", "text": "my sister", "relationship": "sister", "start": 0}],
                "location_mentions": []})
        with self.assertRaises(ValidationError):
            Mentions.model_validate({"person_mentions": []})
        with self.assertRaises(ValidationError):
            Corrections.model_validate({"corrections": [] , "extra": True})
        with self.assertRaises(ValidationError):
            Corrections.model_validate({"corrections": [{"span_id": "s", "original": "J0hn"}]})
        with self.assertRaises(ValidationError):
            Corrections.model_validate({"corrections": [{"span_id": "s", "original": 7, "replacement": "John"}]})

    async def test_prompts_define_json_contracts_and_protect_historical_writing(self):
        for phrase in ("connexion", "honour", "to-day", "not by itself an OCR error",
                       "Do not invent missing words", "TARGET spans", "immediately"):
            self.assertIn(phrase, CORRECTION_PROMPT)
        self.assertIn('"corrections":[]', CORRECTION_PROMPT)
        for field in ("person_mentions", "relationship_mentions", "location_mentions"):
            self.assertIn(field, MENTION_PROMPT)
        self.assertIn('"person_mentions":[]', MENTION_PROMPT)
        self.assertIn('"location_mentions":[]', MENTION_PROMPT)

    async def test_unique_exact_quotes_code_point_offsets_context_and_unchanged_text(self):
        text = "☃ Dear Émile, I recieved a note"
        normalizer = self.normalizer(json.dumps({"corrections": [
            {"span_id": "s", "original": "recieved", "replacement": "received"},
            {"span_id": "context", "original": "J0hn", "replacement": "John"},
        ]}), json.dumps({"person_mentions": [
            {"span_id": "s", "text": "Émile"}, {"span_id": "context", "text": "John"},
        ], "relationship_mentions": [], "location_mentions": []}))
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
        ], "relationship_mentions": [], "location_mentions": []}))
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
        ]}), '{"person_mentions":[{"span_id":"s","text":"J0hn"},{"span_id":"s","text":"J0hn"}],"relationship_mentions":[],"location_mentions":[]}')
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
        ], "relationship_mentions": [], "location_mentions": []}))
        result = await review_ocr(normalizer, [self.span(text)])
        self.assertEqual([(s.source_offset, s.original_text) for s in result[0].suggestions],
                         [(0, "Elder Titrlay"), (18, "Elden Mercado")])
        self.assertTrue(all(getattr(s, "person_id", None) is None for s in result[0].suggestions))

    async def test_unclear_coordinated_person_quote_is_not_guessed(self):
        normalizer = self.normalizer(mentions=json.dumps({"person_mentions": [
            {"span_id": "s", "text": "Trinidad and Tobago"},
            {"span_id": "s", "text": "Alice and Bob"},
        ], "relationship_mentions": [], "location_mentions": []}))
        result = await review_ocr(normalizer, [self.span("Trinidad and Tobago met Alice and Bob")])
        self.assertEqual(result[0].suggestions, [])

    async def test_context_only_output_rejected_even_when_quote_exists_in_target(self):
        async def post(url, json):
            payload = __import__("json").loads(json["messages"][1]["content"])
            item = payload["context"][0] if payload["context"] else payload["target"][0]
            result = ({"corrections": [{"span_id": item["id"], "original": "J0hn", "replacement": "John"}]}
                      if "corrections" in json["format"]["properties"] else
                      {"person_mentions": [{"span_id": item["id"], "text": "J0hn"}],
                       "relationship_mentions": [], "location_mentions": []})
            if not payload["context"]:
                result = {"corrections": []} if "corrections" in result else {
                    "person_mentions": [], "relationship_mentions": [], "location_mentions": []}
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
                {"corrections": matches} if correction else {
                    "person_mentions": mentions, "relationship_mentions": [], "location_mentions": []})}},
                request=httpx.Request("POST", url))
        normalizer = self.normalizer()
        normalizer.client.post.side_effect = post
        result = await review_ocr(normalizer, [self.span(text, "original")], budget=10, targets=1)
        self.assertEqual([(s.type, s.source_offset) for s in result[0].suggestions],
                         [("transcription_correction", 51), ("person", 51)])
        self.assertEqual(result[0].normalized_content, text)
        correction_calls = [call for call in normalizer.client.post.call_args_list
                            if "corrections" in call.kwargs["json"]["format"]["properties"]]
        target_chunks = [json.loads(call.kwargs["json"]["messages"][1]["content"])["target"][0]
                         for call in correction_calls]
        self.assertEqual(len({item["id"] for item in target_chunks}), len(target_chunks))
        self.assertEqual("".join(item["content"] for item in target_chunks), text)
        for call in normalizer.client.post.call_args_list:
            payload = json.loads(call.kwargs["json"]["messages"][1]["content"])
            spans_in_request = payload["target"] + payload["context"]
            estimated = sum(max(1, (len(item["content"]) + 2) // 3) for item in spans_in_request)
            self.assertLessEqual(estimated, 10)

    async def test_repeated_quote_in_another_target_chunk_maps_by_temporary_target_id(self):
        text = "Anna " + "x" * 50 + " Anna"
        async def post(url, json):
            target = __import__("json").loads(json["messages"][1]["content"])["target"][0]
            result = ({"corrections": [{"span_id": target["id"], "original": "Anna", "replacement": "Ana"}]}
                      if "corrections" in json["format"]["properties"] else
                      {"person_mentions": [{"span_id": target["id"], "text": "Anna"}],
                       "relationship_mentions": [], "location_mentions": []})
            return httpx.Response(200, json={"message": {"content": __import__("json").dumps(result)}},
                                  request=httpx.Request("POST", url))
        normalizer = self.normalizer()
        normalizer.client.post.side_effect = post
        result = await review_ocr(normalizer, [self.span(text)], budget=10, targets=1)
        self.assertEqual([(item.type, item.source_offset) for item in result[0].suggestions],
                         [("transcription_correction", 0), ("person", 0),
                          ("transcription_correction", 56), ("person", 56)])
        self.assertEqual(result[0].normalized_content, text)

    async def test_repeated_quote_within_one_target_chunk_is_rejected(self):
        text = "rnission then rnission"
        normalizer = self.normalizer(json.dumps({"corrections": [
            {"span_id": "s", "original": "rnission", "replacement": "mission"},
        ]}))
        result = await review_ocr(normalizer, [self.span(text)], targets=1)
        self.assertEqual(result[0].suggestions, [])

    async def test_context_quote_not_present_in_identified_target_chunk_is_rejected(self):
        async def post(url, json):
            payload = __import__("json").loads(json["messages"][1]["content"])
            is_correction = "corrections" in json["format"]["properties"]
            result = ({"corrections": [{"span_id": payload["target"][0]["id"],
                                         "original": "contextword", "replacement": "context word"}]}
                      if is_correction else {"person_mentions": [], "relationship_mentions": [], "location_mentions": []})
            return httpx.Response(200, json={"message": {"content": __import__("json").dumps(result)}},
                                  request=httpx.Request("POST", url))
        normalizer = self.normalizer()
        normalizer.client.post.side_effect = post
        result = await review_ocr(normalizer, [self.span("target text", "target", 0),
                                                self.span("contextword", "context", 1)], targets=1, context=1)
        self.assertEqual(result[0].suggestions, [])

    async def test_combining_unicode_offsets_and_multiline_correction_are_exact(self):
        text = "Cafe\u0301 saw the rnission\nand returned."
        normalizer = self.normalizer(json.dumps({"corrections": [
            {"span_id": "s", "original": "rnission", "replacement": "mission"},
        ]}))
        result = await review_ocr(normalizer, [self.span(text)])
        suggestion = result[0].suggestions[0]
        self.assertEqual(suggestion.source_offset, text.index("rnission"))
        self.assertEqual(text[suggestion.source_offset:suggestion.source_offset + suggestion.source_length], "rnission")
        self.assertEqual(result[0].normalized_content, text)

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

    async def test_twenty_ten_and_five_target_windows_cover_every_span_once(self):
        spans = [self.span(f"visual line {index}", str(index), index, 1) for index in range(60)]
        for target_count in (20, 10, 5):
            with self.subTest(target_count=target_count):
                parts = list(windows(spans, targets=target_count, context=5, budget=1000))
                flattened = [span.id for target, _ in parts for span in target]
                self.assertEqual(flattened, [span.id for span in spans])
                self.assertTrue(all(0 < len(target) <= target_count for target, _ in parts))
                self.assertTrue(all(span.page_number == target[0].page_number
                                    for target, context in parts for span in context))

    async def test_windowing_rejects_a_long_span_that_was_not_split(self):
        with self.assertRaisesRegex(ValueError, "split long spans first"):
            list(windows([self.span("x" * 40)], targets=1, budget=10))

    async def test_malformed_output_retries_before_person_pass_without_persisting(self):
        empty_mentions = '{"person_mentions":[],"relationship_mentions":[],"location_mentions":[]}'
        responses = ["not JSON", '{"corrections":[]}', empty_mentions]
        async def post(url, json):
            return httpx.Response(200, json={"message": {"content": responses.pop(0)}},
                                  request=httpx.Request("POST", url))
        normalizer = self.normalizer()
        normalizer.client.post.side_effect = post
        result = await review_ocr(normalizer, [self.span("Dear Ada")], retries=1)
        self.assertEqual(normalizer.client.post.await_count, 3)
        self.assertEqual(result[0].normalized_content, "Dear Ada")
        normalizer = self.normalizer("bad JSON")
        with self.assertRaises(IncompleteSpanSetError) as raised:
            await review_ocr(normalizer, [self.span("Dear Ada")], retries=0)
        self.assertEqual(normalizer.client.post.await_count, 1)
        self.assertIn("validation_failure=malformed_json", raised.exception.diagnostic_summary)
        self.assertNotIn("Dear Ada", raised.exception.diagnostic_summary)

    async def test_malformed_mention_output_fails_without_partial_results(self):
        normalizer = self.normalizer('{"corrections":[{"span_id":"s","original":"J0hn","replacement":"John"}]}',
                                     '{"person_mentions":[{"span_id":"s","text":"John","start":0}],"relationship_mentions":[],"location_mentions":[]}')
        with self.assertRaises(IncompleteSpanSetError):
            await review_ocr(normalizer, [self.span("J0hn")], retries=0)
        self.assertEqual(normalizer.client.post.await_count, 2)

    async def test_openai_length_finish_is_rejected_even_when_content_is_valid_then_retried(self):
        content = '{"corrections":[]}'
        responses = [
            {"choices": [{"finish_reason": "length", "message": {"content": content}}],
             "usage": {"prompt_tokens": 61, "completion_tokens": 128}},
            {"choices": [{"finish_reason": "stop", "message": {"content": content}}]},
            {"choices": [{"finish_reason": "stop", "message": {"content":
                '{"person_mentions":[],"relationship_mentions":[],"location_mentions":[]}'}}]},
        ]
        async def post(url, json):
            return httpx.Response(200, json=responses.pop(0), request=httpx.Request("POST", url))

        client = SimpleNamespace(post=AsyncMock(side_effect=post))
        normalizer = SimpleNamespace(provider="openai", endpoint="https://models.example/v1", model="test",
            ocr_num_ctx=4096, ocr_num_predict=128, client=client)
        with self.assertLogs("archive-worker", level="WARNING") as captured:
            result = await review_ocr(normalizer, [self.span("private OCR passage")], retries=1)
        self.assertEqual(client.post.await_count, 3)
        self.assertEqual(result[0].suggestions, [])
        logs = "\n".join(captured.output)
        self.assertIn("provider=openai backend=generic model=test pass=Corrections", logs)
        self.assertIn("finish_reason=length", logs)
        self.assertIn("prompt_tokens=61 completion_tokens=128", logs)
        self.assertIn("retry_attempt=1", logs)
        self.assertIn("validation_failure=truncated_generation", logs)
        self.assertNotIn("private OCR passage", logs)

    async def test_unknown_completion_metadata_is_safe_when_content_valid(self):
        async def post(url, json):
            content = '{"corrections":[]}' if json["messages"][0]["content"] == CORRECTION_PROMPT else (
                '{"person_mentions":[],"relationship_mentions":[],"location_mentions":[]}')
            return httpx.Response(200, json={"choices": [{"finish_reason": "provider_extension",
                "message": {"content": content}}]}, request=httpx.Request("POST", url))
        client = SimpleNamespace(post=AsyncMock(side_effect=post))
        normalizer = SimpleNamespace(provider="openai", endpoint="https://models.example/v1", model="test",
            ocr_num_ctx=4096, ocr_num_predict=128, client=client)
        result = await review_ocr(normalizer, [self.span("Dear Ada")], retries=0)
        self.assertEqual(result[0].suggestions, [])

    async def test_invalid_openai_structured_responses_fail_closed(self):
        bad_bodies = [
            {},
            {"choices": [{"message": {"content": ""}}]},
            {"choices": [{"message": {"content": "not JSON"}}]},
            {"choices": [{"message": {"content": "{}"}}]},
            {"choices": [{"message": {"content": '{"corrections":[],"extra":1}'}}]},
            {"choices": [{"message": {"content":
                '{"corrections":[{"span_id":"s","original":7,"replacement":"John"}]}'}}]},
        ]
        for body in bad_bodies:
            with self.subTest(body=body):
                client = SimpleNamespace(post=AsyncMock(return_value=httpx.Response(
                    200, json=body, request=httpx.Request("POST", "https://models.example/v1/chat/completions"))))
                normalizer = SimpleNamespace(provider="openai", endpoint="https://models.example/v1",
                    model="test", ocr_num_ctx=4096, ocr_num_predict=128, client=client)
                with self.assertRaises(IncompleteSpanSetError):
                    await review_ocr(normalizer, [self.span("secret source text")], retries=0)
                self.assertEqual(client.post.await_count, 1)

    async def test_ollama_length_metadata_rejects_valid_looking_content(self):
        valid = '{"corrections":[]}'
        responses = [
            {"done": True, "done_reason": "length", "message": {"content": valid}},
            {"message": {"content": valid}},
            {"message": {"content": '{"person_mentions":[],"relationship_mentions":[],"location_mentions":[]}'}}
        ]
        async def post(url, json):
            return httpx.Response(200, json=responses.pop(0), request=httpx.Request("POST", url))
        normalizer = self.normalizer()
        normalizer.client.post.side_effect = post
        with self.assertLogs("archive-worker", level="WARNING") as captured:
            await review_ocr(normalizer, [self.span("secret source text")], retries=1)
        self.assertEqual(normalizer.client.post.await_count, 3)
        self.assertIn("truncated_generation", "\n".join(captured.output))

    async def test_provider_http_error_is_not_retried_or_logged_with_response_body(self):
        client = SimpleNamespace(post=AsyncMock(return_value=httpx.Response(
            400, text="private provider response", request=httpx.Request("POST", "https://models.example/v1/chat/completions"))))
        normalizer = SimpleNamespace(provider="openai", endpoint="https://models.example/v1", model="test",
            ocr_num_ctx=4096, ocr_num_predict=128, client=client)
        with self.assertLogs("archive-worker", level="WARNING") as captured, self.assertRaises(httpx.HTTPStatusError):
            await review_ocr(normalizer, [self.span("private source")], retries=2)
        self.assertEqual(client.post.await_count, 1)
        logs = "\n".join(captured.output)
        self.assertIn("category=http_error", logs)
        self.assertNotIn("private provider response", logs)
        self.assertNotIn("private source", logs)

    async def test_duplicate_source_span_ids_rejected(self):
        with self.assertRaisesRegex(ValueError, "duplicate OCR span IDs"):
            await review_ocr(self.normalizer(), [self.span("first"), self.span("second")])

    async def test_distinct_models_finish_corrections_before_mentions(self):
        async def post(url, json):
            result = ('{"corrections":[]}' if json["model"] == "correction" else
                      '{"person_mentions":[],"relationship_mentions":[],"location_mentions":[]}')
            return httpx.Response(200, json={"message": {"content": result}}, request=httpx.Request("POST", url))
        normalizer = self.normalizer()
        normalizer.client.post.side_effect = post
        await review_ocr(normalizer, [self.span("Dear Ada", str(i), i) for i in range(3)], targets=1,
                         correction_model="correction", person_model="person")
        self.assertEqual([call.kwargs["json"]["model"] for call in normalizer.client.post.call_args_list],
                         ["correction"] * 3 + ["person"] * 3)


if __name__ == "__main__":
    unittest.main()
