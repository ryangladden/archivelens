package discovery

import (
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"
)

func candidateID(prefix string, index int) uuid.UUID {
	return uuid.NewSHA1(uuid.Nil, []byte(fmt.Sprintf("%s-%d", prefix, index)))
}

func TestStructuredQuotaReservesAuthorAndKeepsAlternatives(t *testing.T) {
	preferred, general := []uuid.UUID{}, []uuid.UUID{}
	for i := range 150 {
		preferred = append(preferred, candidateID("preferred", i))
	}
	for i := range 120 {
		general = append(general, candidateID("general", i))
	}
	got, err := SelectStructuredCandidates(preferred, general, false, false)
	if err != nil || len(got.Items) != MaxStructuredDocuments || !got.CandidateLimited ||
		got.Items[0] != preferred[0] || got.Items[99] != preferred[99] ||
		got.Items[100] != general[0] || got.Items[199] != general[99] {
		t.Fatalf("structured quota starved strong alternatives: %#v %v", got, err)
	}
	withOverlap := append(append([]uuid.UUID(nil), preferred...), general...)
	got, err = SelectStructuredCandidates(preferred, withOverlap, false, false)
	if err != nil || len(got.Items) != MaxStructuredDocuments || got.Items[100] != general[0] {
		t.Fatal("overlapping author hits consumed the general-document quota", err)
	}
	got, err = SelectStructuredCandidates(preferred, general[:20], false, false)
	if err != nil || got.CandidateLimited || len(got.Items) != 170 ||
		got.Items[100] != general[0] || got.Items[120] != preferred[100] {
		t.Fatal("unused general budget did not return to preferred authors", err)
	}
	got, err = SelectStructuredCandidates(preferred[:1], preferred[:1], false, true)
	if err != nil || !got.CandidateLimited || len(got.Items) != 1 {
		t.Fatal("upstream truncated SQL candidate set was called exhaustive", err)
	}
	if _, err := SelectStructuredCandidates([]uuid.UUID{uuid.Nil}, nil, false, false); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("invalid document candidate accepted")
	}
}

func TestSemanticQuotaDiversifiesDocumentsAndDeduplicatesSegments(t *testing.T) {
	preferred, general := []SegmentCandidate{}, []SegmentCandidate{}
	for i := range 130 {
		preferred = append(preferred, SegmentCandidate{DocumentID: candidateID("author-doc", i), SegmentID: candidateID("author-seg", i)})
	}
	for i := range 120 {
		general = append(general, SegmentCandidate{DocumentID: candidateID("other-doc", i), SegmentID: candidateID("other-seg", i)})
	}
	got, err := SelectSemanticCandidates(preferred, general, false, false)
	if err != nil || !got.CandidateLimited || len(got.Items) != MaxSemanticDocuments ||
		got.Items[99] != preferred[99] || got.Items[100] != general[0] {
		t.Fatalf("semantic author quota hid alternatives: %#v %v", got, err)
	}
	withOverlap := append(append([]SegmentCandidate(nil), preferred...), general...)
	got, err = SelectSemanticCandidates(preferred, withOverlap, false, false)
	if err != nil || len(got.Items) != MaxSemanticDocuments || got.Items[100] != general[0] {
		t.Fatal("overlapping author hits consumed the general-segment quota", err)
	}
	got, err = SelectSemanticCandidates(preferred, nil, false, false)
	if err != nil || got.CandidateLimited || len(got.Items) != len(preferred) || got.Items[100] != preferred[100] {
		t.Fatal("unused general ANN capacity did not return to preferred authors", err)
	}
	got, err = SelectSemanticCandidates(preferred[:1], []SegmentCandidate{preferred[0], general[0]}, false, false)
	if err != nil || got.CandidateLimited || len(got.Items) != 2 || got.Items[1] != general[0] {
		t.Fatal("duplicate segment boosted a document or hid alternatives", err)
	}
	busy := []SegmentCandidate{}
	for i := range 5 {
		busy = append(busy, SegmentCandidate{DocumentID: candidateID("same-doc", 1), SegmentID: candidateID("one-of-five", i)})
	}
	got, err = SelectSemanticCandidates(nil, busy, false, false)
	if err != nil || len(got.Items) != MaxSegmentsPerDocument || !got.CandidateLimited {
		t.Fatal("one document exhausted ANN segment window", err)
	}
	if _, err := SelectSemanticCandidates(nil, []SegmentCandidate{{DocumentID: uuid.Nil, SegmentID: uuid.New()}}, false, false); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("invalid segment candidate accepted")
	}
	if _, err := SelectSemanticCandidates(preferred[:1], []SegmentCandidate{{DocumentID: uuid.New(), SegmentID: preferred[0].SegmentID}}, false, false); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("same segment appeared under two documents")
	}
}
