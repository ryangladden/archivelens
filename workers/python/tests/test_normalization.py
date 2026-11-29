import json
import unittest
from unittest.mock import AsyncMock, patch

import httpx

from archive_worker.models import NormalizedSpan, TextSpan
from archive_worker.normalization import IncompleteSpanSetError, OllamaNormalizer, PROMPT_VERSION, map_source_range, minimal_word_change, retryable_provider_error


class NormalizationTests(unittest.IsolatedAsyncioTestCase):
    async def test_openai_compatible_normalizer_uses_chat_completions_and_bearer_auth(self) -> None:
        normalizer = OllamaNormalizer("https://api.example/v1", "gpt-6-luna", 30, provider="openai", api_key="secret")
        source = TextSpan(id="span-1", ordinal=0, content="Dear Ada")
        response = httpx.Response(200, json={"choices": [{"message": {"content": json.dumps({"spans": [
            {"span_id": "span-1", "normalized_content": "Dear Ada", "suggestions": []}
        ]})}}]}, request=httpx.Request("POST", "https://api.example/v1/chat/completions"))
        try:
            with patch.object(normalizer.client, "post", new_callable=AsyncMock, return_value=response) as post:
                result = await normalizer.normalize([source])
            self.assertEqual(result[0].normalized_content, "Dear Ada")
            self.assertEqual(post.call_args.args[0], "https://api.example/v1/chat/completions")
            self.assertEqual(post.call_args.kwargs["json"]["model"], "gpt-6-luna")
            self.assertEqual(post.call_args.kwargs["json"]["response_format"], {"type": "json_object"})
            self.assertEqual(post.call_args.kwargs["json"]["reasoning_effort"], "none")
            self.assertNotIn("chat_template_kwargs", post.call_args.kwargs["json"])
            self.assertEqual(normalizer.client.headers["Authorization"], "Bearer secret")
            self.assertEqual(await normalizer.model_version(), "gpt-6-luna")
        finally:
            await normalizer.close()

    async def test_llama_cpp_normalizer_disables_template_thinking_by_default(self) -> None:
        normalizer = OllamaNormalizer("https://api.example/v1", "qwen3.5:9b", 30,
                                      provider="openai", api_key="secret", ocr_backend="llama_cpp")
        source = TextSpan(id="span-1", ordinal=0, content="Dear Ada")
        response = httpx.Response(200, json={"choices": [{"message": {"content": json.dumps({"spans": [
            {"span_id": "span-1", "normalized_content": "Dear Ada", "suggestions": []}
        ]})}}]}, request=httpx.Request("POST", "https://api.example/v1/chat/completions"))
        try:
            with patch.object(normalizer.client, "post", new_callable=AsyncMock, return_value=response) as post:
                await normalizer.normalize([source], source_method="pdfium")
            body = post.call_args.kwargs["json"]
            self.assertEqual(body["reasoning_effort"], "none")
            self.assertEqual(body["chat_template_kwargs"], {"enable_thinking": False})
        finally:
            await normalizer.close()

    async def test_openai_normalizer_accepts_configured_reasoning_level(self) -> None:
        normalizer = OllamaNormalizer("https://api.example/v1", "qwen3.5:9b", 30,
                                      provider="openai", api_key="secret", ocr_backend="llama_cpp",
                                      reasoning_level="high")
        source = TextSpan(id="span-1", ordinal=0, content="Dear Ada")
        response = httpx.Response(200, json={"choices": [{"message": {"content": json.dumps({"spans": [
            {"span_id": "span-1", "normalized_content": "Dear Ada", "suggestions": []}
        ]})}}]}, request=httpx.Request("POST", "https://api.example/v1/chat/completions"))
        try:
            with patch.object(normalizer.client, "post", new_callable=AsyncMock, return_value=response) as post:
                await normalizer.normalize([source], source_method="pdfium")
            body = post.call_args.kwargs["json"]
            self.assertEqual(body["reasoning_effort"], "high")
            self.assertEqual(body["chat_template_kwargs"], {"enable_thinking": True})
        finally:
            await normalizer.close()

    async def test_tika_text_is_normalized_without_transcription_suggestions(self) -> None:
        normalizer = OllamaNormalizer("http://ollama", "test-model", 30)
        source = TextSpan(id="span-1", ordinal=0, content="Dear Ada")
        model_result = {"spans": [{"span_id": "span-1", "normalized_content": "Dear Ada", "suggestions": [
            {"type": "transcription_correction", "original_text": "Ada", "suggested_text": "Ava", "confidence": .8},
            {"type": "person", "original_text": "Ada", "suggested_text": "Ada", "confidence": .9},
        ]}]}
        response = httpx.Response(200, json={"message": {"content": json.dumps(model_result)}}, request=httpx.Request("POST", "http://ollama/api/chat"))
        try:
            with patch.object(normalizer.client, "post", new_callable=AsyncMock, return_value=response) as post:
                result = await normalizer.normalize([source], source_method="tika")
                prompt = post.call_args.kwargs["json"]["messages"][0]["content"]
                self.assertFalse(post.call_args.kwargs["json"]["think"])
            self.assertEqual(result[0].normalized_content, "Dear Ada")
            self.assertEqual([item.type for item in result[0].suggestions], ["person"])
            self.assertEqual((result[0].suggestions[0].content_offset, result[0].suggestions[0].content_length), (5, 3))
            self.assertNotIn("transcription_correction", prompt)
        finally:
            await normalizer.close()

    async def test_ocr_retains_transcription_suggestions(self) -> None:
        normalizer = OllamaNormalizer("http://ollama", "test-model", 30)
        source = TextSpan(id="span-1", ordinal=0, content="Dear Ava")
        model_result = {"spans": [{"span_id": "span-1", "normalized_content": "Dear Ada", "suggestions": [
            {"type": "transcription_correction", "original_text": "Ava", "suggested_text": "Ada", "confidence": .8},
        ]}]}
        response = httpx.Response(200, json={"message": {"content": json.dumps(model_result)}}, request=httpx.Request("POST", "http://ollama/api/chat"))
        try:
            with patch.object(normalizer.client, "post", new_callable=AsyncMock, return_value=response):
                result = await normalizer.normalize([source], source_method="paddleocr")
            self.assertEqual([item.type for item in result[0].suggestions], ["transcription_correction"])
            self.assertEqual((result[0].suggestions[0].content_offset, result[0].suggestions[0].content_length), (5, 3))
            self.assertEqual(result[0].normalized_content, source.content)
        finally:
            await normalizer.close()

    async def test_ocr_prompts_and_records_person_and_relationship_suggestions(self) -> None:
        normalizer = OllamaNormalizer("http://ollama", "test-model", 30)
        source = TextSpan(id="span-1", ordinal=0, content="I remember my wife Jane Smith and my sister Anne Jones.")
        model_result = {"spans": [{"span_id": source.id, "normalized_content": source.content, "suggestions": [
            {"type": "relationship", "original_text": "my wife", "suggested_text": "wife", "confidence": .9},
            {"type": "person", "original_text": "Jane Smith", "suggested_text": "Jane Smith", "confidence": .95},
            {"type": "relationship", "original_text": "my sister", "suggested_text": "sister", "confidence": .9},
            {"type": "person", "original_text": "Anne Jones", "suggested_text": "Anne Jones", "confidence": .95},
        ]}]}
        response = httpx.Response(200, json={"message": {"content": json.dumps(model_result)}}, request=httpx.Request("POST", "http://ollama/api/chat"))
        try:
            with patch.object(normalizer.client, "post", new_callable=AsyncMock, return_value=response) as post:
                result = await normalizer.normalize([source])
                prompt = post.call_args.kwargs["json"]["messages"][0]["content"]
            suggestions = result[0].suggestions
            self.assertEqual([(item.type, item.original_text, item.suggested_text) for item in suggestions], [
                ("relationship", "my wife", "wife"), ("person", "Jane Smith", "Jane Smith"),
                ("relationship", "my sister", "sister"), ("person", "Anne Jones", "Anne Jones")])
            self.assertIn("explicit person's name", prompt)
            self.assertIn("explicit kinship reference", prompt)
            self.assertIn("do not stop after the first name", prompt)
            self.assertEqual(post.call_args.kwargs["json"]["options"]["num_predict"], 4096)
        finally:
            await normalizer.close()

    async def test_ocr_prompt_and_offsets_support_multi_word_corrections(self) -> None:
        normalizer = OllamaNormalizer("http://ollama", "test-model", 30)
        source = TextSpan(id="span-1", ordinal=0, content="Dear J0hn Sm1th, welcome")
        model_result = {"spans": [{"span_id": "span-1", "normalized_content": source.content, "suggestions": [
            {"type": "transcription_correction", "original_text": "J0hn Sm1th", "suggested_text": "John Smith", "confidence": .75},
            {"type": "transcription_correction", "original_text": "Dear Sm1th", "suggested_text": "Dear Smith", "confidence": .8},
        ]}]}
        response = httpx.Response(200, json={"message": {"content": json.dumps(model_result)}}, request=httpx.Request("POST", "http://ollama/api/chat"))
        try:
            with patch.object(normalizer.client, "post", new_callable=AsyncMock, return_value=response) as post:
                result = await normalizer.normalize([source], source_method="paddleocr")
                prompt = post.call_args.kwargs["json"]["messages"][0]["content"]
            self.assertEqual(len(result[0].suggestions), 1)
            suggestion = result[0].suggestions[0]
            self.assertEqual((suggestion.source_offset, suggestion.source_length), (5, len("J0hn Sm1th")))
            self.assertEqual((suggestion.content_offset, suggestion.content_length), (5, len("J0hn Sm1th")))
            self.assertEqual(suggestion.suggested_text, "John Smith")
            self.assertIn("contiguous multi-word phrase", prompt)
            self.assertIn("do not correct or rewrite any text directly", prompt)
            self.assertEqual(PROMPT_VERSION, "archive-normalization-v7-contextual-ocr")
            self.assertIn("If uncertain, omit the correction", prompt)
        finally:
            await normalizer.close()

    async def test_llm_merges_contextual_alternatives_without_editing_text(self) -> None:
        normalizer = OllamaNormalizer("http://ollama", "test-model", 30)
        span = TextSpan(id="s1", ordinal=0, content="A litle story")
        model_result = {"spans": [{"span_id": "s1", "normalized_content": "A little story", "suggestions": [
            {"type": "transcription_correction", "original_text": "litle", "suggested_text": "little",
             "alternatives": ["little", "litle", "littler"], "confidence": .9},
            {"type": "transcription_correction", "original_text": "litle", "suggested_text": "litter", "confidence": .5},
        ]}]}
        response = httpx.Response(200, json={"message": {"content": json.dumps(model_result)}}, request=httpx.Request("POST", "http://ollama/api/chat"))
        try:
            with patch.object(normalizer.client, "post", new_callable=AsyncMock, return_value=response) as post:
                result = await normalizer.normalize([span])
            self.assertNotIn("spellcheck_candidates", post.call_args.kwargs["json"]["messages"][1]["content"])
            self.assertEqual(result[0].normalized_content, span.content)
            self.assertEqual(len(result[0].suggestions), 1)
            self.assertEqual([(option.text, option.source) for option in result[0].suggestions[0].options],
                             [("little", "llm"), ("littler", "llm"), ("litter", "llm")])
        finally:
            await normalizer.close()

    async def test_incomplete_span_set_is_retryable_if_single_span_fails(self) -> None:
        self.assertTrue(retryable_provider_error(IncompleteSpanSetError("incomplete span set")))

    async def test_incomplete_span_response_retries_as_smaller_batches(self) -> None:
        normalizer = OllamaNormalizer("http://ollama", "test-model", 30)
        spans = [TextSpan(id=f"s{i}", ordinal=i, content=f"line {i}") for i in range(3)]
        calls = []

        async def normalize(batch, **kwargs):
            calls.append([span.id for span in batch])
            if len(batch) > 1:
                raise IncompleteSpanSetError("incomplete span set")
            span = batch[0]
            return [NormalizedSpan(span_id=span.id, normalized_content=span.content)]

        normalizer.normalize = normalize
        try:
            result = await normalizer.normalize_resilient(spans)
            self.assertEqual([span.span_id for span in result], ["s0", "s1", "s2"])
            self.assertEqual(calls, [["s0", "s1", "s2"], ["s0"], ["s1", "s2"], ["s1"], ["s2"]])
        finally:
            await normalizer.close()

    async def test_llm_transcription_suggestions_can_be_disabled(self) -> None:
        normalizer = OllamaNormalizer("http://ollama", "test-model", 30)
        span = TextSpan(id="s1", ordinal=0, content="litle")
        model_result = {"spans": [{"span_id": "s1", "normalized_content": "little", "suggestions": [
            {"type": "transcription_correction", "original_text": "litle", "suggested_text": "little", "confidence": .8}
        ]}]}
        response = httpx.Response(200, json={"message": {"content": json.dumps(model_result)}}, request=httpx.Request("POST", "http://ollama/api/chat"))
        try:
            with patch.object(normalizer.client, "post", new_callable=AsyncMock, return_value=response):
                result = await normalizer.normalize([span], transcription_suggestions=False)
            self.assertEqual(result[0].normalized_content, "litle")
            self.assertEqual(result[0].suggestions, [])
        finally:
            await normalizer.close()

    async def test_source_ranges_map_through_insertions_and_unicode(self) -> None:
        self.assertEqual(map_source_range("Ada wrote", "In 1920, Ada wrote", 0, 3), (9, 3))
        self.assertEqual(map_source_range("😀 Ada wrote", "Letter: 😀 Ada wrote", 2, 3), (10, 3))

    async def test_source_range_is_skipped_when_normalization_deletes_it(self) -> None:
        self.assertIsNone(map_source_range("left removed right", "left right", 5, 7))

    async def test_ocr_suggestion_keeps_only_changed_words_and_offsets(self) -> None:
        normalizer = OllamaNormalizer("http://ollama", "test-model", 30)
        source = TextSpan(id="span-1", ordinal=0, content="A litle bt upset")
        model_result = {"spans": [{"span_id": "span-1", "normalized_content": source.content, "suggestions": [
            {"type": "transcription_correction", "original_text": source.content,
             "suggested_text": "A little bit upset", "confidence": .85},
            {"type": "transcription_correction", "original_text": "upset",
             "suggested_text": "upset", "confidence": .7},
        ]}]}
        response = httpx.Response(200, json={"message": {"content": json.dumps(model_result)}}, request=httpx.Request("POST", "http://ollama/api/chat"))
        try:
            with patch.object(normalizer.client, "post", new_callable=AsyncMock, return_value=response):
                result = await normalizer.normalize([source])
            self.assertEqual(len(result[0].suggestions), 1)
            suggestion = result[0].suggestions[0]
            self.assertEqual((suggestion.source_offset, suggestion.source_length), (2, len("litle bt")))
            self.assertEqual((suggestion.content_offset, suggestion.content_length), (2, len("litle bt")))
            self.assertEqual((suggestion.original_text, suggestion.suggested_text), ("litle bt", "little bit"))
        finally:
            await normalizer.close()

    async def test_minimal_word_change_preserves_whole_words_and_skips_no_op(self) -> None:
        self.assertEqual(minimal_word_change("A litle bt upset", "A little bit upset"), (2, "litle bt", "little bit"))
        self.assertEqual(minimal_word_change("Dear J0hn", "Dear John"), (5, "J0hn", "John"))
        self.assertEqual(minimal_word_change("😀 A litle bt upset", "😀 A little bit upset"), (4, "litle bt", "little bit"))
        self.assertIsNone(minimal_word_change("unchanged", "unchanged"))
        self.assertEqual(minimal_word_change("Hello", "Hello!"), (0, "Hello", "Hello!"))
