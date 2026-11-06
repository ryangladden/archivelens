from dataclasses import dataclass
import os
from urllib.parse import urlparse


def require_https_endpoint(name: str, value: str) -> str:
    parsed = urlparse(value)
    if parsed.scheme != "https" or not parsed.hostname or parsed.username or parsed.password:
        raise ValueError(f"{name} must be an HTTPS URL without embedded credentials")
    return value.rstrip("/")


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
    maximum_transcription_source_bytes: int
    heartbeat_seconds: float
    ocr_language: str
    ocr_device: str
    ollama_endpoint: str
    ollama_model: str
    openai_api_key: str
    openai_endpoint: str
    openai_normalization_model: str
    ollama_classification_model: str
    ollama_api_key: str
    default_normalization_provider: str
    default_classification_provider: str
    default_embedding_provider: str
    openai_embedding_model: str
    ollama_embedding_model: str
    text_segmentation_target_tokens: int
    text_segmentation_overlap: int
    ollama_timeout_seconds: float
    llm_transcription_suggestions: bool = True
    jev_api_key: str = ""
    jev_endpoint: str = "https://api.typesafe.ai/v1/systemone"
    jev_model: str = "jev-latest"
    ollama_classification_yes_threshold: float = 0.6
    ollama_classification_num_ctx: int = 32768
    jev_classification_yes_threshold: float = 0.5
    ocr_correction_model: str = "qwen3.5:9b"
    ocr_person_model: str = "qwen3.5:9b"
    ocr_num_ctx: int = 8192
    ocr_num_predict: int = 2048
    ocr_window_targets: int = 20
    ocr_window_context: int = 5
    ocr_input_token_budget: int = 3200
    ocr_output_retries: int = 1
    discovery_query_provider: str = "openai"
    discovery_query_model: str = "gpt-6-luna"
    discovery_decision_provider: str = "jev"
    discovery_decision_model: str = "jev-latest"

    @classmethod
    def from_environment(cls) -> "Settings":
        internal_token = os.environ.get("INTERNAL_SERVICE_TOKEN", "")
        worker_token = os.environ.get("WORKER_SERVICE_TOKEN", internal_token)
        if not internal_token or not worker_token:
            raise RuntimeError("INTERNAL_SERVICE_TOKEN and WORKER_SERVICE_TOKEN are required")
        normalization_provider = os.environ.get("DEFAULT_NORMALIZATION_PROVIDER", "ollama").strip().lower()
        classification_provider = os.environ.get("DEFAULT_CLASSIFICATION_PROVIDER", "ollama").strip().lower()
        embedding_provider = os.environ.get("DEFAULT_EMBEDDING_PROVIDER", "ollama").strip().lower()
        if normalization_provider not in {"ollama", "openai"}:
            raise ValueError("DEFAULT_NORMALIZATION_PROVIDER must be ollama or openai")
        if classification_provider not in {"ollama", "jev"}:
            raise ValueError("DEFAULT_CLASSIFICATION_PROVIDER must be ollama or jev")
        if embedding_provider not in {"ollama", "openai"}:
            raise ValueError("DEFAULT_EMBEDDING_PROVIDER must be ollama or openai")
        segmentation_target = int(os.environ.get("TEXT_SEGMENTATION_TARGET_TOKENS", "375"))
        segmentation_overlap = int(os.environ.get("TEXT_SEGMENTATION_OVERLAP", "100"))
        ollama_classification_num_ctx = int(os.environ.get("OLLAMA_CLASSIFICATION_NUM_CTX", "32768"))
        if segmentation_target < 1 or segmentation_overlap < 0 or segmentation_overlap >= segmentation_target:
            raise ValueError("text segmentation target must be positive and overlap must be smaller than target")
        if ollama_classification_num_ctx < 1:
            raise ValueError("OLLAMA_CLASSIFICATION_NUM_CTX must be positive")
        maximum_source_bytes = int(os.environ.get("MAXIMUM_SOURCE_BYTES", str(250 << 20)))
        maximum_transcription_source_bytes = int(os.environ.get("MAXIMUM_TRANSCRIPTION_SOURCE_BYTES", str(1 << 30)))
        if maximum_source_bytes < 1 or maximum_transcription_source_bytes < maximum_source_bytes:
            raise ValueError("transcription source limit must be at least the positive source limit")
        legacy_jev_endpoint = os.environ.get("JEV_API_URL")
        openai_endpoint = require_https_endpoint("OPENAI_ENDPOINT", os.environ.get("OPENAI_ENDPOINT", "https://api.openai.com/v1"))
        jev_endpoint = require_https_endpoint("JEV_ENDPOINT", os.environ.get("JEV_ENDPOINT", legacy_jev_endpoint or "https://api.typesafe.ai/v1/systemone"))
        ocr_num_ctx = int(os.environ.get("OCR_OLLAMA_NUM_CTX", "8192"))
        ocr_num_predict = int(os.environ.get("OCR_OLLAMA_NUM_PREDICT", "2048"))
        ocr_window_targets = int(os.environ.get("OCR_WINDOW_TARGETS", "20"))
        ocr_window_context = int(os.environ.get("OCR_WINDOW_CONTEXT", "5"))
        ocr_input_token_budget = int(os.environ.get("OCR_INPUT_TOKEN_BUDGET", "3200"))
        ocr_output_retries = int(os.environ.get("OCR_OUTPUT_RETRIES", "1"))
        if (min(ocr_num_ctx, ocr_num_predict, ocr_window_targets, ocr_input_token_budget) < 1
                or ocr_window_context < 0 or not 0 <= ocr_output_retries <= 3
                or ocr_input_token_budget + ocr_num_predict + 512 > ocr_num_ctx):
            raise ValueError("invalid OCR normalization settings or context budget")
        discovery_query_provider = os.environ.get("DISCOVERY_QUERY_PROVIDER", "openai").strip().lower()
        discovery_decision_provider = os.environ.get("DISCOVERY_DECISION_PROVIDER", "jev").strip().lower()
        if (discovery_query_provider, discovery_decision_provider) not in {("openai", "jev"), ("ollama", "ollama")}:
            raise ValueError("unsupported Discovery provider pair")
        discovery_query_model = os.environ.get("DISCOVERY_QUERY_MODEL", "gpt-6-luna" if discovery_query_provider == "openai" else "qwen3.5:9b").strip()
        discovery_decision_model = os.environ.get("DISCOVERY_DECISION_MODEL", "jev-latest" if discovery_decision_provider == "jev" else "nimble-32k").strip()
        if not discovery_query_model or not discovery_decision_model or max(len(discovery_query_model), len(discovery_decision_model)) > 120:
            raise ValueError("Discovery model names must be nonempty and bounded")
        return cls(
            backend_url=os.environ.get("BACKEND_URL", "http://localhost:8080").rstrip("/"),
            internal_service_token=internal_token,
            worker_service_token=worker_token,
            worker_id=os.environ.get("WORKER_ID", "artifact-worker-1"),
            maximum_source_bytes=maximum_source_bytes,
            maximum_transcription_source_bytes=maximum_transcription_source_bytes,
            heartbeat_seconds=float(os.environ.get("HEARTBEAT_SECONDS", "30")),
            ocr_language=os.environ.get("OCR_LANGUAGE", "en"),
            ocr_device=os.environ.get("OCR_DEVICE", "cpu"),
            ollama_endpoint=os.environ.get("OLLAMA_ENDPOINT", "").rstrip("/"),
            ollama_model=os.environ.get("OLLAMA_NORMALIZATION_MODEL", os.environ.get("OLLAMA_MODEL", "qwen3:4b")),
            openai_api_key=os.environ.get("OPENAI_API_KEY", "").strip(),
            openai_endpoint=openai_endpoint,
            openai_normalization_model=os.environ.get("OPENAI_NORMALIZATION_MODEL", "gpt-6-luna"),
            ollama_classification_model=os.environ.get("OLLAMA_CLASSIFICATION_MODEL", "nimble"),
            ollama_api_key=os.environ.get("OLLAMA_API_KEY", "").strip(),
            default_normalization_provider=normalization_provider,
            default_classification_provider=classification_provider,
            default_embedding_provider=embedding_provider,
            openai_embedding_model=os.environ.get("OPENAI_EMBEDDING_MODEL", "text-embedding-3-small"),
            ollama_embedding_model=os.environ.get("OLLAMA_EMBEDDING_MODEL", "bge-m3"),
            text_segmentation_target_tokens=segmentation_target,
            text_segmentation_overlap=segmentation_overlap,
            ollama_timeout_seconds=float(os.environ.get("OLLAMA_TIMEOUT_SECONDS", "300")),
            llm_transcription_suggestions=environment_bool("LLM_TRANSCRIPTION_SUGGESTIONS"),
            jev_api_key=os.environ.get("JEV_API_KEY", "").strip(),
            jev_endpoint=jev_endpoint,
            jev_model=os.environ.get("JEV_CLASSIFICATION_MODEL", os.environ.get("JEV_MODEL", "jev-latest")),
            ollama_classification_yes_threshold=environment_threshold("OLLAMA_CLASSIFICATION_YES_THRESHOLD", 0.6),
            ollama_classification_num_ctx=ollama_classification_num_ctx,
            jev_classification_yes_threshold=environment_threshold("JEV_CLASSIFICATION_YES_THRESHOLD", 0.5),
            ocr_correction_model=os.environ.get("OCR_CORRECTION_MODEL", "qwen3.5:9b").strip() or "qwen3.5:9b",
            ocr_person_model=os.environ.get("OCR_PERSON_MODEL", "qwen3.5:9b").strip() or "qwen3.5:9b",
            ocr_num_ctx=ocr_num_ctx,
            ocr_num_predict=ocr_num_predict,
            ocr_window_targets=ocr_window_targets,
            ocr_window_context=ocr_window_context,
            ocr_input_token_budget=ocr_input_token_budget,
            ocr_output_retries=ocr_output_retries,
            discovery_query_provider=discovery_query_provider,
            discovery_query_model=discovery_query_model,
            discovery_decision_provider=discovery_decision_provider,
            discovery_decision_model=discovery_decision_model,
        )
