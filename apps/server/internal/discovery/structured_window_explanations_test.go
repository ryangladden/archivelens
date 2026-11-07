package discovery

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestExplainStructuredWindowKeepsUnknownFailureAndCompleteNonmatchSeparate(t *testing.T) {
	ctx, user, doc := context.Background(), uuid.New(), uuid.New()
	request := StructuredWindowRequest{Metadata: &StructuredCandidateQuery{DocumentType: "letter"}, Taxonomy: &ClassificationCandidateQuery{Emotions: []string{"joy"}, Themes: []string{"family_life"}}}
	base := StructuredWindowStores{Metadata: windowMetadataStub{ids: []uuid.UUID{doc}}, Taxonomy: windowTaxonomyStub{},
		Status: windowStatusStub{status: "not_matched"}, Criteria: windowCriteriaStub{status: "not_matched"}, Segments: windowSegmentsStub{},
		Evidence: windowEvidenceStub{}, Revalidator: windowRecheckStub{}}
	w, err := base.Load(ctx, user, request)
	if err != nil {
		t.Fatal(err)
	}
	out, err := ExplainStructuredWindow(request, w)
	if err != nil || len(out.Documents) != 1 || out.Documents[0].DocumentID != doc || len(out.Documents[0].Criteria) != 3 || out.Documents[0].PassagePreviewLimited {
		t.Fatalf("valid window not explained: %+v %v", out, err)
	}
	checks := out.Documents[0].Criteria
	if checks[0].Criterion != ScoreType || checks[0].Status != "unknown" || checks[0].ReasonCode != "document_type_unknown" ||
		checks[1].Criterion != ScoreEmotion || checks[1].Label != "joy" || checks[1].Status != "not_matched" || checks[1].ReasonCode != "complete_current_classification_nonmatch" ||
		checks[2].Criterion != ScoreTheme || checks[2].Label != "family_life" || checks[2].Status != "not_matched" {
		t.Fatalf("unknown metadata or per-label complete nonmatches misrepresented: %+v", checks)
	}
	base.Metadata = windowMetadataStub{err: errors.New("metadata down")}
	base.Taxonomy = windowTaxonomyStub{ids: []uuid.UUID{doc}}
	base.Status = windowStatusStub{status: "matched"}
	base.Criteria = windowCriteriaStub{status: "matched"}
	w, err = base.Load(ctx, user, request)
	if err != nil {
		t.Fatal(err)
	}
	out, err = ExplainStructuredWindow(request, w)
	if err != nil || !out.MetadataUnavailable || out.ClassificationUnavailable || len(out.Documents) != 1 ||
		len(out.Documents[0].Criteria) != 3 || out.Documents[0].Criteria[0].Status != "unavailable" ||
		out.Documents[0].Criteria[0].ReasonCode != "metadata_source_unavailable" || out.Documents[0].Criteria[1].Status != "verified" {
		t.Fatalf("one-source failure silently discarded criterion: %+v %v", out, err)
	}
	// No private name, provider prose, or passage identifier is part of the
	// diagnostic type; its reason codes cannot echo a private alias.
	base.Metadata = windowMetadataStub{ids: []uuid.UUID{doc}}
	base.Taxonomy = windowTaxonomyStub{err: errors.New("taxonomy down")}
	w, err = base.Load(ctx, user, request)
	if err != nil {
		t.Fatal(err)
	}
	out, err = ExplainStructuredWindow(request, w)
	if err != nil || !out.ClassificationUnavailable || len(out.Documents) != 1 || out.Documents[0].Criteria[0].Status != "unknown" ||
		out.Documents[0].Criteria[1].Status != "unavailable" || out.Documents[0].Criteria[2].Status != "unavailable" {
		t.Fatalf("taxonomy failure misreported as negative evidence: %+v %v", out, err)
	}
}

func TestExplainStructuredWindowRetainsUnavailableSemanticAndRelativeIntent(t *testing.T) {
	user, doc := uuid.New(), uuid.New()
	frozen, _ := time.Parse("2006-01-02", "2026-11-06")
	proposal, err := ResolveRelativeDate("last year", frozen)
	if err != nil {
		t.Fatal(err)
	}
	q := StructuredWindowRequest{Metadata: &StructuredCandidateQuery{DocumentType: "letter"}, UnservedSemantic: "around the farmhouse", UnservedRelative: &proposal}
	stores := StructuredWindowStores{Metadata: windowMetadataStub{ids: []uuid.UUID{doc}}, Evidence: windowEvidenceStub{}, Revalidator: windowRecheckStub{}}
	window, err := stores.Load(context.Background(), user, q)
	if err != nil || len(window.Evidence) != 1 || len(window.MetadataCriteria) != 1 {
		t.Fatalf("unserved context changed the structured window: %+v %v", window, err)
	}
	out, err := ExplainStructuredWindow(q, window)
	if err != nil || len(out.Documents) != 1 || len(out.Documents[0].Criteria) != 3 ||
		out.Documents[0].Criteria[1].Criterion != ScoreDate || out.Documents[0].Criteria[1].Status != "unavailable" ||
		out.Documents[0].Criteria[2].Criterion != ScoreContext || out.Documents[0].Criteria[2].Status != "unavailable" {
		t.Fatalf("unserved criteria were hidden or called evidence: %+v %v", out, err)
	}
	q.UnservedRelative = &ResolvedRelativeDate{Phrase: "last year", ReferenceDate: "2026-11-06"}
	if _, err := stores.Load(context.Background(), user, q); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("forged relative bounds accepted", err)
	}
	q = StructuredWindowRequest{UnservedSemantic: "only this subject"}
	if _, err := stores.Load(context.Background(), user, q); !errors.Is(err, ErrStructuredEvidenceUnavailable) {
		t.Fatal("semantic-only input returned a misleading empty window", err)
	}
}

func TestExplainStructuredWindowNeverMakesAdjacentPhraseExact(t *testing.T) {
	q := ClassificationCandidateQuery{Emotions: []string{"joy"}, Mappings: []StructuredTaxonomyMapping{
		{Criterion: ScoreEmotion, RequestedTerm: "happy", Label: "joy", Match: "adjacent"},
		{Criterion: ScoreEmotion, RequestedTerm: "joy", Label: "joy", Match: "exact"},
	}}
	if err := q.validate(); err != nil {
		t.Fatal(err)
	}
	matched := explainTaxonomyMappings(q, []ClassificationCriterionStatus{{Criterion: ScoreEmotion, Label: "joy", Status: "matched"}}, false)
	if len(matched) != 2 || matched[0].Status != "near" || matched[0].RequestedTerm != "happy" ||
		matched[0].ReasonCode != "adjacent_label_current_match" || matched[1].Status != "verified" || matched[1].RequestedTerm != "joy" {
		t.Fatal("reviewed adjacent phrase became an exact match or was dropped", matched)
	}
	absent := explainTaxonomyMappings(q, []ClassificationCriterionStatus{{Criterion: ScoreEmotion, Label: "joy", Status: "not_matched"}}, false)
	if absent[0].Status != "unknown" || absent[1].Status != "not_matched" {
		t.Fatal("mapped label absence became proof about a different phrase", absent)
	}
	failed := explainTaxonomyMappings(q, nil, true)
	if failed[0].Status != "unavailable" || failed[1].Status != "unavailable" {
		t.Fatal("source failure became a nonmatch", failed)
	}
	q.Mappings[1].RequestedTerm = "happy"
	if !errors.Is(q.validate(), ErrInvalidCandidate) {
		t.Fatal("same phrase/label with contradictory match accepted")
	}
}

func TestExplainStructuredWindowKeepsCappedPassagePreviewDistinctFromFullCoverage(t *testing.T) {
	doc, run, segRun := uuid.New(), uuid.New(), uuid.New()
	q := StructuredWindowRequest{Taxonomy: &ClassificationCandidateQuery{Emotions: []string{"joy", "sadness"}}}
	w := StructuredWindow{Evidence: []StructuredEvidence{{DocumentID: doc}}, MetadataCriteria: []StructuredMetadataCriterion{},
		Classification: []ClassificationStatus{{DocumentID: doc, Status: "matched"}},
		Criteria: []ClassificationCriterionStatus{
			{DocumentID: doc, Criterion: ScoreEmotion, Label: "joy", Status: "matched", ClassificationRunID: run, SegmentationRunID: segRun},
			{DocumentID: doc, Criterion: ScoreEmotion, Label: "sadness", Status: "not_matched", ClassificationRunID: run, SegmentationRunID: segRun},
		}, Passages: []ClassifiedDocumentEvidence{{DocumentID: doc, Limited: true, Segments: []ClassifiedSegment{{
			DocumentID: doc, SegmentID: uuid.New(), SegmentationRunID: segRun, ClassificationRunID: run,
			FirstSpanID: uuid.New(), LastSpanID: uuid.New(), Emotions: []string{"joy"},
		}}}}}
	out, err := ExplainStructuredWindow(q, w)
	if err != nil || len(out.Documents) != 1 || !out.Documents[0].PassagePreviewLimited || len(out.Documents[0].Criteria) != 2 ||
		out.Documents[0].Criteria[0].Status != "verified" || out.Documents[0].Criteria[1].Status != "not_matched" ||
		out.Documents[0].Criteria[1].ReasonCode != "complete_current_classification_nonmatch" {
		t.Fatalf("capped excerpt changed checked per-label coverage: %+v %v", out, err)
	}
}

func TestExplainStructuredWindowRejectsContradictoryOrCappedProof(t *testing.T) {
	doc := uuid.New()
	q := StructuredWindowRequest{Taxonomy: &ClassificationCandidateQuery{Emotions: []string{"joy"}}}
	initial := StructuredWindow{Evidence: []StructuredEvidence{{DocumentID: doc}}, MetadataCriteria: []StructuredMetadataCriterion{},
		Classification: []ClassificationStatus{{DocumentID: doc, Status: "unknown"}},
		Criteria:       []ClassificationCriterionStatus{{DocumentID: doc, Criterion: ScoreEmotion, Label: "joy", Status: "unknown"}}, Passages: []ClassifiedDocumentEvidence{}}
	out, err := ExplainStructuredWindow(q, initial)
	if err != nil || len(out.Documents) != 1 || len(out.Documents[0].Criteria) != 1 || out.Documents[0].Criteria[0].Status != "unknown" {
		t.Fatalf("incomplete run became a nonmatch: %+v %v", out, err)
	}
	initial.Criteria[0].Status = "not_matched"
	if _, err := ExplainStructuredWindow(q, initial); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("incomplete run forged verified nonmatch", err)
	}
	initial.Criteria[0].Status = "unknown"
	initial.Passages = []ClassifiedDocumentEvidence{{DocumentID: doc, Limited: true}}
	if _, err := ExplainStructuredWindow(q, initial); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("unverified capped passage surfaced", err)
	}
	initial.Passages = []ClassifiedDocumentEvidence{}
	initial.ClassificationUnavailable = true
	if _, err := ExplainStructuredWindow(q, initial); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("source failure kept stale classification", err)
	}
}
