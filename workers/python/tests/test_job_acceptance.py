import asyncio
import importlib
import logging
from dataclasses import replace
from unittest.mock import AsyncMock

import pytest
from fastapi import BackgroundTasks, HTTPException

from archive_worker import artifact_generation
from archive_worker.backend import BackendError
from archive_worker.models import (
    ArtifactJobRequest,
    DispatchDetails,
    EmbeddingInput,
    EmbeddingSegment,
    ProcessingInput,
    SignedRequest,
    TextSpan,
)
from archive_worker.provider_config import ProviderTask


@pytest.mark.parametrize("job_type", ["artifacts", "transcription", "normalization", "segmentation", "embedding"])
def test_directory_failure_releases_attempt_and_reports_safe_error(monkeypatch, caplog, job_type: str) -> None:
    monkeypatch.setenv("INTERNAL_SERVICE_TOKEN", "test-internal-token")
    monkeypatch.setenv("WORKER_SERVICE_TOKEN", "test-worker-token")
    worker = importlib.import_module("archive_worker.main")
    job = ArtifactJobRequest(job_id="disk-job", attempt_id=f"disk-{job_type}", document_id="document")
    monkeypatch.setattr(worker.tempfile, "mkdtemp", lambda **_: (_ for _ in ()).throw(OSError("private disk path")))
    job_details = AsyncMock()
    monkeypatch.setattr(worker.backend, "job_details", job_details)
    endpoint = {
        "artifacts": worker.accept_artifact_job,
        "transcription": worker.accept_transcription_job,
        "normalization": worker.accept_normalization_job,
        "segmentation": worker.accept_segmentation_job,
        "embedding": worker.accept_embedding_job,
    }[job_type]

    with pytest.raises(HTTPException) as raised:
        asyncio.run(endpoint(job, BackgroundTasks()))

    assert raised.value.status_code == 503
    assert raised.value.detail == "worker could not accept the job"
    assert job.attempt_id not in worker.active_attempts
    job_details.assert_not_awaited()
    assert job.job_id in caplog.text and job.attempt_id in caplog.text
    assert "private disk path" not in caplog.text


@pytest.mark.parametrize("job_type", ["artifacts", "transcription", "normalization", "segmentation", "embedding"])
@pytest.mark.parametrize("backend_status", [409, 503])
def test_acceptance_backend_failures_log_safe_job_context(monkeypatch, caplog, job_type: str, backend_status: int) -> None:
    monkeypatch.setenv("INTERNAL_SERVICE_TOKEN", "test-internal-token")
    monkeypatch.setenv("WORKER_SERVICE_TOKEN", "test-worker-token")
    worker = importlib.import_module("archive_worker.main")
    job = ArtifactJobRequest(job_id="acceptance-job", attempt_id=f"acceptance-{job_type}-{backend_status}", document_id="document")
    monkeypatch.setattr(worker.backend, "job_details", AsyncMock(side_effect=BackendError("private backend detail", backend_status)))
    endpoint = {
        "artifacts": worker.accept_artifact_job,
        "transcription": worker.accept_transcription_job,
        "normalization": worker.accept_normalization_job,
        "segmentation": worker.accept_segmentation_job,
        "embedding": worker.accept_embedding_job,
    }[job_type]

    with pytest.raises(HTTPException) as raised:
        asyncio.run(endpoint(job, BackgroundTasks()))

    assert raised.value.status_code == backend_status
    assert job.job_id in caplog.text
    assert job.attempt_id in caplog.text
    assert f"BackendError ({backend_status})" in caplog.text
    assert "private backend detail" not in caplog.text
    assert job.attempt_id not in worker.active_attempts


def test_embedding_job_persists_versioned_segment_vectors_and_completes(monkeypatch, tmp_path, caplog) -> None:
    monkeypatch.setenv("INTERNAL_SERVICE_TOKEN", "test-internal-token")
    monkeypatch.setenv("WORKER_SERVICE_TOKEN", "test-worker-token")
    worker = importlib.import_module("archive_worker.main")
    segment_id = "00000000-0000-4000-8000-000000000001"
    source = EmbeddingInput(document_id="document", segmentation_run_id="00000000-0000-4000-8000-000000000002", segments=[
        EmbeddingSegment(id=segment_id, ordinal=0, content="private segment text")
    ])
    update_state = AsyncMock()
    record = AsyncMock()
    complete = AsyncMock()
    monkeypatch.setattr(worker.backend, "update_state", update_state)
    monkeypatch.setattr(worker.backend, "embedding_input", AsyncMock(return_value=source))
    monkeypatch.setattr(worker.backend, "record_embeddings", record)
    monkeypatch.setattr(worker.backend, "complete_processing", complete)

    class FakeEmbedder:
        def __init__(self, provider, endpoint, model, timeout, *, api_key=""):
            assert provider == "ollama" and model == worker.settings.ollama_embedding_model
        async def model_version(self):
            return "model-digest"
        async def embed(self, texts):
            assert texts == ["private segment text"]
            return [[0.1, 0.2, 0.3]], "model-digest"
        async def close(self):
            pass

    monkeypatch.setattr(worker, "SegmentEmbedder", FakeEmbedder)
    details = DispatchDetails(job_id="job", attempt_id="embedding-test", document_id="document", job_type="embedding", state="accepted")
    directory = tmp_path / "embedding-test"
    directory.mkdir()
    asyncio.run(worker.process_embeddings(details, directory))

    payload = record.await_args.args[1]
    assert payload["provider_type"] == "ollama"
    assert payload["embedding_space_id"].startswith("legacy-v1-")
    assert payload["model_version"] == "model-digest"
    assert payload["dimensions"] == 3 and payload["total_segments"] == 1
    assert payload["segments"][0]["segment_id"] == segment_id
    assert len(payload["segments"][0]["content_sha256"]) == 64
    complete.assert_awaited_once_with("document", "job", "embedding-test")
    assert "private segment text" not in caplog.text


def test_paddleocr_uses_ollama_tasks_when_text_normalization_is_openai(monkeypatch, tmp_path) -> None:
    worker = importlib.import_module("archive_worker.main")
    settings = replace(worker.settings, default_normalization_provider="openai",
        openai_endpoint="https://openai.example/v1", openai_api_key="openai-secret",
        openai_normalization_model="remote-normalizer", ollama_endpoint="http://ollama:11434",
        ocr_correction_model="ocr-corrector", ocr_person_model="ocr-people")
    tasks = {
        "normalization": ProviderTask("normalization", "hosted", "openai_compatible",
            "https://openai.example/v1", "remote-normalizer", timeout_seconds=199, api_key="openai-secret"),
        "ocr_correction": ProviderTask("ocr_correction", "local", "ollama",
            "http://ollama:11434", "ocr-corrector", timeout_seconds=41, reasoning_level="low"),
        "ocr_person_suggestions": ProviderTask("ocr_person_suggestions", "local", "ollama",
            "http://ollama:11434", "ocr-people", timeout_seconds=17, reasoning_level="high"),
    }
    monkeypatch.setattr(type(settings), "resolve_task", lambda _self, name: tasks[name])
    monkeypatch.setattr(worker, "settings", settings)
    span = TextSpan(id="span-ocr", ordinal=0, content="private OCR text")
    source = ProcessingInput(document_id="document", version_id="version", source_method="paddleocr", spans=[span])
    monkeypatch.setattr(worker.backend, "processing_input", AsyncMock(return_value=source))
    record = AsyncMock()
    complete = AsyncMock()
    monkeypatch.setattr(worker.backend, "record_normalization", record)
    monkeypatch.setattr(worker.backend, "complete_processing", complete)
    review = AsyncMock(return_value=[worker.NormalizedSpan(span_id=span.id, normalized_content=span.content)])
    monkeypatch.setattr(worker, "review_ocr", review)
    class FakeNormalizer:
        def __init__(self, endpoint, model, timeout, *, provider, api_key="", ocr_backend="generic",
                     reasoning_level="none"):
            assert (endpoint, model, timeout, provider) == ("http://ollama:11434", "ocr-corrector", 41, "ollama")
            assert api_key == ""
            assert ocr_backend == "generic"
            assert reasoning_level == "low"

        async def model_version(self):
            return "ocr-model-digest"

        async def close(self):
            pass

    monkeypatch.setattr(worker, "OllamaNormalizer", FakeNormalizer)
    details = DispatchDetails(job_id="job", attempt_id="attempt", document_id="document", job_type="normalization", state="accepted")
    assert asyncio.run(worker._job_provider(details)) == "ollama"
    asyncio.run(worker._process_normalization(details, tmp_path))

    review.assert_awaited_once()
    assert review.await_args.kwargs["correction_model"] == "ocr-corrector"
    assert review.await_args.kwargs["person_model"] == "ocr-people"
    assert review.await_args.kwargs["correction_timeout_seconds"] == 41
    assert review.await_args.kwargs["person_timeout_seconds"] == 17
    assert review.await_args.kwargs["correction_reasoning_level"] == "low"
    assert review.await_args.kwargs["person_reasoning_level"] == "high"
    assert record.await_args.kwargs["provider_type"] == "ollama"
    assert record.await_args.kwargs["model"] == "ocr-corrector"
    complete.assert_awaited_once_with("document", "job", "attempt")


def test_backend_failure_log_and_job_error_include_request_id_not_body(monkeypatch, tmp_path, caplog) -> None:
    monkeypatch.setenv("INTERNAL_SERVICE_TOKEN", "test-internal-token")
    monkeypatch.setenv("WORKER_SERVICE_TOKEN", "test-worker-token")
    worker = importlib.import_module("archive_worker.main")
    request_id = "00000000-0000-4000-8000-000000000004"
    monkeypatch.setattr(worker.backend, "processing_input", AsyncMock(side_effect=BackendError("private backend detail", 500, request_id)))
    update_state = AsyncMock()
    monkeypatch.setattr(worker.backend, "update_state", update_state)
    details = DispatchDetails(job_id="job", attempt_id="attempt", document_id="document", job_type="segmentation", state="accepted")

    asyncio.run(worker.process_segmentation(details, tmp_path))

    assert request_id in caplog.text
    assert request_id in update_state.await_args.kwargs["error_message"]
    assert "main.py:process_segmentation:" in caplog.text
    assert "private backend detail" not in caplog.text
    assert "private backend detail" not in update_state.await_args.kwargs["error_message"]


@pytest.mark.parametrize("job_type", ["normalization", "segmentation"])
def test_text_job_rejection_logs_job_and_attempt(monkeypatch, caplog, job_type: str) -> None:
    monkeypatch.setenv("INTERNAL_SERVICE_TOKEN", "test-internal-token")
    monkeypatch.setenv("WORKER_SERVICE_TOKEN", "test-worker-token")
    worker = importlib.import_module("archive_worker.main")
    job = ArtifactJobRequest(job_id="invalid-job", attempt_id=f"invalid-{job_type}", document_id="document")
    details = DispatchDetails(job_id=job.job_id, attempt_id=job.attempt_id, document_id=job.document_id, job_type="artifacts", state="queued")
    monkeypatch.setattr(worker.backend, "job_details", AsyncMock(return_value=details))
    monkeypatch.setattr(worker.backend, "update_state", AsyncMock())
    endpoint = worker.accept_normalization_job if job_type == "normalization" else worker.accept_segmentation_job

    with pytest.raises(HTTPException) as raised:
        asyncio.run(endpoint(job, BackgroundTasks()))

    assert raised.value.status_code == 422
    assert job.job_id in caplog.text
    assert job.attempt_id in caplog.text
    assert job_type in caplog.text
    assert job.attempt_id not in worker.active_attempts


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
    assert "main.py:_process_normalization:" in caplog.text


def test_classification_without_key_fails_without_changing_segmentation(monkeypatch, tmp_path) -> None:
    worker = importlib.import_module("archive_worker.main")
    monkeypatch.setattr(worker, "settings", replace(worker.settings, default_classification_provider="jev", jev_api_key="", jev_endpoint="https://jev.example/v1/systemone"))
    update = AsyncMock()
    monkeypatch.setattr(worker.backend, "update_state", update)
    load = AsyncMock()
    monkeypatch.setattr(worker.backend, "classification_input", load)
    details = DispatchDetails(job_id="job", attempt_id="missing-jev-key", document_id="document",
                              job_type="classification", state="accepted")
    directory = tmp_path / "missing-jev-key"
    directory.mkdir()
    asyncio.run(worker.process_classification(details, directory))
    assert update.await_args.args[2] == "failed"
    assert update.await_args.kwargs["error_code"] == "jev_not_configured"
    assert update.await_args.kwargs["retryable"] is False
    load.assert_not_awaited()


def test_classification_uses_shared_taxonomy_after_segmentation(monkeypatch, tmp_path) -> None:
    monkeypatch.setenv("INTERNAL_SERVICE_TOKEN", "test-internal-token")
    monkeypatch.setenv("WORKER_SERVICE_TOKEN", "test-worker-token")
    worker = importlib.import_module("archive_worker.main")
    task = ProviderTask(task="classification", provider_name="local", provider_type="ollama",
                        endpoint="http://ollama:11434", model="nimble", timeout_seconds=211)
    monkeypatch.setattr(type(worker.settings), "resolve_task", lambda _self, _name: task)
    taxonomy = worker.settings.classification_taxonomy
    run_id = "00000000-0000-4000-8000-000000000001"
    segment_id = "00000000-0000-4000-8000-000000000002"
    monkeypatch.setattr(worker.backend, "classification_input", AsyncMock(return_value={
        "document_id": "document", "segmentation_run_id": run_id,
        "segments": [{"id": segment_id, "ordinal": 0, "content": "I am happy."}],
    }))
    result = {"base_emotions": ["joy"], "base_scores": {"joy": .9}, "secondary_emotion": "happy",
              "secondary_bases": ["joy"], "secondary_scores": {"happy": .9}, "themes": [], "theme_scores": {},
              "base_threshold": taxonomy["emotion_threshold"], "theme_threshold": taxonomy["theme_threshold"],
              "emotion_taxonomy_version": "emotions-v2", "theme_taxonomy_version": "themes-v3",
              "taxonomy_hash": taxonomy["hash"], "theme_group_scores": {}}
    classifier = type("ClassifierStub", (), {"emotions": {"version": "emotions-v2"},
        "themes": {"version": "themes-v3"}, "taxonomy": taxonomy,
        "classify": AsyncMock(return_value=result), "close": AsyncMock()})()
    classifier_configs = []
    def make_classifier(api_key, config, taxonomy):
        classifier_configs.append((api_key, config, taxonomy))
        return classifier
    monkeypatch.setattr(worker, "JevClassifier", make_classifier)
    record = AsyncMock()
    complete = AsyncMock()
    monkeypatch.setattr(worker.backend, "record_classification", record)
    monkeypatch.setattr(worker.backend, "complete_processing", complete)
    monkeypatch.setattr(worker.backend, "update_state", AsyncMock())
    details = DispatchDetails(job_id="job", attempt_id="classification-test", document_id="document",
                              job_type="classification", state="accepted")
    directory = tmp_path / "classification-test"
    directory.mkdir()
    asyncio.run(worker.process_classification(details, directory))
    config = classifier_configs[0][1]
    if not taxonomy["themes"]["gated"]:
        expected_limit = 48
    elif task.protocol == "ollama" or task.model.casefold().startswith("nimble"):
        expected_limit = 64
    else:
        expected_limit = 255
    assert record.await_count == 1
    assert classifier_configs[0][2] is taxonomy
    assert config.max_questions_per_request == expected_limit
    assert config.num_ctx == (worker.settings.ollama_classification_num_ctx if task.protocol == "ollama" else None)
    assert config.timeout_seconds == task.timeout_seconds
    assert record.await_args.args[1]["provider_type"] == task.protocol
    assert record.await_args.args[1]["segments"][0]["secondary_emotion"] == "happy"
    assert record.await_args.args[1]["segmentation_run_id"] == run_id
    assert record.await_args.args[1]["taxonomy_hash"] == taxonomy["hash"]
    complete.assert_awaited_once()


def test_ocr_normalization_without_llm_preserves_text_without_suggestions(monkeypatch, tmp_path) -> None:
    worker = importlib.import_module("archive_worker.main")
    monkeypatch.setattr(worker, "settings", replace(worker.settings, ollama_endpoint="", llm_transcription_suggestions=False))
    monkeypatch.setattr(worker.backend, "processing_input", AsyncMock(return_value=ProcessingInput(
        document_id="document", version_id="version", source_method="paddleocr", spans=[TextSpan(id="span", ordinal=0, content="litle")]
    )))
    record = AsyncMock()
    monkeypatch.setattr(worker.backend, "record_normalization", record)
    monkeypatch.setattr(worker.backend, "complete_processing", AsyncMock())
    monkeypatch.setattr(worker.backend, "update_state", AsyncMock())
    details = DispatchDetails(job_id="job", attempt_id="spellcheck-only", document_id="document", job_type="normalization", state="accepted")
    directory = tmp_path / "spellcheck-only"
    directory.mkdir()
    asyncio.run(worker.process_normalization(details, directory))
    assert record.await_count == 1
    assert record.await_args.args[3][0].normalized_content == "litle"
    assert record.await_args.args[3][0].suggestions == []
    assert record.await_args.kwargs["provider_type"] == "identity"


def test_normalization_close_failure_still_releases_attempt(monkeypatch, tmp_path, caplog) -> None:
    worker = importlib.import_module("archive_worker.main")
    monkeypatch.setattr(worker, "settings", replace(worker.settings, ollama_endpoint="http://ollama"))
    normalizer = type("NormalizerStub", (), {})()
    normalizer.model_version = AsyncMock(return_value="test-version")
    normalizer.close = AsyncMock(side_effect=OSError("private socket detail"))
    monkeypatch.setattr(worker, "OllamaNormalizer", lambda *_, **__: normalizer)
    monkeypatch.setattr(worker.backend, "processing_input", AsyncMock(return_value=ProcessingInput(
        document_id="document", version_id="version", source_method="paddleocr", spans=[]
    )))
    complete = AsyncMock()
    monkeypatch.setattr(worker.backend, "complete_processing", complete)
    monkeypatch.setattr(worker.backend, "update_state", AsyncMock())
    details = DispatchDetails(job_id="job", attempt_id="close-failure", document_id="document", job_type="normalization", state="accepted")
    directory = tmp_path / "close-failure"
    directory.mkdir()
    worker.active_attempts.add(details.attempt_id)

    asyncio.run(worker.process_normalization(details, directory))

    complete.assert_awaited_once()
    assert details.attempt_id not in worker.active_attempts
    assert not directory.exists()
    assert "normalizer cleanup failed for job job attempt close-failure" in caplog.text
    assert "private socket detail" not in caplog.text


def test_pdfium_extracted_spans_keep_page_geometry_and_provider(monkeypatch, tmp_path) -> None:
    import json
    worker = importlib.import_module("archive_worker.main")
    directory = tmp_path / "pdfium-job"
    directory.mkdir()
    extracted = directory / "source.txt"
    geometry = [[.1, .2], [.4, .2], [.4, .3], [.1, .3]]
    extracted.write_text(json.dumps({"format": "archive-pdfium-spans-v1", "spans": [
        {"ordinal": 0, "span_type": "text_block", "page_number": 3,
         "original_transcription": "Dear Mary Smith", "source_geometry": geometry}
    ]}), encoding="utf-8")
    record = AsyncMock()
    monkeypatch.setattr(worker.backend, "update_state", AsyncMock())
    monkeypatch.setattr(worker.backend, "record_transcription", record)
    monkeypatch.setattr(worker.backend, "complete_transcription", AsyncMock())
    details = DispatchDetails(job_id="job", attempt_id="pdfium-job", document_id="document", job_type="transcription", state="accepted")
    asyncio.run(worker.process_transcription(details, [], extracted, directory))
    assert record.await_args.kwargs["method"] == "pdfium"
    assert record.await_args.kwargs["provider_type"] == "pdfium_local"
    assert record.await_args.args[3][0].page_number == 3
    assert record.await_args.args[3][0].source_geometry == geometry


@pytest.mark.parametrize("job_type", ["artifacts", "transcription", "segmentation"])
def test_processing_failures_do_not_report_raw_exception_text(monkeypatch, tmp_path, caplog, job_type: str) -> None:
    monkeypatch.setenv("INTERNAL_SERVICE_TOKEN", "test-internal-token")
    monkeypatch.setenv("WORKER_SERVICE_TOKEN", "test-worker-token")
    worker = importlib.import_module("archive_worker.main")
    secret = "private document text"
    update_state = AsyncMock(side_effect=[ValueError(secret), None])
    monkeypatch.setattr(worker.backend, "update_state", update_state)
    directory = tmp_path / job_type
    directory.mkdir()
    details = DispatchDetails(job_id="job", attempt_id=f"private-{job_type}", document_id="document", job_type=job_type, state="accepted")

    if job_type == "artifacts":
        asyncio.run(worker.process_artifacts(details, [], directory))
    elif job_type == "transcription":
        asyncio.run(worker.process_transcription(details, [], None, directory))
    else:
        asyncio.run(worker.process_segmentation(details, directory))

    reported = update_state.await_args.kwargs
    assert update_state.await_args.args[2] == "failed"
    assert reported["retryable"] is True
    assert reported["error_code"] == {
        "artifacts": "artifact_processing_failed",
        "transcription": "transcription_processing_failed",
        "segmentation": "segmentation_failed",
    }[job_type]
    assert secret not in reported["error_message"]
    assert secret not in caplog.text
    assert details.attempt_id in caplog.text


def test_failure_reporting_error_is_logged_without_private_detail(monkeypatch, tmp_path, caplog) -> None:
    monkeypatch.setenv("INTERNAL_SERVICE_TOKEN", "test-internal-token")
    monkeypatch.setenv("WORKER_SERVICE_TOKEN", "test-worker-token")
    worker = importlib.import_module("archive_worker.main")
    monkeypatch.setattr(worker.backend, "update_state", AsyncMock(side_effect=[ValueError("private original detail"), BackendError("private reporting detail", 503, "00000000-0000-4000-8000-000000000004")]))
    details = DispatchDetails(job_id="job", attempt_id="attempt", document_id="document", job_type="segmentation", state="accepted")

    asyncio.run(worker.process_segmentation(details, tmp_path))

    assert "could not record segmentation failure for job job attempt attempt" in caplog.text
    assert "BackendError (503) request_id=00000000-0000-4000-8000-000000000004" in caplog.text
    assert "private original detail" not in caplog.text
    assert "private reporting detail" not in caplog.text


def test_segmentation_validation_error_does_not_expose_span_content(monkeypatch, tmp_path, caplog) -> None:
    monkeypatch.setenv("INTERNAL_SERVICE_TOKEN", "test-internal-token")
    monkeypatch.setenv("WORKER_SERVICE_TOKEN", "test-worker-token")
    worker = importlib.import_module("archive_worker.main")
    with pytest.raises(ValueError) as raised:
        ProcessingInput.model_validate({
            "document_id": "document", "version_id": "version",
            "spans": [{"id": "span", "ordinal": 0, "content": {"text": "private family history"}}],
        })
    monkeypatch.setattr(worker.backend, "processing_input", AsyncMock(side_effect=raised.value))
    update_state = AsyncMock()
    monkeypatch.setattr(worker.backend, "update_state", update_state)
    directory = tmp_path / "segmentation"
    directory.mkdir()
    details = DispatchDetails(job_id="job", attempt_id="private-segmentation", document_id="document", job_type="segmentation", state="accepted")

    asyncio.run(worker.process_segmentation(details, directory))

    assert "private family history" not in update_state.await_args.kwargs["error_message"]
    assert "private family history" not in caplog.text
    assert "main.py:process_segmentation:" in caplog.text


def test_artifact_processing_uses_single_source_fallback(monkeypatch, tmp_path, caplog) -> None:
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
    monkeypatch.setattr(artifact_generation, "generate_document_artifacts", generate)
    monkeypatch.setattr(worker.backend, "update_state", AsyncMock())
    monkeypatch.setattr(worker.backend, "prepare_artifact_outputs", AsyncMock(return_value=[]))
    monkeypatch.setattr(worker.backend, "record_artifacts", AsyncMock())
    monkeypatch.setattr(worker.backend, "complete_artifacts", AsyncMock())

    with caplog.at_level(logging.INFO, logger="archive-worker"):
        asyncio.run(worker.process_artifacts(details, [source_path], directory))

    assert generated_keys == [source_key]
    worker.backend.complete_artifacts.assert_awaited_once()
    assert "artifact job job attempt single-source completed" in caplog.text


def test_artifact_pdfium_failure_is_recorded_without_source_details(monkeypatch, tmp_path) -> None:
    worker = importlib.import_module("archive_worker.main")
    source = SignedRequest(kind="original", method="GET", url="http://storage/source", object_key="documents/document/original/source.pdf", page_number=1)
    details = DispatchDetails(job_id="job", attempt_id="pdfium-error", document_id="document", job_type="artifacts", state="accepted", source=source)
    update_state = AsyncMock()
    monkeypatch.setattr(worker.backend, "update_state", update_state)
    directory = tmp_path / "pdfium-error"
    directory.mkdir()

    asyncio.run(worker.process_artifacts(details, [directory / "source.pdf"], directory))

    assert update_state.await_args.args[2] == "failed"
    assert update_state.await_args.kwargs["retryable"] is True
    assert "source.pdf" not in update_state.await_args.kwargs["error_message"]


@pytest.mark.parametrize("job_type", ["artifacts", "transcription"])
def test_missing_job_sources_log_rejected_attempt(monkeypatch, caplog, job_type: str) -> None:
    monkeypatch.setenv("INTERNAL_SERVICE_TOKEN", "test-internal-token")
    monkeypatch.setenv("WORKER_SERVICE_TOKEN", "test-worker-token")
    worker = importlib.import_module("archive_worker.main")
    job = ArtifactJobRequest(job_id="missing-source-job", attempt_id=f"missing-{job_type}", document_id="document")
    details = DispatchDetails(job_id=job.job_id, attempt_id=job.attempt_id, document_id=job.document_id, job_type=job_type, state="queued")
    monkeypatch.setattr(worker.backend, "job_details", AsyncMock(return_value=details))
    update_state = AsyncMock()
    monkeypatch.setattr(worker.backend, "update_state", update_state)
    endpoint = worker.accept_artifact_job if job_type == "artifacts" else worker.accept_transcription_job

    with pytest.raises(HTTPException) as raised:
        asyncio.run(endpoint(job, BackgroundTasks()))

    assert raised.value.status_code == 422
    stage = "artifact" if job_type == "artifacts" else "transcription"
    assert f"{stage} job missing-source-job attempt {job.attempt_id} rejected" in caplog.text
    assert update_state.await_args.args[2] == "cancelled"
    assert job.attempt_id not in worker.active_attempts
