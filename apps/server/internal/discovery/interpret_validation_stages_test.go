package discovery

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func TestLegacySuccessfulParserValidationStagesPreserveSentinelAndPermissionOrder(t *testing.T) {
	for _, tc := range []struct {
		name, stage, reason string
		change              func(*WorkerResult)
	}{
		{"provenance", "legacy_provenance", "invalid_worker_header", func(w *WorkerResult) { w.TaxonomyHash = "private model hash" }},
		{"criteria", "legacy_criteria", "invalid_criteria", func(w *WorkerResult) { w.Interpretation.DocumentTypes = []string{"private model value"} }},
		{"anchor", "legacy_anchor", "unquoted_phrase", func(w *WorkerResult) { w.Interpretation.UnsupportedMediumPhrases = []string{"private unquoted hint"} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parsed := sample()
			tc.change(&parsed)
			parser := &parserStub{result: parsed}
			people := &personStub{}
			_, err := (Service{Parser: parser, Persons: people}).Interpret(context.Background(), uuid.New(), "letters by Ada private query phrase")
			var failure *diagnostics.ValidationFailure
			if !errors.Is(err, ErrInvalidInterpretation) || !errors.As(err, &failure) || failure.Stage != tc.stage || failure.Reason != tc.reason || !strings.Contains(diagnostics.Location(err), "discovery/interpret.go:") || parser.called != 1 || len(people.names) != 0 {
				t.Fatalf("validation/permission order changed: %T %+v origin=%q calls=%d", err, failure, diagnostics.Location(err), len(people.names))
			}
			if strings.Contains(err.Error(), "private") {
				t.Fatal("private response text exposed")
			}
		})
	}
}
