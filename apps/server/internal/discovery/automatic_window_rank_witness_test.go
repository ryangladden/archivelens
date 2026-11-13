package discovery

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestCompleteRankFingerprintBindsCompetitorsRunPlanOwnerAndKey(t *testing.T) {
	owner, otherOwner, doc, segmentation, run := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	first, second := uuid.New(), uuid.New()
	state := classifiedRankState{DocumentID: doc, SegmentationRunID: segmentation, ClassificationRunID: run,
		SegmentationCount: 2, ClassificationCount: 2, EmotionTaxonomy: "emotions-v2", ThemeTaxonomy: "themes-v2",
		Configuration: "classification-config-v1", Rows: []classifiedRankRow{
			{SegmentID: first, ClassificationID: uuid.New(), ContentSHA256: strings.Repeat("a", 64),
				BaseEmotions: []string{"joy", "sadness"}, Themes: []string{"family_life", "education_learning"}},
			{SegmentID: second, ClassificationID: uuid.New(), ContentSHA256: strings.Repeat("b", 64),
				BaseEmotions: []string{"joy"}, SecondaryEmotion: "sadness", Themes: []string{"family_life"}},
		}}
	key := bytes.Repeat([]byte{1}, 32)
	plan := [32]byte{1}
	baseline, err := keyedCompleteRankFingerprint(key, owner, plan, state)
	if err != nil || baseline == ([32]byte{}) {
		t.Fatal("complete state was refused", err)
	}
	changed := state
	changed.Rows = append([]classifiedRankRow(nil), state.Rows...)
	changed.Rows[0].BaseEmotions = []string{"sadness", "joy"}
	changed.Rows[0].Themes = []string{"education_learning", "family_life"}
	changed.Rows[0], changed.Rows[1] = changed.Rows[1], changed.Rows[0]
	if got, err := keyedCompleteRankFingerprint(key, owner, plan, changed); err != nil || got != baseline {
		t.Fatal("row/label ordering changed an equivalent ranked state", err)
	}
	assertChange := func(name string, state classifiedRankState, owner uuid.UUID, key []byte, plan [32]byte) {
		t.Helper()
		got, err := keyedCompleteRankFingerprint(key, owner, plan, state)
		if err != nil || got == baseline {
			t.Fatal(name, "did not change complete-run witness", err)
		}
	}
	changed = state
	changed.Rows = append([]classifiedRankRow(nil), state.Rows...)
	changed.Rows[1].Themes = []string{"education_learning"} // competing segment, selected row untouched
	assertChange("competitor label", changed, owner, key, plan)
	changed.Rows[1].ContentSHA256 = strings.Repeat("c", 64)
	assertChange("competitor content", changed, owner, key, plan)
	changed = state
	changed.ClassificationRunID = uuid.New()
	assertChange("run revision", changed, owner, key, plan)
	changed = state
	changed.Configuration = "classification-config-v2"
	assertChange("configuration", changed, owner, key, plan)
	assertChange("owner", state, otherOwner, key, plan)
	assertChange("key rotation", state, owner, bytes.Repeat([]byte{2}, 32), plan)
	assertChange("requested mapping", state, owner, key, [32]byte{2})
}

func TestCompleteRankFingerprintRefusesPartialOversizedOrMalformedStates(t *testing.T) {
	state := classifiedRankState{DocumentID: uuid.New(), SegmentationRunID: uuid.New(), ClassificationRunID: uuid.New(),
		SegmentationCount: 1, ClassificationCount: 1, EmotionTaxonomy: "emotions-v2", ThemeTaxonomy: "themes-v2", Configuration: "v1",
		Rows: []classifiedRankRow{{SegmentID: uuid.New(), ClassificationID: uuid.New(), ContentSHA256: strings.Repeat("a", 64), BaseEmotions: []string{"joy"}}}}
	key, owner, plan := bytes.Repeat([]byte{1}, 32), uuid.New(), [32]byte{1}
	assertRefused := func(name string, state classifiedRankState) {
		t.Helper()
		fingerprint, err := keyedCompleteRankFingerprint(key, owner, plan, state)
		if !errors.Is(err, ErrStructuredEvidenceChanged) || fingerprint != ([32]byte{}) {
			t.Fatal(name, "was accepted as complete", err)
		}
	}
	changed := state
	changed.ClassificationCount = 2
	assertRefused("count mismatch", changed)
	changed = state
	changed.SegmentationCount = 513
	changed.ClassificationCount = 513
	assertRefused("run over 512", changed)
	changed = state
	changed.Rows = append([]classifiedRankRow(nil), state.Rows[0], state.Rows[0])
	changed.ClassificationCount, changed.SegmentationCount = 2, 2
	assertRefused("duplicate segment", changed)
	changed.Rows[1].SegmentID = uuid.New()
	assertRefused("duplicate classification row", changed)
	changed = state
	changed.Rows = append([]classifiedRankRow(nil), state.Rows...)
	changed.Rows[0].ContentSHA256 = strings.Repeat("A", 64)
	assertRefused("noncanonical hash", changed)
	changed.Rows[0].ContentSHA256 = state.Rows[0].ContentSHA256
	changed.Rows[0].BaseEmotions = []string{"joy", "joy"}
	assertRefused("duplicate label", changed)
	if got, err := keyedCompleteRankFingerprint(key[:16], owner, plan, state); !errors.Is(err, ErrStructuredEvidenceChanged) || got != ([32]byte{}) {
		t.Fatal("short key produced witness", err)
	}
}
