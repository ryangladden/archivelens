import pytest

from archive_worker.config import Settings


def environment(monkeypatch, **values):
    defaults = {
        "INTERNAL_SERVICE_TOKEN": "internal-test",
        "WORKER_SERVICE_TOKEN": "worker-test",
    }
    for key in (
        "OLLAMA_ENDPOINT", "OLLAMA_API_KEY", "OLLAMA_NORMALIZATION_MODEL", "OLLAMA_CLASSIFICATION_MODEL",
        "OLLAMA_EMBEDDING_MODEL", "OPENAI_API_KEY", "OPENAI_ENDPOINT", "OPENAI_NORMALIZATION_MODEL",
        "OPENAI_EMBEDDING_MODEL", "DEFAULT_NORMALIZATION_PROVIDER", "DEFAULT_CLASSIFICATION_PROVIDER",
        "DEFAULT_EMBEDDING_PROVIDER", "JEV_API_KEY", "JEV_ENDPOINT", "JEV_API_URL",
        "JEV_CLASSIFICATION_MODEL", "JEV_MODEL", "JEV_TIMEOUT_SECONDS", "OLLAMA_TIMEOUT_SECONDS", "TEXT_SEGMENTATION_TARGET_TOKENS",
        "TEXT_SEGMENTATION_OVERLAP", "OLLAMA_CLASSIFICATION_NUM_CTX", "JEV_CLASSIFICATION_YES_THRESHOLD",
        "LLM_TRANSCRIPTION_SUGGESTIONS", "MAXIMUM_SOURCE_BYTES", "MAXIMUM_TRANSCRIPTION_SOURCE_BYTES",
        "OCR_OLLAMA_NUM_CTX", "OCR_OLLAMA_NUM_PREDICT", "OCR_INPUT_TOKEN_BUDGET", "OCR_THINKING_ENABLED",
        "OCR_CORRECTION_MODEL", "OCR_PERSON_MODEL", "OCR_WINDOW_TARGETS", "OCR_WINDOW_CONTEXT", "OCR_OUTPUT_RETRIES",
        "DISCOVERY_QUERY_PROVIDER", "DISCOVERY_QUERY_MODEL", "DISCOVERY_DECISION_PROVIDER", "DISCOVERY_DECISION_MODEL",
        "WORKER_MODEL_CONFIG_PATH", "HOSTED_OPENAI_API_KEY",
    ):
        monkeypatch.delenv(key, raising=False)
    for key, value in {**defaults, **values}.items():
        monkeypatch.setenv(key, value)


def test_deployment_provider_defaults_are_ollama(monkeypatch):
    environment(monkeypatch)
    settings = Settings.from_environment()
    assert settings.default_normalization_provider == "ollama"
    assert settings.default_classification_provider == "ollama"
    assert settings.default_embedding_provider == "ollama"
    assert settings.ollama_model == "qwen3:4b"
    assert settings.ollama_classification_model == "nimble"
    assert settings.ollama_embedding_model == "bge-m3"
    assert settings.ollama_api_key == ""
    assert settings.ollama_classification_num_ctx == 32768
    assert settings.jev_classification_yes_threshold == 0.5
    assert settings.classification_emotion_threshold == 0.5
    assert settings.classification_theme_threshold == 0.5
    assert settings.jev_timeout_seconds == 120
    assert settings.text_segmentation_target_tokens == 375
    assert settings.text_segmentation_overlap == 100
    assert settings.maximum_source_bytes == 250 << 20
    assert settings.maximum_transcription_source_bytes == 1 << 30
    assert settings.ocr_correction_model == settings.ocr_person_model == "qwen3.5:9b"
    assert (settings.discovery_query_provider, settings.discovery_query_model) == ("openai", "gpt-6-luna")
    assert (settings.discovery_decision_provider, settings.discovery_decision_model) == ("jev", "jev-latest")
    assert (settings.ocr_num_ctx, settings.ocr_num_predict, settings.ocr_window_targets, settings.ocr_window_context, settings.ocr_input_token_budget) == (8192, 2048, 20, 5, 3200)
    assert all(settings.resolve_task(task).reasoning_level == "none" for task in (
        "normalization", "discovery_interpretation", "ocr_correction", "ocr_person_suggestions"))


def test_deployment_provider_overrides_and_jev_endpoint_precedence(monkeypatch):
    environment(monkeypatch, DEFAULT_NORMALIZATION_PROVIDER="openai", DEFAULT_CLASSIFICATION_PROVIDER="jev",
        OPENAI_API_KEY="openai-secret", OPENAI_ENDPOINT="https://openai.example/v1",
        OPENAI_NORMALIZATION_MODEL="custom-normalizer", JEV_API_KEY="jev-secret",
        JEV_ENDPOINT="https://jev.example/v1/systemone", JEV_API_URL="https://old.example/jev",
        TEXT_SEGMENTATION_TARGET_TOKENS="900", TEXT_SEGMENTATION_OVERLAP="180",
        OLLAMA_CLASSIFICATION_NUM_CTX="16384",
        JEV_CLASSIFICATION_YES_THRESHOLD="0.55")
    settings = Settings.from_environment()
    assert settings.default_normalization_provider == "openai"
    assert settings.default_classification_provider == "jev"
    assert settings.openai_endpoint == "https://openai.example/v1"
    assert settings.openai_normalization_model == "custom-normalizer"
    assert settings.jev_endpoint == "https://jev.example/v1/systemone"
    assert settings.text_segmentation_target_tokens == 900
    assert settings.text_segmentation_overlap == 180
    assert settings.ollama_classification_num_ctx == 16384
    assert settings.jev_classification_yes_threshold == 0.55
    # The Discovery decision-gate threshold does not configure the shared taxonomy.
    assert settings.classification_emotion_threshold == 0.5
    assert settings.classification_theme_threshold == 0.5


def test_legacy_provider_timeouts_are_configurable_and_must_be_positive_finite(monkeypatch):
    environment(monkeypatch)
    settings = Settings.from_environment()
    assert settings.jev_timeout_seconds == 120
    assert settings.resolve_task("normalization").timeout_seconds == 300
    assert settings.resolve_task("discovery_decisions").timeout_seconds == 120

    environment(monkeypatch, DEFAULT_CLASSIFICATION_PROVIDER="jev", OLLAMA_TIMEOUT_SECONDS="45",
                 JEV_TIMEOUT_SECONDS="90")
    settings = Settings.from_environment()
    assert settings.resolve_task("normalization").timeout_seconds == 45
    assert settings.resolve_task("classification").timeout_seconds == 90
    assert settings.resolve_task("discovery_decisions").timeout_seconds == 90

    for key in ("JEV_TIMEOUT_SECONDS", "OLLAMA_TIMEOUT_SECONDS"):
        for value in ("0", "-1", "nan", "inf", "3601"):
            environment(monkeypatch, **{key: value})
            with pytest.raises(ValueError, match=key):
                Settings.from_environment()


def test_discovery_provider_pairs_fail_closed(monkeypatch):
    environment(monkeypatch, DISCOVERY_QUERY_PROVIDER="openai", DISCOVERY_DECISION_PROVIDER="ollama")
    with pytest.raises(ValueError, match="Discovery provider pair"):
        Settings.from_environment()
    environment(monkeypatch, DISCOVERY_QUERY_PROVIDER="ollama", DISCOVERY_DECISION_PROVIDER="ollama")
    settings = Settings.from_environment()
    assert (settings.discovery_query_model, settings.discovery_decision_model) == ("qwen3.5:9b", "nimble-32k")


def test_discovery_models_must_be_named(monkeypatch):
    environment(monkeypatch, DISCOVERY_QUERY_MODEL="  ")
    with pytest.raises(ValueError, match="Discovery model names"):
        Settings.from_environment()
    environment(monkeypatch, DISCOVERY_DECISION_MODEL="  ")
    with pytest.raises(ValueError, match="Discovery model names"):
        Settings.from_environment()


def test_openai_and_jev_custom_endpoints_require_https(monkeypatch):
    environment(monkeypatch, OPENAI_ENDPOINT="http://openai.example/v1")
    with pytest.raises(ValueError, match="HTTPS"):
        Settings.from_environment()
    environment(monkeypatch, JEV_ENDPOINT="http://jev.example/v1/systemone")
    with pytest.raises(ValueError, match="HTTPS"):
        Settings.from_environment()


def test_transcription_source_limit_must_cover_the_positive_source_limit(monkeypatch):
    environment(monkeypatch, MAXIMUM_SOURCE_BYTES="100", MAXIMUM_TRANSCRIPTION_SOURCE_BYTES="99")
    with pytest.raises(ValueError, match="source limit"):
        Settings.from_environment()


def test_ocr_models_can_be_configured_independently(monkeypatch):
    environment(monkeypatch, OCR_CORRECTION_MODEL="correction:latest", OCR_PERSON_MODEL="mentions:latest")
    settings = Settings.from_environment()
    assert settings.ocr_correction_model == "correction:latest"
    assert settings.ocr_person_model == "mentions:latest"
    assert settings.ollama_model == "qwen3:4b"


def test_discovery_parser_model_can_be_configured_independently(monkeypatch):
    environment(monkeypatch, DISCOVERY_QUERY_MODEL="query:latest")
    settings = Settings.from_environment()
    assert settings.discovery_query_model == "query:latest"
    assert settings.ocr_person_model == "qwen3.5:9b"


def test_legacy_ocr_thinking_flag_does_not_override_task_defaults(monkeypatch):
    environment(monkeypatch, OCR_THINKING_ENABLED="true")
    settings = Settings.from_environment()
    assert settings.resolve_task("ocr_correction").reasoning_level == "none"
    assert settings.resolve_task("ocr_person_suggestions").reasoning_level == "none"


def test_ocr_context_budget_accepts_exact_reservation_and_rejects_one_over(monkeypatch):
    environment(monkeypatch, OCR_OLLAMA_NUM_CTX="8192", OCR_OLLAMA_NUM_PREDICT="2048",
                OCR_INPUT_TOKEN_BUDGET="4864")
    assert Settings.from_environment().ocr_input_token_budget == 4864
    environment(monkeypatch, OCR_OLLAMA_NUM_CTX="8192", OCR_OLLAMA_NUM_PREDICT="2048",
                OCR_INPUT_TOKEN_BUDGET="4865")
    with pytest.raises(ValueError, match="context budget"):
        Settings.from_environment()


def test_ocr_context_reserves_room_for_structured_output(monkeypatch):
    environment(monkeypatch, OCR_OLLAMA_NUM_CTX="2048", OCR_OLLAMA_NUM_PREDICT="1024", OCR_INPUT_TOKEN_BUDGET="1200")
    with pytest.raises(ValueError, match="context budget"):
        Settings.from_environment()


def test_invalid_provider_and_segmentation_values_rejected(monkeypatch):
    environment(monkeypatch, DEFAULT_NORMALIZATION_PROVIDER="unknown")
    with pytest.raises(ValueError, match="DEFAULT_NORMALIZATION_PROVIDER"):
        Settings.from_environment()
    environment(monkeypatch, TEXT_SEGMENTATION_TARGET_TOKENS="250", TEXT_SEGMENTATION_OVERLAP="250")
    with pytest.raises(ValueError, match="overlap"):
        Settings.from_environment()
