package discovery

import (
	"context"
	"sort"

	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
)

type TaxonomyOptions struct {
	TaxonomyHash   string   `json:"taxonomy_hash"`
	EmotionVersion string   `json:"emotion_version"`
	ThemeVersion   string   `json:"theme_version"`
	Emotions       []string `json:"emotions"`
	Themes         []string `json:"themes"`
}

// Options contain only deployment-wide labels, never archive documents,
// Person candidates, query text, or model scores.
func (s Service) TaxonomyOptions(_ context.Context) (TaxonomyOptions, error) {
	emotions, themes, err := jobs.DiscoveryTaxonomyLabels()
	if err != nil {
		return TaxonomyOptions{}, err
	}
	result := TaxonomyOptions{TaxonomyHash: jobs.ActiveClassificationTaxonomy().Hash, EmotionVersion: "emotions-v2", ThemeVersion: jobs.CurrentThemeTaxonomyVersion,
		Emotions: make([]string, 0, len(emotions)), Themes: make([]string, 0, len(themes))}
	for label := range emotions {
		result.Emotions = append(result.Emotions, label)
	}
	for label := range themes {
		result.Themes = append(result.Themes, label)
	}
	sort.Strings(result.Emotions)
	sort.Strings(result.Themes)
	return result, nil
}
