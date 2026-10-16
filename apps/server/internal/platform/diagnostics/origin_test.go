package diagnostics

import (
	"errors"
	"strings"
	"testing"
)

func TestAtPreservesCauseAndRecordsStaticLocation(t *testing.T) {
	cause := errors.New("private detail")
	wrapped := At(cause)
	if !errors.Is(wrapped, cause) {
		t.Fatal("cause no longer unwraps")
	}
	origin := wrapped.(*Origin)
	if !strings.Contains(origin.Location(), "apps/server/internal/platform/diagnostics/origin_test.go:") {
		t.Fatalf("unexpected origin: %q", origin.Location())
	}
	if At(nil) != nil {
		t.Fatal("nil error should stay nil")
	}
	if At(wrapped) != wrapped {
		t.Fatal("first origin should be preserved")
	}
	if Location(errors.New("unmarked")) != "" || Location(wrapped) != origin.Location() {
		t.Fatal("wrapped origin lookup failed")
	}
}
