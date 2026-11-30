from pathlib import Path

import pytest
import archive_worker.classification_taxonomy as taxonomy_config
from archive_worker.classification_taxonomy import (
    TaxonomyConfigurationError,
    load_effective_taxonomy,
)


def test_default_effective_taxonomy_has_shared_go_identity_and_authored_query_criteria():
    value = load_effective_taxonomy()
    assert value["hash"] == "9ac77c03466f67c59bfb040dc43de223ccc66b927c157920b7eceab975ede3f5"
    assert len(value["emotions"]["base_tags"]) == 6
    assert len(value["emotions"]["nuanced_emotions"]) == 32
    assert len(value["themes"]["theme_tags"]) == 114
    assert value["emotions"]["gated"] is True
    assert value["themes"]["gated"] is False
    assert "author's expressed emotional tone" in value["emotions"]["base_tags"]["joy"]["query"]
    assert "central" in value["themes"]["theme_tags"]["family_life"]["query"]


def test_packaged_taxonomy_loads_from_shallow_container_path(monkeypatch):
    """The image puts the module under /app, which has no parents[3]."""
    example = (Path(__file__).resolve().parents[3] / "config/classification-taxonomy.example.yaml").read_bytes()
    packaged = Path("/etc/archivelens/classification-taxonomy.yaml")
    monkeypatch.delenv("CLASSIFICATION_TAXONOMY_CONFIG_PATH", raising=False)
    monkeypatch.setattr(taxonomy_config, "__file__", "/app/archive_worker/classification_taxonomy.py")
    monkeypatch.setattr(Path, "is_file", lambda path: path == packaged)
    monkeypatch.setattr(Path, "read_bytes", lambda path: example if path == packaged else b"")
    assert taxonomy_config._load_file(None)["classification"]["emotions"]["gated"] is True


def test_shallow_container_path_without_packaged_taxonomy_does_not_raise(monkeypatch):
    monkeypatch.delenv("CLASSIFICATION_TAXONOMY_CONFIG_PATH", raising=False)
    monkeypatch.setattr(taxonomy_config, "__file__", "/app/archive_worker/classification_taxonomy.py")
    monkeypatch.setattr(Path, "is_file", lambda path: False)
    assert taxonomy_config._load_file(None) == {"version": 1, "classification": {}}


def test_defaults_can_be_overridden_field_by_field_when_excluded(tmp_path: Path):
    path = tmp_path / "taxonomy.yaml"
    path.write_text('''version: 1
classification:
  thresholds:
    emotion: 0.6
    theme: 0.4
  emotions:
    include_defaults: false
    gated: true
    tags:
      joy:
        criteria:
          query: "Search for the author's expressed joy."
        threshold: 0.8
        inherit_secondary: true
        secondary_tags:
          delighted:
            criteria:
              classification: "A distinct custom joyful tone."
              query: "Search for the author's expressed delighted tone."
  themes:
    include_defaults: false
    gated: false
    tags:
      conflict:
        criteria:
          classification: "Conflict is central to the document."
          query: "Search for documents centrally about conflict."
''', encoding="utf-8")
    value = load_effective_taxonomy(path)
    assert set(value["emotions"]["base_tags"]) == {"joy"}
    assert value["emotions"]["base_tags"]["joy"]["classification"] != ""
    assert value["emotions"]["base_tags"]["joy"]["query"] == "Search for the author's expressed joy."
    assert value["emotions"]["base_tags"]["joy"]["threshold"] == 0.8
    assert "happy" in value["emotions"]["nuanced_emotions"]
    assert value["emotions"]["nuanced_emotions"]["neutral"]["base"] == []
    assert value["emotions"]["nuanced_emotions"]["delighted"]["threshold"] == 0.6
    assert value["emotions"]["nuanced_emotions"]["delighted"]["base"] == ["joy"]
    assert set(value["themes"]["theme_tags"]) == {"conflict"}
    assert value["themes"]["theme_tags"]["conflict"]["threshold"] == 0.4


def test_inherit_secondary_false_drops_default_children_but_keeps_configured_child(tmp_path: Path):
    path = tmp_path / "taxonomy.yaml"
    path.write_text('''version: 1
classification:
  emotions:
    include_defaults: true
    tags:
      joy:
        inherit_secondary: false
        secondary_tags:
          delighted:
            criteria:
              classification: "A custom positive tone."
              query: "Find documents whose author's voice is delighted."
''', encoding="utf-8")
    value = load_effective_taxonomy(path)
    assert "happy" not in value["emotions"]["nuanced_emotions"]
    assert "delighted" in value["emotions"]["nuanced_emotions"]
    assert "neutral" in value["emotions"]["nuanced_emotions"]
    assert value["emotions"]["nuanced_emotions"]["delighted"]["base"] == ["joy"]


def test_taxonomy_hash_preserves_sub_micro_threshold_precision(tmp_path: Path):
    path = tmp_path / "taxonomy.yaml"
    hashes = []
    for threshold in ("0.5000001", "0.5000002"):
        path.write_text(f"version: 1\nclassification:\n  thresholds:\n    emotion: {threshold}\n", encoding="utf-8")
        hashes.append(load_effective_taxonomy(path)["hash"])
    assert hashes[0] != hashes[1]
    assert hashes[0] == "863b0149498e1ed62997119b11eb742ac4c2ad161226f3bcc4abb4075d6fa219"

    per_tag_hashes = []
    for threshold in ("0.5000001", "0.5000002"):
        path.write_text(
            "version: 1\nclassification:\n  emotions:\n    tags:\n      joy:\n        threshold: " + threshold + "\n",
            encoding="utf-8",
        )
        per_tag_hashes.append(load_effective_taxonomy(path)["hash"])
    assert per_tag_hashes[0] != per_tag_hashes[1]


@pytest.mark.parametrize("text", [
    '''version: 1
classification:
  emotions:
    tags:
      invented:
        criteria:
          classification: "No query field"
''',
    '''version: 1
classification:
  thresholds:
    emotion: 1.1
''',
    '''version: 1
classification:
  emotions: {}
  emotions: {}
''',
    '''version: 1
classification:
  themes:
    tags:
      bad:
        criteria:
          classification: "too long"
          query: "too long"
        unknown: true
''',
    '''version: 1
classification:
  themes:
    tags:
      parent:
        criteria:
          classification: "Parent."
          query: "Search parent."
        secondary_tags:
          child:
            criteria:
              classification: "Child."
              query: "Search child."
            secondary_tags:
              grandchild:
                criteria:
                  classification: "Grandchild."
                  query: "Search grandchild."
''',
])
def test_invalid_taxonomy_fails_closed(tmp_path: Path, text: str):
    path = tmp_path / "taxonomy.yaml"
    path.write_text(text, encoding="utf-8")
    with pytest.raises(TaxonomyConfigurationError):
        load_effective_taxonomy(path)
