from dataclasses import dataclass
import os


@dataclass(frozen=True)
class Settings:
    backend_url: str
    internal_service_token: str
    worker_service_token: str
    worker_id: str
    maximum_source_bytes: int
    heartbeat_seconds: float
    ocr_language: str
    ocr_device: str
    ollama_endpoint: str
    ollama_model: str
    ollama_timeout_seconds: float
    tika_endpoint: str
    tika_timeout_seconds: float

    @classmethod
    def from_environment(cls) -> "Settings":
        internal_token = os.environ.get("INTERNAL_SERVICE_TOKEN", "")
        worker_token = os.environ.get("WORKER_SERVICE_TOKEN", internal_token)
        if not internal_token or not worker_token:
            raise RuntimeError("INTERNAL_SERVICE_TOKEN and WORKER_SERVICE_TOKEN are required")
        return cls(
            backend_url=os.environ.get("BACKEND_URL", "http://localhost:8080").rstrip("/"),
            internal_service_token=internal_token,
            worker_service_token=worker_token,
            worker_id=os.environ.get("WORKER_ID", "artifact-worker-1"),
            maximum_source_bytes=int(os.environ.get("MAXIMUM_SOURCE_BYTES", str(250 << 20))),
            heartbeat_seconds=float(os.environ.get("HEARTBEAT_SECONDS", "30")),
            ocr_language=os.environ.get("OCR_LANGUAGE", "en"),
            ocr_device=os.environ.get("OCR_DEVICE", "cpu"),
            ollama_endpoint=os.environ.get("OLLAMA_ENDPOINT", "").rstrip("/"),
            ollama_model=os.environ.get("OLLAMA_MODEL", "qwen3:4b"),
            ollama_timeout_seconds=float(os.environ.get("OLLAMA_TIMEOUT_SECONDS", "300")),
            tika_endpoint=os.environ.get("TIKA_ENDPOINT", "").strip(),
            tika_timeout_seconds=float(os.environ.get("TIKA_TIMEOUT_SECONDS", "180")),
        )
