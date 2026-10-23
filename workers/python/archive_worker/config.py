from dataclasses import dataclass
import os


def environment_threshold(name: str, default: float = 0.5) -> float:
    value = float(os.environ.get(name, str(default)))
    if not 0 <= value <= 1:
        raise ValueError(f"{name} must be between 0 and 1")
    return value


def environment_bool(name: str, default: bool = True) -> bool:
    value = os.environ.get(name)
    if value is None:
        return default
    if value.lower() in ("true", "1"):
        return True
    if value.lower() in ("false", "0"):
        return False
    raise ValueError(f"{name} must be true or false")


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
    spellcheck_transcription_suggestions: bool = True
    llm_transcription_suggestions: bool = True
    jev_api_key: str = ""
    jev_api_url: str = "https://api.typesafe.ai/v1/systemone"
    jev_model: str = "jev-latest"
    classification_base_threshold: float = 0.5
    classification_theme_threshold: float = 0.5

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
            spellcheck_transcription_suggestions=environment_bool("SPELLCHECK_TRANSCRIPTION_SUGGESTIONS"),
            llm_transcription_suggestions=environment_bool("LLM_TRANSCRIPTION_SUGGESTIONS"),
            jev_api_key=os.environ.get("JEV_API_KEY", "").strip(),
            jev_api_url=os.environ.get("JEV_API_URL", "https://api.typesafe.ai/v1/systemone"),
            jev_model=os.environ.get("JEV_MODEL", "jev-latest"),
            classification_base_threshold=environment_threshold("CLASSIFICATION_BASE_THRESHOLD"),
            classification_theme_threshold=environment_threshold("CLASSIFICATION_THEME_THRESHOLD"),
        )
