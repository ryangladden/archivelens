import asyncio
import importlib
from unittest.mock import AsyncMock

from fastapi import BackgroundTasks
import pytest

from archive_worker.models import ArtifactJobRequest


@pytest.mark.parametrize("job_type", ["normalization", "segmentation"])
def test_duplicate_text_job_delivery_is_accepted_without_starting_again(monkeypatch, job_type: str) -> None:
    monkeypatch.setenv("INTERNAL_SERVICE_TOKEN", "test-internal-token")
    monkeypatch.setenv("WORKER_SERVICE_TOKEN", "test-worker-token")
    worker = importlib.import_module("archive_worker.main")
    attempt_id = f"test-{job_type}-attempt"
    details = AsyncMock(side_effect=AssertionError("duplicate delivery loaded job details"))
    monkeypatch.setattr(worker.backend, "job_details", details)
    worker.active_attempts.add(attempt_id)

    try:
        endpoint = worker.accept_normalization_job if job_type == "normalization" else worker.accept_segmentation_job
        tasks = BackgroundTasks()
        response = asyncio.run(endpoint(ArtifactJobRequest(job_id="job", attempt_id=attempt_id, document_id="document"), tasks))
        assert response.status_code == 202
        assert not tasks.tasks
        details.assert_not_awaited()
    finally:
        worker.active_attempts.discard(attempt_id)
