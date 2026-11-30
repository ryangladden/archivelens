"""Validated, deployment-wide non-secret classification taxonomy configuration."""

from __future__ import annotations

import hashlib
import json
import os
import re
from pathlib import Path
from typing import Any

import yaml

TAXONOMY_DIR = Path(__file__).parent / "taxonomies"
MAX_CONFIG_BYTES = 256 * 1024
MAX_CRITERIA_CHARS = 640
MAX_EMOTION_LABELS = 64
MAX_THEME_LABELS = 160
KEY_RE = re.compile(r"^[a-z][a-z0-9_]{0,63}$")


class TaxonomyConfigurationError(ValueError):
    """The shared effective taxonomy is malformed or exceeds its bounds."""


class _UniqueSafeLoader(yaml.SafeLoader):
    pass


def _unique_mapping(loader: yaml.SafeLoader, node: yaml.MappingNode, deep: bool = False) -> dict:
    mapping = {}
    for key_node, value_node in node.value:
        key = loader.construct_object(key_node, deep=deep)
        if not isinstance(key, str) or key in mapping:
            raise TaxonomyConfigurationError("classification taxonomy contains duplicate or invalid keys")
        mapping[key] = loader.construct_object(value_node, deep=deep)
    return mapping


_UniqueSafeLoader.add_constructor(yaml.resolver.BaseResolver.DEFAULT_MAPPING_TAG, _unique_mapping)


def _load_file(path: str | os.PathLike[str] | None) -> dict[str, Any]:
    selected = str(path or os.environ.get("CLASSIFICATION_TAXONOMY_CONFIG_PATH", "")).strip()
    if selected:
        file = Path(selected)
    else:
        packaged = Path("/etc/archivelens/classification-taxonomy.yaml")
        if packaged.is_file():
            file = packaged
        else:
            parents = Path(__file__).resolve().parents
            repository_example = parents[3] / "config/classification-taxonomy.example.yaml" if len(parents) > 3 else None
            file = repository_example if repository_example is not None and repository_example.is_file() else None
            if file is None:
                return {"version": 1, "classification": {}}
    try:
        raw = file.read_bytes()
        if not 1 <= len(raw) <= MAX_CONFIG_BYTES:
            raise TaxonomyConfigurationError("classification taxonomy configuration exceeds its size limit")
        value = yaml.load(raw, Loader=_UniqueSafeLoader)
    except TaxonomyConfigurationError:
        raise
    except (OSError, UnicodeError, yaml.YAMLError, RecursionError) as error:
        raise TaxonomyConfigurationError("classification taxonomy configuration could not be loaded") from error
    if not isinstance(value, dict) or set(value) != {"version", "classification"} or type(value["version"]) is not int or value["version"] != 1 or not isinstance(value["classification"], dict):
        raise TaxonomyConfigurationError("classification taxonomy configuration has an invalid root")
    return value


def _criteria(classification: str, query: str, *, builtin: bool, override: Any) -> tuple[str, str]:
    if override is None:
        if not builtin:
            raise TaxonomyConfigurationError("new tags require classification and query criteria")
        return classification, query
    if not isinstance(override, dict) or set(override) - {"classification", "query"}:
        raise TaxonomyConfigurationError("tag criteria has unsupported fields")
    c = override.get("classification", classification if builtin else "")
    q = override.get("query", query if builtin else "")
    if not isinstance(c, str) or not isinstance(q, str) or not c.strip() or not q.strip():
        raise TaxonomyConfigurationError("tag criteria must contain non-empty classification and query text")
    if len(c) > MAX_CRITERIA_CHARS or len(q) > MAX_CRITERIA_CHARS or any(ord(ch) < 32 for ch in c + q):
        raise TaxonomyConfigurationError("tag criteria exceeds its size or character limit")
    return c, q


def _tag(key: str, classification: str, query: str, threshold: float, parents: list[str] | None = None,
         requires_all: bool = False) -> dict[str, Any]:
    return {"key": key, "classification": classification, "query": query, "threshold": threshold,
            "parents": sorted(parents or []), "requires_all": requires_all}


def _canonical_threshold(value: float) -> str:
    legacy = f"{value:.6f}"
    if float(legacy) == value:
        return legacy
    return repr(value)


def _parse_threshold(value: Any, fallback: float) -> float:
    if value is None:
        return fallback
    if isinstance(value, bool) or not isinstance(value, (int, float)) or not 0 <= value <= 1:
        raise TaxonomyConfigurationError("classification thresholds must be finite numbers between 0 and 1")
    return float(value)


def _overlay_tag(key: str, default: dict[str, Any] | None, raw: Any, global_threshold: float) -> dict[str, Any]:
    if not KEY_RE.fullmatch(key) or not isinstance(raw, dict) or set(raw) - {"criteria", "threshold", "inherit_secondary", "secondary_tags"}:
        raise TaxonomyConfigurationError("classification tag entry is invalid")
    if "inherit_secondary" in raw and type(raw["inherit_secondary"]) is not bool:
        raise TaxonomyConfigurationError("inherit_secondary must be a boolean")
    if "secondary_tags" in raw and not isinstance(raw["secondary_tags"], dict):
        raise TaxonomyConfigurationError("secondary_tags must be a mapping")
    fallback = default or _tag(key, "", "", global_threshold)
    c, q = _criteria(fallback["classification"], fallback["query"], builtin=default is not None, override=raw.get("criteria"))
    return _tag(key, c, q, _parse_threshold(raw.get("threshold"), global_threshold if default is None else fallback["threshold"]),
                list(fallback["parents"]), fallback["requires_all"])


def load_effective_taxonomy(path: str | os.PathLike[str] | None = None) -> dict[str, Any]:
    raw = _load_file(path)
    section = raw.get("classification", {})
    if set(section) - {"thresholds", "emotions", "themes"}:
        raise TaxonomyConfigurationError("classification section has unsupported fields")
    thresholds = section.get("thresholds", {})
    if not isinstance(thresholds, dict) or set(thresholds) - {"emotion", "theme"}:
        raise TaxonomyConfigurationError("classification thresholds are invalid")
    emotion_threshold = _parse_threshold(thresholds.get("emotion"), 0.5)
    theme_threshold = _parse_threshold(thresholds.get("theme"), 0.5)
    emotions_cfg = section.get("emotions", {})
    themes_cfg = section.get("themes", {})
    for cfg in (emotions_cfg, themes_cfg):
        if not isinstance(cfg, dict) or set(cfg) - {"include_defaults", "gated", "tags"}:
            raise TaxonomyConfigurationError("classification category configuration is invalid")
        if "include_defaults" in cfg and type(cfg["include_defaults"]) is not bool or "gated" in cfg and type(cfg["gated"]) is not bool:
            raise TaxonomyConfigurationError("include_defaults and gated must be booleans")
        if "tags" in cfg and not isinstance(cfg["tags"], dict):
            raise TaxonomyConfigurationError("tags must be a mapping")

    emotion_file = json.loads((TAXONOMY_DIR / "emotions-v2.json").read_text(encoding="utf-8"))
    themes_v2 = json.loads((TAXONOMY_DIR / "themes-v2.json").read_text(encoding="utf-8"))
    themes_v3 = json.loads((TAXONOMY_DIR / "themes-v3.json").read_text(encoding="utf-8"))
    if emotion_file.get("version") != "emotions-v2" or themes_v2.get("version") != "themes-v2" or themes_v3.get("version") != "themes-v3" or themes_v3.get("extends") != "themes-v2":
        raise TaxonomyConfigurationError("built-in taxonomy version is invalid")

    default_bases = {}
    for key, desc in emotion_file["base_emotions"].items():
        q = f"The user seeks documents where the author's expressed emotional tone substantially conveys {key}: {desc} This concerns the author's voice, not the user's mood or a topic merely mentioned."
        default_bases[key] = _tag(key, desc, q, emotion_threshold)
    default_secondary = {}
    for key, item in emotion_file["nuanced_emotions"].items():
        desc = item["description"]
        q = f"The user seeks documents whose author's expressed emotional tone substantially conveys {key}: {desc} This concerns the author's voice, not a subject merely mentioned."
        default_secondary[key] = _tag(key, desc, q, emotion_threshold, item.get("base", []), item.get("requires_all_base", False))
    default_themes = {}
    all_theme_groups = {name: dict(labels) for name, labels in themes_v2["theme_groups"].items()}
    for name, labels in themes_v3["theme_groups"].items():
        if name not in all_theme_groups or set(all_theme_groups[name]) & set(labels):
            raise TaxonomyConfigurationError("built-in theme extension is invalid")
        all_theme_groups[name].update(labels)
    for group in all_theme_groups.values():
        for key, desc in group.items():
            if key in default_themes:
                raise TaxonomyConfigurationError("built-in theme keys are not unique")
            default_themes[key] = _tag(key, desc, f"The user seeks documents where this theme is central: {desc} An incidental mention is not enough.", theme_threshold)
    if len(default_bases) != 6 or len(default_secondary) != 32 or len(default_themes) != 114:
        raise TaxonomyConfigurationError("built-in taxonomy catalog has unexpected size")

    include_emotions = emotions_cfg.get("include_defaults", True)
    include_themes = themes_cfg.get("include_defaults", True)
    bases = dict(default_bases) if include_emotions else {}
    secondary = dict(default_secondary) if include_emotions else {"neutral": default_secondary["neutral"]}
    themes = dict(default_themes) if include_themes else {}
    for key, spec in emotions_cfg.get("tags", {}).items():
        default = default_bases.get(key)
        bases[key] = _overlay_tag(key, default, spec, emotion_threshold)
        inherit = spec.get("inherit_secondary", True) if isinstance(spec, dict) else True
        if default and inherit:
            for child_key, child in default_secondary.items():
                if key in child["parents"]:
                    secondary.setdefault(child_key, child)
        if default and not inherit:
            for child_key, child in list(secondary.items()):
                if key in child["parents"]:
                    child = dict(child)
                    child["parents"] = [parent for parent in child["parents"] if parent != key]
                    secondary[child_key] = child
        children = spec.get("secondary_tags", {}) if isinstance(spec, dict) else {}
        for child_key, child_spec in children.items():
            if isinstance(child_spec, dict) and {"inherit_secondary", "secondary_tags"} & set(child_spec):
                raise TaxonomyConfigurationError("nested classification taxonomy tags are not supported")
            child_default = default_secondary.get(child_key)
            current = secondary.get(child_key, child_default)
            child = _overlay_tag(child_key, current, child_spec, emotion_threshold)
            child["parents"] = sorted(set(child["parents"]) | {key})
            secondary[child_key] = child
    for key, spec in themes_cfg.get("tags", {}).items():
        default = default_themes.get(key)
        themes[key] = _overlay_tag(key, default, spec, theme_threshold)
        children = spec.get("secondary_tags", {}) if isinstance(spec, dict) else {}
        for child_key, child_spec in children.items():
            if isinstance(child_spec, dict) and {"inherit_secondary", "secondary_tags"} & set(child_spec):
                raise TaxonomyConfigurationError("nested classification taxonomy tags are not supported")
            child_default = default_themes.get(child_key)
            child = _overlay_tag(child_key, themes.get(child_key, child_default), child_spec, theme_threshold)
            child["parents"] = sorted(set(child["parents"]) | {key})
            themes[child_key] = child

    for key, tag in list(secondary.items()):
        tag = dict(tag)
        tag["parents"] = [parent for parent in tag["parents"] if parent in bases]
        if not tag["parents"] and key not in {"neutral", "calm", "sarcastic"}:
            del secondary[key]
        else:
            secondary[key] = tag
    for key, tag in list(themes.items()):
        tag = dict(tag)
        tag["parents"] = [parent for parent in tag["parents"] if parent in themes]
        themes[key] = tag
    if len(bases) + len(secondary) > MAX_EMOTION_LABELS or len(themes) > MAX_THEME_LABELS:
        raise TaxonomyConfigurationError("effective classification taxonomy exceeds its label limit")
    if set(bases) & set(secondary):
        raise TaxonomyConfigurationError("emotion primary and secondary keys must be unique")
    for key, tag in {**bases, **secondary, **themes}.items():
        if not KEY_RE.fullmatch(key) or len(tag["classification"]) > MAX_CRITERIA_CHARS or len(tag["query"]) > MAX_CRITERIA_CHARS or not tag["classification"].strip() or not tag["query"].strip():
            raise TaxonomyConfigurationError("effective classification tag is invalid")
    for tag in secondary.values():
        if not set(tag["parents"]).issubset(bases):
            raise TaxonomyConfigurationError("secondary emotion has an inactive parent")
    for tag in themes.values():
        if not set(tag["parents"]).issubset(themes):
            raise TaxonomyConfigurationError("theme child has an inactive parent")

    canonical = ["v:1", f"emotion-threshold:{_canonical_threshold(emotion_threshold)}", f"theme-threshold:{_canonical_threshold(theme_threshold)}",
                 f"emotion-gated:{str(emotions_cfg.get('gated', True)).lower()}",
                 f"theme-gated:{str(themes_cfg.get('gated', False)).lower()}"]
    def append_tags(kind: str, tags: dict[str, dict[str, Any]], secondary_kind: bool = False) -> None:
        for key in sorted(tags):
            tag = tags[key]
            for suffix, value in (("classification", tag["classification"]), ("query", tag["query"])):
                field = f"{kind}.{key}.{suffix}"
                canonical.append(f"{len(field.encode('utf-8'))}:{field}{len(value.encode('utf-8'))}:{value}")
            canonical.append(f"{kind}.{key}.threshold:{_canonical_threshold(tag['threshold'])}")
            canonical.append(f"{kind}.{key}.parents:{','.join(sorted(tag['parents']))}")
            canonical.append(f"{kind}.{key}.requires_all:{str(tag['requires_all']).lower()}")
    append_tags("base", bases)
    append_tags("secondary", secondary, True)
    append_tags("theme", themes)
    taxonomy_hash = hashlib.sha256("\n".join(canonical).encode("utf-8")).hexdigest()

    # Classifier-facing compatibility view, retaining the stored result contract.
    emotions = {
        "version": "emotions-v2", "base_emotions": {k: v["classification"] for k, v in bases.items()},
        "base_tags": bases,
        "nuanced_emotions": {k: {"base": v["parents"], "requires_all_base": v["requires_all"], "description": v["classification"], "query_criteria": v["query"], "threshold": v["threshold"]} for k, v in secondary.items()},
        "threshold": emotion_threshold, "gated": emotions_cfg.get("gated", True),
    }
    theme_catalog = {"version": "themes-v3", "theme_groups": {"effective": {k: v["classification"] for k, v in themes.items()}},
                     "theme_tags": themes, "theme_group_descriptions": {}, "threshold": theme_threshold, "gated": themes_cfg.get("gated", False)}
    return {"emotions": emotions, "themes": theme_catalog, "hash": taxonomy_hash,
            "emotion_threshold": emotion_threshold, "theme_threshold": theme_threshold}
