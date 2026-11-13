package discovery

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestCompleteTaxonomyWinnerRefusesStrongerCompetingSegment(t *testing.T) {
	selected := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	competitor := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	state := classifiedRankState{SegmentationCount: 2, ClassificationCount: 2, Rows: []classifiedRankRow{
		{SegmentID: selected, BaseEmotions: []string{"joy"}, Themes: []string{"family_life"}},
		{SegmentID: competitor, BaseEmotions: []string{"joy"}, Themes: []string{"education_learning"}},
	}}
	emotions := []AutomaticTaxonomyCriterion{{Label: "joy", Match: "exact"}}
	themes := []AutomaticTaxonomyCriterion{{Label: "family_life", Match: "exact"}, {Label: "education_learning", Match: "adjacent"}}
	if err := checkCompleteTaxonomyWinner(state, selected, emotions, themes); err != nil {
		t.Fatal("selected exact emotion and theme lost to adjacent competitor", err)
	}
	if winner, err := selectCompleteTaxonomyWinner(state, emotions, themes); err != nil || winner.id != selected || winner.exact != 2 || winner.adjacent != 0 {
		t.Fatal("original winner/category strengths were not derived from one complete segment", winner, err)
	}
	changed := state
	changed.Rows = append([]classifiedRankRow(nil), state.Rows...)
	changed.Rows[1].Themes = []string{"family_life"} // same complete run, no selected-source change
	if err := checkCompleteTaxonomyWinner(changed, selected, emotions, themes); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("stronger competitor survived full-run tie-breaker", err)
	}
	changed.Rows[1].Themes = []string{"education_learning"}
	changed.Rows[1].BaseEmotions = []string{"sadness"}
	if err := checkCompleteTaxonomyWinner(changed, selected, emotions, themes); err != nil {
		t.Fatal("weaker adjacent-only competitor displaced selected evidence", err)
	}
	changed.Rows[0].BaseEmotions, changed.Rows[0].Themes = []string{}, []string{}
	if err := checkCompleteTaxonomyWinner(changed, selected, emotions, themes); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("selected passage with no topical support was accepted", err)
	}
}

func TestCompleteTaxonomyWinnerRequiresWholeRunAndValidatedMapping(t *testing.T) {
	selected := uuid.New()
	state := classifiedRankState{SegmentationCount: 1, ClassificationCount: 1,
		Rows: []classifiedRankRow{{SegmentID: selected, SecondaryEmotion: "joy"}}}
	criteria := []AutomaticTaxonomyCriterion{{Label: "joy", Match: "exact"}, {Label: "joy", Match: "adjacent"}}
	if err := checkCompleteTaxonomyWinner(state, selected, criteria, nil); err != nil {
		t.Fatal("secondary emotion with exact mapping was refused", err)
	}
	state.ClassificationCount = 2
	if err := checkCompleteTaxonomyWinner(state, selected, criteria, nil); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("partial run was accepted", err)
	}
	state.ClassificationCount = 1
	if err := checkCompleteTaxonomyWinner(state, uuid.New(), criteria, nil); !errors.Is(err, ErrStructuredEvidenceChanged) {
		t.Fatal("absent selected segment was accepted", err)
	}
	if err := checkCompleteTaxonomyWinner(state, selected, []AutomaticTaxonomyCriterion{{Label: "invented", Match: "exact"}}, nil); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("undeployed label accepted", err)
	}
	if err := checkCompleteTaxonomyWinner(state, selected, []AutomaticTaxonomyCriterion{{Label: "joy", Match: "unchecked"}}, nil); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("unrecognized taxonomy mapping accepted", err)
	}
}
