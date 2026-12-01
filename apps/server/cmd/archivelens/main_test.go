package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func TestInvalidLogLevelStopsBeforeOneShotInitialization(t *testing.T) {
	if os.Getenv("ARCHIVELENS_TEST_INVALID_LEVEL") == "1" {
		os.Args = []string{os.Args[0], "--init-db"}
		main() // must fail before it attempts database initialization
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestInvalidLogLevelStopsBeforeOneShotInitialization$")
	cmd.Env = append(os.Environ(), "ARCHIVELENS_TEST_INVALID_LEVEL=1", "ARCHIVELENS_LOG_LEVEL=secret-invalid-value", "DATABASE_URL=")
	output, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "invalid ARCHIVELENS_LOG_LEVEL") || strings.Contains(string(output), "DATABASE_URL is required") || strings.Contains(string(output), "secret-invalid-value") {
		t.Fatalf("one-shot log level validation did not fail closed: exit=%v output=%s", err, output)
	}
}

func TestSafeFailureEventKeepsCauseLocationWithoutErrorText(t *testing.T) {
	var logs bytes.Buffer
	logger := zerolog.New(&logs)
	cause := diagnostics.At(errors.New("private database connection detail"))

	safeFailureEvent(logger.Error(), cause).Msg("database startup failed")

	entry := logs.String()
	if !strings.Contains(entry, `"cause_origin":"apps/server/cmd/archivelens/main_test.go:`) ||
		!strings.Contains(entry, `"cause_type":"*errors.errorString"`) {
		t.Fatalf("safe cause metadata missing: %s", entry)
	}
	if strings.Contains(entry, "private database connection detail") {
		t.Fatalf("dependency error text leaked: %s", entry)
	}
}

func TestReconciliationFailureLogsFailedAttemptWithoutQueueDetail(t *testing.T) {
	var logs bytes.Buffer
	logger := zerolog.New(&logs)
	jobID, attemptID := uuid.New(), uuid.New()
	err := &jobs.QueueDispatchError{JobID: jobID, AttemptID: attemptID, Err: diagnostics.At(errors.New("private queue detail"))}
	logReconciliationFailure(logger, err)
	entry := logs.String()
	if !strings.Contains(entry, jobID.String()) || !strings.Contains(entry, attemptID.String()) || !strings.Contains(entry, "cause_origin") {
		t.Fatalf("reconciliation log lacks safe failure context: %s", entry)
	}
	if strings.Contains(entry, "private queue detail") {
		t.Fatalf("queue detail leaked in log: %s", entry)
	}
}

func TestReconciliationFailureLogsEveryFailedAttemptWithoutQueueDetail(t *testing.T) {
	var logs bytes.Buffer
	logger := zerolog.New(&logs)
	firstJob, firstAttempt := uuid.New(), uuid.New()
	secondJob, secondAttempt := uuid.New(), uuid.New()
	err := &jobs.QueueDispatchError{
		JobID: firstJob, AttemptID: firstAttempt,
		FailedAttempts: []jobs.DispatchFailure{
			{JobID: firstJob, AttemptID: firstAttempt},
			{JobID: secondJob, AttemptID: secondAttempt},
		},
		Err: diagnostics.At(errors.New("private queue detail")),
	}
	logReconciliationFailure(logger, err)
	entry := logs.String()
	for _, id := range []uuid.UUID{firstJob, firstAttempt, secondJob, secondAttempt} {
		if !strings.Contains(entry, id.String()) {
			t.Fatalf("failed attempt %s missing from logs: %s", id, entry)
		}
	}
	if strings.Count(entry, "job reconciliation dispatch failed") != 2 || !strings.Contains(entry, `"failed_attempt_count":2`) {
		t.Fatalf("expected one bounded structured event per failed attempt: %s", entry)
	}
	if strings.Contains(entry, "private queue detail") {
		t.Fatalf("queue detail leaked in log: %s", entry)
	}
}

func TestReconciliationUsesEachFailedEnqueueCauseAndDoesNotDuplicate(t *testing.T) {
	var logs bytes.Buffer
	logger := zerolog.New(&logs).Level(zerolog.ErrorLevel)
	firstDoc, firstJob, firstAttempt := uuid.New(), uuid.New(), uuid.New()
	secondDoc, secondJob, secondAttempt := uuid.New(), uuid.New(), uuid.New()
	firstCause := diagnostics.At(errors.New("private redis password"))
	secondCause := diagnostics.At(context.DeadlineExceeded)
	dispatch := &jobs.QueueDispatchError{DocumentID: firstDoc, JobID: firstJob, AttemptID: firstAttempt, FailedAttempts: []jobs.DispatchFailure{
		{DocumentID: firstDoc, JobID: firstJob, AttemptID: firstAttempt, Cause: firstCause},
		{DocumentID: secondDoc, JobID: secondJob, AttemptID: secondAttempt, Cause: secondCause},
	}, Err: errors.Join(firstCause, secondCause)}
	logReconciliationFailure(logger, dispatch)
	lines := bytes.Split(bytes.TrimSpace(logs.Bytes()), []byte("\n"))
	if len(lines) != 2 {
		t.Fatalf("one event per failed attempt: %s", logs.String())
	}
	for i, tc := range []struct {
		doc, job, attempt uuid.UUID
		category          string
	}{{firstDoc, firstJob, firstAttempt, "unknown"}, {secondDoc, secondJob, secondAttempt, "timeout"}} {
		line := string(lines[i])
		for _, part := range []string{tc.doc.String(), tc.job.String(), tc.attempt.String(), `"operation":"reconcile_enqueue"`, `"dispatch_state":"durable_pending"`, `"retryable":true`, `"queue_category":"` + tc.category + `"`, `"cause_origin":"apps/server/cmd/archivelens/main_test.go:`} {
			if !strings.Contains(line, part) {
				t.Fatalf("missing %s: %s", part, line)
			}
		}
		if strings.Contains(line, "private redis password") || strings.Contains(line, "request_id") {
			t.Fatalf("unsafe background log: %s", line)
		}
	}
}

func TestLineOCRPersistenceFailureLogsDraftWithoutDatabaseDetail(t *testing.T) {
	var logs bytes.Buffer
	logger := zerolog.New(&logs)
	draftID, attemptID := uuid.New(), uuid.New()
	err := &jobs.LineDraftPersistenceError{DraftID: draftID, AttemptID: attemptID, Err: diagnostics.At(errors.New("private database detail"))}
	logLineOCRFailure(logger.Error(), err)
	entry := logs.String()
	if !strings.Contains(entry, draftID.String()) || !strings.Contains(entry, attemptID.String()) || !strings.Contains(entry, "cause_origin") || !strings.Contains(entry, `"operation":"process_line_ocr_draft"`) || !strings.Contains(entry, `"event":"operational_failure"`) {
		t.Fatalf("line OCR log lacks safe failure context: %s", entry)
	}
	if strings.Contains(entry, "private database detail") {
		t.Fatalf("database detail leaked in log: %s", entry)
	}
}
