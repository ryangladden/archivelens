import unittest
from unittest.mock import patch

from fastapi.testclient import TestClient
from PIL import Image

from archive_worker import main
from archive_worker.models import TranscriptionSpan


class StubTranscriber:
    def transcribe(self, _):
        return [TranscriptionSpan(ordinal=0, original_transcription="Dear Ada")]


class LineRecoveryAPITests(unittest.TestCase):
    def setUp(self) -> None:
        self.client = TestClient(main.app)
        self.request = {
            "url": "http://storage/internal/source.png",
            "polygon": [[0.1, 0.1], [0.8, 0.1], [0.8, 0.2], [0.1, 0.2]],
        }
        self.headers = {"Authorization": f"Bearer {main.settings.worker_service_token}"}

    def test_unauthenticated_call_is_rejected_before_download(self) -> None:
        async def forbidden_download(*_):
            self.fail("worker downloaded source for unauthenticated caller")

        with patch.object(main.backend, "download", side_effect=forbidden_download):
            response = self.client.post("/v1/transcribe/line", json=self.request)
        self.assertEqual(response.status_code, 401)

    def test_valid_crop_returns_draft_only(self) -> None:
        async def download(_, destination):
            Image.new("RGB", (400, 200), "white").save(destination)
            return "image/png"

        with patch.object(main.backend, "download", side_effect=download), patch.object(main, "transcriber", StubTranscriber()):
            response = self.client.post("/v1/transcribe/line", json=self.request, headers=self.headers)
        self.assertEqual(response.status_code, 200)
        self.assertEqual(response.json(), {"text": "Dear Ada"})

    def test_invalid_selection_does_not_run_ocr(self) -> None:
        async def download(_, destination):
            Image.new("RGB", (400, 200), "white").save(destination)
            return "image/png"

        request = {**self.request, "polygon": [[0.1, 0.1], [0.8, 0.2], [0.1, 0.2], [0.8, 0.1]]}
        with patch.object(main.backend, "download", side_effect=download), patch.object(main, "transcriber", StubTranscriber()):
            response = self.client.post("/v1/transcribe/line", json=request, headers=self.headers)
        self.assertEqual(response.status_code, 422)
