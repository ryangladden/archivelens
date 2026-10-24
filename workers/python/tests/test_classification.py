import asyncio
from unittest.mock import AsyncMock

import httpx

import pytest

from archive_worker.config import environment_threshold
from archive_worker.classification import (
    ClassificationConfig, InvalidClassification, JevClassifier,
    initial_request, load_taxonomies, read_choice, read_nouls, secondary_request,
)


def test_combined_request_contains_each_base_and_all_96_themes():
    emotions, themes = load_taxonomies()
    request = initial_request("I remember my family.", emotions, themes)
    assert len(request["questions"]) == 101
    assert all(item["type"] == "noul" for item in request["questions"].values())
    assert "neutral" in request["questions"]


def test_second_pass_restricts_choices_and_includes_neutral_fallback():
    emotions, _ = load_taxonomies()
    request = secondary_request("I am worried.", ["fear"], emotions)
    choices = request["questions"]["emotion"]["criteria"]
    assert "anxious" in choices
    assert "neutral" in choices and "calm" in choices
    assert "grateful" not in choices
    assert set(secondary_request("A record.", [], emotions)["questions"]["emotion"]["criteria"]) == {"calm", "neutral"}
    assert read_choice({"answers": {"emotion": {"type": "choice", "choice": "neutral"}}}, request) == "neutral"
    with pytest.raises(InvalidClassification):
        read_choice({"answers": {"emotion": {"type": "choice", "choice": "grateful"}}}, request)


def test_threshold_env_defaults_and_override(monkeypatch):
    monkeypatch.delenv("CLASSIFICATION_BASE_THRESHOLD", raising=False)
    assert environment_threshold("CLASSIFICATION_BASE_THRESHOLD") == 0.5
    monkeypatch.setenv("CLASSIFICATION_BASE_THRESHOLD", "0.72")
    assert environment_threshold("CLASSIFICATION_BASE_THRESHOLD") == 0.72
    monkeypatch.setenv("CLASSIFICATION_BASE_THRESHOLD", "nan")
    with pytest.raises(ValueError):
        environment_threshold("CLASSIFICATION_BASE_THRESHOLD")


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
        classifier = JevClassifier("", ClassificationConfig(endpoint="https://ollama.example/v1/systemone", model="nimble"))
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
            assert __import__("json").loads(calls[0].content)["model"] == "nimble"
        finally:
            await classifier.close()
    asyncio.run(run())


def test_classifier_makes_two_requests_and_records_effective_config():
    async def run():
        classifier = JevClassifier("test-key", ClassificationConfig(base_threshold=0.6, theme_threshold=0.7))
        questions = initial_request("I am happy.", classifier.emotions, classifier.themes)["questions"]
        answers = {key: {"type": "noul", "noul": 0.2} for key in questions}
        answers["joy"]["noul"] = 0.65
        answers["family_life"]["noul"] = 0.72
        classifier._query = AsyncMock(side_effect=[{"answers": answers}, {"answers": {"emotion": {"type": "choice", "choice": "happy"}}}])
        try:
            result = await classifier.classify("I am happy.")
            assert classifier._query.await_count == 2
            assert result["base_emotions"] == ["joy"]
            assert result["secondary_emotion"] == "happy"
            assert result["themes"] == ["family_life"]
            assert result["base_threshold"] == 0.6 and result["theme_threshold"] == 0.7
        finally:
            await classifier.close()
    asyncio.run(run())
