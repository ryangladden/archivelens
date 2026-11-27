import asyncio
from collections.abc import Awaitable, Callable
from contextlib import asynccontextmanager, suppress
from datetime import date
from hashlib import sha256
import logging
from pathlib import Path
import shutil
import tempfile

from fastapi import BackgroundTasks, Depends, FastAPI, Header, HTTPException, Response, status
import httpx
from pydantic import BaseModel, ConfigDict, Field

from .artifacts import InvalidSource
from .artifact_generation import generate_artifact_files
from .backend import BackendClient, BackendError
from .config import Settings
from .discovery_query import interpret as interpret_discovery
from .classification import ClassificationConfig, JevClassifier
from .embeddings import SegmentEmbedder
from .models import ArtifactJobRequest, DispatchDetails, GeneratedArtifact, NormalizedSpan, PortraitValidationRequest, TranscriptionSpan
from .line_recovery import InvalidLineSelection, InvalidLineSource, crop_line
from .job_sources import download_artifact_sources, download_transcription_sources
from .job_reporting import report_processing_failure, safe_log_summary as _safe_log_summary
from .normalization import OllamaNormalizer, PROMPT_VERSION, TYPED_PROMPT_VERSION, retryable_provider_error
from .pdf_text import PDFIUM_ARTIFACT_FORMAT, decode_pdfium_spans
from .ocr import ImageTranscriber
from .ocr_suggestions import review_ocr
from .ollama_admission import OllamaAdmission
from .portraits import validate_person_portrait
from .segmentation import segment_spans


logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(name)s %(message)s")
# httpx INFO messages include full URLs, including temporary S3 signatures.
# Keep HTTP errors in our own sanitized job diagnostics instead of request logs.
logging.getLogger("httpx").setLevel(logging.WARNING)
logging.getLogger("httpcore").setLevel(logging.WARNING)


class HealthCheckAccessLogFilter(logging.Filter):
    def filter(self, record: logging.LogRecord) -> bool:
        args = record.args
        if record.name == "uvicorn.access" and isinstance(args, tuple) and len(args) >= 3:
            method, path = args[1], str(args[2]).split("?", 1)[0]
            if method == "GET" and path in ("/health/live", "/health/ready"):
                return False
        return True


logging.getLogger("uvicorn.access").addFilter(HealthCheckAccessLogFilter())
logger = logging.getLogger("archive-worker")
settings = Settings.from_environment()
backend = BackendClient(settings)
active_attempts: set[str] = set()
active_lock = asyncio.Lock()
model_inference_lock = asyncio.Lock()
ollama_admission = OllamaAdmission(backend)
transcriber: ImageTranscriber | None = None
transcriber_lock = asyncio.Lock()


@asynccontextmanager
async def lifespan(_: FastAPI):
    yield
    await backend.close()


app = FastAPI(title="Archive Lens worker", version="0.1.0", lifespan=lifespan)


class LineTranscriptionRequest(BaseModel):
    url: str
    polygon: list[list[float]]


class QueryEmbeddingRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")
    query: str = Field(min_length=1, max_length=512)


class DiscoveryInterpretRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")
    query: str = Field(min_length=1, max_length=200)
    reference_date: date  # Go-captured UTC date, not a date extracted from query
    relationship_options: list[str] = Field(min_length=1, max_length=128)


class DiscoveryCriteriaSuggestionRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")
    query: str = Field(min_length=1, max_length=200)
    reference_date: date
    relationship_options: list[str] = Field(min_length=1, max_length=128)


async def authenticate(authorization: str | None = Header(default=None)) -> None:
    if authorization != f"Bearer {settings.worker_service_token}":
        raise HTTPException(status_code=status.HTTP_401_UNAUTHORIZED, detail="invalid worker credentials")


@app.get("/health/live")
async def live() -> dict[str, str]:
    return {"status": "ok"}


@app.get("/health/ready")
async def ready() -> dict[str, str]:
    return {"status": "ready"}


@app.post(
    "/v1/validate/person-portrait",
    status_code=status.HTTP_204_NO_CONTENT,
    dependencies=[Depends(authenticate)],
)
async def validate_portrait(request: PortraitValidationRequest) -> Response:
    temporary_directory = Path(tempfile.mkdtemp(prefix="archivelens-person-portrait-"))
    portrait_path = temporary_directory / "portrait.webp"
    try:
        content_type = await backend.download(request.url, portrait_path)
        await asyncio.to_thread(validate_person_portrait, portrait_path, content_type, request.expected_size)
        return Response(status_code=status.HTTP_204_NO_CONTENT)
    except InvalidSource as error:
        raise HTTPException(status_code=status.HTTP_422_UNPROCESSABLE_CONTENT, detail=str(error)) from error
    except BackendError as error:
        code = status.HTTP_422_UNPROCESSABLE_CONTENT if error.status_code == 422 else status.HTTP_503_SERVICE_UNAVAILABLE
        raise HTTPException(status_code=code, detail=str(error)) from error
    except Exception as error:
        logger.error("person portrait validation failed: %s", _safe_log_summary(error))
        raise HTTPException(status_code=status.HTTP_503_SERVICE_UNAVAILABLE, detail="portrait validation failed") from error
    finally:
        shutil.rmtree(temporary_directory, ignore_errors=True)


@app.post("/v1/transcribe/line", dependencies=[Depends(authenticate)])
async def transcribe_selected_line(request: LineTranscriptionRequest) -> dict[str, str]:
    global transcriber
    temporary_directory = Path(tempfile.mkdtemp(prefix="archivelens-line-ocr-"))
    source = temporary_directory / "source.png"
    crop = temporary_directory / "line.png"
    try:
        content_type = await backend.download(request.url, source)
        if content_type not in ("image/png", "application/octet-stream"):
            raise InvalidLineSource("The transcription source is invalid")
        await asyncio.to_thread(crop_line, source, request.polygon, crop)
        async with transcriber_lock:
            if transcriber is None:
                transcriber = await asyncio.to_thread(ImageTranscriber, settings.ocr_language, settings.ocr_device)
            try:
                spans = await asyncio.to_thread(transcriber.transcribe, crop)
            except ValueError as error:
                raise InvalidLineSelection("No text was found in that selection") from error
        text = " ".join(span.original_transcription for span in spans).strip()
        if not text or len(text) > 2000:
            raise InvalidLineSelection("No usable text was found in that selection")
        return {"text": text}
    except InvalidLineSelection as error:
        raise HTTPException(status_code=status.HTTP_422_UNPROCESSABLE_CONTENT, detail=str(error)) from error
    except InvalidLineSource as error:
        logger.error("selected line source invalid: %s", _safe_log_summary(error))
        raise HTTPException(status_code=status.HTTP_503_SERVICE_UNAVAILABLE, detail="The line source is unavailable") from error
    except BackendError as error:
        logger.error("selected line source download failed: %s", _safe_log_summary(error))
        raise HTTPException(status_code=status.HTTP_503_SERVICE_UNAVAILABLE, detail="The line source is unavailable") from error
    except Exception as error:
        logger.error("selected line OCR failed: %s", _safe_log_summary(error))
        raise HTTPException(status_code=status.HTTP_503_SERVICE_UNAVAILABLE, detail="The selection could not be transcribed") from error
    finally:
        shutil.rmtree(temporary_directory, ignore_errors=True)


@app.post(
    "/v1/jobs/artifacts",
    status_code=status.HTTP_202_ACCEPTED,
    dependencies=[Depends(authenticate)],
)
async def accept_artifact_job(job: ArtifactJobRequest, tasks: BackgroundTasks) -> Response:
    temporary_directory = await _begin_attempt(job, "artifacts")
    if temporary_directory is None:
        return Response(status_code=status.HTTP_202_ACCEPTED)
    attempt_key = job.attempt_id
    source_paths: list[Path] = []
    try:
        details = await backend.job_details(job.job_id, job.attempt_id)
        if (
            details.job_type != "artifacts"
            or details.document_id != job.document_id
            or details.job_id != job.job_id
            or details.attempt_id != job.attempt_id
        ):
            raise InvalidSource("job dispatch details do not match the request")
        source_paths = await download_artifact_sources(details, backend, temporary_directory, settings.maximum_source_bytes)
        if details.state in ("queued", "dispatching"):
            await backend.update_state(job.job_id, job.attempt_id, "accepted")
        elif details.state not in ("accepted", "running"):
            raise InvalidSource(f"job cannot be resumed from state {details.state}")
    except InvalidSource as error:
        logger.warning("artifact job %s attempt %s rejected: %s", job.job_id, job.attempt_id, _safe_log_summary(error))
        try:
            await backend.update_state(
                job.job_id,
                job.attempt_id,
                "cancelled",
                retryable=False,
                error_code="invalid_source",
                error_message=str(error),
            )
        except Exception as report_error:
            logger.error("could not record artifact rejection for job %s attempt %s: %s", job.job_id, job.attempt_id, _safe_log_summary(report_error))
        await _release_attempt(attempt_key, temporary_directory)
        raise HTTPException(status_code=status.HTTP_422_UNPROCESSABLE_CONTENT, detail=str(error)) from error
    except BackendError as error:
        logger.warning("could not accept artifact job %s attempt %s: %s", job.job_id, job.attempt_id, _safe_log_summary(error))
        await _release_attempt(attempt_key, temporary_directory)
        code = status.HTTP_409_CONFLICT if error.status_code == 409 else status.HTTP_503_SERVICE_UNAVAILABLE
        raise HTTPException(status_code=code, detail=str(error)) from error
    except Exception as error:
        logger.error("could not accept artifact job %s attempt %s: %s", job.job_id, job.attempt_id, _safe_log_summary(error))
        await _release_attempt(attempt_key, temporary_directory)
        raise HTTPException(status_code=status.HTTP_503_SERVICE_UNAVAILABLE, detail="worker could not accept the job") from error

    tasks.add_task(process_artifacts, details, source_paths, temporary_directory)
    return Response(status_code=status.HTTP_202_ACCEPTED)


@app.post(
    "/v1/jobs/transcription",
    status_code=status.HTTP_202_ACCEPTED,
    dependencies=[Depends(authenticate)],
)
async def accept_transcription_job(job: ArtifactJobRequest, tasks: BackgroundTasks) -> Response:
    temporary_directory = await _begin_attempt(job, "transcription")
    if temporary_directory is None:
        return Response(status_code=status.HTTP_202_ACCEPTED)
    attempt_key = job.attempt_id
    source_paths: list[Path] = []
    extracted_text_path: Path | None = None
    try:
        details = await backend.job_details(job.job_id, job.attempt_id)
        if (
            details.job_type != "transcription"
            or details.document_id != job.document_id
            or details.job_id != job.job_id
            or details.attempt_id != job.attempt_id
        ):
            raise InvalidSource("job dispatch details do not match the request")
        source_paths, extracted_text_path = await download_transcription_sources(
            details, backend, temporary_directory, settings.maximum_transcription_source_bytes
        )
        if details.state in ("queued", "dispatching"):
            await backend.update_state(job.job_id, job.attempt_id, "accepted")
        elif details.state not in ("accepted", "running"):
            raise InvalidSource(f"job cannot be resumed from state {details.state}")
    except InvalidSource as error:
        logger.warning("transcription job %s attempt %s rejected: %s", job.job_id, job.attempt_id, _safe_log_summary(error))
        try:
            await backend.update_state(
                job.job_id, job.attempt_id, "cancelled", retryable=False,
                error_code="invalid_source", error_message=str(error),
            )
        except Exception as report_error:
            logger.error("could not record transcription rejection for job %s attempt %s: %s", job.job_id, job.attempt_id, _safe_log_summary(report_error))
        await _release_attempt(attempt_key, temporary_directory)
        raise HTTPException(status_code=status.HTTP_422_UNPROCESSABLE_CONTENT, detail=str(error)) from error
    except BackendError as error:
        logger.warning("could not accept transcription job %s attempt %s: %s", job.job_id, job.attempt_id, _safe_log_summary(error))
        await _release_attempt(attempt_key, temporary_directory)
        code = status.HTTP_409_CONFLICT if error.status_code == 409 else status.HTTP_503_SERVICE_UNAVAILABLE
        raise HTTPException(status_code=code, detail=str(error)) from error
    except Exception as error:
        logger.error("could not accept transcription job %s attempt %s: %s", job.job_id, job.attempt_id, _safe_log_summary(error))
        await _release_attempt(attempt_key, temporary_directory)
        raise HTTPException(status_code=status.HTTP_503_SERVICE_UNAVAILABLE, detail="worker could not accept the job") from error

    tasks.add_task(process_transcription, details, source_paths, extracted_text_path, temporary_directory)
    return Response(status_code=status.HTTP_202_ACCEPTED)


@app.post("/v1/jobs/normalization", status_code=status.HTTP_202_ACCEPTED, dependencies=[Depends(authenticate)])
async def accept_normalization_job(job: ArtifactJobRequest, tasks: BackgroundTasks) -> Response:
    accepted = await _accept_text_job(job, "normalization")
    if accepted is not None:
        details, temporary_directory = accepted
        tasks.add_task(process_normalization, details, temporary_directory)
    return Response(status_code=status.HTTP_202_ACCEPTED)


@app.post("/v1/jobs/classification", status_code=status.HTTP_202_ACCEPTED, dependencies=[Depends(authenticate)])
async def accept_classification_job(job: ArtifactJobRequest, tasks: BackgroundTasks) -> Response:
    accepted = await _accept_text_job(job, "classification")
    if accepted is not None:
        details, temporary_directory = accepted
        tasks.add_task(process_classification, details, temporary_directory)
    return Response(status_code=status.HTTP_202_ACCEPTED)


@app.post("/v1/jobs/segmentation", status_code=status.HTTP_202_ACCEPTED, dependencies=[Depends(authenticate)])
async def accept_segmentation_job(job: ArtifactJobRequest, tasks: BackgroundTasks) -> Response:
    accepted = await _accept_text_job(job, "segmentation")
    if accepted is not None:
        details, temporary_directory = accepted
        tasks.add_task(process_segmentation, details, temporary_directory)
    return Response(status_code=status.HTTP_202_ACCEPTED)


@app.post("/v1/jobs/embedding", status_code=status.HTTP_202_ACCEPTED, dependencies=[Depends(authenticate)])
async def accept_embedding_job(job: ArtifactJobRequest, tasks: BackgroundTasks) -> Response:
    accepted = await _accept_text_job(job, "embedding")
    if accepted is not None:
        details, temporary_directory = accepted
        tasks.add_task(process_embeddings, details, temporary_directory)
    return Response(status_code=status.HTTP_202_ACCEPTED)


@app.post("/v1/discovery/interpret", dependencies=[Depends(authenticate)])
async def interpret_discovery_query(request: DiscoveryInterpretRequest) -> dict:
    query = request.query.strip()
    if not query or any(ord(character) < 32 or ord(character) == 127 for character in query):
        raise HTTPException(status_code=status.HTTP_422_UNPROCESSABLE_CONTENT, detail="invalid search query")
    provider = settings.discovery_query_provider
    endpoint = settings.openai_endpoint if provider == "openai" else settings.ollama_endpoint
    key = settings.openai_api_key if provider == "openai" else settings.ollama_api_key
    decision_endpoint = settings.jev_endpoint if settings.discovery_decision_provider == "jev" else settings.ollama_endpoint
    decision_key = settings.jev_api_key if settings.discovery_decision_provider == "jev" else settings.ollama_api_key
    if not endpoint or not decision_endpoint or (provider == "openai" and not key) or (settings.discovery_decision_provider == "jev" and not decision_key):
        raise HTTPException(status_code=status.HTTP_503_SERVICE_UNAVAILABLE, detail="Discovery interpretation unavailable")
    try:
        # Go's worker client times out at 90s. Bound the entire interpretation,
        # including queueing and all taxonomy batches, below that deadline.
        async with asyncio.timeout(75):
            async with _model_slot(provider):
                return await interpret_discovery(query, endpoint, settings.discovery_query_model,
                                                 min(settings.ollama_timeout_seconds, 60.0), key,
                                                 settings.discovery_decision_model,
                                                 provider=provider,
                                                 decision_provider=settings.discovery_decision_provider,
                                                 decision_endpoint=decision_endpoint,
                                                 decision_api_key=decision_key,
                                                 gate_threshold=(settings.jev_classification_yes_threshold
                                                                 if settings.discovery_decision_provider == "jev" else 0.5),
                                                 reference_date=request.reference_date.isoformat(),
                                                 relationship_options=request.relationship_options)
    except Exception as error:
        logger.error("Discovery interpretation failed: %s", _safe_log_summary(error))
        raise HTTPException(status_code=status.HTTP_503_SERVICE_UNAVAILABLE,
                            detail="Discovery interpretation unavailable") from error


@app.post("/v1/discovery/criteria-suggestions", dependencies=[Depends(authenticate)])
async def suggest_discovery_criteria(request: DiscoveryCriteriaSuggestionRequest) -> dict:
    query = request.query
    if not query.strip() or any(ord(character) < 32 or ord(character) == 127 for character in query):
        raise HTTPException(status_code=status.HTTP_422_UNPROCESSABLE_CONTENT, detail="invalid search query")
    provider = settings.discovery_query_provider
    endpoint = settings.openai_endpoint if provider == "openai" else settings.ollama_endpoint
    key = settings.openai_api_key if provider == "openai" else settings.ollama_api_key
    decision_endpoint = settings.jev_endpoint if settings.discovery_decision_provider == "jev" else settings.ollama_endpoint
    decision_key = settings.jev_api_key if settings.discovery_decision_provider == "jev" else settings.ollama_api_key
    if not endpoint or not decision_endpoint or (provider == "openai" and not key) or (settings.discovery_decision_provider == "jev" and not decision_key):
        raise HTTPException(status_code=status.HTTP_503_SERVICE_UNAVAILABLE, detail="Discovery suggestions unavailable")
    try:
        async with asyncio.timeout(75):
            async with _model_slot(provider):
                return await interpret_discovery(
                    query, endpoint, settings.discovery_query_model, min(settings.ollama_timeout_seconds, 60.0), key,
                    settings.discovery_decision_model, provider=provider,
                    decision_provider=settings.discovery_decision_provider, decision_endpoint=decision_endpoint,
                    decision_api_key=decision_key,
                    gate_threshold=(settings.jev_classification_yes_threshold
                                    if settings.discovery_decision_provider == "jev" else 0.5),
                    reference_date=request.reference_date.isoformat(),
                    relationship_options=request.relationship_options, assisted=True)
    except Exception as error:
        logger.error("Discovery criteria suggestion failed: %s", _safe_log_summary(error))
        raise HTTPException(status_code=status.HTTP_503_SERVICE_UNAVAILABLE,
                            detail="Discovery suggestions unavailable") from error


@app.post("/v1/embeddings/query", dependencies=[Depends(authenticate)])
async def embed_query(request: QueryEmbeddingRequest) -> dict[str, object]:
    query = request.query.strip()
    if not query or len(query) > 512 or any(ord(character) < 32 or ord(character) == 127 for character in query):
        raise HTTPException(status_code=status.HTTP_422_UNPROCESSABLE_CONTENT, detail="invalid search query")
    provider = settings.default_embedding_provider
    model = settings.ollama_embedding_model if provider == "ollama" else settings.openai_embedding_model
    endpoint = settings.ollama_endpoint if provider == "ollama" else settings.openai_endpoint
    api_key = settings.ollama_api_key if provider == "ollama" else settings.openai_api_key
    embedder = SegmentEmbedder(provider, endpoint, model, settings.ollama_timeout_seconds, api_key=api_key)
    try:
        async with _model_slot(provider):
            vectors, model_version = await embedder.embed([query])
        vector = vectors[0]
        return {
            "provider_type": provider,
            "model": model,
            "model_version": model_version,
            "configuration_version": "segment-content-v1",
            "dimensions": len(vector),
            "metric": "cosine",
            "embedding": vector,
        }
    except Exception as error:
        logger.error("query embedding failed: %s", _safe_log_summary(error))
        raise HTTPException(status_code=status.HTTP_503_SERVICE_UNAVAILABLE, detail="query embedding unavailable") from error
    finally:
        await embedder.close()


async def _accept_text_job(job: ArtifactJobRequest, job_type: str) -> tuple[DispatchDetails, Path] | None:
    temporary_directory = await _begin_attempt(job, job_type)
    if temporary_directory is None:
        return None
    attempt_key = job.attempt_id
    try:
        details = await backend.job_details(job.job_id, job.attempt_id)
        if details.job_type != job_type or details.document_id != job.document_id or details.job_id != job.job_id or details.attempt_id != job.attempt_id or details.source is not None:
            raise InvalidSource("job dispatch details do not match the request")
        if details.state in ("queued", "dispatching"):
            await backend.update_state(job.job_id, job.attempt_id, "accepted")
        elif details.state not in ("accepted", "running"):
            raise InvalidSource(f"job cannot be resumed from state {details.state}")
        return details, temporary_directory
    except InvalidSource as error:
        logger.warning("%s job %s attempt %s rejected: %s", job_type, job.job_id, job.attempt_id, _safe_log_summary(error))
        try:
            await backend.update_state(job.job_id, job.attempt_id, "cancelled", retryable=False, error_code="invalid_job", error_message=str(error))
        except Exception as report_error:
            logger.error("could not record %s rejection for job %s attempt %s: %s", job_type, job.job_id, job.attempt_id, _safe_log_summary(report_error))
        await _release_attempt(attempt_key, temporary_directory)
        raise HTTPException(status_code=status.HTTP_422_UNPROCESSABLE_CONTENT, detail=str(error)) from error
    except BackendError as error:
        logger.warning("could not accept %s job %s attempt %s: %s", job_type, job.job_id, job.attempt_id, _safe_log_summary(error))
        await _release_attempt(attempt_key, temporary_directory)
        code = status.HTTP_409_CONFLICT if error.status_code == 409 else status.HTTP_503_SERVICE_UNAVAILABLE
        raise HTTPException(status_code=code, detail=str(error)) from error
    except Exception as error:
        logger.error("could not accept %s job %s attempt %s: %s", job_type, job.job_id, job.attempt_id, _safe_log_summary(error))
        await _release_attempt(attempt_key, temporary_directory)
        raise HTTPException(status_code=status.HTTP_503_SERVICE_UNAVAILABLE, detail="worker could not accept the job") from error


async def _begin_attempt(job: ArtifactJobRequest, job_type: str) -> Path | None:
    async with active_lock:
        if job.attempt_id in active_attempts:
            return None
        active_attempts.add(job.attempt_id)
    try:
        return Path(tempfile.mkdtemp(prefix=f"archivelens-{job_type}-"))
    except Exception as error:
        async with active_lock:
            active_attempts.discard(job.attempt_id)
        logger.error("could not prepare %s job %s attempt %s: %s", job_type, job.job_id, job.attempt_id, _safe_log_summary(error))
        raise HTTPException(status_code=status.HTTP_503_SERVICE_UNAVAILABLE, detail="worker could not accept the job") from error


async def process_artifacts(details: DispatchDetails, source_paths: list[Path], temporary_directory: Path) -> None:
    heartbeat_stop = asyncio.Event()
    heartbeat_task: asyncio.Task[None] | None = None
    try:
        await backend.update_state(details.job_id, details.attempt_id, "running")
        heartbeat_task = asyncio.create_task(_heartbeat(details, heartbeat_stop))
        sources = details.sources or ([details.source] if details.source else [])
        output_directory = temporary_directory / "outputs"
        source_keys = [source.object_key for source in sources]
        artifact_files = await generate_artifact_files(source_paths, source_keys, output_directory)
        requests = await backend.prepare_artifact_outputs(details.job_id, details.attempt_id, [GeneratedArtifact(kind=item.kind,object_key="",mime_type=item.mime_type,page_number=item.page_number) for item in artifact_files])
        outputs = {(output["kind"],output["page_number"]): output for output in requests}
        generated: list[GeneratedArtifact] = []
        for artifact in artifact_files:
            output = outputs.get((artifact.kind,artifact.page_number))
            if output is None or output["method"] != "PUT":
                raise RuntimeError(f"missing upload request for {artifact.kind}")
            content_type = output.get("headers",{}).get("Content-Type", "")
            if content_type != artifact.mime_type:
                raise RuntimeError(f"invalid upload content type for {artifact.kind}")
            await backend.upload(output["url"], artifact.path, output.get("headers",{}))
            generated.append(
                GeneratedArtifact(
                    kind=artifact.kind,
                    object_key=output["object_key"],
                    mime_type=artifact.mime_type,
                    page_number=artifact.page_number,
                )
            )
        await backend.record_artifacts(
            details.document_id, details.job_id, details.attempt_id, generated
        )
        await backend.complete_artifacts(details.document_id, details.job_id, details.attempt_id)
        logger.info("artifact job %s attempt %s completed", details.job_id, details.attempt_id)
    except Exception as error:
        retryable = retryable_provider_error(error) if isinstance(error, httpx.HTTPStatusError) else True
        await report_processing_failure(
            backend, logger, details, stage="artifact", error=error, retryable=retryable,
            error_code="artifact_processing_failed", message_prefix="Artifact processing failed",
        )
    finally:
        heartbeat_stop.set()
        if heartbeat_task is not None:
            heartbeat_task.cancel()
            with suppress(asyncio.CancelledError):
                await heartbeat_task
        await _release_attempt(details.attempt_id, temporary_directory)


async def process_transcription(details: DispatchDetails, source_paths: list[Path], extracted_text_path: Path | None, temporary_directory: Path) -> None:
    global transcriber
    heartbeat_stop = asyncio.Event()
    heartbeat_task: asyncio.Task[None] | None = None
    try:
        await backend.update_state(details.job_id, details.attempt_id, "running")
        heartbeat_task = asyncio.create_task(_heartbeat(details, heartbeat_stop))
        spans = []
        used_extracted_text = extracted_text_path is not None
        used_pdfium = False
        if used_extracted_text:
            extracted_text = await asyncio.to_thread(extracted_text_path.read_text, encoding="utf-8")
            if extracted_text.startswith('{"format": "' + PDFIUM_ARTIFACT_FORMAT + '"'):
                spans = decode_pdfium_spans(extracted_text)
                used_pdfium = True
            else:
                spans = _text_block_spans(extracted_text)
            if not spans:
                raise InvalidSource("the extracted text artifact contains no usable text")
        else:
            ordinal = 0
            for page_number, source_path in enumerate(source_paths, 1):
                async with transcriber_lock:
                    if transcriber is None: transcriber = await asyncio.to_thread(ImageTranscriber, settings.ocr_language, settings.ocr_device)
                    page_spans = await asyncio.to_thread(transcriber.transcribe, source_path)
                for span in page_spans: span.ordinal=ordinal; span.page_number=page_number; ordinal += 1
                spans.extend(page_spans)
        for start in range(0, len(spans), 100):
            await backend.record_transcription(
                details.document_id,
                details.job_id,
                details.attempt_id,
                spans[start : start + 100],
                len(spans), method="pdfium" if used_pdfium else "tika" if used_extracted_text else "paddleocr",
                provider_type="pdfium_local" if used_pdfium else "apache_tika" if used_extracted_text else "paddleocr_local",
                model="PDFium" if used_pdfium else "Apache Tika" if used_extracted_text else "PP-OCRv5_mobile",
                model_version="5.13.0" if used_pdfium else "4.x" if used_extracted_text else "3",
                configuration_version="page-lines-v1" if used_pdfium else "body-text-v1" if used_extracted_text else "english-cpu-v1",
            )
        await backend.complete_transcription(details.document_id, details.job_id, details.attempt_id)
        logger.info("transcription job %s attempt %s completed with %d spans", details.job_id, details.attempt_id, len(spans))
    except Exception as error:
        await report_processing_failure(
            backend, logger, details, stage="transcription", error=error, retryable=True,
            error_code="transcription_processing_failed", message_prefix="Transcription failed",
        )
    finally:
        heartbeat_stop.set()
        if heartbeat_task is not None:
            heartbeat_task.cancel()
            with suppress(asyncio.CancelledError):
                await heartbeat_task
        await _release_attempt(details.attempt_id, temporary_directory)


def _text_block_spans(text: str, maximum_characters: int = 2000) -> list[TranscriptionSpan]:
    paragraphs = [paragraph.strip() for paragraph in text.replace("\r\n", "\n").replace("\r", "\n").split("\n\n") if paragraph.strip()]
    blocks: list[str] = []
    for paragraph in paragraphs:
        while len(paragraph) > maximum_characters:
            split_at = paragraph.rfind(" ", 0, maximum_characters + 1)
            if split_at < maximum_characters // 2:
                split_at = maximum_characters
            blocks.append(paragraph[:split_at].strip())
            paragraph = paragraph[split_at:].strip()
        if paragraph:
            blocks.append(paragraph)
    return [
        TranscriptionSpan(ordinal=ordinal, span_type="text_block", original_transcription=content, page_number=1)
        for ordinal, content in enumerate(blocks)
    ]


@asynccontextmanager
async def _model_slot(provider: str):
    if provider == "ollama":
        async with model_inference_lock:
            async with ollama_admission.hold():
                yield
    else:
        yield


async def _job_provider(details: DispatchDetails) -> str:
    if details.job_type == "normalization":
        provider = settings.default_normalization_provider
        if not settings.llm_transcription_suggestions and provider == "ollama":
            # OCR correction suggestions can be disabled without requiring a model.
            source = await backend.processing_input(details.job_id, details.attempt_id)
            if source.source_method == "paddleocr":
                return "local"
        return provider
    return {
        "classification": settings.default_classification_provider,
        "embedding": settings.default_embedding_provider,
    }[details.job_type]


# Hold the distributed slot for the entire Ollama stage. Remote providers do not
# consume Ollama capacity. A single heartbeat covers both waiting and processing.
async def _run_serialized_model_job(
    processor: Callable[[DispatchDetails, Path], Awaitable[None]],
    details: DispatchDetails,
    temporary_directory: Path,
) -> None:
    heartbeat_stop = asyncio.Event()
    heartbeat_task: asyncio.Task[None] | None = None
    try:
        heartbeat_task = asyncio.create_task(_heartbeat(details, heartbeat_stop))
        provider = await _job_provider(details)
        if provider == "ollama" and model_inference_lock.locked():
            logger.info("%s job %s attempt %s waiting for Ollama admission", details.job_type, details.job_id, details.attempt_id)
        async with _model_slot(provider):
            await backend.update_state(details.job_id, details.attempt_id, "running")
            await processor(details, temporary_directory)
    except asyncio.CancelledError:
        raise
    except Exception as error:
        await report_processing_failure(
            backend, logger, details, stage=details.job_type, error=error, retryable=True,
            error_code=f"{details.job_type}_failed", message_prefix=f"{details.job_type.title()} job could not start",
        )
    finally:
        heartbeat_stop.set()
        if heartbeat_task is not None:
            heartbeat_task.cancel()
            with suppress(asyncio.CancelledError):
                await heartbeat_task
        await _release_attempt(details.attempt_id, temporary_directory)


async def process_normalization(details: DispatchDetails, temporary_directory: Path) -> None:
    await _run_serialized_model_job(_process_normalization, details, temporary_directory)


async def _process_normalization(details: DispatchDetails, temporary_directory: Path) -> None:
    normalizer: OllamaNormalizer | None = None
    try:
        source = await backend.processing_input(details.job_id, details.attempt_id)
        use_llm = source.source_method in ("tika", "pdfium") or settings.llm_transcription_suggestions
        provider = settings.default_normalization_provider
        ocr_split = use_llm and provider == "ollama" and source.source_method == "paddleocr"
        model = settings.openai_normalization_model if provider == "openai" else (settings.ocr_correction_model if ocr_split else settings.ollama_model)
        endpoint = settings.openai_endpoint if provider == "openai" else settings.ollama_endpoint
        api_key = settings.openai_api_key if provider == "openai" else settings.ollama_api_key
        if use_llm and (not endpoint or (provider == "openai" and not api_key)):
            missing = "OPENAI_API_KEY/OPENAI_ENDPOINT" if provider == "openai" else "OLLAMA_ENDPOINT"
            await backend.update_state(details.job_id, details.attempt_id, "failed", retryable=False,
                error_code=f"{provider}_not_configured", error_message=f"{missing} is not configured")
            logger.warning("normalization job %s attempt %s stopped: %s is not configured", details.job_id, details.attempt_id, missing)
            return
        if use_llm:
            normalizer = OllamaNormalizer(endpoint, model, settings.ollama_timeout_seconds,
                provider=provider, api_key=api_key)
            model_version = await normalizer.model_version()
        else:
            model_version = "identity-v1"
        if ocr_split:
            normalizer.ocr_num_ctx = settings.ocr_num_ctx
            normalizer.ocr_num_predict = settings.ocr_num_predict
            all_normalized = await review_ocr(normalizer, source.spans,
                targets=settings.ocr_window_targets, context=settings.ocr_window_context,
                budget=settings.ocr_input_token_budget, retries=settings.ocr_output_retries,
                correction_model=settings.ocr_correction_model, person_model=settings.ocr_person_model,
                job_id=details.job_id, attempt_id=details.attempt_id)
        else:
            all_normalized = []
            for start in range(0, len(source.spans), 20):
                batch = source.spans[start:start + 20]
                if normalizer is not None:
                    all_normalized.extend(await normalizer.normalize_resilient(batch, source_method=source.source_method,
                        transcription_suggestions=settings.llm_transcription_suggestions))
                else:
                    all_normalized.extend(NormalizedSpan(span_id=span.id, normalized_content=span.content) for span in batch)
        prompt_version = TYPED_PROMPT_VERSION if source.source_method in ("tika", "pdfium") else ("archive-ocr-two-pass-v4-conservative-punctuation" if ocr_split else PROMPT_VERSION if use_llm else "archive-identity-v1")
        config_version = (f"ocr-two-pass-v4-{settings.ocr_correction_model}-{settings.ocr_person_model}-ctx{settings.ocr_num_ctx}-out{settings.ocr_num_predict}-targets{settings.ocr_window_targets}-context{settings.ocr_window_context}-budget{settings.ocr_input_token_budget}"
            if ocr_split else f"structured-span-batches-v4-{provider if use_llm else 'local'}-llm-{int(settings.llm_transcription_suggestions)}")
        for start in range(0, len(all_normalized), 100):
            await backend.record_normalization(details.document_id, details.job_id, details.attempt_id, all_normalized[start:start + 100], len(source.spans), model_version, prompt_version,
                provider_type=provider if use_llm else "identity",
                model=model if use_llm else "identity",
                configuration_version=config_version)
        await backend.complete_processing(details.document_id, details.job_id, details.attempt_id)
        logger.info("normalization job %s attempt %s completed with %d spans", details.job_id, details.attempt_id, len(source.spans))
    except Exception as error:
        retryable = retryable_provider_error(error) or (
            isinstance(error, BackendError)
            and (error.status_code in (408, 429) or error.status_code >= 500)
        )
        error_code = "normalization_failed" if retryable else (
            "normalization_backend_rejected" if isinstance(error, BackendError) else "normalization_provider_rejected"
        )
        await report_processing_failure(
            backend, logger, details, stage="normalization", error=error, retryable=retryable,
            error_code=error_code, message_prefix="Normalization failed",
        )
    finally:
        try:
            if normalizer is not None:
                await normalizer.close()
        except Exception as error:
            logger.error("normalizer cleanup failed for job %s attempt %s: %s", details.job_id, details.attempt_id, _safe_log_summary(error))


async def process_classification(details: DispatchDetails, temporary_directory: Path) -> None:
    await _run_serialized_model_job(_process_classification, details, temporary_directory)


async def _process_classification(details: DispatchDetails, temporary_directory: Path) -> None:
    classifier: JevClassifier | None = None
    try:
        provider = settings.default_classification_provider
        if provider == "ollama":
            endpoint = settings.ollama_endpoint
            if endpoint:
                endpoint = endpoint if endpoint.endswith("/v1/systemone") else f"{endpoint}/v1/systemone"
            api_key = settings.ollama_api_key
            model = settings.ollama_classification_model
        else:
            endpoint = settings.jev_endpoint
            api_key = settings.jev_api_key
            model = settings.jev_model
        if not endpoint or (provider == "jev" and not api_key):
            missing = "OLLAMA_ENDPOINT" if provider == "ollama" else "JEV_ENDPOINT/JEV_API_KEY"
            await backend.update_state(details.job_id, details.attempt_id, "failed", retryable=False,
                error_code=f"{provider}_not_configured", error_message=f"{missing} is not configured")
            return
        source = await backend.classification_input(details.job_id, details.attempt_id)
        if source.get("document_id") != details.document_id or not source.get("segments"):
            raise RuntimeError("classification input is incomplete")
        yes_threshold = settings.ollama_classification_yes_threshold if provider == "ollama" else settings.jev_classification_yes_threshold
        question_limit = 64 if provider == "ollama" else 255
        classifier = JevClassifier(api_key, ClassificationConfig(
            base_threshold=yes_threshold, theme_threshold=yes_threshold,
            endpoint=endpoint, model=model, max_questions_per_request=question_limit,
            num_ctx=settings.ollama_classification_num_ctx if provider == "ollama" else None,
            timeout_seconds=settings.ollama_timeout_seconds if provider == "ollama" else 30,
        ))
        run_id = source["segmentation_run_id"]
        context_fallback_splits = 0
        for start in range(0, len(source["segments"]), 20):
            segments = source["segments"][start:start + 20]
            results = []
            for segment in segments:
                result = await classifier.classify(segment["content"])
                context_fallback_splits += result.get("context_fallback_splits", 0)
                results.append({
                    "segment_id": segment["id"],
                    "content_sha256": sha256(segment["content"].encode("utf-8")).hexdigest(),
                    "base_emotions": result["base_emotions"], "base_scores": result["base_scores"],
                    "secondary_emotion": result["secondary_emotion"], "secondary_bases": result["secondary_bases"],
                    "themes": result["themes"], "theme_scores": result["theme_scores"],
                })
            await backend.record_classification(details.document_id, {
                "job_id": details.job_id, "attempt_id": details.attempt_id,
                "segmentation_run_id": run_id, "provider_type": provider, "model": model,
                "model_version": model, "emotion_taxonomy_version": classifier.emotions["version"],
                "theme_taxonomy_version": classifier.themes["version"],
                "configuration_version": f"{provider}-systemone-layered-v2", "base_threshold": yes_threshold,
                "theme_threshold": yes_threshold,
                "total_segments": len(source["segments"]), "segments": results,
            })
        await backend.complete_processing(details.document_id, details.job_id, details.attempt_id)
        if context_fallback_splits:
            logger.warning("classification job %s required %d context-driven theme request splits for model %s", details.job_id, context_fallback_splits, model)
        logger.info("classification job %s attempt %s completed with %d segments", details.job_id, details.attempt_id, len(source["segments"]))
    except Exception as error:
        retryable = retryable_provider_error(error) or (isinstance(error, BackendError) and (error.status_code in (408, 429) or error.status_code >= 500))
        await report_processing_failure(
            backend, logger, details, stage="classification", error=error, retryable=retryable,
            error_code="classification_failed" if retryable else "classification_provider_rejected",
            message_prefix="Classification failed",
        )
    finally:
        try:
            if classifier is not None:
                await classifier.close()
        except Exception as error:
            logger.error("classifier cleanup failed for job %s attempt %s: %s", details.job_id, details.attempt_id, _safe_log_summary(error))


async def process_segmentation(details: DispatchDetails, temporary_directory: Path) -> None:
    heartbeat_stop = asyncio.Event()
    heartbeat_task: asyncio.Task[None] | None = None
    try:
        await backend.update_state(details.job_id, details.attempt_id, "running")
        heartbeat_task = asyncio.create_task(_heartbeat(details, heartbeat_stop))
        source = await backend.processing_input(details.job_id, details.attempt_id)
        target_tokens = settings.text_segmentation_target_tokens
        overlap_tokens = settings.text_segmentation_overlap
        segments = await asyncio.to_thread(segment_spans, source.spans, target_tokens, overlap_tokens)
        if not segments:
            raise RuntimeError("segmentation input was empty")
        for start in range(0, len(segments), 100):
            await backend.record_segmentation(details.document_id, details.job_id, details.attempt_id, segments[start:start + 100], len(segments), target_tokens=target_tokens, overlap_tokens=overlap_tokens)
        await backend.complete_processing(details.document_id, details.job_id, details.attempt_id)
        logger.info("segmentation job %s attempt %s completed with %d segments", details.job_id, details.attempt_id, len(segments))
    except Exception as error:
        await report_processing_failure(
            backend, logger, details, stage="segmentation", error=error, retryable=True,
            error_code="segmentation_failed", message_prefix="Segmentation failed",
        )
    finally:
        heartbeat_stop.set()
        if heartbeat_task is not None:
            heartbeat_task.cancel()
            with suppress(asyncio.CancelledError):
                await heartbeat_task
        await _release_attempt(details.attempt_id, temporary_directory)


async def process_embeddings(details: DispatchDetails, temporary_directory: Path) -> None:
    await _run_serialized_model_job(_process_embeddings, details, temporary_directory)


async def _process_embeddings(details: DispatchDetails, temporary_directory: Path) -> None:
    embedder: SegmentEmbedder | None = None
    try:
        source = await backend.embedding_input(details.job_id, details.attempt_id)
        if not source.segments:
            raise RuntimeError("embedding input was empty")
        provider = settings.default_embedding_provider
        model = settings.ollama_embedding_model if provider == "ollama" else settings.openai_embedding_model
        endpoint = settings.ollama_endpoint if provider == "ollama" else settings.openai_endpoint
        api_key = settings.ollama_api_key if provider == "ollama" else settings.openai_api_key
        embedder = SegmentEmbedder(provider, endpoint, model, settings.ollama_timeout_seconds, api_key=api_key)
        model_version = await embedder.model_version()
        total_segments = len(source.segments)
        for start in range(0, total_segments, 32):
            batch = source.segments[start:start + 32]
            vectors, returned_model = await embedder.embed([segment.content for segment in batch])
            if returned_model != model_version or len(vectors) != len(batch):
                raise RuntimeError("embedding provider returned inconsistent batch metadata")
            dimensions = len(vectors[0])
            await backend.record_embeddings(details.document_id, {
                "job_id": details.job_id,
                "attempt_id": details.attempt_id,
                "segmentation_run_id": source.segmentation_run_id,
                "provider_type": provider,
                "model": model,
                "model_version": model_version,
                "configuration_version": "segment-content-v1",
                "dimensions": dimensions,
                "metric": "cosine",
                "total_segments": total_segments,
                "segments": [
                    {
                        "segment_id": segment.id,
                        "content_sha256": sha256(segment.content.encode("utf-8")).hexdigest(),
                        "embedding": vector,
                    }
                    for segment, vector in zip(batch, vectors, strict=True)
                ],
            })
        await backend.complete_processing(details.document_id, details.job_id, details.attempt_id)
        logger.info("embedding job %s attempt %s completed with %d segments (%s, %d dimensions)", details.job_id, details.attempt_id, total_segments, model, dimensions)
    except Exception as error:
        await report_processing_failure(
            backend, logger, details, stage="embedding", error=error, retryable=True,
            error_code="embedding_failed", message_prefix="Segment embedding failed",
        )
    finally:
        if embedder is not None:
            try:
                await embedder.close()
            except Exception as error:
                logger.error("embedding client cleanup failed for job %s attempt %s: %s", details.job_id, details.attempt_id, _safe_log_summary(error))


async def _heartbeat(details: DispatchDetails, stop: asyncio.Event) -> None:
    while not stop.is_set():
        try:
            await asyncio.wait_for(stop.wait(), timeout=settings.heartbeat_seconds)
        except TimeoutError:
            try:
                await backend.heartbeat(details.job_id, details.attempt_id)
            except Exception as error:
                logger.error("heartbeat failed for job %s attempt %s: %s", details.job_id, details.attempt_id, _safe_log_summary(error))


async def _release_attempt(attempt_id: str, temporary_directory: Path) -> None:
    shutil.rmtree(temporary_directory, ignore_errors=True)
    async with active_lock:
        active_attempts.discard(attempt_id)
