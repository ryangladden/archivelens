package discovery

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestTopicalOrderingPrefersVerifiedTypeOnlyAtComparableTopicalStrength(t *testing.T) {
	wrong, matched := uuid.New(), uuid.New()
	q := StructuredWindowRequest{Metadata: &StructuredCandidateQuery{DocumentType: "letter"}}
	w := StructuredWindow{Evidence: []StructuredEvidence{{DocumentID: wrong, DocumentType: "journal"}, {DocumentID: matched, DocumentType: "letter"}}}
	for _, doc := range w.Evidence {
		checks, err := EvaluateStructuredRoleMetadata(doc, q, q.Metadata, nil)
		if err != nil {
			t.Fatal(err)
		}
		w.MetadataCriteria = append(w.MetadataCriteria, checks...)
	}
	fused := FusedCandidateEvidence{Documents: w.Evidence, Candidates: DiscoveryCandidateFusion{Documents: []DiscoveryCandidateDocument{
		{DocumentID: wrong, Structured: true}, {DocumentID: matched, Structured: true},
	}}}
	got, err := OrderFusedTopicalCandidates(q, w, fused, nil)
	if err != nil || len(got) != 2 || got[0].DocumentID != matched || got[0].TypeStatus != "verified" ||
		got[1].DocumentID != wrong || got[1].TypeStatus != "not_matched" ||
		got[0].TopicTier != "unsupported" || got[1].TopicTier != "unsupported" {
		t.Fatal("verified document type was not a tie-breaker or invented topical support", err, got)
	}
}

func TestTopicalOrderingUsesStableIDForMetadataOnlyTiesAndIgnoresExtraPeople(t *testing.T) {
	first := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	second := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	q := StructuredWindowRequest{Metadata: &StructuredCandidateQuery{DocumentType: "letter"}}
	w := StructuredWindow{Evidence: []StructuredEvidence{{DocumentID: first}, {DocumentID: second, People: []ConfirmedAssociation{
		{PersonID: uuid.New(), Role: "author"}, {PersonID: uuid.New(), Role: "mention"}}}}, MetadataCriteria: []StructuredMetadataCriterion{}}
	for _, doc := range w.Evidence {
		checks, err := EvaluateStructuredRoleMetadata(doc, q, q.Metadata, nil)
		if err != nil {
			t.Fatal(err)
		}
		w.MetadataCriteria = append(w.MetadataCriteria, checks...)
	}
	fused := FusedCandidateEvidence{Documents: []StructuredEvidence{w.Evidence[0], w.Evidence[1]}, Candidates: DiscoveryCandidateFusion{
		Documents: []DiscoveryCandidateDocument{{DocumentID: first, Structured: true}, {DocumentID: second, Structured: true}}}}
	got, err := OrderFusedTopicalCandidates(q, w, fused, nil)
	if err != nil || len(got) != 2 || got[0].DocumentID != second || got[1].DocumentID != first ||
		got[0].BestSegmentID != uuid.Nil || got[1].BestSegmentID != uuid.Nil ||
		got[0].TopicTier != "unsupported" || got[1].TopicTier != "unsupported" ||
		got[0].ClassificationStatus != "not_requested" || got[1].TopicReasonCode != "no_verified_topical_passage" {
		t.Fatal("extra People changed metadata-only order or invented topical evidence", err, got)
	}
	// Two lanes may fail independently, but a declared degraded source is not
	// silently converted into verified topical evidence.
	fused.Candidates.Documents[0].Structured = false
	if _, err = OrderFusedTopicalCandidates(q, w, fused, nil); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("candidate with no checked lane accepted", err)
	}
}
