import logging

from archive_worker import main  # noqa: F401 - import configures outbound HTTP logging


def test_presigned_artifact_urls_are_not_logged_by_http_client(caplog) -> None:
    signature = "X-Amz-Signature=private-signature"
    with caplog.at_level(logging.INFO):
        logging.getLogger("httpx").info("HTTP Request: GET https://storage.example/object?%s", signature)
        logging.getLogger("httpcore.http11").info("HTTP Request: GET https://storage.example/object?%s", signature)
    assert signature not in caplog.text
    assert logging.getLogger("httpx").isEnabledFor(logging.WARNING)
