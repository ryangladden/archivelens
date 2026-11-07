package discovery

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

// These are Phase 0 shape checks, not a permission check or a public DTO.
// Future retrieval must authorize all documents, spans, and Persons *before*
// constructing a card; this validator cannot make untrusted evidence safe.
type ContractNavigation struct {
	DocumentID uuid.UUID
	SpanID     uuid.UUID
	PageNumber *int // only when the cited passage actually links that page
}

type ContractPassage struct {
	Lanes                  []string  // structured, semantic, or both
	ClassificationRunID    uuid.UUID // required for structured evidence only
	EmbeddingRunID         uuid.UUID // required for semantic evidence only
	Navigation             ContractNavigation
	SegmentIDs             []uuid.UUID
	SegmentationRunID      uuid.UUID
	NormalizationVersionID uuid.UUID
	FirstSpanID            uuid.UUID
	LastSpanID             uuid.UUID
	Snippet                string
	Pages                  []int
	PagesLimited           bool // page union may omit additional linked pages after 500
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
	classificationRun, embeddingRun := uuid.Nil, uuid.Nil
	checkRuns := func(p ContractPassage) bool {
		if p.ClassificationRunID != uuid.Nil {
			if classificationRun != uuid.Nil && classificationRun != p.ClassificationRunID {
				return false
			}
			classificationRun = p.ClassificationRunID
		}
		if p.EmbeddingRunID != uuid.Nil {
			if embeddingRun != uuid.Nil && embeddingRun != p.EmbeddingRunID {
				return false
			}
			embeddingRun = p.EmbeddingRunID
		}
		return true
	}
	pageLimited := false
	if card.BestPassage != nil {
		if !validPassage(*card.BestPassage, card.DocumentID) || !checkRuns(*card.BestPassage) {
			return ErrInvalidScoreInput
		}
		pageLists = append(pageLists, card.BestPassage.Pages)
		pageLimited = card.BestPassage.PagesLimited
		for _, id := range card.BestPassage.SegmentIDs {
			if seenSegments[id] {
				return ErrInvalidScoreInput
			}
			seenSegments[id] = true
		}
	}
	for _, passage := range card.OtherPassages {
		if !validPassage(passage, card.DocumentID) || !checkRuns(passage) ||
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
		pageLimited = pageLimited || passage.PagesLimited
	}
	coverage, err := SummarizeMatchingPages(pageLists)
	if err != nil || !slices.Equal(coverage.Ranges, card.MatchingPageRanges) ||
		(coverage.Truncated || pageLimited) != card.PageCoverageTruncated {
		return ErrInvalidScoreInput
	}
	return nil
}

func validPassage(p ContractPassage, documentID uuid.UUID) bool {
	if len(p.Lanes) < 1 || len(p.Lanes) > 2 || p.Navigation.DocumentID != documentID || p.Navigation.SpanID == uuid.Nil ||
		p.SegmentationRunID == uuid.Nil || p.NormalizationVersionID == uuid.Nil ||
		p.FirstSpanID == uuid.Nil || p.LastSpanID == uuid.Nil ||
		len(p.SegmentIDs) == 0 || len(p.SegmentIDs) > 16 ||
		!utf8.ValidString(p.Snippet) || utf8.RuneCountInString(p.Snippet) > MaxSnippetRunes ||
		strings.TrimSpace(p.Snippet) == "" || len(p.Pages) > MaxMatchingPages || p.PagesLimited && len(p.Pages) != MaxMatchingPages {
		return false
	}
	structured, semantic := false, false
	for _, lane := range p.Lanes {
		switch lane {
		case "structured":
			if structured {
				return false
			}
			structured = true
		case "semantic":
			if semantic {
				return false
			}
			semantic = true
		default:
			return false
		}
	}
	if (p.ClassificationRunID != uuid.Nil) != structured || (p.EmbeddingRunID != uuid.Nil) != semantic {
		return false
	}
	if p.Navigation.PageNumber != nil && !slices.Contains(p.Pages, *p.Navigation.PageNumber) {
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
