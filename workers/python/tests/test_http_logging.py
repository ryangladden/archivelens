import logging

from archive_worker import main  # noqa: F401 - import configures outbound HTTP logging


def test_worker_health_checks_are_filtered_but_application_access_logs_remain() -> None:
    access_filter = next(
        item for item in logging.getLogger("uvicorn.access").filters
        if isinstance(item, main.HealthCheckAccessLogFilter)
    )
    health = logging.LogRecord(
        "uvicorn.access", logging.INFO, __file__, 1, '%s - "%s %s HTTP/%s" %d',
        ("127.0.0.1", "GET", "/health/ready", "1.1", 200), None,
    )
    application = logging.LogRecord(
        "uvicorn.access", logging.INFO, __file__, 1, '%s - "%s %s HTTP/%s" %d',
        ("127.0.0.1", "GET", "/api/v1/documents", "1.1", 200), None,
    )
    assert not access_filter.filter(health)
    assert access_filter.filter(application)


def test_presigned_artifact_urls_are_not_logged_by_http_client(caplog) -> None:
    signature = "X-Amz-Signature=private-signature"
    with caplog.at_level(logging.INFO):
        logging.getLogger("httpx").info("HTTP Request: GET https://storage.example/object?%s", signature)
        logging.getLogger("httpcore.http11").info("HTTP Request: GET https://storage.example/object?%s", signature)
    assert signature not in caplog.text
    assert logging.getLogger("httpx").isEnabledFor(logging.WARNING)
