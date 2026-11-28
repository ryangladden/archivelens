package jobs

import (
	"context"
	"errors"
	"math"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func validClassificationBatch() ClassificationBatch {
	taxonomy := ActiveClassificationTaxonomy()
	baseScores := map[string]float64{}
	for label := range taxonomy.BaseEmotions {
		baseScores[label] = 0.1
	}
	baseScores["joy"] = 0.9
	active := map[string]bool{"joy": true}
	secondaryScores := map[string]float64{}
	for label, tag := range taxonomy.SecondaryEmotions {
		if label != "neutral" && (!taxonomy.EmotionGated || len(tag.Parents) == 0 || secondaryParentsPass(tag, active)) {
			secondaryScores[label] = 0.1
		}
	}
	secondaryScores["happy"] = 0.9
	themeScores := map[string]float64{}
	for label := range taxonomy.Themes {
		themeScores[label] = 0.1
	}
	return ClassificationBatch{
		JobID: uuid.New(), AttemptID: uuid.New(), SegmentationRunID: uuid.New(), ProviderType: "jev", Model: "jev-latest", ModelVersion: "jev-latest",
		EmotionTaxonomyVersion: "emotions-v2", ThemeTaxonomyVersion: CurrentThemeTaxonomyVersion,
		ConfigurationVersion: "jev-systemone-v4-taxonomy-" + taxonomy.Hash, TaxonomyHash: taxonomy.Hash,
		BaseThreshold: taxonomy.EmotionThreshold, ThemeThreshold: taxonomy.ThemeThreshold, TotalSegments: 1,
		Segments: []ClassificationResult{{SegmentID: uuid.New(), ContentSHA256: strings.Repeat("a", 64), BaseEmotions: []string{"joy"}, BaseScores: baseScores,
			SecondaryEmotion: "happy", SecondaryBases: append([]string{}, taxonomy.SecondaryEmotions["happy"].Parents...), SecondaryScores: secondaryScores,
			Themes: []string{}, ThemeScores: themeScores}},
	}
}

func TestClassificationRunManifestRequiresPersistedWholeRunScores(t *testing.T) {
	taxonomy := ActiveClassificationTaxonomy()
	batch := validClassificationBatch()
	first := batch.Segments[0]
	second := first
	second.SegmentID = uuid.New()
	batch.TotalSegments = 2
	batch.Segments = []ClassificationResult{first, second}

	partial := classificationRunManifest(taxonomy, batch.Segments[:1], batch.TotalSegments)
	if len(partial.Complete["emotions"]) != 0 || len(partial.Complete["themes"]) != 0 {
		t.Fatal("an incoming partial batch established whole-run coverage")
	}

	complete := classificationRunManifest(taxonomy, batch.Segments, batch.TotalSegments)
	if _, ok := complete.Complete["emotions"]["happy"]; !ok {
		t.Fatal("persisted candidate scores across the full run were not complete")
	}
	if _, ok := complete.Complete["emotions"]["neutral"]; !ok {
		t.Fatal("neutral fallback was not assessed from complete persisted candidate scores")
	}
	if _, ok := complete.Complete["themes"]["parenthood"]; !ok {
		t.Fatal("fully scored theme was not marked completely assessed")
	}

	delete(batch.Segments[1].SecondaryScores, "happy")
	delete(batch.Segments[1].ThemeScores, "family_life")
	incomplete := classificationRunManifest(taxonomy, batch.Segments, batch.TotalSegments)
	if _, ok := incomplete.Complete["emotions"]["happy"]; ok {
		t.Fatal("secondary label missing persisted candidate score became complete")
	}
	if _, ok := incomplete.Complete["emotions"]["neutral"]; ok {
		t.Fatal("neutral fallback was claimed without a complete persisted candidate map")
	}
	if _, ok := incomplete.Complete["themes"]["family_life"]; ok {
		t.Fatal("theme missing a persisted score was marked complete")
	}
}

func TestClassificationValidatesSharedTaxonomyAndSecondaryWinner(t *testing.T) {
	service := NewService(&jobTestStore{}, nil, nil)
	if err := service.RecordClassification(context.Background(), uuid.New(), validClassificationBatch()); err != nil {
		t.Fatal(err)
	}
}

func TestClassificationUsesAdditiveV3CatalogAndRetainsLegacyLabels(t *testing.T) {
	_, oldThemes, err := DiscoveryTaxonomyLabelsForThemeVersion("themes-v2")
	if err != nil {
		t.Fatal(err)
	}
	_, currentThemes, err := DiscoveryTaxonomyLabels()
	if err != nil {
		t.Fatal(err)
	}
	if len(oldThemes) != 96 || len(currentThemes) != 114 {
		t.Fatalf("taxonomy sizes v2=%d v3=%d", len(oldThemes), len(currentThemes))
	}
	for label := range oldThemes {
		if !currentThemes[label] {
			t.Fatalf("v3 removed legacy key %q", label)
		}
	}
	if _, known := currentThemes["decisions_and_tradeoffs"]; !known {
		t.Fatal("missing v3-only theme")
	}
}

func TestThemeParentEligibilityUsesEachParentsThreshold(t *testing.T) {
	parent := EffectiveTag{Key: "parent", Threshold: 0.25}
	child := EffectiveTag{Key: "child", Parents: []string{"parent"}}
	if !themeParentsPass(child, map[string]float64{"parent": 0.3}, map[string]EffectiveTag{"parent": parent}) {
		t.Fatal("parent score passing its own threshold was rejected")
	}
	if themeParentsPass(child, map[string]float64{"parent": 0.2}, map[string]EffectiveTag{"parent": parent}) {
		t.Fatal("parent score below its own threshold was accepted")
	}
}

func TestClassificationAllowsOllamaSystemOneProvider(t *testing.T) {
	batch := validClassificationBatch()
	batch.ProviderType = "ollama"
	if err := NewService(&jobTestStore{}, nil, nil).RecordClassification(context.Background(), uuid.New(), batch); err != nil {
		t.Fatal(err)
	}
}

func TestClassificationSecondaryWinnerUsesInclusiveThresholdAndLexicalTieBreak(t *testing.T) {
	service := NewService(&jobTestStore{}, nil, nil)
	taxonomy := ActiveClassificationTaxonomy()
	batch := validClassificationBatch()
	scores := batch.Segments[0].SecondaryScores
	labels := make([]string, 0, len(scores))
	for label := range scores {
		labels = append(labels, label)
	}
	sort.Strings(labels)
	if len(labels) < 2 {
		t.Fatal("fixture needs at least two eligible secondary candidates")
	}
	first, second := labels[0], labels[1]
	scores[first], scores[second] = 1, 1
	batch.Segments[0].SecondaryEmotion = first
	batch.Segments[0].SecondaryBases = append([]string{}, taxonomy.SecondaryEmotions[first].Parents...)
	if err := service.RecordClassification(context.Background(), uuid.New(), batch); err != nil {
		t.Fatalf("lexical tie winner rejected: %v", err)
	}
	batch.Segments[0].SecondaryEmotion = second
	batch.Segments[0].SecondaryBases = append([]string{}, taxonomy.SecondaryEmotions[second].Parents...)
	if err := service.RecordClassification(context.Background(), uuid.New(), batch); !errors.Is(err, ErrInvalidArtifact) {
		t.Fatalf("non-lexical tie winner accepted: %v", err)
	}

	batch = validClassificationBatch()
	for label := range batch.Segments[0].SecondaryScores {
		batch.Segments[0].SecondaryScores[label] = math.Nextafter(taxonomy.SecondaryEmotions[label].Threshold, 0)
	}
	batch.Segments[0].SecondaryEmotion = "neutral"
	batch.Segments[0].SecondaryBases = nil
	if err := service.RecordClassification(context.Background(), uuid.New(), batch); err != nil {
		t.Fatalf("below-threshold neutral fallback rejected: %v", err)
	}

	batch = validClassificationBatch()
	label := "happy"
	threshold := taxonomy.SecondaryEmotions[label].Threshold
	batch.Segments[0].SecondaryScores[label] = threshold
	batch.Segments[0].SecondaryEmotion = label
	batch.Segments[0].SecondaryBases = append([]string{}, taxonomy.SecondaryEmotions[label].Parents...)
	if err := service.RecordClassification(context.Background(), uuid.New(), batch); err != nil {
		t.Fatalf("score exactly at the inclusive threshold rejected: %v", err)
	}
}

func TestClassificationRejectsUnassessedOrInconsistentBatchLabels(t *testing.T) {
	service := NewService(&jobTestStore{}, nil, nil)
	cases := []struct {
		name   string
		change func(*ClassificationBatch)
	}{
		{"unknown base label", func(x *ClassificationBatch) { x.Segments[0].BaseEmotions = append(x.Segments[0].BaseEmotions, "invented") }},
		{"duplicate base label", func(x *ClassificationBatch) { x.Segments[0].BaseEmotions = append(x.Segments[0].BaseEmotions, "joy") }},
		{"unknown theme", func(x *ClassificationBatch) { x.Segments[0].ThemeScores["invented"] = 0.2 }},
		{"wrong secondary winner", func(x *ClassificationBatch) {
			x.Segments[0].SecondaryEmotion = "grateful"
			x.Segments[0].SecondaryBases = []string{"joy"}
		}},
		{"secondary score omitted", func(x *ClassificationBatch) { delete(x.Segments[0].SecondaryScores, "happy") }},
		{"nil secondary score map", func(x *ClassificationBatch) { x.Segments[0].SecondaryScores = nil }},
		{"non-finite secondary score", func(x *ClassificationBatch) { x.Segments[0].SecondaryScores["happy"] = math.NaN() }},
		{"out-of-range secondary score", func(x *ClassificationBatch) { x.Segments[0].SecondaryScores["happy"] = 1.01 }},
		{"reserved neutral cannot be scored", func(x *ClassificationBatch) { x.Segments[0].SecondaryScores["neutral"] = 0.9 }},
		{"gated candidate cannot be scored", func(x *ClassificationBatch) {
			taxonomy := ActiveClassificationTaxonomy()
			eligible := eligibleSecondaryLabels(taxonomy, x.Segments[0].BaseScores)
			for label := range taxonomy.SecondaryEmotions {
				if label != "neutral" && !eligible[label] {
					x.Segments[0].SecondaryScores[label] = 0.9
					return
				}
			}
		}},
		{"secondary score above threshold omitted from winner", func(x *ClassificationBatch) {
			x.Segments[0].SecondaryEmotion = "neutral"
			x.Segments[0].SecondaryBases = nil
		}},
		{"unknown secondary", func(x *ClassificationBatch) { x.Segments[0].SecondaryEmotion = "invented" }},
		{"wrong bases", func(x *ClassificationBatch) { x.Segments[0].SecondaryBases = []string{"fear"} }},
		{"missing theme score", func(x *ClassificationBatch) { delete(x.Segments[0].ThemeScores, "family_life") }},
		{"wrong taxonomy family", func(x *ClassificationBatch) { x.ThemeTaxonomyVersion = "future" }},
		{"taxonomy mismatch", func(x *ClassificationBatch) { x.TaxonomyHash = strings.Repeat("0", 64) }},
		{"threshold mismatch", func(x *ClassificationBatch) { x.BaseThreshold = 0.6 }},
		{"duplicate segment", func(x *ClassificationBatch) { x.Segments = append(x.Segments, x.Segments[0]) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			batch := validClassificationBatch()
			tc.change(&batch)
			if err := service.RecordClassification(context.Background(), uuid.New(), batch); !errors.Is(err, ErrInvalidArtifact) {
				t.Fatalf("got %v", err)
			}
		})
	}
}
