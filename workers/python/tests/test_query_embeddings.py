import asyncio
from types import SimpleNamespace

import pytest
from fastapi import HTTPException
from pydantic import ValidationError

from archive_worker import main
from archive_worker.provider_config import ProviderTask


class FakeEmbedder:
    def __init__(self, provider, endpoint, model, timeout, *, api_key=""):
        assert (provider, endpoint, model, timeout, api_key) == ("ollama", "http://ollama:11434", "bge-m3", 123, "")
        self.closed = False

    async def embed(self, texts):
        assert texts == ["a letter about a family journey"]
        return [[0.1, 0.2]], "sha256:model"

    async def close(self):
        self.closed = True


def test_query_embedding_uses_the_configured_segment_profile(monkeypatch):
    task = ProviderTask("query_embedding", "local", "ollama", "http://ollama:11434", "bge-m3",
                        timeout_seconds=123, embedding_space_id="archive-embed-v1")
    monkeypatch.setattr(main, "settings", SimpleNamespace(
        resolve_task=lambda name: task if name == "query_embedding" else None,
        ollama_timeout_seconds=300,
    ))
    monkeypatch.setattr(main, "SegmentEmbedder", FakeEmbedder)

    result = asyncio.run(main.embed_query(main.QueryEmbeddingRequest(query="a letter about a family journey")))

    assert result == {
        "provider_type": "ollama",
        "model": "bge-m3",
        "embedding_space_id": "archive-embed-v1",
        "model_version": "sha256:model",
        "configuration_version": "segment-content-v1",
        "dimensions": 2,
        "metric": "cosine",
        "embedding": [0.1, 0.2],
    }


def test_query_embedding_request_accepts_configured_length_and_rejects_client_vectors():
    assert len(main.QueryEmbeddingRequest(query="x" * 512).query) == 512
    with pytest.raises(ValidationError):
        main.QueryEmbeddingRequest(query="x" * 513)
    with pytest.raises(ValidationError):
        main.QueryEmbeddingRequest(query="safe", embedding=[1.0, 0.0])


def test_query_embedding_rejects_empty_or_control_text():
    for query in ("  ", "bad\nquery"):
        with pytest.raises(HTTPException) as error:
            asyncio.run(main.embed_query(main.QueryEmbeddingRequest(query=query)))
        assert error.value.status_code == 422
