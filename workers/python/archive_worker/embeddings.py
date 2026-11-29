"""Provider adapters for durable segment embedding jobs."""
from __future__ import annotations

import math

import httpx


class EmbeddingError(RuntimeError):
    pass


class SegmentEmbedder:
    def __init__(self, provider: str, endpoint: str, model: str, timeout: float, *, api_key: str = "", transport: httpx.AsyncBaseTransport | None = None):
        if provider not in {"ollama", "openai"}:
            raise ValueError("unsupported embedding provider")
        if not endpoint:
            raise RuntimeError(f"{provider.upper()} embedding endpoint is not configured")
        if provider == "openai" and not api_key:
            raise RuntimeError("OPENAI_API_KEY is required for OpenAI embeddings")
        self.provider = provider
        self.endpoint = endpoint.rstrip("/")
        self.model = model
        self.client = httpx.AsyncClient(
            timeout=httpx.Timeout(timeout, connect=min(timeout, 10.0)),
            headers={"Authorization": f"Bearer {api_key}"} if api_key else {},
            transport=transport,
        )
        self._model_version: str | None = None

    async def close(self) -> None:
        await self.client.aclose()

    async def model_version(self) -> str:
        if self._model_version:
            return self._model_version
        if self.provider == "openai":
            self._model_version = self.model
            return self._model_version
        response = await self.client.get(f"{self.endpoint}/api/tags")
        response.raise_for_status()
        for item in response.json().get("models", []):
            name = item.get("name") or item.get("model")
            expected_names = {self.model, f"{self.model}:latest"} if ":" not in self.model else {self.model}
            if name in expected_names:
                self._model_version = item.get("digest") or self.model
                return self._model_version
        self._model_version = self.model
        return self._model_version

    async def embed(self, texts: list[str]) -> tuple[list[list[float]], str]:
        if not texts or len(texts) > 128 or any(not text.strip() for text in texts):
            raise ValueError("embedding input batch is invalid")
        if self.provider == "ollama":
            response = await self.client.post(
                f"{self.endpoint}/api/embed", json={"model": self.model, "input": texts}
            )
            response.raise_for_status()
            payload = response.json()
            vectors = payload.get("embeddings")
            model_version = await self.model_version()
        else:
            response = await self.client.post(
                f"{self.endpoint}/embeddings",
                json={"model": self.model, "input": texts},
            )
            response.raise_for_status()
            payload = response.json()
            items = payload.get("data")
            if not isinstance(items, list):
                raise EmbeddingError("embedding provider response is incomplete")
            items.sort(key=lambda item: item.get("index", 0))
            vectors = [item.get("embedding") for item in items]
            model_version = await self.model_version()
        if not isinstance(vectors, list) or len(vectors) != len(texts):
            raise EmbeddingError("embedding provider returned an incomplete batch")
        normalized: list[list[float]] = []
        dimensions: int | None = None
        for vector in vectors:
            if not isinstance(vector, list) or not vector:
                raise EmbeddingError("embedding provider returned an invalid vector")
            values = [float(value) for value in vector]
            if dimensions is None:
                dimensions = len(values)
            if len(values) != dimensions or any(not math.isfinite(value) for value in values):
                raise EmbeddingError("embedding provider returned inconsistent vectors")
            normalized.append(values)
        return normalized, str(model_version)
