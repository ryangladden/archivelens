package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func TestFailureMessageIdentifiesOperationWithoutDependencyDetails(t *testing.T) {
	message := failureMessage("connect to database", diagnostics.At(errors.New("private database URL and credentials")))
	if !strings.Contains(message, "connect to database") || !strings.Contains(message, "cause_type=*errors.errorString") || !strings.Contains(message, "main_test.go:") {
		t.Fatalf("safe failure context missing: %s", message)
	}
	if strings.Contains(message, "private database URL and credentials") {
		t.Fatalf("dependency detail leaked: %s", message)
	}
}
