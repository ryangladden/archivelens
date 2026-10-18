package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/rs/zerolog"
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
