import asyncio
from unittest.mock import AsyncMock

import httpx
import pytest
from archive_worker.classification import (
    DIRECT_THEME_BATCH_SIZE,
    MAX_JEV_EVALUATIONS,
    MAX_NIMBLE_EVALUATIONS,
    ClassificationConfig,
    InvalidClassification,
    JevClassifier,
    initial_request,
    load_taxonomies,
    read_nouls,
    secondary_request,
    theme_detail_request,
)
from archive_worker.classification_taxonomy import load_effective_taxonomy


def test_base_request_and_queries_use_separate_authored_taxonomy_criteria():
    emotions, themes = load_taxonomies()
    request = initial_request("I remember my family.", emotions, themes, include_theme_groups=False)
    assert len(request["questions"]) == 6
    assert all(item["type"] == "noul" for item in request["questions"].values())
    assert "joy" in request["questions"] and "surprise" in request["questions"]
    assert "theme_group_family_and_kinship" not in request["questions"]
    assert "author's voice" in emotions["base_tags"]["joy"]["query"]
    assert "central" in themes["theme_tags"]["family_life"]["query"]
    details = theme_detail_request("I remember my family.", {"all": {"family_life": "classification criteria"}}, ["all"], screened=False)
    assert len(details["questions"]) == 1 and "incidental mention" in details["questions"]["family_life"]["instructions"]


def test_secondary_candidates_are_independently_scored_without_neutral_candidate():
    emotions, _ = load_taxonomies()
    request = secondary_request("I am worried.", ["anxious", "fearful"], emotions)
    assert set(request["questions"]) == {"anxious", "fearful"}
    assert all(question["type"] == "noul" for question in request["questions"].values())
    assert "neutral" not in request["questions"]
    with pytest.raises(InvalidClassification):
        read_nouls({"answers": {"anxious": {"noul": True}}}, request)


def test_classifier_scores_full_theme_catalog_and_deterministically_selects_secondary():
    async def run():
        classifier = JevClassifier("test-key", ClassificationConfig(max_questions_per_request=DIRECT_THEME_BATCH_SIZE))
        requests = []

        async def query(request):
            requests.append(request)
            questions = request["questions"]
            if set(questions).issubset(classifier.emotions["base_emotions"]):
                answers = {label: {"type": "noul", "noul": 0.1} for label in questions}
                answers["joy"]["noul"] = 0.75
                return {"answers": answers}
            if set(questions).issubset(classifier.emotions["nuanced_emotions"]):
                answers = {label: {"type": "noul", "noul": 0.1} for label in questions}
                for label in ("happy", "grateful"):
                    if label in answers:
                        answers[label]["noul"] = 0.8
                return {"answers": answers}
            answers = {label: {"type": "noul", "noul": 0.1} for label in questions}
            if "travel_journey" in answers:
                answers["travel_journey"]["noul"] = 0.75
            return {"answers": answers}

        classifier._query = AsyncMock(side_effect=query)
        try:
            result = await classifier.classify("I remember a journey with joy.")
            assert len(result["theme_scores"]) == 114
            assert result["themes"] == ["travel_journey"]
            assert result["base_emotions"] == ["joy"]
            assert result["secondary_emotion"] == "grateful"  # equal score; lexical tie-break
            assert result["secondary_bases"] == ["joy"]
            assert result["taxonomy_hash"] == classifier.taxonomy["hash"]
            assert [len(request["questions"]) for request in requests if set(request["questions"]).issubset(classifier.themes["theme_groups"]["effective"])] == [48, 48, 18]
            assert all(not any(key.startswith("theme_group_") for key in request["questions"]) for request in requests)
        finally:
            await classifier.close()
    asyncio.run(run())


def test_gated_emotions_skip_children_without_parent_and_neutral_is_no_candidate_fallback():
    async def run():
        classifier = JevClassifier("", ClassificationConfig())
        requests = []

        async def query(request):
            requests.append(request)
            questions = request["questions"]
            return {"answers": {label: {"type": "noul", "noul": 0.1} for label in questions}}

        classifier._query = AsyncMock(side_effect=query)
        try:
            result = await classifier.classify("A neutral record.")
            assert result["secondary_emotion"] == "neutral"
            secondary = next(request["questions"] for request in requests
                             if request["questions"] and set(request["questions"]).issubset(classifier.emotions["nuanced_emotions"]))
            assert "happy" not in secondary and "fearful" not in secondary
            assert set(secondary) == {"calm", "sarcastic"}
        finally:
            await classifier.close()
    asyncio.run(run())


def test_per_tag_secondary_threshold_precedes_deterministic_winner(tmp_path):
    config_path = tmp_path / "taxonomy.yaml"
    config_path.write_text('''version: 1
classification:
  emotions:
    include_defaults: false
    gated: false
    tags:
      joy:
        inherit_secondary: false
        secondary_tags:
          alpha:
            threshold: 0.8
            criteria:
              classification: "First candidate."
              query: "Find an author's alpha tone."
          beta:
            threshold: 0.7
            criteria:
              classification: "Second candidate."
              query: "Find an author's beta tone."
  themes:
    include_defaults: false
    gated: false
''', encoding="utf-8")
    taxonomy = load_effective_taxonomy(config_path)

    async def run():
        classifier = JevClassifier("", ClassificationConfig(), taxonomy=taxonomy)
        async def query(request):
            labels = request["questions"]
            if set(labels).issubset(classifier.emotions["base_emotions"]):
                return {"answers": {label: {"noul": 0.1} for label in labels}}
            if set(labels).issubset(classifier.emotions["nuanced_emotions"]):
                return {"answers": {"alpha": {"noul": 0.75}, "beta": {"noul": 0.72}}}
            return {"answers": {}}
        classifier._query = AsyncMock(side_effect=query)
        try:
            result = await classifier.classify("A record.")
            assert result["secondary_emotion"] == "beta"
            assert result["secondary_scores"] == {"alpha": 0.75, "beta": 0.72}
            assert result["base_emotions"] == []
            assert result["themes"] == []
        finally:
            await classifier.close()
    asyncio.run(run())


def test_gated_theme_child_uses_parent_specific_threshold(tmp_path):
    config_path = tmp_path / "taxonomy.yaml"
    config_path.write_text('''version: 1
classification:
  thresholds:
    theme: 0.5
  themes:
    include_defaults: false
    gated: true
    tags:
      parent:
        threshold: 0.25
        criteria:
          classification: "A parent topic."
          query: "Find documents about the parent topic."
        secondary_tags:
          child:
            threshold: 0.6
            criteria:
              classification: "A child topic."
              query: "Find documents about the child topic."
''', encoding="utf-8")
    taxonomy = load_effective_taxonomy(config_path)

    async def run():
        classifier = JevClassifier("", ClassificationConfig(), taxonomy=taxonomy)
        seen_theme_labels = []
        async def query(request):
            labels = request["questions"]
            if set(labels).issubset(classifier.emotions["base_emotions"]):
                return {"answers": {label: {"noul": 0.1} for label in labels}}
            if set(labels).issubset(classifier.emotions["nuanced_emotions"]):
                return {"answers": {label: {"noul": 0.1} for label in labels}}
            seen_theme_labels.extend(labels)
            scores = {label: 0.3 if label == "parent" else 0.7 for label in labels}
            return {"answers": {label: {"noul": score} for label, score in scores.items()}}
        classifier._query = AsyncMock(side_effect=query)
        try:
            result = await classifier.classify("A record about a child topic.")
            assert seen_theme_labels == ["parent", "child"]
            assert result["theme_scores"] == {"parent": 0.3, "child": 0.7}
            assert result["themes"] == ["parent", "child"]
        finally:
            await classifier.close()
    asyncio.run(run())


def test_systemone_wire_request_and_safe_context_error():
    async def run():
        classifier = JevClassifier("test-secret", ClassificationConfig(endpoint="https://example.invalid/jev"))
        request = {"state": "untrusted segment", "questions": {"joy": {"type": "noul", "instructions": "tone"}}}
        calls = []
        def respond(message: httpx.Request) -> httpx.Response:
            calls.append(message)
            return httpx.Response(200, json={"answers": {"joy": {"noul": 0.75}}})
        await classifier.client.aclose()
        classifier.client = httpx.AsyncClient(transport=httpx.MockTransport(respond))
        try:
            answer = await classifier._query(request)
            assert answer["answers"]["joy"]["noul"] == 0.75
            assert calls[0].headers["Authorization"] == "Bearer test-secret"
            assert calls[0].url == "https://example.invalid/jev"
            assert __import__("json").loads(calls[0].content)["model"] == "jev-latest"
        finally:
            await classifier.close()
    asyncio.run(run())


def test_provider_question_limits_remain_bounded():
    assert MAX_JEV_EVALUATIONS == 255
    assert MAX_NIMBLE_EVALUATIONS == 64
    assert DIRECT_THEME_BATCH_SIZE == 48
    _, themes = load_taxonomies()
    assert len(theme_detail_request("text", themes["theme_groups"], ["effective"]) ["questions"]) == 114
