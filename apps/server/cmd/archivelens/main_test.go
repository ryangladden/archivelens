package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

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

func TestLineOCRPersistenceFailureLogsDraftWithoutDatabaseDetail(t *testing.T) {
	var logs bytes.Buffer
	logger := zerolog.New(&logs)
	draftID, attemptID := uuid.New(), uuid.New()
	err := &jobs.LineDraftPersistenceError{DraftID: draftID, AttemptID: attemptID, Err: diagnostics.At(errors.New("private database detail"))}
	logLineOCRFailure(logger.Error(), err)
	entry := logs.String()
	if !strings.Contains(entry, draftID.String()) || !strings.Contains(entry, attemptID.String()) || !strings.Contains(entry, "cause_origin") {
		t.Fatalf("line OCR log lacks safe failure context: %s", entry)
	}
	if strings.Contains(entry, "private database detail") {
		t.Fatalf("database detail leaked in log: %s", entry)
	}
}
