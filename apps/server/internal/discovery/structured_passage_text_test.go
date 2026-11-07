package discovery

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"
)

func TestStructuredSnippetIsRuneBoundedAndCannotInventLocation(t *testing.T) {
	if got := boundedStructuredSnippet("  \nFamily moved.\t"); got != "Family moved." {
		t.Fatal(got)
	}
	long := strings.Repeat("é", MaxStructuredSnippetRunes+5)
	got := boundedStructuredSnippet(long)
	if utf8.RuneCountInString(got) != MaxStructuredSnippetRunes+1 || !strings.HasSuffix(got, "…") || !utf8.ValidString(got) {
		t.Fatal("multi-byte snippet was not safely bounded")
	}
	if _, err := SummarizeMatchingPages([][]int{{2, 5, 20}}); err != nil {
		t.Fatal(err)
	}
	segment := ClassifiedSegment{DocumentID: uuid.New(), SegmentID: uuid.New(), SegmentationRunID: uuid.New(), ClassificationRunID: uuid.New(), FirstSpanID: uuid.New(), LastSpanID: uuid.New()}
	if _, err := (PostgresStructuredPassageText{}).LoadStructuredPassageTexts(context.Background(), uuid.New(), []ClassifiedSegment{segment, segment}); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("duplicate segment accepted", err)
	}
	if _, err := (PostgresStructuredPassageText{}).LoadStructuredPassageTexts(context.Background(), uuid.New(), []ClassifiedSegment{segment}); !errors.Is(err, ErrStructuredEvidenceUnavailable) {
		t.Fatal("missing source accepted", err)
	}
}
