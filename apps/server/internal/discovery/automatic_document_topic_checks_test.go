package discovery

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestAutomaticDocumentTopicChecksDoNotPromoteApproximateOrFailedLanes(t *testing.T) {
	stores, plan, classified, semantic, _, _ := automaticTopicFixture()
	got, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(got.DocumentTopicChecks) != 2 || len(got.EffectiveCriteria) != 2 ||
		got.DocumentTopicChecks[0].DocumentID != classified || got.DocumentTopicChecks[0].CriterionIndex != 0 || got.DocumentTopicChecks[0].Status != "verified" ||
		got.DocumentTopicChecks[1].DocumentID != semantic || got.DocumentTopicChecks[1].Status != "not_checked" {
		t.Fatal("best classified segment and ANN-only doc received incorrect taxonomy evidence", got, err)
	}
	plan.Emotions[0].Match = "adjacent"
	adjacent, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(adjacent.DocumentTopicChecks) != 2 || adjacent.DocumentTopicChecks[0].Status != "near" || adjacent.DocumentTopicChecks[1].Status != "not_checked" {
		t.Fatal("adjacent request became exact or ANN-only match", adjacent, err)
	}
	stores.Structured.Taxonomy = windowTaxonomyStub{err: ErrStructuredEvidenceUnavailable}
	failed, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(failed.DocumentTopicChecks) != 1 || failed.DocumentTopicChecks[0].Status != "unavailable" {
		t.Fatal("failed taxonomy source became a nonmatch", failed, err)
	}
}
func TestDocumentTopicChecksRequireTheBestSegmentForPositiveLabel(t *testing.T) {
	doc, other, ann := uuid.New(), uuid.New(), uuid.New()
	best, different := uuid.New(), uuid.New()
	out := AutomaticTopicWindow{EffectiveCriteria: []AutomaticEffectiveCriterion{{Kind: "emotion", Label: "joy", Match: "exact"}}, Items: []FusedBestExcerpt{
		{Candidate: FusedTopicalCandidate{DocumentID: doc, BestSegmentID: best}},
		{Candidate: FusedTopicalCandidate{DocumentID: other}},
		{Candidate: FusedTopicalCandidate{DocumentID: ann, BestSegmentID: uuid.New()}},
	}}
	w := StructuredWindow{Evidence: []StructuredEvidence{{DocumentID: doc}, {DocumentID: other}}, Criteria: []ClassificationCriterionStatus{
		{DocumentID: doc, Criterion: ScoreEmotion, Label: "joy", Status: "matched"},
		{DocumentID: other, Criterion: ScoreEmotion, Label: "joy", Status: "not_matched"},
	}, Passages: []ClassifiedDocumentEvidence{{DocumentID: doc, Segments: []ClassifiedSegment{{DocumentID: doc, SegmentID: different, Emotions: []string{"joy"}}}}}}
	if err := setAutomaticDocumentTopicChecks(&out, w); err != nil || len(out.DocumentTopicChecks) != 3 || out.DocumentTopicChecks[0].Status != "unknown" ||
		out.DocumentTopicChecks[1].Status != "not_matched" || out.DocumentTopicChecks[2].Status != "not_checked" {
		t.Fatal("label in another segment, complete-run nonmatch, or ANN-only doc was misrepresented", out, err)
	}
	w.Passages[0].Segments[0].SegmentID = best
	if err := setAutomaticDocumentTopicChecks(&out, w); err != nil || out.DocumentTopicChecks[0].Status != "verified" {
		t.Fatal("checked best segment lost its label", out, err)
	}
	w.Criteria = w.Criteria[:1]
	if err := setAutomaticDocumentTopicChecks(&out, w); err != ErrStructuredEvidenceChanged {
		t.Fatal("missing per-document checked label was silently treated as negative", err)
	}
}
