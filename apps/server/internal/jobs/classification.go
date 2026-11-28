package jobs

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type ClassificationSegment struct {
	ID      uuid.UUID `json:"id"`
	Ordinal int       `json:"ordinal"`
	Content string    `json:"content"`
}
type ClassificationInput struct {
	DocumentID        uuid.UUID               `json:"document_id"`
	SegmentationRunID uuid.UUID               `json:"segmentation_run_id"`
	Segments          []ClassificationSegment `json:"segments"`
}
type ClassificationResult struct {
	SegmentID        uuid.UUID          `json:"segment_id"`
	ContentSHA256    string             `json:"content_sha256"`
	BaseEmotions     []string           `json:"base_emotions"`
	BaseScores       map[string]float64 `json:"base_scores"`
	SecondaryEmotion string             `json:"secondary_emotion"`
	SecondaryBases   []string           `json:"secondary_bases"`
	Themes           []string           `json:"themes"`
	ThemeScores      map[string]float64 `json:"theme_scores"`
}
type ClassificationBatch struct {
	JobID                  uuid.UUID              `json:"job_id"`
	AttemptID              uuid.UUID              `json:"attempt_id"`
	SegmentationRunID      uuid.UUID              `json:"segmentation_run_id"`
	ProviderType           string                 `json:"provider_type"`
	Model                  string                 `json:"model"`
	ModelVersion           string                 `json:"model_version"`
	EmotionTaxonomyVersion string                 `json:"emotion_taxonomy_version"`
	ThemeTaxonomyVersion   string                 `json:"theme_taxonomy_version"`
	ConfigurationVersion   string                 `json:"configuration_version"`
	BaseThreshold          float64                `json:"base_threshold"`
	ThemeThreshold         float64                `json:"theme_threshold"`
	TotalSegments          int                    `json:"total_segments"`
	Segments               []ClassificationResult `json:"segments"`
}

//go:embed taxonomies/emotions-v2.json
var emotionCatalogJSON []byte

//go:embed taxonomies/themes-v2.json
var themeCatalogV2JSON []byte

//go:embed taxonomies/themes-v3.json
var themeCatalogV3JSON []byte

func classificationLabels() (map[string][]string, map[string]bool, map[string]bool, map[string]bool, error) {
	return classificationLabelsForThemeVersion("themes-v3")
}

func classificationLabelsForThemeVersion(themeVersion string) (map[string][]string, map[string]bool, map[string]bool, map[string]bool, error) {
	var emotions struct {
		Version         string            `json:"version"`
		BaseEmotions    map[string]string `json:"base_emotions"`
		NuancedEmotions map[string]struct {
			Base            []string `json:"base"`
			RequiresAllBase bool     `json:"requires_all_base"`
		} `json:"nuanced_emotions"`
	}
	var themes struct {
		Version     string                       `json:"version"`
		Extends     string                       `json:"extends"`
		ThemeGroups map[string]map[string]string `json:"theme_groups"`
	}
	if err := json.Unmarshal(emotionCatalogJSON, &emotions); err != nil {
		return nil, nil, nil, nil, err
	}
	if emotions.Version != "emotions-v2" || themeVersion != "themes-v2" && themeVersion != "themes-v3" {
		return nil, nil, nil, nil, ErrInvalidArtifact
	}
	catalog := themeCatalogV2JSON
	if themeVersion == "themes-v3" {
		var base, delta struct {
			Version                string                       `json:"version"`
			Extends                string                       `json:"extends"`
			ThemeGroups            map[string]map[string]string `json:"theme_groups"`
			ThemeGroupDescriptions map[string]string            `json:"theme_group_descriptions"`
		}
		if json.Unmarshal(themeCatalogV2JSON, &base) != nil || json.Unmarshal(themeCatalogV3JSON, &delta) != nil ||
			base.Version != "themes-v2" || delta.Version != "themes-v3" || delta.Extends != "themes-v2" || len(delta.ThemeGroups) == 0 {
			return nil, nil, nil, nil, ErrInvalidArtifact
		}
		base.Version = "themes-v3"
		addedCount := 0
		for name, additions := range delta.ThemeGroups {
			group, exists := base.ThemeGroups[name]
			if !exists {
				return nil, nil, nil, nil, ErrInvalidArtifact
			}
			for label, description := range additions {
				if _, duplicate := group[label]; duplicate || label == "" || description == "" {
					return nil, nil, nil, nil, ErrInvalidArtifact
				}
				group[label] = description
				addedCount++
			}
		}
		if addedCount != 18 {
			return nil, nil, nil, nil, ErrInvalidArtifact
		}
		merged, err := json.Marshal(base)
		if err != nil {
			return nil, nil, nil, nil, err
		}
		catalog = merged
	}
	if err := json.Unmarshal(catalog, &themes); err != nil {
		return nil, nil, nil, nil, err
	}
	if themes.Version != themeVersion {
		return nil, nil, nil, nil, ErrInvalidArtifact
	}
	baseLabels := map[string]bool{}
	for label := range emotions.BaseEmotions {
		baseLabels[label] = true
	}
	variants := map[string][]string{}
	requiresAllBase := map[string]bool{}
	for label, option := range emotions.NuancedEmotions {
		variants[label] = option.Base
		requiresAllBase[label] = option.RequiresAllBase
	}
	tags := map[string]bool{}
	for _, group := range themes.ThemeGroups {
		for label := range group {
			if tags[label] {
				return nil, nil, nil, nil, ErrInvalidArtifact
			}
			tags[label] = true
		}
	}
	expectedThemes := 96
	if themeVersion == "themes-v3" {
		expectedThemes = 114
	}
	if len(tags) != expectedThemes {
		return nil, nil, nil, nil, ErrInvalidArtifact
	}
	return variants, requiresAllBase, baseLabels, tags, nil
}

const CurrentThemeTaxonomyVersion = "themes-v3"

// DiscoveryTaxonomyLabels exposes the current deployed classification vocabulary
// to query validation; a model may not invent search labels.
func DiscoveryTaxonomyLabels() (map[string]bool, map[string]bool, error) {
	return DiscoveryTaxonomyLabelsForThemeVersion(CurrentThemeTaxonomyVersion)
}

func DiscoveryTaxonomyLabelsForThemeVersion(themeVersion string) (map[string]bool, map[string]bool, error) {
	variants, _, bases, themes, err := classificationLabelsForThemeVersion(themeVersion)
	if err != nil {
		return nil, nil, err
	}
	for label := range variants {
		bases[label] = true
	}
	return bases, themes, nil
}

// ThemeLabelsRequireV3 distinguishes new labels from the preserved v2 catalog.
// A v2 run is not complete negative evidence for a criterion that did not exist in v2.
func ThemeLabelsRequireV3(labels []string) (bool, error) {
	_, legacy, err := DiscoveryTaxonomyLabelsForThemeVersion("themes-v2")
	if err != nil {
		return false, err
	}
	_, current, err := DiscoveryTaxonomyLabels()
	if err != nil {
		return false, err
	}
	for _, label := range labels {
		if !current[label] {
			return false, ErrInvalidArtifact
		}
		if !legacy[label] {
			return true, nil
		}
	}
	return false, nil
}

func validScores(scores map[string]float64) bool {
	for _, value := range scores {
		if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 1 {
			return false
		}
	}
	return true
}
func (s *Service) ClassificationInput(ctx context.Context, jobID, attemptID uuid.UUID) (ClassificationInput, error) {
	return s.store.ClassificationInput(ctx, jobID, attemptID)
}
func (s *Service) RecordClassification(ctx context.Context, documentID uuid.UUID, input ClassificationBatch) error {
	if input.JobID == uuid.Nil || input.AttemptID == uuid.Nil || input.SegmentationRunID == uuid.Nil || input.TotalSegments < 1 || len(input.Segments) == 0 ||
		(input.ProviderType != "jev" && input.ProviderType != "ollama") || input.Model == "" || input.ModelVersion == "" || input.ConfigurationVersion == "" ||
		input.EmotionTaxonomyVersion != "emotions-v2" || (input.ThemeTaxonomyVersion != "themes-v2" && input.ThemeTaxonomyVersion != "themes-v3") ||
		math.IsNaN(input.BaseThreshold) || input.BaseThreshold < 0 || input.BaseThreshold > 1 ||
		math.IsNaN(input.ThemeThreshold) || input.ThemeThreshold < 0 || input.ThemeThreshold > 1 {
		return ErrInvalidArtifact
	}
	variants, requiresAllBase, baseEmotionNames, themeLabels, err := classificationLabelsForThemeVersion(input.ThemeTaxonomyVersion)
	if err != nil {
		return diagnostics.At(err)
	}
	seenSegments := map[uuid.UUID]bool{}
	for _, result := range input.Segments {
		if result.SegmentID == uuid.Nil || seenSegments[result.SegmentID] || len(result.ContentSHA256) != 64 || !validScores(result.BaseScores) || len(result.BaseScores) != len(baseEmotionNames) || !validScores(result.ThemeScores) {
			return ErrInvalidArtifact
		}
		seenSegments[result.SegmentID] = true
		for label := range result.BaseScores {
			if !baseEmotionNames[label] {
				return ErrInvalidArtifact
			}
		}
		for label := range result.ThemeScores {
			if !themeLabels[label] {
				return ErrInvalidArtifact
			}
		}
		allowedBases, ok := variants[result.SecondaryEmotion]
		if !ok || len(allowedBases) != len(result.SecondaryBases) {
			return ErrInvalidArtifact
		}
		for i, label := range allowedBases {
			if result.SecondaryBases[i] != label {
				return ErrInvalidArtifact
			}
		}
		selectedBases := map[string]bool{}
		for _, label := range result.BaseEmotions {
			if !baseEmotionNames[label] || selectedBases[label] || result.BaseScores[label] < input.BaseThreshold {
				return ErrInvalidArtifact
			}
			selectedBases[label] = true
		}
		// Secondary labels may describe more than one plausible base (for example,
		// hopeful spans joy and fear). The secondary pass permits any overlapping
		// base unless its taxonomy entry explicitly requires all bases; selected
		// base labels are still independently checked against the scores above.
		if requiresAllBase[result.SecondaryEmotion] {
			for _, label := range allowedBases {
				if !selectedBases[label] {
					return ErrInvalidArtifact
				}
			}
		} else if len(allowedBases) > 0 {
			matched := false
			for _, label := range allowedBases {
				if selectedBases[label] {
					matched = true
				}
			}
			if !matched {
				return ErrInvalidArtifact
			}
		}
		selectedThemes := map[string]bool{}
		for _, label := range result.Themes {
			score, exists := result.ThemeScores[label]
			if !themeLabels[label] || !exists || selectedThemes[label] || score < input.ThemeThreshold {
				return ErrInvalidArtifact
			}
			selectedThemes[label] = true
		}
		for label, score := range result.ThemeScores {
			if (score >= input.ThemeThreshold) != selectedThemes[label] {
				return ErrInvalidArtifact
			}
		}
	}
	return s.store.RecordClassification(ctx, documentID, input)
}
func (s *Service) CompleteClassification(ctx context.Context, documentID, jobID, attemptID uuid.UUID) error {
	return s.store.CompleteClassification(ctx, documentID, jobID, attemptID)
}

func (s *PostgresStore) ClassificationInput(ctx context.Context, jobID, attemptID uuid.UUID) (ClassificationInput, error) {
	var result ClassificationInput
	err := s.db.QueryRow(ctx, `SELECT j.document_id,r.id FROM jobs j JOIN segmentation_runs r ON r.document_id=j.document_id AND r.status='succeeded' WHERE j.id=$1 AND j.current_attempt_id=$2 AND j.job_type='classification' AND j.state IN ('queued','dispatching','accepted','running') AND r.id=(SELECT id FROM segmentation_runs WHERE document_id=j.document_id AND status='succeeded' ORDER BY updated_at DESC LIMIT 1)`, jobID, attemptID).Scan(&result.DocumentID, &result.SegmentationRunID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ClassificationInput{}, ErrStaleAttempt
	}
	if err != nil {
		return ClassificationInput{}, diagnostics.At(err)
	}
	rows, err := s.db.Query(ctx, `SELECT id,ordinal,content FROM document_segments WHERE segmentation_run_id=$1 ORDER BY ordinal`, result.SegmentationRunID)
	if err != nil {
		return ClassificationInput{}, diagnostics.At(err)
	}
	defer rows.Close()
	result.Segments = []ClassificationSegment{}
	for rows.Next() {
		var item ClassificationSegment
		if err := rows.Scan(&item.ID, &item.Ordinal, &item.Content); err != nil {
			return ClassificationInput{}, diagnostics.At(err)
		}
		result.Segments = append(result.Segments, item)
	}
	if err := rows.Err(); err != nil {
		return ClassificationInput{}, diagnostics.At(err)
	}
	if len(result.Segments) == 0 {
		return ClassificationInput{}, ErrInvalidArtifact
	}
	return result, nil
}

func (s *PostgresStore) RecordClassification(ctx context.Context, documentID uuid.UUID, input ClassificationBatch) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	var count int
	err = tx.QueryRow(ctx, `SELECT r.expected_segment_count FROM jobs j JOIN segmentation_runs r ON r.id=$4 AND r.document_id=j.document_id AND r.status='succeeded' WHERE j.id=$1 AND j.current_attempt_id=$2 AND j.document_id=$3 AND j.job_type='classification' AND j.state IN ('accepted','running') AND r.id=(SELECT id FROM segmentation_runs WHERE document_id=$3 AND status='succeeded' ORDER BY updated_at DESC LIMIT 1) FOR UPDATE OF j,r`, input.JobID, input.AttemptID, documentID, input.SegmentationRunID).Scan(&count)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrStaleAttempt
	}
	if err != nil {
		return diagnostics.At(err)
	}
	if count != input.TotalSegments {
		return ErrInvalidArtifact
	}
	var runID uuid.UUID
	err = tx.QueryRow(ctx, `INSERT INTO classification_runs (id,document_id,segmentation_run_id,job_id,attempt_id,provider_type,model,model_version,emotion_taxonomy_version,theme_taxonomy_version,configuration_version,base_threshold,theme_threshold,expected_segment_count,status) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,'processing') ON CONFLICT (attempt_id) DO UPDATE SET updated_at=now() WHERE classification_runs.segmentation_run_id=EXCLUDED.segmentation_run_id AND classification_runs.model=EXCLUDED.model AND classification_runs.model_version=EXCLUDED.model_version AND classification_runs.emotion_taxonomy_version=EXCLUDED.emotion_taxonomy_version AND classification_runs.theme_taxonomy_version=EXCLUDED.theme_taxonomy_version AND classification_runs.configuration_version=EXCLUDED.configuration_version AND classification_runs.base_threshold=EXCLUDED.base_threshold AND classification_runs.theme_threshold=EXCLUDED.theme_threshold AND classification_runs.expected_segment_count=EXCLUDED.expected_segment_count AND classification_runs.status='processing' RETURNING id`, uuid.New(), documentID, input.SegmentationRunID, input.JobID, input.AttemptID, input.ProviderType, input.Model, input.ModelVersion, input.EmotionTaxonomyVersion, input.ThemeTaxonomyVersion, input.ConfigurationVersion, input.BaseThreshold, input.ThemeThreshold, input.TotalSegments).Scan(&runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalidArtifact
	}
	if err != nil {
		return diagnostics.At(err)
	}
	for _, item := range input.Segments {
		var content string
		err := tx.QueryRow(ctx, `SELECT content FROM document_segments WHERE id=$1 AND segmentation_run_id=$2`, item.SegmentID, input.SegmentationRunID).Scan(&content)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidArtifact
		}
		if err != nil {
			return diagnostics.At(err)
		}
		hash := sha256.Sum256([]byte(content))
		if hex.EncodeToString(hash[:]) != item.ContentSHA256 {
			return ErrInvalidArtifact
		}
		base, _ := json.Marshal(item.BaseEmotions)
		scores, _ := json.Marshal(item.BaseScores)
		secondary, _ := json.Marshal(item.SecondaryBases)
		themes, _ := json.Marshal(item.Themes)
		themeScores, _ := json.Marshal(item.ThemeScores)
		_, err = tx.Exec(ctx, `INSERT INTO segment_classifications (id,classification_run_id,segment_id,content_sha256,base_emotions,base_scores,secondary_emotion,secondary_bases,themes,theme_scores) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT (classification_run_id,segment_id) DO UPDATE SET content_sha256=EXCLUDED.content_sha256,base_emotions=EXCLUDED.base_emotions,base_scores=EXCLUDED.base_scores,secondary_emotion=EXCLUDED.secondary_emotion,secondary_bases=EXCLUDED.secondary_bases,themes=EXCLUDED.themes,theme_scores=EXCLUDED.theme_scores`, uuid.New(), runID, item.SegmentID, item.ContentSHA256, base, scores, item.SecondaryEmotion, secondary, themes, themeScores)
		if err != nil {
			return diagnostics.At(err)
		}
	}
	return diagnostics.At(tx.Commit(ctx))
}

func (s *PostgresStore) CompleteClassification(ctx context.Context, documentID, jobID, attemptID uuid.UUID) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	var locked uuid.UUID
	if err = tx.QueryRow(ctx, `SELECT id FROM documents WHERE id=$1 FOR UPDATE`, documentID).Scan(&locked); err != nil {
		return diagnostics.At(err)
	}
	var runID uuid.UUID
	err = tx.QueryRow(ctx, `SELECT r.id FROM classification_runs r JOIN jobs j ON j.id=r.job_id JOIN segmentation_runs s ON s.id=r.segmentation_run_id WHERE r.document_id=$1 AND r.job_id=$2 AND r.attempt_id=$3 AND j.current_attempt_id=$3 AND j.state IN ('accepted','running') AND r.status='processing' AND s.status='succeeded' AND s.id=(SELECT id FROM segmentation_runs WHERE document_id=$1 AND status='succeeded' ORDER BY updated_at DESC LIMIT 1) AND (SELECT count(*) FROM segment_classifications WHERE classification_run_id=r.id)=r.expected_segment_count FOR UPDATE OF r,j`, documentID, jobID, attemptID).Scan(&runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalidArtifact
	}
	if err != nil {
		return diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE classification_runs SET status='succeeded',updated_at=now() WHERE id=$1`, runID); err != nil {
		return diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE job_attempts SET state='succeeded',completed_at=now() WHERE id=$1`, attemptID); err != nil {
		return diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE jobs SET state='succeeded',updated_at=now() WHERE id=$1`, jobID); err != nil {
		return diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE documents SET classification_processing_state='succeeded',updated_at=now() WHERE id=$1`, documentID); err != nil {
		return diagnostics.At(err)
	}
	return diagnostics.At(tx.Commit(ctx))
}
