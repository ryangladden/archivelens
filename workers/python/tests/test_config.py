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
        "JEV_CLASSIFICATION_MODEL", "JEV_MODEL", "TEXT_SEGMENTATION_TARGET_TOKENS",
        "TEXT_SEGMENTATION_OVERLAP", "OLLAMA_CLASSIFICATION_YES_THRESHOLD", "OLLAMA_CLASSIFICATION_NUM_CTX", "JEV_CLASSIFICATION_YES_THRESHOLD",
        "LLM_TRANSCRIPTION_SUGGESTIONS", "MAXIMUM_SOURCE_BYTES", "MAXIMUM_TRANSCRIPTION_SOURCE_BYTES",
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
    assert settings.ollama_classification_yes_threshold == 0.6
    assert settings.ollama_classification_num_ctx == 32768
    assert settings.jev_classification_yes_threshold == 0.5
    assert settings.text_segmentation_target_tokens == 375
    assert settings.text_segmentation_overlap == 100
    assert settings.maximum_source_bytes == 250 << 20
    assert settings.maximum_transcription_source_bytes == 1 << 30


def test_deployment_provider_overrides_and_jev_endpoint_precedence(monkeypatch):
    environment(monkeypatch, DEFAULT_NORMALIZATION_PROVIDER="openai", DEFAULT_CLASSIFICATION_PROVIDER="jev",
        OPENAI_API_KEY="openai-secret", OPENAI_ENDPOINT="https://openai.example/v1",
        OPENAI_NORMALIZATION_MODEL="custom-normalizer", JEV_API_KEY="jev-secret",
        JEV_ENDPOINT="https://jev.example/v1/systemone", JEV_API_URL="https://old.example/jev",
        TEXT_SEGMENTATION_TARGET_TOKENS="900", TEXT_SEGMENTATION_OVERLAP="180",
        OLLAMA_CLASSIFICATION_YES_THRESHOLD="0.65", OLLAMA_CLASSIFICATION_NUM_CTX="16384",
        JEV_CLASSIFICATION_YES_THRESHOLD="0.55")
    settings = Settings.from_environment()
    assert settings.default_normalization_provider == "openai"
    assert settings.default_classification_provider == "jev"
    assert settings.openai_endpoint == "https://openai.example/v1"
    assert settings.openai_normalization_model == "custom-normalizer"
    assert settings.jev_endpoint == "https://jev.example/v1/systemone"
    assert settings.text_segmentation_target_tokens == 900
    assert settings.text_segmentation_overlap == 180
    assert settings.ollama_classification_yes_threshold == 0.65
    assert settings.ollama_classification_num_ctx == 16384
    assert settings.jev_classification_yes_threshold == 0.55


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


def test_invalid_provider_and_segmentation_values_rejected(monkeypatch):
    environment(monkeypatch, DEFAULT_NORMALIZATION_PROVIDER="unknown")
    with pytest.raises(ValueError, match="DEFAULT_NORMALIZATION_PROVIDER"):
        Settings.from_environment()
    environment(monkeypatch, TEXT_SEGMENTATION_TARGET_TOKENS="250", TEXT_SEGMENTATION_OVERLAP="250")
    with pytest.raises(ValueError, match="overlap"):
        Settings.from_environment()
