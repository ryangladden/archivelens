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
	return ClassificationBatch{JobID: uuid.New(), AttemptID: uuid.New(), SegmentationRunID: uuid.New(), ProviderType: "jev", Model: "jev-latest", ModelVersion: "jev-latest", EmotionTaxonomyVersion: "emotions-v2", ThemeTaxonomyVersion: "themes-v2", ConfigurationVersion: "jev-systemone-layered-v2", BaseThreshold: 0.5, ThemeThreshold: 0.5, TotalSegments: 1, Segments: []ClassificationResult{{SegmentID: uuid.New(), ContentSHA256: strings.Repeat("a", 64), BaseEmotions: []string{"joy"}, BaseScores: baseScores, SecondaryEmotion: "happy", SecondaryBases: variants["happy"], Themes: []string{}, ThemeScores: themeScores}}}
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
