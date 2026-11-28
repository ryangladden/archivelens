import asyncio
from unittest.mock import AsyncMock

import httpx

import pytest

from archive_worker.config import environment_threshold
from archive_worker.classification import (
    MAX_JEV_EVALUATIONS, MAX_NIMBLE_EVALUATIONS, ClassificationConfig, InvalidClassification, JevClassifier,
    SystemOneHTTPError, initial_request, load_taxonomies, read_choice, read_nouls, secondary_request, theme_detail_request,
)
from archive_worker.job_reporting import safe_error_summary
from archive_worker.normalization import retryable_provider_error


def test_layered_first_request_screens_six_emotions_and_ten_overarching_themes():
    emotions, themes = load_taxonomies()
    request = initial_request("I remember my family.", emotions, themes)
    assert len(request["questions"]) == 16
    assert all(item["type"] == "noul" for item in request["questions"].values())
    assert "disgust" in request["questions"] and "surprise" in request["questions"]
    assert "theme_group_family_and_kinship" in request["questions"]
    assert "neutral" not in request["questions"]
    family = theme_detail_request("I remember my family.", themes["theme_groups"], ["family_and_kinship"])
    assert len(family["questions"]) == 11 and "family_life" in family["questions"]


def test_second_pass_restricts_choices_and_includes_neutral_fallback():
    emotions, _ = load_taxonomies()
    request = secondary_request("I am worried.", ["fear"], emotions)
    choices = request["questions"]["emotion"]["criteria"]
    assert "anxious" in choices
    assert "neutral" in choices and "calm" in choices
    assert "grateful" not in choices
    assert set(secondary_request("A record.", [], emotions)["questions"]["emotion"]["criteria"]) == {"calm", "neutral", "sarcastic"}
    assert read_choice({"answers": {"emotion": {"type": "choice", "choice": "neutral"}}}, request) == "neutral"
    with pytest.raises(InvalidClassification):
        read_choice({"answers": {"emotion": {"type": "choice", "choice": "grateful"}}}, request)


def test_threshold_env_defaults_and_override(monkeypatch):
    monkeypatch.delenv("OLLAMA_CLASSIFICATION_YES_THRESHOLD", raising=False)
    monkeypatch.delenv("JEV_CLASSIFICATION_YES_THRESHOLD", raising=False)
    assert environment_threshold("OLLAMA_CLASSIFICATION_YES_THRESHOLD", 0.6) == 0.6
    assert environment_threshold("JEV_CLASSIFICATION_YES_THRESHOLD", 0.5) == 0.5
    monkeypatch.setenv("OLLAMA_CLASSIFICATION_YES_THRESHOLD", "0.72")
    assert environment_threshold("OLLAMA_CLASSIFICATION_YES_THRESHOLD", 0.6) == 0.72
    monkeypatch.setenv("OLLAMA_CLASSIFICATION_YES_THRESHOLD", "nan")
    with pytest.raises(ValueError):
        environment_threshold("OLLAMA_CLASSIFICATION_YES_THRESHOLD", 0.6)


def test_noul_answer_validation_and_threshold_config():
    emotions, themes = load_taxonomies()
    request = initial_request("A record.", emotions, themes)
    answers = {label: {"type": "noul", "noul": 0.1} for label in request["questions"]}
    answers["joy"]["noul"] = True
    with pytest.raises(InvalidClassification):
        read_nouls({"answers": answers}, request)
    for value in (-0.1, 1.1):
        with pytest.raises(ValueError):
            ClassificationConfig(base_threshold=value)


def test_jev_wire_request_uses_model_and_bearer_token():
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


def test_systemone_client_allows_unauthenticated_ollama_endpoint():
    async def run():
        classifier = JevClassifier("", ClassificationConfig(endpoint="https://ollama.example/v1/systemone", model="nimble", num_ctx=32768))
        request = {"state": "segment", "questions": {"joy": {"type": "noul", "instructions": "tone"}}}
        calls = []
        def respond(message: httpx.Request) -> httpx.Response:
            calls.append(message)
            return httpx.Response(200, json={"answers": {"joy": {"noul": 0.7}}})
        await classifier.client.aclose()
        classifier.client = httpx.AsyncClient(transport=httpx.MockTransport(respond))
        try:
            await classifier._query(request)
            assert "Authorization" not in calls[0].headers
            payload = __import__("json").loads(calls[0].content)
            assert payload["model"] == "nimble"
            assert payload["options"] == {"num_ctx": 32768}
        finally:
            await classifier.close()
    asyncio.run(run())


def test_classifier_uses_three_layered_requests_and_effective_yes_threshold():
    async def run():
        classifier = JevClassifier("test-key", ClassificationConfig(base_threshold=0.6, theme_threshold=0.6))
        initial_questions = initial_request("I am happy.", classifier.emotions, classifier.themes)["questions"]
        initial_answers = {key: {"type": "noul", "noul": 0.1} for key in initial_questions}
        initial_answers["joy"]["noul"] = 0.65
        initial_answers["theme_group_family_and_kinship"]["noul"] = 0.7
        detail_questions = theme_detail_request("I am happy.", classifier.themes["theme_groups"], ["family_and_kinship"])["questions"]
        detail_answers = {key: {"type": "noul", "noul": 0.1} for key in detail_questions}
        detail_answers["family_life"]["noul"] = 0.72
        classifier._query = AsyncMock(side_effect=[{"answers": initial_answers}, {"answers": detail_answers}, {"answers": {"emotion": {"type": "choice", "choice": "happy"}}}])
        try:
            result = await classifier.classify("I am happy.")
            assert classifier._query.await_count == 3
            assert result["base_emotions"] == ["joy"]
            assert result["secondary_emotion"] == "happy"
            assert result["themes"] == ["family_life"]
            assert result["theme_scores"] == {"family_life": 0.72, **{k: 0.1 for k in detail_questions if k != "family_life"}}
            assert result["base_threshold"] == result["theme_threshold"] == 0.6
        finally:
            await classifier.close()
    asyncio.run(run())


def test_nimble_splits_specific_theme_evaluations_at_64_questions():
    async def run():
        classifier = JevClassifier("", ClassificationConfig(endpoint="http://ollama/v1/systemone", model="nimble", max_questions_per_request=MAX_NIMBLE_EVALUATIONS))
        request_counts = []
        async def query(request):
            request_counts.append(len(request["questions"]))
            if any(label.startswith("theme_group_") for label in request["questions"]):
                return {"answers": {label: {"type": "noul", "noul": 0.9 if label == "joy" or label.startswith("theme_group_") else 0.1} for label in request["questions"]}}
            if "emotion" in request["questions"]:
                return {"answers": {"emotion": {"type": "choice", "choice": "happy"}}}
            return {"answers": {label: {"type": "noul", "noul": 0.1} for label in request["questions"]}}
        classifier._query = AsyncMock(side_effect=query)
        try:
            await classifier.classify("A long broad story.")
            assert all(count <= MAX_NIMBLE_EVALUATIONS for count in request_counts)
            assert request_counts == [16, 64, 50, 1]
        finally:
            await classifier.close()
    asyncio.run(run())


def test_context_size_errors_are_split_and_reported_without_response_body():
    async def run():
        classifier = JevClassifier("", ClassificationConfig(endpoint="https://example.invalid/v1/systemone", model="nimble", max_questions_per_request=64))
        counts = []
        async def query(request):
            questions = request["questions"]
            counts.append(len(questions))
            if any(label.startswith("theme_group_") for label in questions):
                return {"answers": {label: {"type": "noul", "noul": 0.9 if label == "joy" or label.startswith("theme_group_") else 0.1} for label in questions}}
            if any(item.get("type") == "choice" for item in questions.values()):
                return {"answers": {"emotion": {"type": "choice", "choice": "happy"}}}
            if len(questions) > 16:
                request = httpx.Request("POST", "https://example.invalid/v1/systemone")
                response = httpx.Response(500, json={"error": "Context size has been exceeded."}, request=request)
                raise SystemOneHTTPError(response, "nimble", "specific_themes", len(questions))
            return {"answers": {label: {"type": "noul", "noul": 0.1} for label in questions}}
        classifier._query = AsyncMock(side_effect=query)
        try:
            result = await classifier.classify("A broad synthetic segment.")
            assert counts[0] == 16 and counts[-1] == 1
            assert sum(count for count in counts[2:-1] if count <= 16) == 114
            assert result["context_fallback_splits"] > 4
            assert len(result["theme_scores"]) == 114
        finally:
            await classifier.close()
    asyncio.run(run())


def test_systemone_error_summary_is_safe_and_informative():
    async def run():
        classifier = JevClassifier("", ClassificationConfig(endpoint="https://example.invalid/v1/systemone", model="nimble"))
        await classifier.client.aclose()
        classifier.client = httpx.AsyncClient(transport=httpx.MockTransport(
            lambda request: httpx.Response(500, json={"error": "Context size has been exceeded."})
        ))
        try:
            request = {"state": "synthetic segment", "questions": {"family_life": {"type": "noul"}}}
            with pytest.raises(SystemOneHTTPError) as caught:
                await classifier._query(request)
            summary = safe_error_summary(caught.value)
            assert "SystemOneHTTPError (500)" in summary
            assert "model=nimble stage=specific_themes questions=1 category=context_size_exceeded" in summary
            assert "Context size has been exceeded" not in summary
            assert not retryable_provider_error(caught.value)
        finally:
            await classifier.close()
    asyncio.run(run())


def test_jev_limit_is_255_and_single_specific_themes_fit():
    assert MAX_JEV_EVALUATIONS == 255
    assert len(theme_detail_request("text", load_taxonomies()[1]["theme_groups"], list(load_taxonomies()[1]["theme_groups"]))["questions"]) == 114
