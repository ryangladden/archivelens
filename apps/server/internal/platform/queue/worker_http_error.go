package queue

import (
	"errors"
	"fmt"

	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// WorkerHTTPError preserves the transport or SkipRetry cause without exposing
// request URLs, tokens, payloads, worker responses, or dependency text.
type WorkerHTTPError struct {
	Status int
	Err    error
}

func (e *WorkerHTTPError) Error() string {
	if e.Status >= 100 && e.Status <= 599 {
		return fmt.Sprintf("worker dispatch failed (%d)", e.Status)
	}
	return "worker dispatch failed"
}
func (e *WorkerHTTPError) Unwrap() error { return e.Err }

func workerHTTPDetails(err error) (status int, category string) {
	category = "unknown"
	var failure *WorkerHTTPError
	if !errors.As(err, &failure) {
		return 0, category
	}
	if failure.Status >= 100 && failure.Status <= 599 {
		status = failure.Status
	}
	return status, diagnostics.QueueCategory(err)
}
