import asyncio
from pathlib import Path
from typing import Any
from uuid import UUID

import httpx

from .config import Settings
from .models import DispatchDetails, EmbeddingInput, GeneratedArtifact, NormalizedSpan, ProcessingInput, Segment, TranscriptionSpan


class BackendError(RuntimeError):
    def __init__(self, message: str, status_code: int = 0, request_id: str = ""):
        super().__init__(message)
        self.status_code = status_code
        self.request_id = request_id


class BackendClient:
    def __init__(self, settings: Settings):
        self.settings = settings
        self.client = httpx.AsyncClient(
            timeout=httpx.Timeout(120.0, connect=10.0),
            headers={"Authorization": f"Bearer {settings.internal_service_token}"},
        )
        self.storage_client = httpx.AsyncClient(timeout=httpx.Timeout(120.0, connect=10.0))

    async def close(self) -> None:
        await self.client.aclose()
        await self.storage_client.aclose()

    async def job_details(self, job_id: str, attempt_id: str) -> DispatchDetails:
        response = await self.client.get(
            f"{self.settings.backend_url}/internal/v1/jobs/{job_id}",
            params={"attempt_id": attempt_id},
        )
        self._require_success(response, "load job details")
        return DispatchDetails.model_validate(response.json())

    async def update_state(
        self,
        job_id: str,
        attempt_id: str,
        state: str,
        *,
        retryable: bool | None = None,
        error_code: str = "",
        error_message: str = "",
    ) -> None:
        body: dict[str, Any] = {
            "attempt_id": attempt_id,
            "state": state,
            "worker_id": self.settings.worker_id,
        }
        if retryable is not None:
            body["retryable"] = retryable
        if error_code:
            body["error_code"] = error_code
        if error_message:
            body["error_message"] = error_message[:2000]
        response = await self.client.patch(
            f"{self.settings.backend_url}/internal/v1/jobs/{job_id}", json=body
        )
        self._require_success(response, f"set job state to {state}")

    async def ollama_admission(self, action: str, owner: str) -> bool:
        if action not in ("acquire", "renew", "release"):
            raise ValueError("unsupported Ollama admission action")
        response = await self.client.post(
            f"{self.settings.backend_url}/internal/v1/ollama-admission/{action}",
            json={"owner": owner},
        )
        self._require_success(response, "Ollama admission")
        return response.json()["acquired"] is True

    async def heartbeat(self, job_id: str, attempt_id: str) -> None:
        response = await self.client.post(
            f"{self.settings.backend_url}/internal/v1/jobs/{job_id}/heartbeat",
            json={"attempt_id": attempt_id},
        )
        self._require_success(response, "heartbeat job")

    async def download(self, url: str, destination: Path) -> str:
        size = 0
        async with self.storage_client.stream("GET", url) as response:
            self._require_success(response, "download source")
            declared_size = int(response.headers.get("content-length", "0"))
            if declared_size > self.settings.maximum_source_bytes:
                raise BackendError("source exceeds the worker size limit", 422)
            with destination.open("wb") as output:
                async for chunk in response.aiter_bytes():
                    size += len(chunk)
                    if size > self.settings.maximum_source_bytes:
                        raise BackendError("source exceeds the worker size limit", 422)
                    output.write(chunk)
            return response.headers.get("content-type", "").split(";", 1)[0].lower()

    async def upload(self, url: str, path: Path, headers: dict[str, str]) -> None:
        content = await asyncio.to_thread(path.read_bytes)
        response = await self.storage_client.put(url, content=content, headers=dict(headers))
        self._require_success(response, f"upload {path.name}")

    async def record_artifacts(
        self,
        document_id: str,
        job_id: str,
        attempt_id: str,
        artifacts: list[GeneratedArtifact],
    ) -> None:
        response = await self.client.post(
            f"{self.settings.backend_url}/internal/v1/documents/{document_id}/artifacts",
            json={
                "job_id": job_id,
                "attempt_id": attempt_id,
                "artifacts": [artifact.model_dump() for artifact in artifacts],
            },
        )
        self._require_success(response, "record artifacts")

    async def prepare_artifact_outputs(self, job_id: str, attempt_id: str, artifacts: list[GeneratedArtifact]) -> list:
        response = await self.client.post(
            f"{self.settings.backend_url}/internal/v1/jobs/{job_id}/artifact-outputs",
            json={"attempt_id": attempt_id, "outputs": [{"kind": item.kind, "page_number": item.page_number} for item in artifacts]},
        )
        self._require_success(response, "prepare artifact uploads")
        return response.json()["items"]

    async def complete_artifacts(self, document_id: str, job_id: str, attempt_id: str) -> None:
        response = await self.client.post(
            f"{self.settings.backend_url}/internal/v1/documents/{document_id}/processing-complete",
            json={"job_id": job_id, "attempt_id": attempt_id},
        )
        if response.status_code == 503 and self._has_durable_followup(response, document_id, ("transcription",)):
            return
        self._require_success(response, "complete artifact processing")

    async def record_transcription(
        self,
        document_id: str,
        job_id: str,
        attempt_id: str,
        spans: list[TranscriptionSpan],
        total_spans: int,
        *, method: str = "paddleocr", provider_type: str = "paddleocr_local",
        model: str = "PP-OCRv5_mobile", model_version: str = "3",
        configuration_version: str = "english-cpu-v1",
    ) -> None:
        response = await self.client.post(
            f"{self.settings.backend_url}/internal/v1/documents/{document_id}/transcription",
            json={
                "job_id": job_id,
                "attempt_id": attempt_id,
                "method": method, "provider_type": provider_type, "model": model,
                "model_version": model_version, "configuration_version": configuration_version,
                "total_spans": total_spans,
                "spans": [span.model_dump() for span in spans],
            },
        )
        self._require_success(response, "record transcription")

    async def complete_transcription(self, document_id: str, job_id: str, attempt_id: str) -> None:
        await self.complete_processing(document_id, job_id, attempt_id)

    async def processing_input(self, job_id: str, attempt_id: str) -> ProcessingInput:
        response = await self.client.get(
            f"{self.settings.backend_url}/internal/v1/jobs/{job_id}/input",
            params={"attempt_id": attempt_id},
        )
        self._require_success(response, "load processing input")
        return ProcessingInput.model_validate(response.json())

    async def record_normalization(self, document_id: str, job_id: str, attempt_id: str, spans: list[NormalizedSpan], total_spans: int, model_version: str, prompt_version: str, *, provider_type: str = "ollama", model: str | None = None, configuration_version: str = "structured-span-batches-v1") -> None:
        response = await self.client.post(
            f"{self.settings.backend_url}/internal/v1/documents/{document_id}/normalization",
            json={
                "job_id": job_id, "attempt_id": attempt_id, "provider_type": provider_type,
                "model": model or self.settings.ollama_model, "model_version": model_version,
                "configuration_version": configuration_version, "prompt_version": prompt_version,
                "total_spans": total_spans, "spans": [span.model_dump() for span in spans],
            },
        )
        self._require_success(response, "record normalization")

    async def classification_input(self, job_id: str, attempt_id: str) -> dict:
        response = await self.client.get(
            f"{self.settings.backend_url}/internal/v1/jobs/{job_id}/classification-input",
            params={"attempt_id": attempt_id},
        )
        self._require_success(response, "load classification input")
        return response.json()

    async def record_classification(self, document_id: str, payload: dict) -> None:
        response = await self.client.post(
            f"{self.settings.backend_url}/internal/v1/documents/{document_id}/classification",
            json=payload,
        )
        self._require_success(response, "record classification")

    async def record_segmentation(self, document_id: str, job_id: str, attempt_id: str, segments: list[Segment], total_segments: int, *, target_tokens: int = 375, overlap_tokens: int = 100) -> None:
        response = await self.client.post(
            f"{self.settings.backend_url}/internal/v1/documents/{document_id}/segmentation",
            json={
                "job_id": job_id, "attempt_id": attempt_id,
                "configuration_version": f"whole-span-{target_tokens}-{overlap_tokens}-v2",
                "target_token_count": target_tokens, "overlap_token_count": overlap_tokens, "total_segments": total_segments,
                "segments": [segment.model_dump() for segment in segments],
            },
        )
        self._require_success(response, "record segmentation")

    async def embedding_input(self, job_id: str, attempt_id: str) -> EmbeddingInput:
        response = await self.client.get(
            f"{self.settings.backend_url}/internal/v1/jobs/{job_id}/embedding-input",
            params={"attempt_id": attempt_id},
        )
        self._require_success(response, "load embedding input")
        return EmbeddingInput.model_validate(response.json())

    async def record_embeddings(self, document_id: str, payload: dict[str, Any]) -> None:
        response = await self.client.post(
            f"{self.settings.backend_url}/internal/v1/documents/{document_id}/embeddings",
            json=payload,
        )
        self._require_success(response, "record segment embeddings")

    async def complete_processing(self, document_id: str, job_id: str, attempt_id: str) -> None:
        response = await self.client.post(
            f"{self.settings.backend_url}/internal/v1/documents/{document_id}/processing-complete",
            json={"job_id": job_id, "attempt_id": attempt_id},
        )
        if response.status_code == 503 and self._has_durable_followup(response, document_id, ("normalization", "segmentation", "classification", "embedding")):
            return
        self._require_success(response, "complete processing")

    @staticmethod
    def _has_durable_followup(response: httpx.Response, document_id: str, expected_job_types: tuple[str, ...]) -> bool:
        try:
            body = response.json()
        except ValueError:
            return False
        if not isinstance(body, dict) or not isinstance(body.get("error"), dict) or body["error"].get("code") != "queue_unavailable":
            return False
        job = body.get("job")
        if not isinstance(job, dict) or job.get("job_type") not in expected_job_types:
            return False
        if not all(isinstance(job.get(key), str) for key in ("job_id", "attempt_id", "document_id")):
            return False
        try:
            job_id, attempt_id, response_document_id = (UUID(job[key]) for key in ("job_id", "attempt_id", "document_id"))
            return all(identity.int != 0 for identity in (job_id, attempt_id, response_document_id)) and response_document_id == UUID(document_id)
        except ValueError:
            return False

    @staticmethod
    def _require_success(response: httpx.Response, operation: str) -> None:
        if response.is_success:
            return
        # Upstream bodies can contain internal details and are surfaced by the
        # worker's dispatch endpoints and persisted job failures.
        request_id = response.headers.get("X-Request-ID", "")
        try:
            request_id = str(UUID(request_id)) if request_id else ""
        except ValueError:
            request_id = ""
        raise BackendError(f"{operation} failed ({response.status_code})", response.status_code, request_id)
