package discoveryquery

import (
	"errors"
	"strings"
	"testing"

	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func TestAssistedTranslationFailureStagesAndSentinel(t *testing.T) {
	const query = "private proposal query"
	const date = "2026-02-03"
	for _, tc := range []struct {
		name, stage, reason string
		change              func(*AssistedWorkerResult)
	}{
		{"intent", "assisted_intent", "invalid_shape", func(w *AssistedWorkerResult) { w.AssistedCriteria.AuthorNames = nil }},
		{"provenance", "assisted_provenance", "invalid_worker_header", func(w *AssistedWorkerResult) { w.ModelVersion = "private model version" }},
		{"interpretation", "assisted_interpretation", "invalid_shape", func(w *AssistedWorkerResult) { w.Interpretation.SemanticQuery = "private model interpretation" }},
		{"inspection", "assisted_inspection", "invalid_inspection", func(w *AssistedWorkerResult) { w.Inspection = nil }},
		{"mapping", "assisted_mapping", "invalid_relationship_field", func(w *AssistedWorkerResult) {
			w.AssistedCriteria.Relationships = []AssistedRelationshipProposal{{Field: "private_relationship_field", Value: "sister", SourcePhrase: "private proposed phrase"}}
			refreshAssistedInspection(w, query, date)
		}},
		{"date_range", "assisted_mapping", "invalid_date_range", func(w *AssistedWorkerResult) {
			min, max := "2027", "2026"
			w.AssistedCriteria.Date = &AssistedInclusiveDate{Min: &min, Max: &max, SourcePhrase: "private time phrase"}
			refreshAssistedInspection(w, query, date)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			worker := assistedWorker(query)
			tc.change(&worker)
			_, err := TranslateAssistedProposal(query, date, worker, assistedOptions())
			var failure *diagnostics.ValidationFailure
			if !errors.Is(err, ErrInvalidAssistedProposal) || !errors.As(err, &failure) || failure.Stage != tc.stage || failure.Reason != tc.reason || !strings.Contains(diagnostics.Location(err), "discoveryquery/assisted_translation.go:") {
				t.Fatalf("stage/sentinel/origin lost: %T %+v %q", err, failure, diagnostics.Location(err))
			}
			if strings.Contains(err.Error(), "private") {
				t.Fatal("private model data leaked in error")
			}
		})
	}
	_, err := TranslateAssistedProposal(query, "invalid-date", assistedWorker(query), assistedOptions())
	var failure *diagnostics.ValidationFailure
	if !errors.As(err, &failure) || failure.Stage != "assisted_provenance" || failure.Reason != "invalid_reference_date" {
		t.Fatal("reference-date stage lost")
	}
}
