package discovery

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestCanonicalTaxonomyCursorMappingOmitsPrivatePhrasesAndRefusesUnsupported(t *testing.T) {
	plan := AutomaticCriteriaPlan{Query: "private query phrase", Emotions: []AutomaticTaxonomyCriterion{
		{RequestedTerm: "first private phrase", Label: "joy", Match: "adjacent"},
		{RequestedTerm: "second private phrase", Label: "joy", Match: "exact"},
		{RequestedTerm: "repeated private phrase", Label: "joy", Match: "exact"},
	}, Themes: []AutomaticTaxonomyCriterion{{RequestedTerm: "a third private phrase", Label: "family_life", Match: "exact"}}}
	mapping, err := canonicalTaxonomyCursorMapping(plan)
	if err != nil || len(mapping) != 3 {
		t.Fatal("canonical public vocabulary mapping failed", err, mapping)
	}
	other := plan
	other.Query = "entirely different private query"
	other.Emotions = []AutomaticTaxonomyCriterion{
		{RequestedTerm: "changed request", Label: "joy", Match: "exact"},
		{RequestedTerm: "changed request again", Label: "joy", Match: "adjacent"},
	}
	other.Themes = []AutomaticTaxonomyCriterion{{RequestedTerm: "changed third request", Label: "family_life", Match: "exact"}}
	second, err := canonicalTaxonomyCursorMapping(other)
	if err != nil || !reflect.DeepEqual(mapping, second) {
		t.Fatal("order or private wording altered public taxonomy mapping", err)
	}
	encoded, err := json.Marshal(mapping)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"private query", "private phrase", "changed request"} {
		if strings.Contains(string(encoded), private) {
			t.Fatal("private term entered mapping")
		}
	}
	other.SemanticQuery = "unsupported"
	if _, err := canonicalTaxonomyCursorMapping(other); !errors.Is(err, ErrAutomaticCriteriaUnserved) {
		t.Fatal("ANN mapping accepted", err)
	}
	other = plan
	other.Emotions[0].Label = "unapproved_private_label"
	if _, err := canonicalTaxonomyCursorMapping(other); !errors.Is(err, ErrInvalidCandidate) {
		t.Fatal("unapproved label accepted", err)
	}
	other = plan
	other.Emotions = make([]AutomaticTaxonomyCriterion, 29)
	for i := range other.Emotions {
		other.Emotions[i] = AutomaticTaxonomyCriterion{Label: "joy", Match: "exact"}
	}
	if _, err := canonicalTaxonomyCursorMapping(other); !errors.Is(err, ErrAutomaticCriteriaUnserved) {
		t.Fatal("mapping size overflow accepted", err)
	}
}
