package discovery

import (
	"slices"
	"testing"

	"github.com/ryangladden/archivelens/apps/server/internal/persons"
)

func TestRelationshipNormalizationKeepsDirectionAndDoesNotGuessClasses(t *testing.T) {
	cases := []struct{ raw, direction, status, value string }{
		{"my brother", "to_user", "exact", "brother"},
		{"Mother-in-law", "to_user", "exact", "mother_in_law"},
		{"author's wife", "to_author", "exact", "wife"},
		{"my wife", "to_author", "direction_conflict", ""},
		{"author's wife", "to_user", "direction_conflict", ""},
		{"family member", "to_user", "class", "family"},
		{"relative", "to_author", "class", "family"},
		{"brother or sister", "to_user", "unresolved", ""},
		{"royal", "to_user", "unresolved", ""},
		{"Fiancée", "to_user", "exact", "fiancee"},
	}
	for _, tc := range cases {
		got := NormalizeRelationship(tc.raw, tc.direction)
		if got.Raw != tc.raw || got.Status != tc.status || got.Value != tc.value {
			t.Errorf("%q (%s): got %#v, want status=%s value=%s", tc.raw, tc.direction, got, tc.status, tc.value)
		}
	}
}

func TestRelativeAndFamilyMemberShareOneVersionedBroadClass(t *testing.T) {
	relative := NormalizeRelationship("relative", "to_user")
	family := NormalizeRelationship("family member", "to_user")
	if RelationshipClassVersion == "" || relative.Status != "class" || relative.Value != "family" ||
		!slices.Equal(relative.Options, family.Options) || len(relative.Options) < 50 ||
		!slices.IsSorted(relative.Options) {
		t.Fatal("family class missing, unversioned, or inconsistent")
	}
	for _, value := range relative.Options {
		if _, ok := persons.CanonicalRelationshipTerm(value); !ok {
			t.Fatalf("class includes unsupported relationship %q", value)
		}
	}
	for _, value := range []string{"wife", "partner", "mother_in_law", "adopted_child", "guardian"} {
		if !slices.Contains(relative.Options, value) {
			t.Fatalf("broad family class omits %q", value)
		}
	}
	for _, value := range []string{"friend", "family_friend", "boyfriend", "former_spouse", "ex_wife", "coworker", "cousin"} {
		if slices.Contains(relative.Options, value) {
			t.Fatalf("broad family class incorrectly includes %q", value)
		}
	}
}
