import asyncio
from contextlib import asynccontextmanager, suppress
import logging
from pathlib import Path
import shutil
import tempfile

import httpx
from fastapi import BackgroundTasks, Depends, FastAPI, Header, HTTPException, Response, status
from pydantic import BaseModel

from .artifacts import InvalidSource, generate_document_artifacts, generate_pdf_artifacts, validate_source
from .backend import BackendClient, BackendError
from .config import Settings
from .continuous_documents import generate_continuous_artifacts, is_continuous_document
from .models import ArtifactJobRequest, DispatchDetails, GeneratedArtifact, PortraitValidationRequest, TranscriptionSpan
from .line_recovery import InvalidLineSelection, InvalidLineSource, crop_line
from .normalization import OllamaNormalizer, PROMPT_VERSION, TIKA_PROMPT_VERSION, retryable_provider_error
from .ocr import ImageTranscriber
from .portraits import validate_person_portrait
from .segmentation import segment_spans
from .tika_client import TikaTextExtractor
from .typed_documents import convert_rtf_to_html, convert_to_pdf, is_typed_document


logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(name)s %(message)s")
logger = logging.getLogger("archive-worker")
settings = Settings.from_environment()
backend = BackendClient(settings)
active_attempts: set[str] = set()
active_lock = asyncio.Lock()
transcriber: ImageTranscriber | None = None
transcriber_lock = asyncio.Lock()
tika_extractor = TikaTextExtractor(settings.tika_endpoint, settings.tika_timeout_seconds)


@asynccontextmanager
async def lifespan(_: FastAPI):
    yield
    await backend.close()


app = FastAPI(title="Archive Lens worker", version="0.1.0", lifespan=lifespan)


class LineTranscriptionRequest(BaseModel):
    url: str
    polygon: list[list[float]]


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
    attempt_key = job.attempt_id
    async with active_lock:
        if attempt_key in active_attempts:
            return Response(status_code=status.HTTP_202_ACCEPTED)
        active_attempts.add(attempt_key)

    temporary_directory = Path(tempfile.mkdtemp(prefix="archivelens-artifacts-"))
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
        _validate_dispatch_contract(details)
        for index, source in enumerate(details.sources or ([details.source] if details.source else [])):
            source_path = temporary_directory / f"source-{index:04d}{Path(source.object_key).suffix}"
            content_type = await backend.download(source.url, source_path)
            await asyncio.to_thread(validate_source, source_path, source.object_key, content_type)
            source_paths.append(source_path)
        if sum(path.stat().st_size for path in source_paths) > settings.maximum_source_bytes:
            raise InvalidSource("document sources exceed the worker size limit")
        if details.state in ("queued", "dispatching"):
            await backend.update_state(job.job_id, job.attempt_id, "accepted")
        elif details.state not in ("accepted", "running"):
            raise InvalidSource(f"job cannot be resumed from state {details.state}")
    except InvalidSource as error:
        logger.warning("artifact job %s rejected: %s", job.job_id, error)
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
    attempt_key = job.attempt_id
    async with active_lock:
        if attempt_key in active_attempts:
            return Response(status_code=status.HTTP_202_ACCEPTED)
        active_attempts.add(attempt_key)

    temporary_directory = Path(tempfile.mkdtemp(prefix="archivelens-transcription-"))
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
        for index, source in enumerate(details.sources or ([details.source] if details.source else [])):
            if source.method != "GET" or source.kind not in ("transcription_source", "extracted_text"):
                raise InvalidSource("the transcription source request is invalid")
            path = temporary_directory / f"source-{index:04d}{Path(source.object_key).suffix}"
            content_type = await backend.download(source.url, path)
            if source.kind == "extracted_text":
                if extracted_text_path is not None:
                    raise InvalidSource("the extracted text request contains duplicates")
                if content_type not in ("text/plain", "", "application/octet-stream"):
                    raise InvalidSource("the extracted text content type is invalid")
                try:
                    extracted_text_path = path
                    text = path.read_text(encoding="utf-8-sig").replace("\x00", "").strip()
                except (OSError, UnicodeError) as error:
                    raise InvalidSource("the extracted text artifact is unreadable") from error
                if not text or not any(character.isalnum() for character in text):
                    raise InvalidSource("the extracted text artifact is empty")
            else:
                await asyncio.to_thread(validate_source, path, source.object_key, content_type)
                source_paths.append(path)
        if bool(extracted_text_path) == bool(source_paths):
            raise InvalidSource("the transcription source request is invalid")
        if details.state in ("queued", "dispatching"):
            await backend.update_state(job.job_id, job.attempt_id, "accepted")
        elif details.state not in ("accepted", "running"):
            raise InvalidSource(f"job cannot be resumed from state {details.state}")
    except InvalidSource as error:
        logger.warning("transcription job %s rejected: %s", job.job_id, error)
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


@app.post("/v1/jobs/segmentation", status_code=status.HTTP_202_ACCEPTED, dependencies=[Depends(authenticate)])
async def accept_segmentation_job(job: ArtifactJobRequest, tasks: BackgroundTasks) -> Response:
    accepted = await _accept_text_job(job, "segmentation")
    if accepted is not None:
        details, temporary_directory = accepted
        tasks.add_task(process_segmentation, details, temporary_directory)
    return Response(status_code=status.HTTP_202_ACCEPTED)


async def _accept_text_job(job: ArtifactJobRequest, job_type: str) -> tuple[DispatchDetails, Path] | None:
    attempt_key = job.attempt_id
    async with active_lock:
        if attempt_key in active_attempts:
            return None
        active_attempts.add(attempt_key)
    temporary_directory = Path(tempfile.mkdtemp(prefix=f"archivelens-{job_type}-"))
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


async def process_artifacts(details: DispatchDetails, source_paths: list[Path], temporary_directory: Path) -> None:
    heartbeat_stop = asyncio.Event()
    heartbeat_task: asyncio.Task[None] | None = None
    try:
        await backend.update_state(details.job_id, details.attempt_id, "running")
        heartbeat_task = asyncio.create_task(_heartbeat(details, heartbeat_stop))
        sources = details.sources or ([details.source] if details.source else [])
        output_directory = temporary_directory / "outputs"
        source_keys = [source.object_key for source in sources]
        if len(source_paths) == 1 and is_continuous_document(source_keys[0]):
            rtf_html = await asyncio.to_thread(convert_rtf_to_html, source_paths[0], output_directory / "conversion") if Path(source_keys[0]).suffix.lower() == ".rtf" else None
            artifact_files = await asyncio.to_thread(generate_continuous_artifacts, source_paths[0], source_keys[0], output_directory, rtf_html)
        elif len(source_paths) == 1 and (Path(source_keys[0]).suffix.lower() == ".pdf" or is_typed_document(source_keys[0])):
            normalized_pdf: Path | None = None
            pdf_path = source_paths[0]
            if is_typed_document(source_keys[0]):
                normalized_pdf = await asyncio.to_thread(convert_to_pdf, source_paths[0], output_directory / "conversion")
                pdf_path = normalized_pdf
            tika_text = await tika_extractor.extract_pdf_text(pdf_path)
            artifact_files = await asyncio.to_thread(
                generate_pdf_artifacts, pdf_path, output_directory, normalized_pdf, tika_text or None
            )
        else:
            artifact_files = await asyncio.to_thread(generate_document_artifacts, source_paths, source_keys, output_directory)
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
        logger.info("artifact job %s completed", details.job_id)
    except Exception as error:
        failure = _safe_error_summary(error)
        logger.error("artifact job %s attempt %s failed: %s", details.job_id, details.attempt_id, _safe_log_summary(error))
        try:
            await backend.update_state(
                details.job_id,
                details.attempt_id,
                "failed",
                retryable=True,
                error_code="artifact_processing_failed",
                error_message=f"Artifact processing failed: {failure}",
            )
        except Exception as report_error:
            logger.error("could not record artifact failure for job %s attempt %s: %s", details.job_id, details.attempt_id, _safe_log_summary(report_error))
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
        used_tika_text = extracted_text_path is not None
        if used_tika_text:
            extracted_text = await asyncio.to_thread(extracted_text_path.read_text, encoding="utf-8")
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
                len(spans), method="tika" if used_tika_text else "paddleocr",
                provider_type="apache_tika" if used_tika_text else "paddleocr_local",
                model="Apache Tika" if used_tika_text else "PP-OCRv5_mobile",
                model_version="4.x" if used_tika_text else "3",
                configuration_version="body-text-v1" if used_tika_text else "english-cpu-v1",
            )
        await backend.complete_transcription(details.document_id, details.job_id, details.attempt_id)
        logger.info("transcription job %s completed with %d spans", details.job_id, len(spans))
    except Exception as error:
        failure = _safe_error_summary(error)
        logger.error("transcription job %s attempt %s failed: %s", details.job_id, details.attempt_id, _safe_log_summary(error))
        try:
            await backend.update_state(
                details.job_id, details.attempt_id, "failed", retryable=True,
                error_code="transcription_processing_failed", error_message=f"Transcription failed: {failure}",
            )
        except Exception as report_error:
            logger.error("could not record transcription failure for job %s attempt %s: %s", details.job_id, details.attempt_id, _safe_log_summary(report_error))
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


async def process_normalization(details: DispatchDetails, temporary_directory: Path) -> None:
    heartbeat_stop = asyncio.Event()
    heartbeat_task: asyncio.Task[None] | None = None
    normalizer: OllamaNormalizer | None = None
    try:
        await backend.update_state(details.job_id, details.attempt_id, "running")
        heartbeat_task = asyncio.create_task(_heartbeat(details, heartbeat_stop))
        if not settings.ollama_endpoint:
            await backend.update_state(
                details.job_id, details.attempt_id, "failed", retryable=False,
                error_code="ollama_not_configured", error_message="OLLAMA_ENDPOINT is not configured",
            )
            logger.warning("normalization job %s stopped because OLLAMA_ENDPOINT is not configured", details.job_id)
            return
        source = await backend.processing_input(details.job_id, details.attempt_id)
        normalizer = OllamaNormalizer(settings.ollama_endpoint, settings.ollama_model, settings.ollama_timeout_seconds)
        model_version = await normalizer.model_version()
        for start in range(0, len(source.spans), 20):
            normalized = await normalizer.normalize(source.spans[start:start + 20], source_method=source.source_method)
            prompt_version = TIKA_PROMPT_VERSION if source.source_method == "tika" else PROMPT_VERSION
            await backend.record_normalization(details.document_id, details.job_id, details.attempt_id, normalized, len(source.spans), model_version, prompt_version)
        await backend.complete_processing(details.document_id, details.job_id, details.attempt_id)
        logger.info("normalization job %s completed with %d spans", details.job_id, len(source.spans))
    except Exception as error:
        failure = _safe_error_summary(error)
        logger.error("normalization job %s attempt %s failed: %s", details.job_id, details.attempt_id, _safe_log_summary(error))
        retryable = retryable_provider_error(error) or (
            isinstance(error, BackendError)
            and (error.status_code in (408, 429) or error.status_code >= 500)
        )
        error_code = "normalization_failed" if retryable else (
            "normalization_backend_rejected" if isinstance(error, BackendError) else "normalization_provider_rejected"
        )
        try:
            await backend.update_state(
                details.job_id, details.attempt_id, "failed", retryable=retryable,
                error_code=error_code,
                error_message=f"Normalization failed: {failure}",
            )
        except Exception as report_error:
            logger.error("could not record normalization failure for job %s attempt %s: %s", details.job_id, details.attempt_id, _safe_log_summary(report_error))
    finally:
        heartbeat_stop.set()
        if heartbeat_task is not None:
            heartbeat_task.cancel()
            with suppress(asyncio.CancelledError):
                await heartbeat_task
        if normalizer is not None:
            await normalizer.close()
        await _release_attempt(details.attempt_id, temporary_directory)


async def process_segmentation(details: DispatchDetails, temporary_directory: Path) -> None:
    heartbeat_stop = asyncio.Event()
    heartbeat_task: asyncio.Task[None] | None = None
    try:
        await backend.update_state(details.job_id, details.attempt_id, "running")
        heartbeat_task = asyncio.create_task(_heartbeat(details, heartbeat_stop))
        source = await backend.processing_input(details.job_id, details.attempt_id)
        segments = await asyncio.to_thread(segment_spans, source.spans)
        if not segments:
            raise RuntimeError("segmentation input was empty")
        for start in range(0, len(segments), 100):
            await backend.record_segmentation(details.document_id, details.job_id, details.attempt_id, segments[start:start + 100], len(segments))
        await backend.complete_processing(details.document_id, details.job_id, details.attempt_id)
        logger.info("segmentation job %s completed with %d segments", details.job_id, len(segments))
    except Exception as error:
        failure = _safe_error_summary(error)
        logger.error("segmentation job %s attempt %s failed: %s", details.job_id, details.attempt_id, _safe_log_summary(error))
        try:
            await backend.update_state(details.job_id, details.attempt_id, "failed", retryable=True, error_code="segmentation_failed", error_message=f"Segmentation failed: {failure}")
        except Exception as report_error:
            logger.error("could not record segmentation failure for job %s attempt %s: %s", details.job_id, details.attempt_id, _safe_log_summary(report_error))
    finally:
        heartbeat_stop.set()
        if heartbeat_task is not None:
            heartbeat_task.cancel()
            with suppress(asyncio.CancelledError):
                await heartbeat_task
        await _release_attempt(details.attempt_id, temporary_directory)


def _validate_dispatch_contract(details: DispatchDetails) -> None:
    sources = details.sources or ([details.source] if details.source else [])
    if not sources:
        raise InvalidSource("the source request is missing")
    if any(source.method != "GET" or source.kind != "original" for source in sources):
        raise InvalidSource("a source request is invalid")
    if [source.page_number for source in sources] != list(range(1, len(sources) + 1)):
        raise InvalidSource("source pages are not contiguous")


def _safe_error_summary(error: Exception) -> str:
    status_code = (
        error.status_code if isinstance(error, BackendError) else
        error.response.status_code if isinstance(error, httpx.HTTPStatusError) else None
    )
    error_type = type(error).__name__
    summary = f"{error_type} ({status_code})" if status_code is not None else error_type
    if isinstance(error, BackendError) and error.request_id:
        summary += f" request_id={error.request_id}"
    return summary


def _safe_log_summary(error: Exception) -> str:
    locations: list[str] = []
    traceback = error.__traceback__
    worker_directory = Path(__file__).parent
    while traceback is not None:
        code = traceback.tb_frame.f_code
        filename = Path(code.co_filename)
        if filename.parent == worker_directory:
            locations.append(f"{filename.name}:{code.co_name}:{traceback.tb_lineno}")
        traceback = traceback.tb_next
    summary = _safe_error_summary(error)
    return f"{summary} at {' <- '.join(locations[-8:])}" if locations else summary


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
