"""Safe diagnostics and durable failure reporting for worker jobs."""

import logging
from pathlib import Path

import httpx

from .backend import BackendClient, BackendError
from .models import DispatchDetails


def safe_error_summary(error: Exception) -> str:
    status_code = (
        error.status_code if isinstance(error, BackendError) else
        error.response.status_code if isinstance(error, httpx.HTTPStatusError) else None
    )
    error_type = type(error).__name__
    summary = f"{error_type} ({status_code})" if status_code is not None else error_type
    if isinstance(error, BackendError) and error.request_id:
        summary += f" request_id={error.request_id}"
    diagnostic = getattr(error, "diagnostic_summary", "")
    if diagnostic:
        summary += f" {diagnostic}"
    return summary


def safe_log_summary(error: Exception) -> str:
    locations: list[str] = []
    traceback = error.__traceback__
    worker_directory = Path(__file__).parent
    while traceback is not None:
        code = traceback.tb_frame.f_code
        filename = Path(code.co_filename)
        if filename.parent == worker_directory:
            locations.append(f"{filename.name}:{code.co_name}:{traceback.tb_lineno}")
        traceback = traceback.tb_next
    summary = safe_error_summary(error)
    return f"{summary} at {' <- '.join(locations[-8:])}" if locations else summary


async def report_processing_failure(
    client: BackendClient,
    logger: logging.Logger,
    details: DispatchDetails,
    *,
    stage: str,
    error: Exception,
    retryable: bool,
    error_code: str,
    message_prefix: str,
) -> None:
    logger.error("%s job %s attempt %s failed: %s", stage, details.job_id, details.attempt_id, safe_log_summary(error))
    try:
        await client.update_state(
            details.job_id, details.attempt_id, "failed", retryable=retryable,
            error_code=error_code, error_message=f"{message_prefix}: {safe_error_summary(error)}",
        )
    except Exception as report_error:
        logger.error(
            "could not record %s failure for job %s attempt %s: %s",
            stage, details.job_id, details.attempt_id, safe_log_summary(report_error),
        )
