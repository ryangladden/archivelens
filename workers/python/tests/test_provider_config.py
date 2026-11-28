from __future__ import annotations

from pathlib import Path

import pytest

from archive_worker.config import Settings
from archive_worker.provider_config import (
    ProviderConfigurationError,
    load_model_routing,
)

CONFIG = """\
version: 1
providers:
  local:
    type: ollama
    endpoint: http://ollama.internal:11434
  hosted:
    type: openai_compatible
    endpoint: https://models.example/v1
    api_key_env: HOSTED_KEY
  jev:
    type: systemone_jev
    endpoint: https://jev.example/v1/systemone
    api_key_env: JEV_KEY
tasks:
  normalization: {provider: local, model: qwen-normalizer}
  classification: {provider: local, model: nimble}
  document_embedding: {provider: local, model: embed-v2, space_id: archive-embed-v2}
  query_embedding: {provider: local, model: embed-v2, space_id: archive-embed-v2}
  discovery_interpretation: {provider: hosted, model: interpreter}
  discovery_decisions: {provider: jev, model: jev-latest}
  ocr_correction: {provider: local, model: ocr-correction}
  ocr_person_suggestions: {provider: local, model: ocr-person}
"""


def write_config(tmp_path, content=CONFIG):
    path = tmp_path / "providers.yaml"
    path.write_text(content, encoding="utf-8")
    return path


def test_checked_in_example_provider_yaml_is_loadable(monkeypatch):
    monkeypatch.setenv("HOSTED_OPENAI_API_KEY", "hosted-secret")
    monkeypatch.setenv("JEV_API_KEY", "jev-secret")
    example = Path(__file__).resolve().parents[1] / "model-providers.example.yaml"
    routing = load_model_routing(example)
    assert routing.resolve("document_embedding").embedding_space_id == "archive-bge-m3-v1"


def test_yaml_routing_is_authoritative_and_secrets_are_hidden(monkeypatch, tmp_path):
    monkeypatch.setenv("HOSTED_KEY", "hosted-secret")
    monkeypatch.setenv("JEV_KEY", "jev-secret")
    monkeypatch.setenv("OPENAI_API_KEY", "ignored-legacy-key")
    monkeypatch.setenv("OLLAMA_ENDPOINT", "http://ignored-legacy-ollama")
    path = write_config(tmp_path)

    routing = load_model_routing(path)
    document = routing.resolve("document_embedding")
    query = routing.resolve("query_embedding")
    hosted = routing.resolve("discovery_interpretation")
    assert routing.yaml_authoritative
    assert (document.provider_name, document.model, document.space_id) == ("local", "embed-v2", "archive-embed-v2")
    assert document.embedding_space_id == query.embedding_space_id == "archive-embed-v2"
    assert (hosted.endpoint, hosted.model, hosted.api_key) == ("https://models.example/v1", "interpreter", "hosted-secret")
    assert "hosted-secret" not in repr(hosted)
    assert "jev-secret" not in repr(routing.connections)
    assert routing.resolve("ocr_correction").model == "ocr-correction"
    assert routing.resolve("ocr_person_suggestions").model == "ocr-person"
    classification = routing.resolve("classification")
    assert classification.model == "nimble"
    assert not hasattr(classification, "threshold")
    assert not hasattr(classification, "theme_mode")


def test_yaml_settings_ignore_legacy_provider_environment(monkeypatch, tmp_path):
    monkeypatch.setenv("INTERNAL_SERVICE_TOKEN", "internal")
    monkeypatch.setenv("WORKER_MODEL_CONFIG_PATH", str(write_config(tmp_path)))
    monkeypatch.setenv("HOSTED_KEY", "hosted-secret")
    monkeypatch.setenv("JEV_KEY", "jev-secret")
    monkeypatch.setenv("DEFAULT_NORMALIZATION_PROVIDER", "unknown")
    monkeypatch.setenv("OPENAI_ENDPOINT", "http://not-https.example/v1")
    monkeypatch.setenv("JEV_CLASSIFICATION_YES_THRESHOLD", "0.8")

    settings = Settings.from_environment()
    assert settings.model_routing.yaml_authoritative
    assert settings.resolve_task("normalization").model == "qwen-normalizer"
    assert settings.resolve_task("discovery_interpretation").model == "interpreter"
    assert settings.openai_api_key == "hosted-secret"
    assert "hosted-secret" not in repr(settings)
    assert "models.example" not in repr(settings)
    assert settings.ollama_endpoint == "http://ollama.internal:11434"
    assert settings.classification_emotion_threshold == 0.5
    assert settings.classification_theme_threshold == 0.5
    assert settings.classification_theme_mode == "direct"
    assert settings.classification_emotion_mode == "gated"


def test_yaml_provider_routing_rejects_taxonomy_policy_fields(monkeypatch, tmp_path):
    monkeypatch.setenv("HOSTED_KEY", "hosted-secret")
    monkeypatch.setenv("JEV_KEY", "jev-secret")
    for suffix in (
        ", threshold: {emotion: 0.63, theme: 0.42}",
        ", theme_mode: gated",
        ", emotion_mode: direct",
    ):
        config = CONFIG.replace(
            "classification: {provider: local, model: nimble}",
            "classification: {provider: local, model: nimble" + suffix + "}",
        )
        with pytest.raises(ProviderConfigurationError, match="entry is invalid"):
            load_model_routing(write_config(tmp_path, config))


def test_task_defaults_resolve_and_explicit_assignments_override(monkeypatch, tmp_path):
    monkeypatch.setenv("HOSTED_KEY", "hosted-secret")
    monkeypatch.setenv("JEV_KEY", "jev-secret")
    defaults = CONFIG.replace("tasks:\n", "defaults:\n", 1)
    routing = load_model_routing(write_config(tmp_path, defaults))
    assert routing.resolve("normalization").model == "qwen-normalizer"

    overridden = defaults + "\ntasks:\n  normalization: {provider: local, model: explicit-normalizer}\n"
    routing = load_model_routing(write_config(tmp_path, overridden))
    assert routing.resolve("normalization").model == "explicit-normalizer"
    assert routing.resolve("classification").model == "nimble"


def test_yaml_credential_reference_never_falls_back_to_legacy_key(monkeypatch, tmp_path):
    monkeypatch.delenv("HOSTED_KEY", raising=False)
    monkeypatch.setenv("OPENAI_API_KEY", "must-not-be-used")
    monkeypatch.setenv("JEV_KEY", "jev-secret")
    with pytest.raises(ProviderConfigurationError, match="referenced credential"):
        load_model_routing(write_config(tmp_path))


def test_embedding_assignments_must_share_exact_space_profile(monkeypatch, tmp_path):
    monkeypatch.setenv("HOSTED_KEY", "hosted-secret")
    monkeypatch.setenv("JEV_KEY", "jev-secret")
    incompatible = CONFIG.replace("space_id: archive-embed-v2}\n  discovery_interpretation", "space_id: archive-embed-v3}\n  discovery_interpretation")
    with pytest.raises(ProviderConfigurationError, match="same provider, model, and space_id"):
        load_model_routing(write_config(tmp_path, incompatible))


def test_yaml_rejects_duplicate_keys(monkeypatch, tmp_path):
    duplicate = CONFIG.replace("    type: ollama\n", "    type: ollama\n    type: systemone_jev\n", 1)
    with pytest.raises(ProviderConfigurationError, match="could not be loaded"):
        load_model_routing(write_config(tmp_path, duplicate))


def test_yaml_rejects_missing_task_and_unsupported_provider_pair(monkeypatch, tmp_path):
    monkeypatch.setenv("HOSTED_KEY", "hosted-secret")
    monkeypatch.setenv("JEV_KEY", "jev-secret")
    missing = CONFIG.replace("  classification: {provider: local, model: nimble}\n", "")
    with pytest.raises(ProviderConfigurationError, match="task classification"):
        load_model_routing(write_config(tmp_path, missing))
    unsupported = CONFIG.replace("provider: hosted, model: interpreter", "provider: local, model: interpreter")
    with pytest.raises(ProviderConfigurationError, match="Discovery provider pair"):
        load_model_routing(write_config(tmp_path, unsupported))


def test_yaml_ocr_backend_is_explicit_and_resolved_for_openai_tasks(monkeypatch, tmp_path):
    monkeypatch.setenv("HOSTED_KEY", "hosted-secret")
    monkeypatch.setenv("JEV_KEY", "jev-secret")
    llama = CONFIG.replace("    api_key_env: HOSTED_KEY", "    api_key_env: HOSTED_KEY\n    ocr_backend: llama_cpp")
    llama = llama.replace("ocr_correction: {provider: local", "ocr_correction: {provider: hosted")
    llama = llama.replace("ocr_person_suggestions: {provider: local", "ocr_person_suggestions: {provider: hosted")
    task = load_model_routing(write_config(tmp_path, llama)).resolve("ocr_correction")
    assert task.ocr_backend == "llama_cpp"


def test_non_llama_openai_provider_uses_generic_ocr_backend(monkeypatch, tmp_path):
    monkeypatch.setenv("HOSTED_KEY", "hosted-secret")
    monkeypatch.setenv("JEV_KEY", "jev-secret")
    generic = CONFIG.replace("ocr_correction: {provider: local", "ocr_correction: {provider: hosted")
    generic = generic.replace("ocr_person_suggestions: {provider: local", "ocr_person_suggestions: {provider: hosted")
    task = load_model_routing(write_config(tmp_path, generic)).resolve("ocr_correction")
    assert task.ocr_backend == "generic"


def test_ollama_rejects_llama_cpp_backend_marker(monkeypatch, tmp_path):
    invalid = CONFIG.replace("    type: ollama\n", "    type: ollama\n    ocr_backend: llama_cpp\n", 1)
    with pytest.raises(ProviderConfigurationError, match="OCR backend"):
        load_model_routing(write_config(tmp_path, invalid))


def test_yaml_ocr_tasks_accept_openai_compatible_provider_when_sharing_connection(monkeypatch, tmp_path):
    monkeypatch.setenv("HOSTED_KEY", "hosted-secret")
    monkeypatch.setenv("JEV_KEY", "jev-secret")
    remote = CONFIG.replace("ocr_correction: {provider: local", "ocr_correction: {provider: hosted")
    remote = remote.replace("ocr_person_suggestions: {provider: local", "ocr_person_suggestions: {provider: hosted")
    routing = load_model_routing(write_config(tmp_path, remote))
    correction = routing.resolve("ocr_correction")
    people = routing.resolve("ocr_person_suggestions")
    assert correction.provider_name == people.provider_name == "hosted"
    assert correction.protocol == people.protocol == "openai"


def test_yaml_ocr_tasks_reject_systemone_provider(monkeypatch, tmp_path):
    monkeypatch.setenv("HOSTED_KEY", "hosted-secret")
    monkeypatch.setenv("JEV_KEY", "jev-secret")
    invalid = CONFIG.replace("ocr_correction: {provider: local", "ocr_correction: {provider: jev")
    invalid = invalid.replace("ocr_person_suggestions: {provider: local", "ocr_person_suggestions: {provider: jev")
    with pytest.raises(ProviderConfigurationError, match="not supported for task ocr_correction"):
        load_model_routing(write_config(tmp_path, invalid))


def test_yaml_ocr_tasks_must_share_one_provider_connection(monkeypatch, tmp_path):
    monkeypatch.setenv("HOSTED_KEY", "hosted-secret")
    monkeypatch.setenv("JEV_KEY", "jev-secret")
    invalid = CONFIG.replace("ocr_person_suggestions: {provider: local", "ocr_person_suggestions: {provider: hosted")
    with pytest.raises(ProviderConfigurationError, match="share one provider connection"):
        load_model_routing(write_config(tmp_path, invalid))


def test_embedding_space_id_is_operator_managed_and_independent_of_credentials(monkeypatch, tmp_path):
    monkeypatch.setenv("HOSTED_KEY", "first-key")
    monkeypatch.setenv("JEV_KEY", "jev-secret")
    path = write_config(tmp_path)
    first = load_model_routing(path).resolve("query_embedding").embedding_space_id
    monkeypatch.setenv("HOSTED_KEY", "rotated-key")
    second = load_model_routing(path).resolve("query_embedding").embedding_space_id
    assert first == second == "archive-embed-v2"
