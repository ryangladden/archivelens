import asyncio
import importlib
from contextlib import asynccontextmanager
from dataclasses import replace
from types import SimpleNamespace

from unittest.mock import AsyncMock

from archive_worker.models import DispatchDetails


def test_model_processing_jobs_share_one_slot_and_waiters_keep_heartbeating(monkeypatch, tmp_path) -> None:
    monkeypatch.setenv("INTERNAL_SERVICE_TOKEN", "test-internal-token")
    monkeypatch.setenv("WORKER_SERVICE_TOKEN", "test-worker-token")
    worker = importlib.import_module("archive_worker.main")
    monkeypatch.setattr(worker, "model_inference_lock", asyncio.Lock())
    monkeypatch.setattr(worker.backend, "update_state", _async_noop)
    waiting_heartbeat = asyncio.Event()
    active = 0
    maximum_active = 0
    completed: list[str] = []

    async def heartbeat(details, stop) -> None:
        if details.job_id == "second":
            waiting_heartbeat.set()
        await stop.wait()

    async def process(details, temporary_directory) -> None:
        nonlocal active, maximum_active
        active += 1
        maximum_active = max(maximum_active, active)
        await asyncio.sleep(0.03)
        active -= 1
        completed.append(details.job_id)

    monkeypatch.setattr(worker, "_heartbeat", heartbeat)
    first_dir = tmp_path / "first"
    second_dir = tmp_path / "second"
    first_dir.mkdir()
    second_dir.mkdir()
    first = DispatchDetails(job_id="first", attempt_id="attempt-first", document_id="doc-first", job_type="normalization", state="accepted")
    second = DispatchDetails(job_id="second", attempt_id="attempt-second", document_id="doc-second", job_type="embedding", state="accepted")

    async def run_both() -> None:
        await asyncio.wait_for(asyncio.gather(
            worker._run_serialized_model_job(process, first, first_dir),
            worker._run_serialized_model_job(process, second, second_dir),
        ), timeout=1)

    asyncio.run(run_both())

    assert maximum_active == 1
    assert completed == ["first", "second"]
    assert waiting_heartbeat.is_set()
    assert not first_dir.exists() and not second_dir.exists()


def test_waiting_ollama_job_is_not_marked_running_before_admission(monkeypatch, tmp_path) -> None:
    worker = importlib.import_module("archive_worker.main")
    monkeypatch.setattr(worker, "model_inference_lock", asyncio.Lock())
    update_state = AsyncMock()
    monkeypatch.setattr(worker.backend, "update_state", update_state)
    waiting = asyncio.Event()
    release = asyncio.Event()
    processed = asyncio.Event()

    @asynccontextmanager
    async def hold():
        waiting.set()
        await release.wait()
        yield

    monkeypatch.setattr(worker.ollama_admission, "hold", hold)
    directory = tmp_path / "waiting"
    directory.mkdir()
    details = DispatchDetails(job_id="waiting", attempt_id="waiting", document_id="doc", job_type="embedding", state="accepted")

    async def process(details, directory):
        processed.set()

    async def run():
        task = asyncio.create_task(worker._run_serialized_model_job(process, details, directory))
        await asyncio.wait_for(waiting.wait(), 1)
        assert update_state.await_count == 0
        assert not processed.is_set()
        release.set()
        await asyncio.wait_for(task, 1)

    asyncio.run(run())
    update_state.assert_awaited_once_with("waiting", "waiting", "running")
    assert processed.is_set() and not directory.exists()


def test_spellcheck_only_ocr_does_not_take_ollama_slot(monkeypatch) -> None:
    worker = importlib.import_module("archive_worker.main")
    monkeypatch.setattr(worker, "settings", replace(worker.settings, llm_transcription_suggestions=False))
    read_input = AsyncMock(return_value=SimpleNamespace(source_method="paddleocr"))
    monkeypatch.setattr(worker.backend, "processing_input", read_input)
    details = DispatchDetails(job_id="job", attempt_id="attempt", document_id="doc", job_type="normalization", state="accepted")
    assert asyncio.run(worker._job_provider(details)) == "local"
    read_input.return_value.source_method = "tika"
    assert asyncio.run(worker._job_provider(details)) == "ollama"


def test_remote_model_jobs_do_not_wait_for_ollama(monkeypatch, tmp_path) -> None:
    worker = importlib.import_module("archive_worker.main")
    async def remote_provider(details):
        return "jev" if details.job_type == "classification" else "openai"

    monkeypatch.setattr(worker, "_job_provider", remote_provider)
    monkeypatch.setattr(worker, "model_inference_lock", asyncio.Lock())
    monkeypatch.setattr(worker.backend, "update_state", AsyncMock())
    started = asyncio.Event()
    release = asyncio.Event()
    active = 0
    maximum_active = 0

    async def process(details, directory):
        nonlocal active, maximum_active
        active += 1
        maximum_active = max(active, maximum_active)
        if maximum_active == 2:
            release.set()
        started.set()
        await release.wait()
        active -= 1

    async def run():
        first, second = tmp_path / "one", tmp_path / "two"
        first.mkdir()
        second.mkdir()
        await asyncio.wait_for(asyncio.gather(*[
            worker._run_serialized_model_job(process, DispatchDetails(
                job_id=name, attempt_id=name, document_id=name, job_type=stage, state="accepted"), path)
            for name, stage, path in (("one", "classification", first), ("two", "embedding", second))
        ]), timeout=1)

    asyncio.run(run())
    assert maximum_active == 2


def test_model_slot_and_directory_are_released_on_processor_failure(monkeypatch, tmp_path) -> None:
    worker = importlib.import_module("archive_worker.main")
    monkeypatch.setattr(worker, "model_inference_lock", asyncio.Lock())
    monkeypatch.setattr(worker.backend, "update_state", AsyncMock())
    report = AsyncMock()
    monkeypatch.setattr(worker, "report_processing_failure", report)
    details = DispatchDetails(job_id="failed", attempt_id="failed-attempt", document_id="doc", job_type="embedding", state="accepted")
    directory = tmp_path / "failed"
    directory.mkdir()

    async def fail(details, directory) -> None:
        raise RuntimeError("private document content")

    asyncio.run(worker._run_serialized_model_job(fail, details, directory))

    assert report.await_count == 1
    assert report.await_args.kwargs["error_code"] == "embedding_failed"
    assert not worker.model_inference_lock.locked()
    assert not directory.exists()


async def _async_noop(*args, **kwargs) -> None:
    return None
