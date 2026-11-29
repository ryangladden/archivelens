import os
from dataclasses import dataclass, field
from math import isfinite

from .classification_taxonomy import load_effective_taxonomy
from .provider_config import (
    ModelRouting,
    ProviderConfigurationError,
    ProviderTask,
    legacy_environment_routing,
    load_model_routing,
)

OCR_REQUEST_OVERHEAD_TOKENS = 1280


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
    ollama_endpoint: str = field(repr=False)
    ollama_model: str
    openai_api_key: str = field(repr=False)
    openai_endpoint: str = field(repr=False)
    openai_normalization_model: str
    ollama_classification_model: str
    ollama_api_key: str = field(repr=False)
    default_normalization_provider: str
    default_classification_provider: str
    default_embedding_provider: str
    openai_embedding_model: str
    ollama_embedding_model: str
    text_segmentation_target_tokens: int
    text_segmentation_overlap: int
    ollama_timeout_seconds: float
    llm_transcription_suggestions: bool = True
    jev_api_key: str = field(default="", repr=False)
    jev_endpoint: str = field(default="https://api.typesafe.ai/v1/systemone", repr=False)
    jev_model: str = "jev-latest"
    jev_timeout_seconds: float = 120
    ollama_classification_num_ctx: int = 32768
    jev_classification_yes_threshold: float = 0.5
    classification_emotion_threshold: float = 0.5
    classification_theme_threshold: float = 0.5
    classification_theme_mode: str = "direct"
    classification_emotion_mode: str = "gated"
    classification_taxonomy: dict = field(default_factory=dict, repr=False)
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
    model_routing: ModelRouting | None = field(default=None, repr=False)

    def resolve_task(self, task: str) -> ProviderTask:
        if self.model_routing is None:
            raise RuntimeError("model routing is unavailable")
        if self.model_routing.yaml_authoritative:
            return self.model_routing.resolve(task)
        # Re-materialize legacy routing from settings so test/deployment overrides
        # remain effective without permitting environment fallback in YAML mode.
        routing = legacy_environment_routing({
            "DEFAULT_NORMALIZATION_PROVIDER": self.default_normalization_provider,
            "DEFAULT_CLASSIFICATION_PROVIDER": self.default_classification_provider,
            "DEFAULT_EMBEDDING_PROVIDER": self.default_embedding_provider,
            "OLLAMA_ENDPOINT": self.ollama_endpoint,
            "OLLAMA_API_KEY": self.ollama_api_key,
            "OLLAMA_NORMALIZATION_MODEL": self.ollama_model,
            "OLLAMA_CLASSIFICATION_MODEL": self.ollama_classification_model,
            "OLLAMA_EMBEDDING_MODEL": self.ollama_embedding_model,
            "OPENAI_ENDPOINT": self.openai_endpoint,
            "OPENAI_API_KEY": self.openai_api_key,
            "OPENAI_NORMALIZATION_MODEL": self.openai_normalization_model,
            "OPENAI_EMBEDDING_MODEL": self.openai_embedding_model,
            "JEV_ENDPOINT": self.jev_endpoint,
            "JEV_API_KEY": self.jev_api_key,
            "JEV_CLASSIFICATION_MODEL": self.jev_model,
            "DISCOVERY_QUERY_PROVIDER": self.discovery_query_provider,
            "DISCOVERY_QUERY_MODEL": self.discovery_query_model,
            "DISCOVERY_DECISION_PROVIDER": self.discovery_decision_provider,
            "DISCOVERY_DECISION_MODEL": self.discovery_decision_model,
            "OCR_CORRECTION_MODEL": self.ocr_correction_model,
            "OCR_PERSON_MODEL": self.ocr_person_model,
            "OLLAMA_TIMEOUT_SECONDS": str(self.ollama_timeout_seconds),
            "JEV_TIMEOUT_SECONDS": str(self.jev_timeout_seconds),
        })
        return routing.resolve(task)

    @classmethod
    def from_environment(cls) -> "Settings":
        internal_token = os.environ.get("INTERNAL_SERVICE_TOKEN", "")
        worker_token = os.environ.get("WORKER_SERVICE_TOKEN", internal_token)
        if not internal_token or not worker_token:
            raise RuntimeError("INTERNAL_SERVICE_TOKEN and WORKER_SERVICE_TOKEN are required")
        config_path = os.environ.get("WORKER_MODEL_CONFIG_PATH", "").strip()
        try:
            routing = load_model_routing(config_path) if config_path else legacy_environment_routing(dict(os.environ))
        except ProviderConfigurationError as error:
            raise ValueError(str(error)) from error
        normalization_task = routing.resolve("normalization")
        classification_task = routing.resolve("classification")
        embedding_task = routing.resolve("document_embedding")
        discovery_task = routing.resolve("discovery_interpretation")
        decision_task = routing.resolve("discovery_decisions")
        normalization_provider = normalization_task.protocol
        classification_provider = classification_task.protocol
        embedding_provider = embedding_task.protocol
        segmentation_target = int(os.environ.get("TEXT_SEGMENTATION_TARGET_TOKENS", "375"))
        segmentation_overlap = int(os.environ.get("TEXT_SEGMENTATION_OVERLAP", "100"))
        ollama_classification_num_ctx = int(os.environ.get("OLLAMA_CLASSIFICATION_NUM_CTX", "32768"))
        if routing.yaml_authoritative:
            ollama_timeout_seconds, jev_timeout_seconds = 300.0, 120.0
        else:
            ollama_timeout_seconds = float(os.environ.get("OLLAMA_TIMEOUT_SECONDS", "300"))
            jev_timeout_seconds = float(os.environ.get("JEV_TIMEOUT_SECONDS", "120"))
        if segmentation_target < 1 or segmentation_overlap < 0 or segmentation_overlap >= segmentation_target:
            raise ValueError("text segmentation target must be positive and overlap must be smaller than target")
        if ollama_classification_num_ctx < 1:
            raise ValueError("OLLAMA_CLASSIFICATION_NUM_CTX must be positive")
        if not isfinite(jev_timeout_seconds) or not 0 < jev_timeout_seconds <= 3600:
            raise ValueError("JEV_TIMEOUT_SECONDS must be finite, greater than zero, and at most 3600")
        if not isfinite(ollama_timeout_seconds) or not 0 < ollama_timeout_seconds <= 3600:
            raise ValueError("OLLAMA_TIMEOUT_SECONDS must be finite, greater than zero, and at most 3600")
        jev_yes_threshold = environment_threshold("JEV_CLASSIFICATION_YES_THRESHOLD", 0.5)
        try:
            classification_taxonomy = load_effective_taxonomy()
        except (ValueError, OSError) as error:
            raise ValueError("classification taxonomy configuration is invalid") from error
        emotion_threshold = classification_taxonomy["emotion_threshold"]
        theme_threshold = classification_taxonomy["theme_threshold"]
        classification_theme_mode = "gated" if classification_taxonomy["themes"]["gated"] else "direct"
        classification_emotion_mode = "gated" if classification_taxonomy["emotions"]["gated"] else "direct"
        maximum_source_bytes = int(os.environ.get("MAXIMUM_SOURCE_BYTES", str(250 << 20)))
        maximum_transcription_source_bytes = int(os.environ.get("MAXIMUM_TRANSCRIPTION_SOURCE_BYTES", str(1 << 30)))
        if maximum_source_bytes < 1 or maximum_transcription_source_bytes < maximum_source_bytes:
            raise ValueError("transcription source limit must be at least the positive source limit")
        openai_endpoint = next((item.endpoint for item in routing.connections.values() if item.protocol == "openai"), "")
        jev_endpoint = next((item.endpoint for item in routing.connections.values() if item.protocol == "jev"), "")
        ollama_endpoint = next((item.endpoint for item in routing.connections.values() if item.protocol == "ollama"), "")
        openai_key = next((item.api_key for item in routing.connections.values() if item.protocol == "openai"), "")
        jev_key = next((item.api_key for item in routing.connections.values() if item.protocol == "jev"), "")
        ollama_key = next((item.api_key for item in routing.connections.values() if item.protocol == "ollama"), "")
        ocr_num_ctx = int(os.environ.get("OCR_OLLAMA_NUM_CTX", "8192"))
        ocr_num_predict = int(os.environ.get("OCR_OLLAMA_NUM_PREDICT", "2048"))
        ocr_window_targets = int(os.environ.get("OCR_WINDOW_TARGETS", "20"))
        ocr_window_context = int(os.environ.get("OCR_WINDOW_CONTEXT", "5"))
        ocr_input_token_budget = int(os.environ.get("OCR_INPUT_TOKEN_BUDGET", "3200"))
        ocr_output_retries = int(os.environ.get("OCR_OUTPUT_RETRIES", "1"))
        if (min(ocr_num_ctx, ocr_num_predict, ocr_window_targets, ocr_input_token_budget) < 1
                or ocr_window_context < 0 or not 0 <= ocr_output_retries <= 3
                or ocr_input_token_budget + ocr_num_predict + OCR_REQUEST_OVERHEAD_TOKENS > ocr_num_ctx):
            raise ValueError("invalid OCR normalization settings or context budget")
        discovery_query_provider = discovery_task.protocol
        discovery_decision_provider = decision_task.protocol
        discovery_query_model = discovery_task.model
        discovery_decision_model = decision_task.model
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
            ollama_endpoint=ollama_endpoint,
            ollama_model=normalization_task.model if normalization_task.protocol == "ollama" else "",
            openai_api_key=openai_key,
            openai_endpoint=openai_endpoint,
            openai_normalization_model=normalization_task.model if normalization_task.protocol == "openai" else "",
            ollama_classification_model=classification_task.model if classification_task.protocol == "ollama" else "",
            ollama_api_key=ollama_key,
            default_normalization_provider=normalization_provider,
            default_classification_provider=classification_provider,
            default_embedding_provider=embedding_provider,
            openai_embedding_model=embedding_task.model if embedding_task.protocol == "openai" else "",
            ollama_embedding_model=embedding_task.model if embedding_task.protocol == "ollama" else "",
            text_segmentation_target_tokens=segmentation_target,
            text_segmentation_overlap=segmentation_overlap,
            ollama_timeout_seconds=ollama_timeout_seconds,
            llm_transcription_suggestions=environment_bool("LLM_TRANSCRIPTION_SUGGESTIONS"),
            jev_api_key=jev_key,
            jev_endpoint=jev_endpoint,
            jev_model=classification_task.model if classification_task.protocol == "jev" else "",
            jev_timeout_seconds=jev_timeout_seconds,
            ollama_classification_num_ctx=ollama_classification_num_ctx,
            jev_classification_yes_threshold=jev_yes_threshold,
            classification_emotion_threshold=emotion_threshold,
            classification_theme_threshold=theme_threshold,
            classification_theme_mode=classification_theme_mode,
            classification_emotion_mode=classification_emotion_mode,
            classification_taxonomy=classification_taxonomy,
            ocr_correction_model=routing.resolve("ocr_correction").model,
            ocr_person_model=routing.resolve("ocr_person_suggestions").model,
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
            model_routing=routing,
        )
