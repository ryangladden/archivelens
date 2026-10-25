import asyncio

import httpx
import pytest

from archive_worker.embeddings import EmbeddingError, SegmentEmbedder


def test_ollama_embeddings_return_consistent_vectors_and_model_digest():
    requests = []

    def respond(request: httpx.Request) -> httpx.Response:
        requests.append(request)
        if request.url.path == "/api/tags":
            return httpx.Response(200, json={"models": [{"name": "nomic-embed-text", "digest": "sha256:abc"}]})
        return httpx.Response(200, json={"model": "nomic-embed-text", "embeddings": [[0.1, 0.2], [0.3, 0.4]]})

    async def run():
        embedder = SegmentEmbedder("ollama", "http://ollama:11434", "nomic-embed-text", 30, transport=httpx.MockTransport(respond))
        try:
            version = await embedder.model_version()
            vectors, returned_version = await embedder.embed(["Ada wrote", "the letter"])
            return version, vectors, returned_version
        finally:
            await embedder.close()

    version, vectors, returned_version = asyncio.run(run())
    assert version == returned_version == "sha256:abc"
    assert vectors == [[0.1, 0.2], [0.3, 0.4]]
    assert requests[1].url.path == "/api/embed"
    assert "Authorization" not in requests[1].headers


def test_openai_embeddings_use_configured_model_and_authentication():
    def respond(request: httpx.Request) -> httpx.Response:
        assert request.url.path == "/v1/embeddings"
        assert request.headers["Authorization"] == "Bearer secret"
        assert request.read() == b'{"model":"text-embedding-3-small","input":["Ada"]}'
        return httpx.Response(200, json={"model": "text-embedding-3-small", "data": [{"index": 0, "embedding": [1.0, 0.0]}]})

    async def run():
        embedder = SegmentEmbedder("openai", "https://api.example/v1", "text-embedding-3-small", 30, api_key="secret", transport=httpx.MockTransport(respond))
        try:
            return await embedder.embed(["Ada"])
        finally:
            await embedder.close()

    vectors, version = asyncio.run(run())
    assert vectors == [[1.0, 0.0]] and version == "text-embedding-3-small"


def test_embedding_provider_rejects_malformed_vector_batches():
    async def run():
        embedder = SegmentEmbedder(
            "ollama", "http://ollama:11434", "model", 30,
            transport=httpx.MockTransport(lambda request: httpx.Response(200, json={"embeddings": [[0.1], [0.2, 0.3]]})),
        )
        try:
            with pytest.raises(EmbeddingError, match="inconsistent"):
                await embedder.embed(["one", "two"])
        finally:
            await embedder.close()

    asyncio.run(run())


def test_openai_provider_requires_api_key():
    with pytest.raises(RuntimeError, match="OPENAI_API_KEY"):
        SegmentEmbedder("openai", "https://api.example/v1", "model", 30)
