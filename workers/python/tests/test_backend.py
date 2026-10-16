import unittest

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
