package discovery

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestTaxonomyLeadProjectionUsesOnlyCurrentWinningRowAndCheckedPages(t *testing.T) {
	selected, competitor, doc := uuid.New(), uuid.New(), uuid.New()
	state := classifiedRankState{Rows: []classifiedRankRow{{SegmentID: selected, BaseEmotions: []string{"joy"}}, {SegmentID: competitor, Themes: []string{"family_life"}}}}
	mapping := []taxonomyCursorCriterion{{Kind: ScoreTheme, Label: "family_life", Match: "exact"}, {Kind: ScoreEmotion, Label: "joy", Match: "exact"}}
	supported, err := winningTaxonomySupport(state, selected, mapping)
	if err != nil || len(supported) != 1 || supported[0].Label != "joy" {
		t.Fatal("borrowed competitor theme", err, supported)
	}
	_, err = winningTaxonomySupport(state, selected, mapping[:1])
	if !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("unproven selected support", err)
	}
	docs := []StructuredEvidence{{DocumentID: doc, Title: "Source"}}
	excerpt := StructuredPassageText{DocumentID: doc, SegmentID: selected, Snippet: "Actual passage", Pages: []int{3, 5}}
	page, err := projectTaxonomyPage(docs, []StructuredPassageText{excerpt}, [][]taxonomyCursorCriterion{supported}, "")
	if err != nil || len(page.Leads) != 1 || page.Leads[0].SourceURL != "/documents/"+doc.String()+"#page=3" || len(page.Leads[0].Support) != 1 || !strings.Contains(page.Leads[0].Support[0].Reason, "selected passage") {
		t.Fatal("invented navigation or explanation", err, page)
	}
	excerpt.PagesLimited = true
	if leaked, err := projectTaxonomyPage(docs, []StructuredPassageText{excerpt}, [][]taxonomyCursorCriterion{supported}, "ticket"); !errors.Is(err, ErrTaxonomyEvidenceUnavailable) || leaked.NextCursor != nil {
		t.Fatal("capped citation escaped", err)
	}
	excerpt.PagesLimited = false
	excerpt.Pages = nil
	if fallback, err := projectTaxonomyPage(docs, []StructuredPassageText{excerpt}, [][]taxonomyCursorCriterion{supported}, ""); err != nil || fallback.Leads[0].SourceURL != "/documents/"+doc.String() {
		t.Fatal("unlinked page was invented instead of checked document fallback", err)
	}
}
