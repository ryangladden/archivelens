"""Strict worker-owned provider routing with stable embedding-space identity."""

from __future__ import annotations

import hashlib
import os
import re
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any
from urllib.parse import urlparse

import yaml

TASKS = (
    "normalization", "classification", "document_embedding", "query_embedding",
    "discovery_interpretation", "discovery_decisions", "ocr_correction", "ocr_person_suggestions",
)
PROVIDER_TYPES = {"ollama", "openai_compatible", "systemone_jev"}
SPACE_ID_PATTERN = re.compile(r"^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,127}$")


class ProviderConfigurationError(ValueError):
    """Configuration is missing, unsafe, or internally incompatible."""


class _UniqueKeyLoader(yaml.SafeLoader):
    pass


def _construct_unique_mapping(loader, node, deep=False):
    mapping = {}
    for key_node, value_node in node.value:
        key = loader.construct_object(key_node, deep=deep)
        try:
            duplicate = key in mapping
        except TypeError as error:
            raise yaml.constructor.ConstructorError("while constructing mapping", node.start_mark,
                "mapping keys must be hashable", key_node.start_mark) from error
        if duplicate:
            raise yaml.constructor.ConstructorError("while constructing mapping", node.start_mark,
                "duplicate mapping key", key_node.start_mark)
        mapping[key] = loader.construct_object(value_node, deep=deep)
    return mapping


_UniqueKeyLoader.add_constructor(yaml.resolver.BaseResolver.DEFAULT_MAPPING_TAG, _construct_unique_mapping)


@dataclass(frozen=True)
class ProviderConnection:
    name: str
    provider_type: str
    endpoint: str = field(repr=False)
    api_key: str = field(default="", repr=False, compare=False)
    ocr_backend: str = "generic"

    @property
    def protocol(self) -> str:
        return {"ollama": "ollama", "openai_compatible": "openai", "systemone_jev": "jev"}[self.provider_type]

@dataclass(frozen=True)
class ProviderTask:
    task: str
    provider_name: str
    provider_type: str
    endpoint: str = field(repr=False)
    model: str
    api_key: str = field(default="", repr=False, compare=False)
    space_id: str = ""
    embedding_space_id: str = ""
    ocr_backend: str = "generic"

    @property
    def protocol(self) -> str:
        return {"ollama": "ollama", "openai_compatible": "openai", "systemone_jev": "jev"}[self.provider_type]


@dataclass(frozen=True)
class ModelRouting:
    connections: dict[str, ProviderConnection]
    assignments: dict[str, tuple[str, str, str]]
    defaults: dict[str, tuple[str, str, str]]
    embedding_space_ids: dict[str, str]
    yaml_authoritative: bool

    def resolve(self, task: str) -> ProviderTask:
        if task not in TASKS:
            raise ProviderConfigurationError("unknown model task")
        assignment = self.assignments.get(task) or self.defaults.get(task)
        if assignment is None:
            raise ProviderConfigurationError(f"no provider is configured for task {task}")
        provider_name, model, space_id = assignment
        provider = self.connections[provider_name]
        return ProviderTask(task, provider.name, provider.provider_type, provider.endpoint, model,
                            provider.api_key, space_id, self.embedding_space_ids.get(task, ""),
                            provider.ocr_backend)


def _endpoint(value: Any, provider_type: str) -> str:
    if not isinstance(value, str) or not value.strip() or value != value.strip():
        raise ProviderConfigurationError("provider endpoint is required")
    parsed = urlparse(value)
    allowed = {"http", "https"} if provider_type == "ollama" else {"https"}
    try:
        port = parsed.port
    except ValueError as error:
        raise ProviderConfigurationError("provider endpoint has an invalid port") from error
    if port == 0:
        raise ProviderConfigurationError("provider endpoint has an invalid port")
    if parsed.scheme not in allowed or not parsed.hostname or parsed.username or parsed.password or parsed.query or parsed.fragment:
        requirement = "HTTPS" if provider_type != "ollama" else "a safe absolute URL"
        raise ProviderConfigurationError(f"provider endpoint must be {requirement} without embedded credentials")
    return value.rstrip("/")


def _load_mapping(path: Path) -> dict[str, Any]:
    try:
        with path.open("r", encoding="utf-8") as source:
            value = yaml.load(source, Loader=_UniqueKeyLoader)
    except (OSError, yaml.YAMLError, TypeError, RecursionError) as error:
        raise ProviderConfigurationError("provider configuration could not be loaded") from error
    if not isinstance(value, dict) or set(value) - {"version", "providers", "defaults", "tasks"}:
        raise ProviderConfigurationError("provider configuration has an invalid root")
    return value


def load_model_routing(path: str | os.PathLike[str]) -> ModelRouting:
    raw = _load_mapping(Path(path))
    if type(raw.get("version")) is not int or raw.get("version") != 1:
        raise ProviderConfigurationError("unsupported provider configuration version")
    provider_values = raw.get("providers")
    if not isinstance(provider_values, dict) or not provider_values:
        raise ProviderConfigurationError("at least one provider must be configured")
    connections: dict[str, ProviderConnection] = {}
    for name, spec in provider_values.items():
        if not isinstance(name, str) or not re.fullmatch(r"[a-zA-Z][a-zA-Z0-9_-]{0,63}", name) or not isinstance(spec, dict):
            raise ProviderConfigurationError("provider entry is invalid")
        if set(spec) - {"type", "endpoint", "api_key_env", "ocr_backend"}:
            raise ProviderConfigurationError("provider entry has unsupported fields")
        kind = spec.get("type")
        if not isinstance(kind, str) or kind not in PROVIDER_TYPES:
            raise ProviderConfigurationError("unsupported provider type")
        endpoint = _endpoint(spec.get("endpoint"), kind)
        ocr_backend = spec.get("ocr_backend", "generic")
        if (not isinstance(ocr_backend, str) or ocr_backend not in {"generic", "llama_cpp"}
                or (ocr_backend != "generic" and kind != "openai_compatible")):
            raise ProviderConfigurationError("OCR backend is unsupported for provider type")
        env_name = spec.get("api_key_env", "")
        if "api_key_env" in spec and (not isinstance(env_name, str) or (env_name and not re.fullmatch(r"[A-Z][A-Z0-9_]{0,127}", env_name))):
            raise ProviderConfigurationError("credential environment variable name is invalid")
        key = os.environ.get(env_name, "").strip() if env_name else ""
        if kind != "ollama" and (not env_name or not key):
            raise ProviderConfigurationError(f"provider {name} is missing its referenced credential")
        connections[name] = ProviderConnection(name, kind, endpoint, key, ocr_backend)

    def parse_assignments(section: str) -> dict[str, tuple[str, str, str]]:
        values = raw.get(section, {})
        if not isinstance(values, dict) or set(values) - set(TASKS):
            raise ProviderConfigurationError(f"{section} contains an unknown task")
        parsed: dict[str, tuple[str, str, str]] = {}
        for task, spec in values.items():
            if not isinstance(spec, dict) or set(spec) - {"provider", "model", "space_id"}:
                raise ProviderConfigurationError(f"{section} entry is invalid")
            name, model, space_id = spec.get("provider"), spec.get("model"), spec.get("space_id", "")
            if not isinstance(name, str) or name not in connections or not isinstance(model, str) or not model.strip() or model != model.strip() or len(model) > 200:
                raise ProviderConfigurationError(f"{section} provider and model are required")
            if task in {"document_embedding", "query_embedding"}:
                if not isinstance(space_id, str) or not SPACE_ID_PATTERN.fullmatch(space_id):
                    raise ProviderConfigurationError("embedding tasks require a valid stable space_id")
            elif space_id:
                raise ProviderConfigurationError("space_id is only valid for embedding tasks")
            parsed[task] = (name, model, space_id)
        return parsed

    defaults = parse_assignments("defaults")
    assignments = parse_assignments("tasks")
    resolved: dict[str, tuple[str, str, str]] = {}
    for task in TASKS:
        entry = assignments.get(task, defaults.get(task))
        if entry is None:
            raise ProviderConfigurationError(f"task {task} needs an explicit assignment or compatible default")
        resolved[task] = entry
    document = resolved["document_embedding"]
    query = resolved["query_embedding"]
    if document != query:
        raise ProviderConfigurationError("document and query embeddings must use the same provider, model, and space_id")
    allowed_task_providers = {
        "normalization": {"ollama", "openai_compatible"},
        "classification": {"ollama", "systemone_jev"},
        "document_embedding": {"ollama", "openai_compatible"},
        "query_embedding": {"ollama", "openai_compatible"},
        "discovery_interpretation": {"ollama", "openai_compatible"},
        "discovery_decisions": {"ollama", "systemone_jev"},
        "ocr_correction": {"ollama", "openai_compatible"},
        "ocr_person_suggestions": {"ollama", "openai_compatible"},
    }
    for task, allowed in allowed_task_providers.items():
        if connections[resolved[task][0]].provider_type not in allowed:
            raise ProviderConfigurationError(f"provider type is not supported for task {task}")
    if (connections[resolved["discovery_interpretation"][0]].protocol,
            connections[resolved["discovery_decisions"][0]].protocol) not in {("openai", "jev"), ("ollama", "ollama")}:
        raise ProviderConfigurationError("unsupported Discovery provider pair")
    if resolved["ocr_correction"][0] != resolved["ocr_person_suggestions"][0]:
        raise ProviderConfigurationError("OCR correction and Person suggestions must share one provider connection")

    identity = document[2]
    return ModelRouting(connections, assignments, defaults,
                        {"document_embedding": identity, "query_embedding": identity}, True)


def legacy_environment_routing(values: dict[str, str]) -> ModelRouting:
    """Adapt existing environment-only deployments without YAML cross-fallback."""
    norm = values.get("DEFAULT_NORMALIZATION_PROVIDER", "ollama").strip().lower()
    classifier = values.get("DEFAULT_CLASSIFICATION_PROVIDER", "ollama").strip().lower()
    embedder = values.get("DEFAULT_EMBEDDING_PROVIDER", "ollama").strip().lower()
    if norm not in {"ollama", "openai"}:
        raise ProviderConfigurationError("DEFAULT_NORMALIZATION_PROVIDER must be ollama or openai")
    if classifier not in {"ollama", "jev"}:
        raise ProviderConfigurationError("DEFAULT_CLASSIFICATION_PROVIDER must be ollama or jev")
    if embedder not in {"ollama", "openai"}:
        raise ProviderConfigurationError("DEFAULT_EMBEDDING_PROVIDER must be ollama or openai")
    ollama = values.get("OLLAMA_ENDPOINT", "").rstrip("/")
    openai_endpoint = _endpoint(values.get("OPENAI_ENDPOINT", "https://api.openai.com/v1"), "openai_compatible")
    jev_endpoint = _endpoint(values.get("JEV_ENDPOINT", values.get("JEV_API_URL", "https://api.typesafe.ai/v1/systemone")), "systemone_jev")
    connections = {
        "legacy_ollama": ProviderConnection("legacy_ollama", "ollama", ollama, values.get("OLLAMA_API_KEY", "").strip()),
        "legacy_openai": ProviderConnection("legacy_openai", "openai_compatible", openai_endpoint, values.get("OPENAI_API_KEY", "").strip()),
        "legacy_jev": ProviderConnection("legacy_jev", "systemone_jev", jev_endpoint, values.get("JEV_API_KEY", "").strip()),
    }
    def choose(name: str, model: str) -> tuple[str, str, str]:
        provider_name = {"ollama": "legacy_ollama", "openai": "legacy_openai", "jev": "legacy_jev"}[name]
        return provider_name, model.strip(), ""
    discovery_provider = values.get("DISCOVERY_QUERY_PROVIDER", "openai").strip().lower()
    decision_provider = values.get("DISCOVERY_DECISION_PROVIDER", "jev").strip().lower()
    if (discovery_provider, decision_provider) not in {("openai", "jev"), ("ollama", "ollama")}:
        raise ProviderConfigurationError("unsupported Discovery provider pair")
    discovery_model = values.get("DISCOVERY_QUERY_MODEL", "gpt-6-luna" if discovery_provider == "openai" else "qwen3.5:9b").strip()
    decision_model = values.get("DISCOVERY_DECISION_MODEL", "jev-latest" if decision_provider == "jev" else "nimble-32k").strip()
    ollama_embedding_model = values.get("OLLAMA_EMBEDDING_MODEL", "bge-m3").strip()
    openai_embedding_model = values.get("OPENAI_EMBEDDING_MODEL", "text-embedding-3-small").strip()
    embedding_assignment = choose(embedder, ollama_embedding_model if embedder == "ollama" else openai_embedding_model)
    assignments = {
        "normalization": choose(norm, values.get("OPENAI_NORMALIZATION_MODEL", "gpt-6-luna") if norm == "openai" else values.get("OLLAMA_NORMALIZATION_MODEL", values.get("OLLAMA_MODEL", "qwen3:4b"))),
        "classification": choose(classifier, values.get("JEV_CLASSIFICATION_MODEL", values.get("JEV_MODEL", "jev-latest")) if classifier == "jev" else values.get("OLLAMA_CLASSIFICATION_MODEL", "nimble")),
        "document_embedding": embedding_assignment,
        "query_embedding": embedding_assignment,
        "discovery_interpretation": choose(discovery_provider, discovery_model),
        "discovery_decisions": choose(decision_provider, decision_model),
        "ocr_correction": ("legacy_ollama", values.get("OCR_CORRECTION_MODEL", "qwen3.5:9b").strip() or "qwen3.5:9b", ""),
        "ocr_person_suggestions": ("legacy_ollama", values.get("OCR_PERSON_MODEL", "qwen3.5:9b").strip() or "qwen3.5:9b", ""),
    }
    # Legacy mode lacks operator-declared identity; retain a deterministic, non-secret profile.
    item = assignments["document_embedding"]
    identity = "legacy-v1-" + hashlib.md5((connections[item[0]].protocol + ":" + item[1]).encode(), usedforsecurity=False).hexdigest()[:24]
    return ModelRouting(connections, assignments, {}, {"document_embedding": identity, "query_embedding": identity}, False)
