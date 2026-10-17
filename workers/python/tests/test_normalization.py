import json
import unittest
from unittest.mock import AsyncMock, patch

import httpx

from archive_worker.models import TextSpan
from archive_worker.normalization import OllamaNormalizer, PROMPT_VERSION, map_source_range, minimal_word_change


class NormalizationTests(unittest.IsolatedAsyncioTestCase):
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
            self.assertIn("Leave uncertain text unchanged", prompt)
            self.assertEqual(PROMPT_VERSION, "archive-normalization-v3")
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
