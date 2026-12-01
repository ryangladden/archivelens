package diagnostics

import (
	"context"
	"errors"
	"net"
	"net/url"
	"testing"
)

func TestQueueCategoryUsesOnlyFixedLabels(t *testing.T) {
	for _, tc := range []struct {
		cause error
		want  string
	}{
		{errors.New("private queue token"), "unknown"},
		{context.Canceled, "canceled"},
		{context.DeadlineExceeded, "timeout"},
		{&url.Error{Op: "secret", URL: "secret", Err: &net.OpError{Op: "dial", Err: errors.New("secret address")}}, "transport"},
	} {
		if got := QueueCategory(tc.cause); got != tc.want {
			t.Fatalf("category %s want %s", got, tc.want)
		}
	}
}
