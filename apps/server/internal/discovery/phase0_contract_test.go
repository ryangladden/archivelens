package discovery

import (
	"testing"

	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
	"github.com/ryangladden/archivelens/apps/server/internal/persons"
)

// Keep the Phase 0 examples aligned with deployed vocabularies. These checks
// never call a model and do not claim the interpreter makes correct choices.
func TestPhase0ExamplesUseDeployedVocabularyAndPreserveAmbiguity(t *testing.T) {
	emotions, themes, err := jobs.DiscoveryTaxonomyLabels()
	if err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"excited", "sad", "angry"} {
		if !emotions[label] {
			t.Fatalf("example emotion %q is no longer deployed", label)
		}
	}
	for _, label := range []string{"political_civic_life", "moving_relocation", "bereavement"} {
		if !themes[label] {
			t.Fatalf("example theme %q is no longer deployed", label)
		}
	}
	for _, label := range []string{"politics_and_goverment", "grief"} {
		if themes[label] {
			t.Fatalf("historical label %q changed status; review examples", label)
		}
	}
	for _, relation := range []string{"grandfather", "wife"} {
		if _, ok := persons.CanonicalRelationshipTerm(relation); !ok {
			t.Fatalf("example relationship %q no longer supported", relation)
		}
	}
	for _, raw := range []string{"self", "cousin", "my pops"} {
		if got := NormalizeRelationship(raw, "to_user"); got.Status != "unresolved" || got.Value != "" {
			t.Fatalf("unconfirmed/unsupported phrase %q gained an automatic filter: %#v", raw, got)
		}
	}
	if got := NormalizeRelationship("my grandpa", "to_user"); got.Status != "exact" || got.Value != "grandfather" {
		t.Fatalf("explicit colloquial relationship lost its versioned mapping: %#v", got)
	}
	if a, b := NormalizeRelationship("relative", "to_user"), NormalizeRelationship("family member", "to_user"); a.Status != "class" || b.Status != "class" || a.Value != b.Value || len(a.Options) != len(b.Options) {
		t.Fatal("general family phrases silently diverged")
	}
}
