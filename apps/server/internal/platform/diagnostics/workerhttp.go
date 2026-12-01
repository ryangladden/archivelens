package diagnostics

import (
	"context"
	"errors"
	"net"

	"github.com/google/uuid"
)

// WorkerHTTPFailure contains only trusted, fixed operation names and bounded
// response metadata. Unwrap preserves both the existing classification sentinel
// (if any) and the transport or decode cause. Error never includes an URL/body.
type WorkerHTTPFailure struct {
	Operation, Category string
	Status              int
	Sentinel, Cause     error
}

func (e *WorkerHTTPFailure) Error() string { return "worker HTTP operation failed" }
func (e *WorkerHTTPFailure) Unwrap() []error {
	var causes []error
	if e.Sentinel != nil {
		causes = append(causes, e.Sentinel)
	}
	if e.Cause != nil {
		causes = append(causes, e.Cause)
	}
	return causes
}
func WorkerHTTP(operation string, status int, cause, sentinel error) error {
	// Operations are assigned only at the two trusted client call sites.
	category := "unavailable"
	switch {
	case errors.Is(cause, context.DeadlineExceeded):
		category = "timeout"
	case errors.Is(cause, context.Canceled):
		category = "canceled"
	default:
		var network net.Error
		switch {
		case errors.As(cause, &network) && network.Timeout():
			category = "timeout"
		case status == 422:
			category = "rejected"
		case status == 401 || status == 403:
			category = "unauthorized"
		case status >= 400 && status < 500:
			category = "rejected"
		case status >= 500:
			category = "unavailable"
		case status == 0:
			category = "transport"
		}
	}
	if status < 100 || status > 599 {
		status = 0
	}
	return &WorkerHTTPFailure{Operation: operation, Category: category, Status: status, Sentinel: sentinel, Cause: cause}
}
func ValidRequestID(ctx context.Context) string {
	id := RequestID(ctx)
	parsed, err := uuid.Parse(id)
	if err != nil || parsed == uuid.Nil {
		return ""
	}
	return parsed.String()
}
