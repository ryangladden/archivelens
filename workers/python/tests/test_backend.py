import asyncio
from types import SimpleNamespace
import unittest
from unittest.mock import AsyncMock

import httpx

from archive_worker.backend import BackendClient, BackendError
from archive_worker.models import NormalizedSpan, Suggestion, SuggestionOption


DOCUMENT_ID = "00000000-0000-4000-8000-000000000001"
JOB_ID = "00000000-0000-4000-8000-000000000002"
ATTEMPT_ID = "00000000-0000-4000-8000-000000000003"


class BackendErrorTests(unittest.TestCase):
    def test_ollama_admission_uses_go_internal_api_only(self) -> None:
        response = httpx.Response(200, json={"acquired": True}, request=httpx.Request("POST", "http://backend/internal/v1/ollama-admission/acquire"))
        backend = BackendClient.__new__(BackendClient)
        backend.settings = SimpleNamespace(backend_url="http://backend")
        backend.client = SimpleNamespace(post=AsyncMock(return_value=response))
        self.assertTrue(asyncio.run(backend.ollama_admission("acquire", ATTEMPT_ID)))
        backend.client.post.assert_awaited_once_with(
            "http://backend/internal/v1/ollama-admission/acquire", json={"owner": ATTEMPT_ID})
        with self.assertRaises(ValueError):
            asyncio.run(backend.ollama_admission("invalid", ATTEMPT_ID))

    def test_normalization_submits_options_and_provider_provenance(self) -> None:
        response = httpx.Response(200, request=httpx.Request("POST", "http://backend/internal/v1/documents/document/normalization"))
        backend = BackendClient.__new__(BackendClient)
        backend.settings = SimpleNamespace(backend_url="http://backend", ollama_model="unused")
        backend.client = SimpleNamespace(post=AsyncMock(return_value=response))
        span = NormalizedSpan(span_id="span", normalized_content="litle", suggestions=[Suggestion(
            type="transcription_correction", source_offset=0, source_length=5,
            content_offset=0, content_length=5, original_text="litle", suggested_text="little",
            confidence=0, options=[SuggestionOption(text="little", source="spellcheck")],
        )])
        asyncio.run(backend.record_normalization("document", "job", "attempt", [span], 1, "en_US-v1", "spellcheck-v1",
            provider_type="hunspell_local", model="en_US", configuration_version="spellcheck-on-llm-off"))
        payload = backend.client.post.await_args.kwargs["json"]
        self.assertEqual(payload["provider_type"], "hunspell_local")
        self.assertEqual(payload["configuration_version"], "spellcheck-on-llm-off")
        self.assertEqual(payload["spans"][0]["suggestions"][0]["options"], [{"text": "little", "source": "spellcheck"}])


    def test_failed_response_preserves_status_without_exposing_body(self) -> None:
        response = httpx.Response(503, text="secret=internal-token", request=httpx.Request("GET", "http://backend/internal/v1/jobs"))

        with self.assertRaises(BackendError) as raised:
            BackendClient._require_success(response, "load job details")

        self.assertEqual(raised.exception.status_code, 503)
        self.assertEqual(str(raised.exception), "load job details failed (503)")
        self.assertNotIn("internal-token", str(raised.exception))

    def test_successful_response_is_accepted(self) -> None:
        response = httpx.Response(200, request=httpx.Request("GET", "http://backend/internal/v1/jobs"))

        BackendClient._require_success(response, "load job details")

    def test_failed_response_retains_only_valid_api_request_id(self) -> None:
        request_id = "00000000-0000-4000-8000-000000000004"
        response = httpx.Response(500, text="private backend detail", headers={"X-Request-ID": request_id}, request=httpx.Request("GET", "http://backend/internal/v1/jobs"))
        with self.assertRaises(BackendError) as raised:
            BackendClient._require_success(response, "load job details")
        self.assertEqual(raised.exception.request_id, request_id)
        self.assertNotIn("private backend detail", str(raised.exception))

        invalid = httpx.Response(500, headers={"X-Request-ID": "private-header"}, request=httpx.Request("GET", "http://backend/internal/v1/jobs"))
        with self.assertRaises(BackendError) as raised:
            BackendClient._require_success(invalid, "load job details")
        self.assertEqual(raised.exception.request_id, "")

    def test_artifact_completion_reports_non_json_503_as_backend_error(self) -> None:
        response = httpx.Response(503, text="service unavailable", request=httpx.Request("POST", "http://backend/internal/v1/documents/document/processing-complete"))
        backend = BackendClient.__new__(BackendClient)
        backend.settings = SimpleNamespace(backend_url="http://backend")
        backend.client = SimpleNamespace(post=AsyncMock(return_value=response))

        with self.assertRaises(BackendError) as raised:
            asyncio.run(backend.complete_artifacts("document", "job", "attempt"))

        self.assertEqual(raised.exception.status_code, 503)
        self.assertEqual(str(raised.exception), "complete artifact processing failed (503)")

    def test_completion_reports_non_object_json_503_as_backend_error(self) -> None:
        for method_name in ("complete_artifacts", "complete_processing"):
            for body in ([], None, "unavailable"):
                with self.subTest(method=method_name, body=body):
                    response = httpx.Response(503, json=body, request=httpx.Request("POST", "http://backend/internal/v1/documents/document/processing-complete"))
                    backend = BackendClient.__new__(BackendClient)
                    backend.settings = SimpleNamespace(backend_url="http://backend")
                    backend.client = SimpleNamespace(post=AsyncMock(return_value=response))

                    with self.assertRaises(BackendError) as raised:
                        asyncio.run(getattr(backend, method_name)("document", "job", "attempt"))

                    self.assertEqual(raised.exception.status_code, 503)

    def test_completion_preserves_valid_durable_job_response(self) -> None:
        for method_name, job_type in (("complete_artifacts", "transcription"), ("complete_processing", "normalization")):
            with self.subTest(method=method_name, job_type=job_type):
                response = httpx.Response(503, json={
                    "error": {"code": "queue_unavailable"},
                    "job": {"job_id": JOB_ID, "attempt_id": ATTEMPT_ID, "document_id": DOCUMENT_ID, "job_type": job_type},
                }, request=httpx.Request("POST", "http://backend/internal/v1/documents/document/processing-complete"))
                backend = BackendClient.__new__(BackendClient)
                backend.settings = SimpleNamespace(backend_url="http://backend")
                backend.client = SimpleNamespace(post=AsyncMock(return_value=response))

                asyncio.run(getattr(backend, method_name)(DOCUMENT_ID, JOB_ID, ATTEMPT_ID))

                backend.client.post.assert_awaited_once()

    def test_completion_rejects_malformed_durable_job_response(self) -> None:
        valid_job = {"job_id": JOB_ID, "attempt_id": ATTEMPT_ID, "document_id": DOCUMENT_ID, "job_type": "normalization"}
        cases = (
            {"job": True, "error": {"code": "queue_unavailable"}},
            {"job": valid_job, "error": {"code": "internal_error"}},
            {"job": {**valid_job, "job_id": "not-a-uuid"}, "error": {"code": "queue_unavailable"}},
            {"job": {**valid_job, "document_id": "00000000-0000-4000-8000-000000000004"}, "error": {"code": "queue_unavailable"}},
        )
        for method_name in ("complete_artifacts", "complete_processing"):
            wrong_type = "normalization" if method_name == "complete_artifacts" else "transcription"
            for body in (*cases, {"job": {**valid_job, "job_type": wrong_type}, "error": {"code": "queue_unavailable"}}):
                with self.subTest(method=method_name, body=body):
                    response = httpx.Response(503, json=body, request=httpx.Request("POST", "http://backend/internal/v1/documents/document/processing-complete"))
                    backend = BackendClient.__new__(BackendClient)
                    backend.settings = SimpleNamespace(backend_url="http://backend")
                    backend.client = SimpleNamespace(post=AsyncMock(return_value=response))

                    with self.assertRaises(BackendError) as raised:
                        asyncio.run(getattr(backend, method_name)(DOCUMENT_ID, JOB_ID, ATTEMPT_ID))

                    self.assertEqual(raised.exception.status_code, 503)
