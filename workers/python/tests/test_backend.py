import asyncio
from types import SimpleNamespace
import unittest
from unittest.mock import AsyncMock

import httpx

from archive_worker.backend import BackendClient, BackendError


class BackendErrorTests(unittest.TestCase):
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

    def test_artifact_completion_preserves_job_created_response(self) -> None:
        response = httpx.Response(503, json={"job": {"id": "transcription-job"}}, request=httpx.Request("POST", "http://backend/internal/v1/documents/document/processing-complete"))
        backend = BackendClient.__new__(BackendClient)
        backend.settings = SimpleNamespace(backend_url="http://backend")
        backend.client = SimpleNamespace(post=AsyncMock(return_value=response))

        asyncio.run(backend.complete_artifacts("document", "job", "attempt"))

        backend.client.post.assert_awaited_once()
