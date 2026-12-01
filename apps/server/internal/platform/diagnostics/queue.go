package diagnostics

import (
	"context"
	"errors"
	"net"
	"net/url"
)

// QueueCategory classifies causes without logging dependency messages, addresses
// or queue payloads. Unknown causes remain unknown rather than guessing.
func QueueCategory(err error) string {
	var netErr net.Error
	var urlErr *url.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	case errors.As(err, &netErr), errors.As(err, &urlErr):
		return "transport"
	default:
		return "unknown"
	}
}
