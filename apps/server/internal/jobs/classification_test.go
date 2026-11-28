package jobs

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"strings"
	"testing"
)

func validClassificationBatch() ClassificationBatch {
	variants, _, bases, themes, err := classificationLabels()
	if err != nil {
		panic(err)
	}
	themeScores := map[string]float64{}
	for label := range themes {
		themeScores[label] = 0.1
	}
	baseScores := map[string]float64{}
	for label := range bases {
		baseScores[label] = 0.1
	}
	baseScores["joy"] = 0.9
	return ClassificationBatch{JobID: uuid.New(), AttemptID: uuid.New(), SegmentationRunID: uuid.New(), ProviderType: "jev", Model: "jev-latest", ModelVersion: "jev-latest", EmotionTaxonomyVersion: "emotions-v2", ThemeTaxonomyVersion: "themes-v3", ConfigurationVersion: "jev-systemone-layered-v3", BaseThreshold: 0.5, ThemeThreshold: 0.5, TotalSegments: 1, Segments: []ClassificationResult{{SegmentID: uuid.New(), ContentSHA256: strings.Repeat("a", 64), BaseEmotions: []string{"joy"}, BaseScores: baseScores, SecondaryEmotion: "happy", SecondaryBases: variants["happy"], Themes: []string{}, ThemeScores: themeScores}}}
}

func TestClassificationAcceptsHistoricalV2ResultsAndRejectsNewLabelsInV2(t *testing.T) {
	service := NewService(&jobTestStore{}, nil, nil)
	batch := validClassificationBatch()
	batch.ThemeTaxonomyVersion = "themes-v2"
	batch.Segments[0].ThemeScores = map[string]float64{"family_life": 0.1}
	if err := service.RecordClassification(context.Background(), uuid.New(), batch); err != nil {
		t.Fatalf("historical themes-v2 result rejected: %v", err)
	}
	batch.Segments[0].ThemeScores = map[string]float64{"decisions_and_tradeoffs": 0.1}
	if err := service.RecordClassification(context.Background(), uuid.New(), batch); !errors.Is(err, ErrInvalidArtifact) {
		t.Fatalf("new theme accepted in themes-v2 run: %v", err)
	}
}

func TestClassificationCatalogV3IsAdditive(t *testing.T) {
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
			t.Fatalf("v3 removed historical label %q", label)
		}
	}
	added := []string{"decisions_and_tradeoffs", "plans_and_possibilities", "expectations_and_pressure", "responsibility", "setbacks_and_disappointments", "opportunity_and_limitation", "advice_and_guidance", "requests_and_favors", "news_and_updates", "visits_and_reunions", "departures_and_returns", "living_at_a_distance", "disagreement_and_repair", "shared_experiences", "waiting_and_anticipation", "beliefs_put_into_practice", "finding_ones_place", "continuity_and_change"}
	for _, label := range added {
		if !currentThemes[label] {
			t.Fatalf("v3 is missing requested theme %q", label)
		}
	}
	if needs, err := ThemeLabelsRequireV3([]string{"family_life"}); err != nil || needs {
		t.Fatalf("legacy theme incorrectly requires v3 evidence: needs=%v err=%v", needs, err)
	}
	if needs, err := ThemeLabelsRequireV3([]string{"decisions_and_tradeoffs"}); err != nil || !needs {
		t.Fatalf("new theme did not require v3 evidence: needs=%v err=%v", needs, err)
	}
}

func TestClassificationAllowsOllamaSystemOneProvider(t *testing.T) {
	service := NewService(&jobTestStore{}, nil, nil)
	batch := validClassificationBatch()
	batch.ProviderType = "ollama"
	if err := service.RecordClassification(context.Background(), uuid.New(), batch); err != nil {
		t.Fatalf("Ollama SystemOne result rejected: %v", err)
	}
}

func TestClassificationAcceptsPartialThemeScoresForLayeredInference(t *testing.T) {
	service := NewService(&jobTestStore{}, nil, nil)
	batch := validClassificationBatch()
	batch.Segments[0].ThemeScores = map[string]float64{"family_life": 0.8}
	batch.Segments[0].Themes = []string{"family_life"}
	if err := service.RecordClassification(context.Background(), uuid.New(), batch); err != nil {
		t.Fatalf("partial layered theme scores rejected: %v", err)
	}
}

func TestClassificationAllowsSecondaryEmotionWithOverlappingBase(t *testing.T) {
	service := NewService(&jobTestStore{}, nil, nil)
	batch := validClassificationBatch()
	batch.Segments[0].SecondaryEmotion = "hopeful"
	batch.Segments[0].SecondaryBases = []string{"joy", "fear"}
	if err := service.RecordClassification(context.Background(), uuid.New(), batch); err != nil {
		t.Fatalf("valid overlapping secondary bases rejected: %v", err)
	}
}

func TestClassificationValidatesTaxonomyAndScoresBeforeStorage(t *testing.T) {
	service := NewService(&jobTestStore{}, nil, nil)
	valid := validClassificationBatch()
	if err := service.RecordClassification(context.Background(), uuid.New(), valid); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		change func(*ClassificationBatch)
	}{
		{"unknown theme", func(x *ClassificationBatch) { x.Segments[0].ThemeScores["invented"] = 0.2 }},
		{"unknown nuance", func(x *ClassificationBatch) { x.Segments[0].SecondaryEmotion = "invented" }},
		{"wrong bases", func(x *ClassificationBatch) { x.Segments[0].SecondaryBases = []string{"fear"} }},
		{"missing required secondary base", func(x *ClassificationBatch) {
			x.Segments[0].SecondaryEmotion = "anxious_anticipation"
			x.Segments[0].SecondaryBases = []string{"fear", "joy"}
		}},
		{"missing theme tag", func(x *ClassificationBatch) { x.Segments[0].ThemeScores["family_life"] = 0.9 }},
		{"wrong taxonomy", func(x *ClassificationBatch) { x.ThemeTaxonomyVersion = "future" }},
		{"duplicate segment", func(x *ClassificationBatch) { x.Segments = append(x.Segments, x.Segments[0]) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			x := validClassificationBatch()
			tc.change(&x)
			if err := service.RecordClassification(context.Background(), uuid.New(), x); !errors.Is(err, ErrInvalidArtifact) {
				t.Fatalf("got %v", err)
			}
		})
	}
}
