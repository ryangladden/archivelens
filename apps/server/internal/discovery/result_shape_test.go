package discovery

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestCardShapeLinksCoverageOnlyToShownCurrentPassages(t *testing.T) {
	doc := uuid.New()
	passage := ContractPassage{
		Lanes: []string{"structured"}, ClassificationRunID: uuid.New(), Navigation: ContractNavigation{DocumentID: doc, SpanID: uuid.New()},
		SegmentIDs: []uuid.UUID{uuid.New()}, SegmentationRunID: uuid.New(),
		NormalizationVersionID: uuid.New(), FirstSpanID: uuid.New(), LastSpanID: uuid.New(),
		Snippet: "a matching passage", Pages: []int{2, 5},
	}
	card := ContractCard{DocumentID: doc, BestPassage: &passage,
		OtherPassages: []ContractPassage{{Lanes: []string{"semantic"}, EmbeddingRunID: uuid.New(), Navigation: ContractNavigation{DocumentID: doc, SpanID: uuid.New()}, SegmentIDs: []uuid.UUID{uuid.New()}, SegmentationRunID: passage.SegmentationRunID,
			NormalizationVersionID: passage.NormalizationVersionID, FirstSpanID: uuid.New(), LastSpanID: uuid.New(),
			Snippet: "another passage", Pages: []int{20}}},
		MatchingPageRanges: []PageRange{{First: 2, Last: 2}, {First: 5, Last: 5}, {First: 20, Last: 20}}}
	if err := ValidateCardShape(card); err != nil {
		t.Fatal("valid card rejected", err)
	}
	metadataOnly := ContractCard{DocumentID: uuid.New()}
	if err := ValidateCardShape(metadataOnly); err != nil {
		t.Fatal("metadata-only card requires a fake passage", err)
	}
	invalid := card
	invalid.MatchingPageRanges = []PageRange{{First: 2, Last: 20}}
	if !errors.Is(ValidateCardShape(invalid), ErrInvalidScoreInput) {
		t.Fatal("page 2–20 was invented from nonconsecutive pages")
	}
	invalid = card
	invalid.OtherPassages = []ContractPassage{card.OtherPassages[0]}
	invalid.OtherPassages[0].SegmentationRunID = uuid.New()
	if !errors.Is(ValidateCardShape(invalid), ErrInvalidScoreInput) {
		t.Fatal("card mixed incompatible segmentation revisions")
	}
	invalid = card
	invalid.OtherPassages = []ContractPassage{card.OtherPassages[0]}
	invalid.OtherPassages[0].Lanes = []string{"structured"}
	invalid.OtherPassages[0].EmbeddingRunID = uuid.Nil
	invalid.OtherPassages[0].ClassificationRunID = uuid.New()
	if !errors.Is(ValidateCardShape(invalid), ErrInvalidScoreInput) {
		t.Fatal("two incompatible classification runs combined in one card")
	}
	invalid = card
	semanticBest := passage
	semanticBest.Lanes = []string{"semantic"}
	semanticBest.ClassificationRunID = uuid.Nil
	semanticBest.EmbeddingRunID = uuid.New()
	invalid.BestPassage = &semanticBest
	if !errors.Is(ValidateCardShape(invalid), ErrInvalidScoreInput) {
		t.Fatal("two incompatible embedding runs combined in one card")
	}
	invalid = card
	invalid.OtherPassages = []ContractPassage{card.OtherPassages[0]}
	invalid.OtherPassages[0].SegmentIDs = []uuid.UUID{passage.SegmentIDs[0]}
	if !errors.Is(ValidateCardShape(invalid), ErrInvalidScoreInput) {
		t.Fatal("duplicate source segment was displayed twice")
	}
	invalid = card
	invalid.OtherPassages = nil
	if !errors.Is(ValidateCardShape(invalid), ErrInvalidScoreInput) {
		t.Fatal("coverage included a passage that was not shown")
	}
	continuous := passage
	continuous.Pages = []int{}
	continuous.Navigation.PageNumber = nil
	noPage := ContractCard{DocumentID: doc, BestPassage: &continuous}
	if err := ValidateCardShape(noPage); err != nil {
		t.Fatal("continuous passage needed an invented page", err)
	}
	page := 1
	continuous.Navigation.PageNumber = &page
	if !errors.Is(ValidateCardShape(noPage), ErrInvalidScoreInput) {
		t.Fatal("unlinked continuous span claimed page 1")
	}
	invalid = metadataOnly
	invalid.MatchingPageRanges = []PageRange{{First: 1, Last: 1}}
	if !errors.Is(ValidateCardShape(invalid), ErrInvalidScoreInput) {
		t.Fatal("metadata-only card invented page 1")
	}
	invalid = metadataOnly
	invalid.OtherPassages = card.OtherPassages
	if !errors.Is(ValidateCardShape(invalid), ErrInvalidScoreInput) {
		t.Fatal("alternative passage exists without a best passage")
	}
}

func TestCardShapeMarksCappedCitationsWithoutInventingUnshownPages(t *testing.T) {
	doc := uuid.New()
	pages := make([]int, MaxMatchingPages)
	ranges := make([]PageRange, MaxMatchingPages)
	for index := range pages {
		pages[index] = 2*index + 2
		ranges[index] = PageRange{First: pages[index], Last: pages[index]}
	}
	page := pages[0]
	passage := ContractPassage{Lanes: []string{"structured"}, ClassificationRunID: uuid.New(), Navigation: ContractNavigation{DocumentID: doc, SpanID: uuid.New(), PageNumber: &page},
		SegmentIDs: []uuid.UUID{uuid.New()}, SegmentationRunID: uuid.New(), NormalizationVersionID: uuid.New(), FirstSpanID: uuid.New(), LastSpanID: uuid.New(), Snippet: "bounded", Pages: pages, PagesLimited: true}
	card := ContractCard{DocumentID: doc, BestPassage: &passage, MatchingPageRanges: ranges, PageCoverageTruncated: true}
	if err := ValidateCardShape(card); err != nil {
		t.Fatal("501st page cannot be represented safely", err)
	}
	card.PageCoverageTruncated = false
	if !errors.Is(ValidateCardShape(card), ErrInvalidScoreInput) {
		t.Fatal("capped citations claimed complete coverage")
	}
	passage.PagesLimited = false
	card.PageCoverageTruncated = true
	if !errors.Is(ValidateCardShape(card), ErrInvalidScoreInput) {
		t.Fatal("uncapped citations claimed invisible pages")
	}
}

func TestCardShapeBoundsSnippetAndRequiresSourceRevisions(t *testing.T) {
	doc := uuid.New()
	passage := ContractPassage{Lanes: []string{"structured", "semantic"}, ClassificationRunID: uuid.New(), EmbeddingRunID: uuid.New(), Navigation: ContractNavigation{DocumentID: doc, SpanID: uuid.New()}, SegmentIDs: []uuid.UUID{uuid.New()}, SegmentationRunID: uuid.New(),
		NormalizationVersionID: uuid.New(), FirstSpanID: uuid.New(), LastSpanID: uuid.New(),
		Snippet: "text", Pages: []int{1}}
	card := ContractCard{DocumentID: doc, BestPassage: &passage,
		MatchingPageRanges: []PageRange{{First: 1, Last: 1}}}
	for _, change := range []func(*ContractPassage){
		func(p *ContractPassage) { p.Snippet = strings.Repeat("𝄞", MaxSnippetRunes+1) },
		func(p *ContractPassage) { p.SegmentationRunID = uuid.Nil },
		func(p *ContractPassage) { p.FirstSpanID = uuid.Nil },
		func(p *ContractPassage) { p.Pages = []int{1, 1} },
		func(p *ContractPassage) { p.SegmentIDs = nil },
		func(p *ContractPassage) { p.Lanes = []string{"structured", "structured"} },
		func(p *ContractPassage) { p.ClassificationRunID = uuid.Nil },
		func(p *ContractPassage) { p.EmbeddingRunID = uuid.Nil },
		func(p *ContractPassage) { p.Navigation.DocumentID = uuid.New() },
		func(p *ContractPassage) { p.Navigation.SpanID = uuid.Nil },
		func(p *ContractPassage) { wrong := 2; p.Navigation.PageNumber = &wrong },
		func(p *ContractPassage) { p.Pages = make([]int, MaxMatchingPages+1) },
		func(p *ContractPassage) { p.PagesLimited = true },
		func(p *ContractPassage) { p.Snippet = "  \n\t" },
	} {
		bad := passage
		change(&bad)
		card.BestPassage = &bad
		if !errors.Is(ValidateCardShape(card), ErrInvalidScoreInput) {
			t.Fatal("invalid passage/source was accepted")
		}
	}
}
