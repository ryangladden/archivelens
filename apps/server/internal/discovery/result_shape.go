package discovery

import (
	"slices"
	"unicode/utf8"

	"github.com/google/uuid"
)

// These are Phase 0 shape checks, not a permission check or a public DTO.
// Future retrieval must authorize all documents, spans, and Persons *before*
// constructing a card; this validator cannot make untrusted evidence safe.
type ContractPassage struct {
	SegmentIDs             []uuid.UUID
	SegmentationRunID      uuid.UUID
	NormalizationVersionID uuid.UUID
	FirstSpanID            uuid.UUID
	LastSpanID             uuid.UUID
	Snippet                string
	Pages                  []int
}

type ContractCard struct {
	DocumentID            uuid.UUID
	BestPassage           *ContractPassage
	OtherPassages         []ContractPassage
	MatchingPageRanges    []PageRange
	PageCoverageTruncated bool
}

func ValidateCardShape(card ContractCard) error {
	if card.DocumentID == uuid.Nil || len(card.OtherPassages) > MaxAdditionalPassages {
		return ErrInvalidScoreInput
	}
	if card.BestPassage == nil && len(card.OtherPassages) != 0 {
		return ErrInvalidScoreInput
	}
	pageLists := [][]int{}
	seenSegments := map[uuid.UUID]bool{}
	if card.BestPassage != nil {
		if !validPassage(*card.BestPassage) {
			return ErrInvalidScoreInput
		}
		pageLists = append(pageLists, card.BestPassage.Pages)
		for _, id := range card.BestPassage.SegmentIDs {
			if seenSegments[id] {
				return ErrInvalidScoreInput
			}
			seenSegments[id] = true
		}
	}
	for _, passage := range card.OtherPassages {
		if !validPassage(passage) ||
			passage.SegmentationRunID != card.BestPassage.SegmentationRunID ||
			passage.NormalizationVersionID != card.BestPassage.NormalizationVersionID {
			return ErrInvalidScoreInput
		}
		for _, id := range passage.SegmentIDs {
			if seenSegments[id] {
				return ErrInvalidScoreInput
			}
			seenSegments[id] = true
		}
		pageLists = append(pageLists, passage.Pages)
	}
	coverage, err := SummarizeMatchingPages(pageLists)
	if err != nil || !slices.Equal(coverage.Ranges, card.MatchingPageRanges) ||
		coverage.Truncated != card.PageCoverageTruncated {
		return ErrInvalidScoreInput
	}
	return nil
}

func validPassage(p ContractPassage) bool {
	if p.SegmentationRunID == uuid.Nil || p.NormalizationVersionID == uuid.Nil ||
		p.FirstSpanID == uuid.Nil || p.LastSpanID == uuid.Nil ||
		len(p.SegmentIDs) == 0 || len(p.SegmentIDs) > 16 ||
		!utf8.ValidString(p.Snippet) || utf8.RuneCountInString(p.Snippet) > MaxSnippetRunes ||
		p.Snippet == "" {
		return false
	}
	for _, id := range p.SegmentIDs {
		if id == uuid.Nil {
			return false
		}
	}
	for index, number := range p.Pages {
		if number < 1 || index > 0 && number <= p.Pages[index-1] {
			return false
		}
	}
	return true
}
