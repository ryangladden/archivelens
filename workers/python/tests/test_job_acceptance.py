import asyncio
from dataclasses import replace
import importlib
from unittest.mock import AsyncMock

from fastapi import BackgroundTasks
import pytest

from archive_worker.backend import BackendError
from archive_worker.models import ArtifactJobRequest, DispatchDetails, SignedRequest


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


@pytest.mark.parametrize(
    ("backend_status", "retryable"),
    [(503, True), (429, True), (422, False)],
)
def test_normalization_classifies_backend_failures(monkeypatch, tmp_path, backend_status: int, retryable: bool) -> None:
    monkeypatch.setenv("INTERNAL_SERVICE_TOKEN", "test-internal-token")
    monkeypatch.setenv("WORKER_SERVICE_TOKEN", "test-worker-token")
    worker = importlib.import_module("archive_worker.main")
    monkeypatch.setattr(worker, "settings", replace(worker.settings, ollama_endpoint="http://ollama"))
    update_state = AsyncMock()
    monkeypatch.setattr(worker.backend, "update_state", update_state)
    monkeypatch.setattr(
        worker.backend,
        "processing_input",
        AsyncMock(side_effect=BackendError(f"load processing input failed ({backend_status})", backend_status)),
    )
    attempt_id = f"test-normalization-{backend_status}"
    directory = tmp_path / attempt_id
    directory.mkdir()
    details = DispatchDetails(job_id="job", attempt_id=attempt_id, document_id="document", job_type="normalization", state="accepted")

    asyncio.run(worker.process_normalization(details, directory))

    assert update_state.await_count == 2
    assert update_state.await_args.kwargs["retryable"] is retryable
    assert update_state.await_args.kwargs["error_code"] == (
        "normalization_failed" if retryable else "normalization_backend_rejected"
    )


def test_normalization_keeps_exception_details_out_of_logs_and_job_errors(monkeypatch, tmp_path, caplog) -> None:
    monkeypatch.setenv("INTERNAL_SERVICE_TOKEN", "test-internal-token")
    monkeypatch.setenv("WORKER_SERVICE_TOKEN", "test-worker-token")
    worker = importlib.import_module("archive_worker.main")
    monkeypatch.setattr(worker, "settings", replace(worker.settings, ollama_endpoint="http://ollama"))
    update_state = AsyncMock()
    monkeypatch.setattr(worker.backend, "update_state", update_state)
    monkeypatch.setattr(worker.backend, "processing_input", AsyncMock(side_effect=ValueError("private document text")))
    directory = tmp_path / "normalization-private-error"
    directory.mkdir()
    details = DispatchDetails(job_id="job", attempt_id="private-error", document_id="document", job_type="normalization", state="accepted")

    asyncio.run(worker.process_normalization(details, directory))

    reported = update_state.await_args.kwargs
    assert reported["error_code"] == "normalization_provider_rejected"
    assert reported["error_message"] == "Normalization failed: ValueError"
    assert "private document text" not in reported["error_message"]
    assert "private document text" not in caplog.text
    assert "private-error" in caplog.text


def test_artifact_processing_uses_single_source_fallback(monkeypatch, tmp_path) -> None:
    monkeypatch.setenv("INTERNAL_SERVICE_TOKEN", "test-internal-token")
    monkeypatch.setenv("WORKER_SERVICE_TOKEN", "test-worker-token")
    worker = importlib.import_module("archive_worker.main")
    source_key = "documents/document/original/source.jpg"
    source = SignedRequest(kind="original", method="GET", url="http://storage/source", object_key=source_key, page_number=1)
    details = DispatchDetails(job_id="job", attempt_id="single-source", document_id="document", job_type="artifacts", state="accepted", source=source)
    directory = tmp_path / "attempt"
    directory.mkdir()
    source_path = directory / "source.jpg"
    generated_keys: list[str] = []

    def generate(sources, keys, destination):
        generated_keys.extend(keys)
        return []

    async def run_inline(function, *args):
        return function(*args)

    monkeypatch.setattr(worker.asyncio, "to_thread", run_inline)
    monkeypatch.setattr(worker, "generate_document_artifacts", generate)
    monkeypatch.setattr(worker.backend, "update_state", AsyncMock())
    monkeypatch.setattr(worker.backend, "prepare_artifact_outputs", AsyncMock(return_value=[]))
    monkeypatch.setattr(worker.backend, "record_artifacts", AsyncMock())
    monkeypatch.setattr(worker.backend, "complete_artifacts", AsyncMock())

    asyncio.run(worker.process_artifacts(details, [source_path], directory))

    assert generated_keys == [source_key]
    worker.backend.complete_artifacts.assert_awaited_once()
