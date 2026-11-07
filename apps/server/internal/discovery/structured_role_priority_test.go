package discovery

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestStructuredRolePriorityNeverLetsFourPeopleBeatStrongerOnePassageTopic(t *testing.T) {
	a, b, m, n := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	strong, weak, unsupported := uuid.New(), uuid.New(), uuid.New()
	base := StructuredCandidateQuery{AuthorID: a, AuthorName: "A", MentionID: m, MentionName: "M"}
	altAuthor := base
	altAuthor.AuthorID, altAuthor.AuthorName = b, "B"
	altMention := base
	altMention.MentionID, altMention.MentionName = n, "N"
	q := StructuredWindowRequest{Metadata: &base, AuthorAlternatives: []StructuredCandidateQuery{altAuthor}, MentionAlternatives: []StructuredCandidateQuery{altMention},
		Taxonomy: &ClassificationCandidateQuery{Emotions: []string{"joy"}, Themes: []string{"family_life"}}}
	many := []ConfirmedAssociation{{PersonID: a, Role: "author"}, {PersonID: b, Role: "author"}, {PersonID: m, Role: "mention"}, {PersonID: n, Role: "mention"}}
	w := StructuredWindow{Evidence: []StructuredEvidence{{DocumentID: strong}, {DocumentID: weak, People: many}, {DocumentID: unsupported, People: many}},
		MetadataCriteria: []StructuredMetadataCriterion{}, Classification: []ClassificationStatus{}, Criteria: []ClassificationCriterionStatus{}, Passages: []ClassifiedDocumentEvidence{}}
	for _, doc := range w.Evidence {
		assessed, err := EvaluateStructuredRoleMetadata(doc, q, q.Metadata, nil)
		if err != nil {
			t.Fatal(err)
		}
		w.MetadataCriteria = append(w.MetadataCriteria, assessed...)
		status := "matched"
		if doc.DocumentID == unsupported {
			status = "unknown"
		}
		w.Classification = append(w.Classification, ClassificationStatus{DocumentID: doc.DocumentID, Status: status})
		run, segRun := uuid.Nil, uuid.Nil
		if status == "matched" {
			run, segRun = uuid.New(), uuid.New()
		}
		for _, label := range []struct {
			kind ScoreCriterion
			name string
		}{{ScoreEmotion, "joy"}, {ScoreTheme, "family_life"}} {
			labelStatus := "matched"
			if status == "unknown" {
				labelStatus = "unknown"
			} else if doc.DocumentID == weak && label.kind == ScoreTheme {
				labelStatus = "not_matched"
			}
			w.Criteria = append(w.Criteria, ClassificationCriterionStatus{DocumentID: doc.DocumentID, Criterion: label.kind, Label: label.name, Status: labelStatus, ClassificationRunID: run, SegmentationRunID: segRun})
		}
		if status == "matched" {
			segment := ClassifiedSegment{DocumentID: doc.DocumentID, SegmentID: uuid.New(), ClassificationRunID: run, SegmentationRunID: segRun,
				FirstSpanID: uuid.New(), LastSpanID: uuid.New(), Emotions: []string{"joy"}}
			if doc.DocumentID == strong {
				segment.Themes = []string{"family_life"}
			}
			w.Passages = append(w.Passages, ClassifiedDocumentEvidence{DocumentID: doc.DocumentID, Segments: []ClassifiedSegment{segment}})
		}
	}
	out, err := ExplainStructuredWindow(q, w)
	if err != nil {
		t.Fatal(err)
	}
	priority, err := PrioritizeStructuredRoleEvidence(q, w, out)
	if err != nil || len(priority) != 3 || priority[0].DocumentID != strong || priority[0].BestPassageExactCategories != 2 ||
		priority[1].DocumentID != weak || priority[1].BestPassageExactCategories != 1 || priority[1].AuthorMatches != 2 || priority[1].MentionMatches != 2 ||
		priority[2].DocumentID != unsupported || priority[2].TopicTier != "unsupported" {
		t.Fatalf("extra people overrode coherent topical evidence: %+v %v", priority, err)
	}
}

func TestStructuredRolePriorityUsesBothRolesThenExtraMatchesOnlyWithinTopicalTie(t *testing.T) {
	a, b, m, n := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	x, y, z := uuid.New(), uuid.New(), uuid.New()
	first := StructuredCandidateQuery{AuthorID: a, AuthorName: "A", MentionID: m, MentionName: "M"}
	secondAuthor := first
	secondAuthor.AuthorID, secondAuthor.AuthorName = b, "B"
	secondMention := first
	secondMention.MentionID, secondMention.MentionName = n, "N"
	q := StructuredWindowRequest{Metadata: &first, AuthorAlternatives: []StructuredCandidateQuery{secondAuthor}, MentionAlternatives: []StructuredCandidateQuery{secondMention}}
	w := StructuredWindow{Evidence: []StructuredEvidence{
		{DocumentID: x, People: []ConfirmedAssociation{{PersonID: a, Role: "author"}, {PersonID: m, Role: "mention"}}},
		{DocumentID: y, People: []ConfirmedAssociation{{PersonID: a, Role: "author"}, {PersonID: b, Role: "author"}}},
		{DocumentID: z, People: []ConfirmedAssociation{{PersonID: a, Role: "author"}, {PersonID: b, Role: "author"}, {PersonID: m, Role: "mention"}, {PersonID: n, Role: "mention"}}},
	}, MetadataCriteria: []StructuredMetadataCriterion{}}
	for _, doc := range w.Evidence {
		assessed, err := EvaluateStructuredRoleMetadata(doc, q, q.Metadata, nil)
		if err != nil {
			t.Fatal(err)
		}
		w.MetadataCriteria = append(w.MetadataCriteria, assessed...)
	}
	explained, err := ExplainStructuredWindow(q, w)
	if err != nil {
		t.Fatal(err)
	}
	ordered, err := PrioritizeStructuredRoleEvidence(q, w, explained)
	if err != nil || len(ordered) != 3 || ordered[0].DocumentID != z || ordered[0].AuthorMatches != 2 || ordered[0].MentionMatches != 2 ||
		ordered[1].DocumentID != x || ordered[2].DocumentID != y {
		t.Fatalf("multiple authors/mentions not OR and tie-broken after both-role coverage: %+v %v", ordered, err)
	}
	explained.Documents[1].Criteria[1].Status = "verified" // a forged explanation cannot produce a ranking
	if _, err := PrioritizeStructuredRoleEvidence(q, w, explained); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("unverified identity manufactured a priority tier", err)
	}
}
