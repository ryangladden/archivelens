package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestAutomaticDocumentCriteriaKeepTypeAndSemanticSourcesSeparate(t *testing.T) {
	stores, plan, letter, journal, _, _ := automaticTopicFixture()
	stores.Structured.Metadata = windowMetadataStub{ids: []uuid.UUID{letter}}
	stores.Structured.Evidence = typedWindowEvidenceStub{types: map[uuid.UUID]string{letter: "letter", journal: "journal"}}
	plan.Emotions = nil
	plan.DocumentTypes = []string{"letter"}
	got, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(got.DocumentCriteria) != 2 || len(got.EffectiveCriteria) != 2 {
		t.Fatal("type/semantic checks missing", got, err)
	}
	status := map[uuid.UUID][2]string{}
	for _, doc := range got.DocumentCriteria {
		if len(doc.Checks) != 2 || doc.Checks[0].CriterionIndex != 0 || doc.Checks[1].CriterionIndex != 1 {
			t.Fatal("checks changed attempted-criteria order", doc)
		}
		status[doc.DocumentID] = [2]string{doc.Checks[0].Status, doc.Checks[1].Status}
	}
	if status[letter] != [2]string{"verified", "not_checked"} || status[journal] != [2]string{"not_matched", "unverified"} {
		t.Fatal("ANN document inherited type or semantic became a verified match", status)
	}
	stores.Structured.Metadata = windowMetadataStub{err: ErrStructuredEvidenceUnavailable}
	degraded, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(degraded.DocumentCriteria) != 1 || degraded.DocumentCriteria[0].Checks[0].Status != "unavailable" ||
		degraded.DocumentCriteria[0].Checks[1].Status != "unverified" {
		t.Fatal("failed metadata became type nonmatch", degraded, err)
	}
	stores.Structured.Metadata = windowMetadataStub{ids: []uuid.UUID{letter}}
	stores.Embedder = &queryEmbeddingStub{err: ErrANNUnavailable}
	degraded, err = stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(degraded.DocumentCriteria) != 1 || degraded.DocumentCriteria[0].Checks[0].Status != "verified" ||
		degraded.DocumentCriteria[0].Checks[1].Status != "unavailable" {
		t.Fatal("failed ANN lane became nonmatch or hid checked type", degraded, err)
	}
}
func TestAutomaticDocumentCriteriaKeepDistinctPositionalMentionsAndDate(t *testing.T) {
	doc := uuid.New()
	out := AutomaticTopicWindow{
		MentionPositions: []int{0, 0, 1}, SemanticStatus: "ok", DateChecks: []AutomaticDateCheck{{DocumentID: doc, Status: "near"}},
		EffectiveCriteria: []AutomaticEffectiveCriterion{{Kind: "author"}, {Kind: "mentioned", Position: 0}, {Kind: "mentioned", Position: 1}, {Kind: "date", Date: &DateIntent{}}, {Kind: "semantic_context"}},
		Items: []FusedBestExcerpt{{Candidate: FusedTopicalCandidate{DocumentID: doc, AuthorStatus: "verified", DateStatus: "near", ANNSelected: true,
			MentionCriteria: []StructuredCriterionExplanation{{Criterion: ScoreMention, SelectionIndex: 0, Status: "unknown"},
				{Criterion: ScoreMention, SelectionIndex: 1, Status: "verified"}, {Criterion: ScoreMention, SelectionIndex: 2, Status: "unknown"}}}}},
	}
	if err := setAutomaticDocumentCriteria(&out); err != nil || len(out.DocumentCriteria) != 1 {
		t.Fatal("checked criteria missing", out, err)
	}
	checks := out.DocumentCriteria[0].Checks
	want := []string{"verified", "verified", "unknown", "near", "unverified"}
	for i, expected := range want {
		if checks[i].CriterionIndex != i || checks[i].Status != expected {
			t.Fatal("mention borrowed another position, or date/ANN became exact", i, checks)
		}
	}
	out.Items[0].Candidate.MentionCriteria[1].Status = "unknown"
	out.Items[0].Candidate.MentionCriteria[2].Status = "verified"
	if err := setAutomaticDocumentCriteria(&out); err != nil || out.DocumentCriteria[0].Checks[1].Status != "unknown" || out.DocumentCriteria[0].Checks[2].Status != "verified" {
		t.Fatal("mentioned clause borrowed another clause's evidence", out, err)
	}
	out.DateChecks[0].DocumentID = uuid.New()
	if err := setAutomaticDocumentCriteria(&out); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("stale date was joined to the wrong document", err)
	}
	out.DateChecks[0].DocumentID = doc
	out.Items[0].Candidate.MentionCriteria[2].SelectionIndex = 0
	if err := setAutomaticDocumentCriteria(&out); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("forged mention position was accepted", err)
	}
}
