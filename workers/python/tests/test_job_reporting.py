import asyncio
import logging
from types import SimpleNamespace
from unittest.mock import AsyncMock

from archive_worker.backend import BackendError
from archive_worker.job_reporting import report_processing_failure, safe_error_summary, safe_log_summary
from archive_worker.models import DispatchDetails


def _details() -> DispatchDetails:
    return DispatchDetails(
        job_id="job-id", attempt_id="attempt-id", document_id="document-id",
        job_type="artifacts", state="running",
    )


def test_processing_failure_reports_safe_cause_and_durable_context(caplog) -> None:
    failure = BackendError("private response body", 503, "00000000-0000-4000-8000-000000000004")
    backend = SimpleNamespace(update_state=AsyncMock())
    with caplog.at_level(logging.ERROR, logger="archive-worker"):
        asyncio.run(report_processing_failure(
            backend, logging.getLogger("archive-worker"), _details(),
            stage="artifact", error=failure, retryable=True,
            error_code="artifact_processing_failed", message_prefix="Artifact processing failed",
        ))

    backend.update_state.assert_awaited_once_with(
        "job-id", "attempt-id", "failed", retryable=True,
        error_code="artifact_processing_failed",
        error_message="Artifact processing failed: BackendError (503) request_id=00000000-0000-4000-8000-000000000004",
    )
    assert "artifact job job-id attempt attempt-id failed" in caplog.text
    assert "private response body" not in caplog.text


def test_reporting_failure_logs_safe_cause_without_leaking_dependency_text(caplog) -> None:
    backend = SimpleNamespace(update_state=AsyncMock(side_effect=BackendError("private retry detail", 503)))
    with caplog.at_level(logging.ERROR, logger="archive-worker"):
        asyncio.run(report_processing_failure(
            backend, logging.getLogger("archive-worker"), _details(),
            stage="transcription", error=ValueError("private document content"), retryable=False,
            error_code="transcription_processing_failed", message_prefix="Transcription failed",
        ))

    assert "could not record transcription failure for job job-id attempt attempt-id: BackendError (503)" in caplog.text
    assert "private retry detail" not in caplog.text
    assert "private document content" not in caplog.text


def test_safe_summaries_omit_exception_text() -> None:
    error = ValueError("private document content")
    assert safe_error_summary(error) == "ValueError"
    assert safe_log_summary(error) == "ValueError"
