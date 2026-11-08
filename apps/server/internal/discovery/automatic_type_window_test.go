package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type typedWindowEvidenceStub struct{ types map[uuid.UUID]string }

func (s typedWindowEvidenceStub) LoadStructuredEvidence(_ context.Context, _ uuid.UUID, ids []uuid.UUID) ([]StructuredEvidence, error) {
	out := make([]StructuredEvidence, 0, len(ids))
	for _, id := range ids {
		out = append(out, StructuredEvidence{DocumentID: id, DocumentType: s.types[id]})
	}
	return out, nil
}

func TestAutomaticTypeOnlyPreservesDocumentEvidenceWithoutInventingPassages(t *testing.T) {
	stores, plan, letter, journal, embed, source := automaticTopicFixture()
	stores.Structured.Metadata = windowMetadataStub{ids: []uuid.UUID{letter, journal}}
	stores.Structured.Evidence = typedWindowEvidenceStub{types: map[uuid.UUID]string{letter: "letter", journal: "journal"}}
	plan.Emotions = nil
	plan.SemanticQuery = ""
	plan.Unserved = nil
	plan.DocumentTypes = []string{"letter", "journal"}
	got, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || got.MetadataStatus != "ok" || got.TaxonomyStatus != "not_requested" || got.StructuredStatus != "ok" ||
		got.SemanticStatus != "not_requested" || len(got.Items) != 2 || len(got.DocumentTypes) != 2 || embed.calls != 0 || source.called {
		t.Fatalf("two-type OR was not served as bounded metadata-only evidence: %+v %v", got, err)
	}
	for _, doc := range got.Items {
		if doc.Candidate.TypeStatus != "verified" || doc.Excerpt != nil || doc.ExcerptStatus != "metadata_only" || doc.Candidate.BestSegmentID != uuid.Nil {
			t.Fatal("document type invented a matching passage", doc)
		}
	}
	plan.DocumentTypes = []string{"letter", "letter"}
	if out, err := stores.Load(context.Background(), uuid.New(), plan); !errors.Is(err, ErrInvalidCandidate) || len(out.Items) != 0 {
		t.Fatal("invalid duplicate type choice was silently accepted", err, out)
	}
	plan.DocumentTypes = []string{"letter", "journal", "audio"}
	if out, err := stores.Load(context.Background(), uuid.New(), plan); !errors.Is(err, ErrInvalidCandidate) || len(out.Items) != 0 {
		t.Fatal("unsupported third type was silently ignored", err, out)
	}
}

func TestAutomaticTypeAndTaxonomyReportEachIndependentStructuredFailure(t *testing.T) {
	stores, plan, letter, journal, _, _ := automaticTopicFixture()
	stores.Structured.Evidence = typedWindowEvidenceStub{types: map[uuid.UUID]string{letter: "letter", journal: "journal"}}
	plan.DocumentTypes = []string{"letter"}
	stores.Structured.Metadata = windowMetadataStub{err: errors.New("metadata unavailable")}
	got, err := stores.Load(context.Background(), uuid.New(), plan)
	metadataCause, _ := got.SourceCauses()
	if err != nil || got.StructuredStatus != "partial" || got.MetadataStatus != "failed" || got.TaxonomyStatus != "ok" || metadataCause == nil ||
		len(got.Items) != 2 || got.Items[0].Candidate.TopicTier != "exact" || got.Items[0].Candidate.TypeStatus != "unavailable" {
		t.Fatal("failed type reader silently weakened a mixed query", err, got)
	}
	stores.Structured.Metadata = windowMetadataStub{ids: []uuid.UUID{letter}}
	stores.Structured.Taxonomy = windowTaxonomyStub{err: errors.New("classification unavailable")}
	got, err = stores.Load(context.Background(), uuid.New(), plan)
	taxonomyCause, _ := got.SourceCauses()
	if err != nil || got.StructuredStatus != "partial" || got.MetadataStatus != "ok" || got.TaxonomyStatus != "failed" || taxonomyCause == nil ||
		len(got.Items) != 2 || got.Items[0].Candidate.TopicTier != "semantic_candidate" ||
		got.Items[1].Candidate.DocumentID != letter || got.Items[1].Candidate.TypeStatus != "verified" || got.Items[1].Candidate.ClassificationStatus != "unavailable" {
		t.Fatal("failed taxonomy reader falsely made metadata-only a topical hit", err, got)
	}
}

func TestAutomaticTypePreferenceDoesNotTurnANNDocumentIntoTypeMatch(t *testing.T) {
	stores, plan, letter, journal, _, _ := automaticTopicFixture()
	stores.Structured.Metadata = windowMetadataStub{ids: []uuid.UUID{letter}}
	stores.Structured.Evidence = typedWindowEvidenceStub{types: map[uuid.UUID]string{letter: "letter", journal: "journal"}}
	plan.Emotions = nil
	plan.DocumentTypes = []string{"letter"}
	got, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || got.MetadataStatus != "ok" || got.SemanticStatus != "ok" || len(got.Items) != 2 ||
		got.Items[0].Candidate.DocumentID != journal || got.Items[0].Candidate.TypeStatus != "not_matched" || got.Items[0].ExcerptStatus != "checked_ann" ||
		got.Items[1].Candidate.DocumentID != letter || got.Items[1].Candidate.TypeStatus != "verified" || got.Items[1].Excerpt != nil {
		t.Fatal("ANN-only different type was hidden or falsely marked as a type match", err, got)
	}
	stores.Structured.Metadata = windowMetadataStub{err: errors.New("metadata unavailable")}
	got, err = stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || got.MetadataStatus != "failed" || got.StructuredStatus != "failed" || got.SemanticStatus != "ok" ||
		len(got.Items) != 1 || got.Items[0].Candidate.TypeStatus != "unavailable" || got.Items[0].ExcerptStatus != "checked_ann" {
		t.Fatal("metadata outage was silently turned into a type nonmatch", err, got)
	}
}
