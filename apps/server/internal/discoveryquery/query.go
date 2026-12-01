package discoveryquery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

var (
	ErrNoServiceableCriteria       = errors.New("Discovery query has no serviceable criteria")
	ErrCandidateLimit              = errors.New("Discovery eligible-document limit exceeded")
	ErrPersonEvidenceLimit         = errors.New("Discovery Person evidence row limit exceeded")
	ErrClassificationDocumentLimit = errors.New("Discovery classification document limit exceeded")
	ErrClassificationEvidenceLimit = errors.New("Discovery classification evidence row limit exceeded")
	ErrContextDocumentLimit        = errors.New("Discovery context document limit exceeded")
	ErrContextSegmentLimit         = errors.New("Discovery context segment limit exceeded")
	ErrContextProfileUnavailable   = errors.New("Discovery context embedding profile unavailable")
	ErrContextUnavailable          = errors.New("Discovery context unavailable")
	ErrQueryTimeout                = errors.New("Discovery SQL query deadline exceeded")
	ErrUnavailable                 = errors.New("Discovery query unavailable")
)

type Component struct {
	Points   float64 `json:"points"`
	Possible float64 `json:"possible"`
	Status   string  `json:"status"`
}
type PersonMatch struct {
	PersonID          uuid.UUID  `json:"person_id"`
	PersonName        string     `json:"person_name"`
	Role              string     `json:"role"`
	MatchedBy         string     `json:"matched_by"`
	Relationship      string     `json:"relationship,omitempty"`
	RelatedPersonID   *uuid.UUID `json:"related_person_id,omitempty"`
	RelatedPersonName string     `json:"related_person_name,omitempty"`
	FromPersonID      *uuid.UUID `json:"from_person_id,omitempty"`
	ToPersonID        *uuid.UUID `json:"to_person_id,omitempty"`
}
type PersonOptionEvidence struct {
	Option string        `json:"option"`
	Points float64       `json:"points"`
	People []PersonMatch `json:"people"`
}
type ClassificationLabelAssessment struct {
	Criterion string `json:"criterion"`
	Label     string `json:"label"`
	Status    string `json:"status"`
}
type TaxonomyLabelAssessment struct {
	Criterion                 string `json:"criterion"`
	Label                     string `json:"label"`
	MatchedDocuments          int    `json:"matched_documents"`
	VerifiedNonmatchDocuments int    `json:"verified_nonmatch_documents"`
	UnknownDocuments          int    `json:"unknown_documents"`
}
type ClassificationEvidence struct {
	Criterion              string    `json:"criterion"`
	Label                  string    `json:"label"`
	Tier                   string    `json:"tier"`
	Snippet                string    `json:"snippet"`
	Truncated              bool      `json:"truncated"`
	SegmentID              uuid.UUID `json:"segment_id"`
	TranscriptionVersionID uuid.UUID `json:"transcription_version_id"`
	NormalizationVersionID uuid.UUID `json:"normalization_version_id"`
	SegmentationRunID      uuid.UUID `json:"segmentation_run_id"`
	ClassificationRunID    uuid.UUID `json:"classification_run_id"`
	FirstSpanID            uuid.UUID `json:"first_span_id"`
	LastSpanID             uuid.UUID `json:"last_span_id"`
	Pages                  []int     `json:"pages"`
	PagesTruncated         bool      `json:"pages_truncated"`
	SourceURL              string    `json:"source_url"`
}
type ContextEmbedding struct {
	ProviderType         string
	EmbeddingSpaceID     string
	Model                string
	ModelVersion         string
	ConfigurationVersion string
	Dimensions           int
	Metric               string
	Vector               []float64
}
type ContextEvidence struct {
	Similarity             float64   `json:"similarity"`
	Points                 float64   `json:"points"`
	Snippet                string    `json:"snippet"`
	Truncated              bool      `json:"truncated"`
	SegmentID              uuid.UUID `json:"segment_id"`
	TranscriptionVersionID uuid.UUID `json:"transcription_version_id"`
	NormalizationVersionID uuid.UUID `json:"normalization_version_id"`
	SegmentationRunID      uuid.UUID `json:"segmentation_run_id"`
	EmbeddingRunID         uuid.UUID `json:"embedding_run_id"`
	FirstSpanID            uuid.UUID `json:"first_span_id"`
	LastSpanID             uuid.UUID `json:"last_span_id"`
	Pages                  []int     `json:"pages"`
	PagesTruncated         bool      `json:"pages_truncated"`
	SourceURL              string    `json:"source_url"`
}
type MatchingSectionLabel struct {
	Criterion string `json:"criterion"`
	Label     string `json:"label"`
	Tier      string `json:"tier"`
}
type MatchingSectionContext struct {
	Similarity float64 `json:"similarity"`
	Points     float64 `json:"points"`
}
type MatchingSection struct {
	Score                  float64                 `json:"score"`
	Snippet                string                  `json:"snippet"`
	Truncated              bool                    `json:"truncated"`
	SegmentID              uuid.UUID               `json:"segment_id"`
	TranscriptionVersionID uuid.UUID               `json:"transcription_version_id"`
	NormalizationVersionID uuid.UUID               `json:"normalization_version_id"`
	SegmentationRunID      uuid.UUID               `json:"segmentation_run_id"`
	FirstSpanID            uuid.UUID               `json:"first_span_id"`
	LastSpanID             uuid.UUID               `json:"last_span_id"`
	Pages                  []int                   `json:"pages"`
	PagesTruncated         bool                    `json:"pages_truncated"`
	ClassificationSupport  []MatchingSectionLabel  `json:"classification_support"`
	ContextSupport         *MatchingSectionContext `json:"context_support,omitempty"`
	SourceURL              string                  `json:"source_url"`
}
type ContextCoverage struct {
	ResultScope                    string `json:"result_scope"`
	MissingEmbeddingDocuments      *int   `json:"missing_embedding_documents"`
	MissingEmbeddingCountAvailable bool   `json:"missing_embedding_count_available"`
}
type Card struct {
	DocumentID                uuid.UUID                       `json:"document_id"`
	Title                     string                          `json:"title"`
	Score                     float64                         `json:"score"`
	Components                map[string]Component            `json:"components"`
	PeopleEvidence            []PersonOptionEvidence          `json:"people_evidence"`
	ClassificationEvidence    []ClassificationEvidence        `json:"classification_evidence"`
	ClassificationAssessments []ClassificationLabelAssessment `json:"classification_assessments"`
	ContextEvidence           *ContextEvidence                `json:"context_evidence,omitempty"`
	MatchingSections          []MatchingSection               `json:"matching_sections"`
	MatchingSectionsTruncated bool                            `json:"matching_sections_truncated"`
	SourceURL                 string                          `json:"source_url"`
}

const (
	maxMatchingSections       = 3
	TaxonomyCohortResultScope = "top 20 among currently classified documents"
	ContextResultScope        = "top 20 by currently verified evidence"
)

type TaxonomyCohort struct {
	ResultScope                    string                    `json:"result_scope"`
	ExcludedUnclassifiedDocuments  *int                      `json:"excluded_unclassified_documents"`
	ExcludedDocumentCountAvailable bool                      `json:"excluded_document_count_available"`
	LabelAssessments               []TaxonomyLabelAssessment `json:"label_assessments"`
}
type Result struct {
	ScoreVersion      string           `json:"score_version"`
	EffectiveCriteria Criteria         `json:"effective_criteria"`
	Unserved          []Unserved       `json:"unserved_criteria"`
	PossiblePoints    float64          `json:"possible_points"`
	CandidateLimited  bool             `json:"candidate_limited"`
	TaxonomyCohort    *TaxonomyCohort  `json:"taxonomy_cohort,omitempty"`
	ContextCoverage   *ContextCoverage `json:"context_coverage,omitempty"`
	Cards             []Card           `json:"cards"`
}
type Store struct {
	DB     *pgxpool.Pool
	Policy Policy
}

// Search scores every member of the complete bounded eligible set in one
// repeatable-read snapshot. Taxonomy queries rank only the complete current-classification
// cohort; Person and classification evidence are bounded at max+1 before materialization.
func (s Store) Search(ctx context.Context, user uuid.UUID, r Request, unserved []Unserved, date DateRange, embeddings ...ContextEmbedding) (Result, error) {
	if s.DB == nil || user == uuid.Nil || s.Policy.Validate() != nil {
		return Result{}, ErrUnavailable
	}
	c := r.Criteria
	typeGroup := c.DocumentType == "letter" || c.DocumentType == "journal"
	dateGroup := date.MinStart != nil || date.MaxEnd != nil
	feelingGroup := len(exactTaxonomyLabels(c.Feelings.Exact, c.Feelings.ExactLabels)) > 0 || len(c.Feelings.Adjacent) > 0
	themeGroup := len(exactTaxonomyLabels(c.Themes.Exact, c.Themes.ExactLabels)) > 0 || len(c.Themes.Adjacent) > 0
	taxonomyGroup := feelingGroup || themeGroup
	contextGroup := strings.TrimSpace(c.Context) != ""
	var contextEmbedding *ContextEmbedding
	if len(embeddings) > 1 {
		return Result{}, ErrContextUnavailable
	}
	if contextGroup {
		if len(embeddings) != 1 || !validContextEmbedding(embeddings[0]) {
			return Result{}, ErrContextUnavailable
		}
		contextEmbedding = &embeddings[0]
	} else if len(embeddings) != 0 {
		return Result{}, ErrContextUnavailable
	}
	authorOptionCount := boolInt(len(c.Authors.Names) > 0) + boolInt(c.Authors.RelationshipToUser != "")
	mentionOptionCount := boolInt(len(c.Mentions.Names) > 0) + len(c.Mentions.RelationshipsToUser) + boolInt(c.Mentions.RelationshipToAuthor != "")
	if !typeGroup && !dateGroup && !feelingGroup && !themeGroup && !contextGroup && authorOptionCount == 0 && mentionOptionCount == 0 {
		return Result{}, ErrNoServiceableCriteria
	}
	possible := 0.0
	if typeGroup {
		possible += s.Policy.Weights.DocumentType
	}
	if dateGroup {
		possible += s.Policy.Weights.Date
	}
	if authorOptionCount > 0 {
		possible += s.Policy.Weights.Author
	}
	if mentionOptionCount > 0 {
		possible += s.Policy.Weights.Mention
	}
	if feelingGroup {
		possible += s.Policy.Weights.Feeling.Exact
	}
	if themeGroup {
		possible += s.Policy.Weights.Theme.Exact
	}
	if contextGroup {
		possible += s.Policy.Weights.Context
	}
	result := Result{ScoreVersion: s.Policy.ScoreVersion, EffectiveCriteria: c,
		Unserved: append([]Unserved{}, unserved...), PossiblePoints: possible, Cards: []Card{}}
	if taxonomyGroup {
		result.TaxonomyCohort = &TaxonomyCohort{ResultScope: TaxonomyCohortResultScope, LabelAssessments: []TaxonomyLabelAssessment{}}
	}
	if contextGroup {
		result.ContextCoverage = &ContextCoverage{ResultScope: ContextResultScope}
	}

	queryCtx, cancel := context.WithTimeout(ctx, time.Duration(s.Policy.Limits.SQLQueryTimeoutMS)*time.Millisecond)
	defer cancel()
	tx, err := s.DB.BeginTx(queryCtx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return withQueryDeadline(queryCtx, result, diagnostics.At(err))
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(queryCtx, "SELECT set_config('statement_timeout',$1,true)", fmt.Sprintf("%dms", s.Policy.Limits.SQLQueryTimeoutMS)); err != nil {
		return withQueryDeadline(queryCtx, result, diagnostics.At(err))
	}
	var min, max any
	if date.MinStart != nil {
		min = *date.MinStart
	}
	if date.MaxEnd != nil {
		max = *date.MaxEnd
	}
	databaseType := c.DocumentType
	if !typeGroup {
		databaseType = "letter" // valid enum sentinel; unsupported audio is not queried
	}
	emotionCriteria := append(exactTaxonomyLabels(c.Feelings.Exact, c.Feelings.ExactLabels), c.Feelings.Adjacent...)
	themeCriteria := append(exactTaxonomyLabels(c.Themes.Exact, c.Themes.ExactLabels), c.Themes.Adjacent...)
	contextProvider, contextModel, contextModelVersion, contextConfiguration, contextMetric, vectorLiteral, contextSpaceID := "", "", "", "", "", "", ""
	contextDimensions := 768
	if contextEmbedding != nil {
		contextProvider, contextModel, contextModelVersion = contextEmbedding.ProviderType, contextEmbedding.Model, contextEmbedding.ModelVersion
		contextConfiguration, contextMetric, contextDimensions = contextEmbedding.ConfigurationVersion, contextEmbedding.Metric, contextEmbedding.Dimensions
		contextSpaceID = contextEmbedding.EmbeddingSpaceID
		vectorLiteral = pgVectorLiteral(contextEmbedding.Vector)
	}
	queryRows, err := tx.Query(queryCtx, querySQL,
		s.Policy.Limits.MaxEligibleDocuments+1, user, typeGroup, databaseType, dateGroup, min, max,
		s.Policy.Date.NearWindowYears, s.Policy.Weights.Date, s.Policy.Weights.DocumentType,
		s.Policy.Limits.PageSize, c.Authors.Names, c.Authors.RelationshipToUser, c.Mentions.Names,
		c.Mentions.RelationshipsToUser, c.Mentions.RelationshipToAuthor, authorOptionCount,
		mentionOptionCount, s.Policy.Weights.Author, s.Policy.Weights.Mention, s.Policy.Limits.MaxPersonEvidenceRows+1,
		exactTaxonomyLabels(c.Feelings.Exact, c.Feelings.ExactLabels), c.Feelings.Adjacent,
		exactTaxonomyLabels(c.Themes.Exact, c.Themes.ExactLabels), c.Themes.Adjacent,
		s.Policy.Limits.MaxClassificationDocuments+1, s.Policy.Limits.MaxClassificationEvidenceRows+1,
		s.Policy.Weights.Feeling.Exact, s.Policy.Weights.Feeling.Adjacent,
		s.Policy.Weights.Theme.Exact, s.Policy.Weights.Theme.Adjacent, taxonomyGroup,
		contextGroup, s.Policy.Limits.MaxContextDocuments+1, s.Policy.Limits.MaxContextSegments+1,
		s.Policy.Context.ProvisionalMinCosineSimilarity, s.Policy.Weights.Context, contextProvider, contextModel,
		contextModelVersion, contextConfiguration, contextDimensions, contextMetric, vectorLiteral, contextSpaceID,
		emotionCriteria, themeCriteria, maxMatchingSections)
	if err != nil {
		return withQueryDeadline(queryCtx, result, diagnostics.At(err))
	}
	for queryRows.Next() {
		var personEvidenceLimited, classificationDocumentsLimited, classificationEvidenceLimited bool
		var contextDocumentsLimited, contextSegmentsLimited, contextProfileIncompatible bool
		var contextMissingCount pgtype.Int8
		var excludedUnclassifiedCount pgtype.Int8
		var eligibleCount pgtype.Int8
		var id pgtype.UUID
		var title, statusType, statusDate pgtype.Text
		var datePoints, typePoints, authorPoints, mentionPoints, feelingPoints, themePoints, contextPoints, contextSimilarity, score pgtype.Float8
		var feelingStatus, themeStatus pgtype.Text
		var evidenceJSON, classificationEvidenceJSON, contextEvidenceJSON, cardAssessmentsJSON, labelAssessmentsJSON, matchingSectionsJSON []byte
		var matchingSectionsTruncated bool
		if err = queryRows.Scan(&personEvidenceLimited, &classificationDocumentsLimited, &classificationEvidenceLimited,
			&contextDocumentsLimited, &contextSegmentsLimited, &contextProfileIncompatible, &contextMissingCount,
			&eligibleCount, &id, &title, &statusType, &statusDate,
			&datePoints, &typePoints, &authorPoints, &mentionPoints, &feelingPoints, &feelingStatus, &themePoints, &themeStatus, &contextPoints, &contextSimilarity, &score,
			&evidenceJSON, &classificationEvidenceJSON, &contextEvidenceJSON, &excludedUnclassifiedCount, &cardAssessmentsJSON, &labelAssessmentsJSON,
			&matchingSectionsJSON, &matchingSectionsTruncated); err != nil {
			err = diagnostics.At(err)
			break
		}
		if classificationDocumentsLimited {
			err = ErrClassificationDocumentLimit
			break
		}
		if contextGroup {
			if contextDocumentsLimited {
				err = ErrContextDocumentLimit
				break
			}
			if contextSegmentsLimited {
				err = ErrContextSegmentLimit
				break
			}
			if contextProfileIncompatible {
				err = ErrContextProfileUnavailable
				break
			}
			if !contextMissingCount.Valid || contextMissingCount.Int64 < 0 {
				err = errors.New("invalid internal Discovery context coverage")
				break
			}
			missing := int(contextMissingCount.Int64)
			result.ContextCoverage.MissingEmbeddingDocuments = &missing
			result.ContextCoverage.MissingEmbeddingCountAvailable = true
		}
		if result.TaxonomyCohort != nil {
			if !excludedUnclassifiedCount.Valid {
				err = errors.New("invalid internal Discovery cohort count")
				break
			}
			count := int(excludedUnclassifiedCount.Int64)
			result.TaxonomyCohort.ExcludedUnclassifiedDocuments = &count
			result.TaxonomyCohort.ExcludedDocumentCountAvailable = true
		}
		if classificationEvidenceLimited {
			err = ErrClassificationEvidenceLimit
			break
		}
		if result.TaxonomyCohort != nil {
			if err = json.Unmarshal(labelAssessmentsJSON, &result.TaxonomyCohort.LabelAssessments); err != nil || !validTaxonomyLabelSummary(result.TaxonomyCohort.LabelAssessments, emotionCriteria, themeCriteria) {
				err = errors.New("invalid internal Discovery label assessment summary")
				break
			}
		}
		if personEvidenceLimited {
			err = ErrPersonEvidenceLimit
			break
		}
		if !id.Valid {
			continue // the checked set is empty; the LEFT JOIN supplies one sentinel row
		}
		if !eligibleCount.Valid || eligibleCount.Int64 > int64(s.Policy.Limits.MaxEligibleDocuments) {
			err = ErrCandidateLimit
			break
		}
		peopleEvidence := []PersonOptionEvidence{}
		if len(evidenceJSON) != 0 {
			if err = json.Unmarshal(evidenceJSON, &peopleEvidence); err != nil {
				err = errors.New("invalid internal Discovery evidence result")
				break
			}
		}
		documentID, idErr := uuid.FromBytes(id.Bytes[:])
		if idErr != nil {
			err = errors.New("invalid internal Discovery document identifier")
			break
		}
		components := map[string]Component{}
		if typeGroup {
			points := 0.0
			if statusType.String == "matched" {
				points = typePoints.Float64
			}
			components["document_type"] = Component{points, s.Policy.Weights.DocumentType, statusType.String}
		}
		if dateGroup {
			points := 0.0
			if statusDate.String == "in_range" {
				points = datePoints.Float64
			}
			components["date"] = Component{points, s.Policy.Weights.Date, statusDate.String}
		}
		authorMatched, mentionMatched := false, false
		for _, reason := range peopleEvidence {
			if len(reason.People) == 0 {
				continue
			}
			if strings.HasPrefix(reason.Option, "authors.") {
				authorMatched = true
			}
			if strings.HasPrefix(reason.Option, "mentions.") {
				mentionMatched = true
			}
		}
		if authorOptionCount > 0 {
			components["author"] = Component{authorPoints.Float64, s.Policy.Weights.Author, personEvidenceStatus(authorMatched, true)}
		}
		if mentionOptionCount > 0 {
			components["mention"] = Component{mentionPoints.Float64, s.Policy.Weights.Mention, personEvidenceStatus(mentionMatched, true)}
		}
		if feelingGroup {
			components["feeling"] = Component{feelingPoints.Float64, s.Policy.Weights.Feeling.Exact, feelingStatus.String}
		}
		if themeGroup {
			components["theme"] = Component{themePoints.Float64, s.Policy.Weights.Theme.Exact, themeStatus.String}
		}
		if contextGroup {
			status := personStatusUnknown
			if contextSimilarity.Valid {
				status = personStatusNoVerifiedMatch
				if contextSimilarity.Float64 > s.Policy.Context.ProvisionalMinCosineSimilarity {
					status = personStatusMatched
				}
			}
			components["context"] = Component{contextPoints.Float64, s.Policy.Weights.Context, status}
		}
		classificationAssessments := []ClassificationLabelAssessment{}
		if len(cardAssessmentsJSON) > 0 {
			if err = json.Unmarshal(cardAssessmentsJSON, &classificationAssessments); err != nil || !validCardClassificationAssessments(classificationAssessments, emotionCriteria, themeCriteria) {
				err = errors.New("invalid internal Discovery label assessments")
				break
			}
		}
		matchingSections := []MatchingSection{}
		if len(matchingSectionsJSON) > 0 {
			if err = json.Unmarshal(matchingSectionsJSON, &matchingSections); err != nil || !validMatchingSections(matchingSections, s.Policy) {
				err = errors.New("invalid internal Discovery matching sections")
				break
			}
		}
		if len(matchingSections) > maxMatchingSections || matchingSectionsTruncated && len(matchingSections) != maxMatchingSections {
			err = errors.New("invalid internal Discovery matching section limit")
			break
		}
		for i := range matchingSections {
			section := &matchingSections[i]
			section.Snippet, section.Truncated = boundedCitationSnippet(section.Snippet, section.Truncated)
			section.Pages = append([]int{}, section.Pages...)
			if len(section.Pages) > 500 {
				section.Pages = section.Pages[:500]
				section.PagesTruncated = true
			}
			section.SourceURL = "/documents/" + documentID.String() + "?search_span=" + section.FirstSpanID.String()
		}
		classificationEvidence := []ClassificationEvidence{}
		if len(classificationEvidenceJSON) > 0 {
			if err = json.Unmarshal(classificationEvidenceJSON, &classificationEvidence); err != nil {
				err = errors.New("invalid internal Discovery classification evidence result")
				break
			}
		}
		for i := range classificationEvidence {
			citation := &classificationEvidence[i]
			if citation.SegmentID == uuid.Nil || citation.TranscriptionVersionID == uuid.Nil || citation.NormalizationVersionID == uuid.Nil ||
				citation.SegmentationRunID == uuid.Nil || citation.ClassificationRunID == uuid.Nil ||
				citation.FirstSpanID == uuid.Nil || citation.LastSpanID == uuid.Nil || citation.Tier != "exact" && citation.Tier != "adjacent" ||
				citation.Criterion != "feeling" && citation.Criterion != "theme" {
				err = errors.New("invalid internal Discovery classification source")
				break
			}
			citation.Snippet, citation.Truncated = boundedCitationSnippet(citation.Snippet, citation.Truncated)
			citation.Pages = append([]int{}, citation.Pages...)
			if len(citation.Pages) > 500 {
				citation.Pages = citation.Pages[:500]
				citation.PagesTruncated = true
			}
			citation.SourceURL = "/documents/" + documentID.String() + "?search_span=" + citation.FirstSpanID.String()
		}
		if err != nil {
			break
		}
		var contextEvidence *ContextEvidence
		if len(contextEvidenceJSON) > 0 && string(contextEvidenceJSON) != "null" {
			var citation ContextEvidence
			if err = json.Unmarshal(contextEvidenceJSON, &citation); err != nil || citation.SegmentID == uuid.Nil || citation.TranscriptionVersionID == uuid.Nil ||
				citation.NormalizationVersionID == uuid.Nil || citation.SegmentationRunID == uuid.Nil || citation.EmbeddingRunID == uuid.Nil || citation.FirstSpanID == uuid.Nil || citation.LastSpanID == uuid.Nil ||
				math.IsNaN(citation.Similarity) || math.IsInf(citation.Similarity, 0) || citation.Similarity < -1 || citation.Similarity > 1 ||
				math.IsNaN(citation.Points) || math.IsInf(citation.Points, 0) || citation.Points < 0 || citation.Points > s.Policy.Weights.Context {
				err = errors.New("invalid internal Discovery context source")
				break
			}
			citation.Snippet, citation.Truncated = boundedCitationSnippet(citation.Snippet, citation.Truncated)
			citation.Pages = append([]int{}, citation.Pages...)
			if len(citation.Pages) > 500 {
				citation.Pages = citation.Pages[:500]
				citation.PagesTruncated = true
			}
			citation.SourceURL = "/documents/" + documentID.String() + "?search_span=" + citation.FirstSpanID.String()
			contextEvidence = &citation
		}
		result.Cards = append(result.Cards, Card{DocumentID: documentID, Title: title.String, Score: score.Float64,
			Components: components, PeopleEvidence: peopleEvidence, ClassificationEvidence: classificationEvidence,
			ClassificationAssessments: classificationAssessments,
			ContextEvidence:           contextEvidence, MatchingSections: matchingSections, MatchingSectionsTruncated: matchingSectionsTruncated,
			SourceURL: "/documents/" + documentID.String()})
	}
	if err == nil {
		err = diagnostics.At(queryRows.Err())
	}
	queryRows.Close()
	if err != nil {
		result.Cards = []Card{}
		clearTaxonomyLabelAssessments(result.TaxonomyCohort)
		if deadlineErr := queryDeadlineError(queryCtx, err); deadlineErr != nil {
			clearExcludedCount(result.TaxonomyCohort)
			clearTaxonomyLabelAssessments(result.TaxonomyCohort)
			clearContextCount(result.ContextCoverage)
			return result, deadlineErr
		}
		if errors.Is(err, ErrCandidateLimit) {
			return result, ErrCandidateLimit
		}
		if errors.Is(err, ErrPersonEvidenceLimit) {
			return result, ErrPersonEvidenceLimit
		}
		if errors.Is(err, ErrClassificationDocumentLimit) {
			clearTaxonomyLabelAssessments(result.TaxonomyCohort)
			return result, ErrClassificationDocumentLimit
		}
		if errors.Is(err, ErrClassificationEvidenceLimit) {
			clearTaxonomyLabelAssessments(result.TaxonomyCohort)
			return result, ErrClassificationEvidenceLimit
		}
		if errors.Is(err, ErrContextDocumentLimit) {
			clearContextCount(result.ContextCoverage)
			return result, ErrContextDocumentLimit
		}
		if errors.Is(err, ErrContextSegmentLimit) {
			clearContextCount(result.ContextCoverage)
			return result, ErrContextSegmentLimit
		}
		if errors.Is(err, ErrContextProfileUnavailable) {
			clearContextCount(result.ContextCoverage)
			return result, ErrContextProfileUnavailable
		}
		clearTaxonomyLabelAssessments(result.TaxonomyCohort)
		return result, diagnostics.At(err)
	}
	if err = tx.Commit(queryCtx); err != nil {
		err = diagnostics.At(err) // commit may be uncertain; do not assert rollback
		result.Cards = []Card{}
		if deadlineErr := queryDeadlineError(queryCtx, err); deadlineErr != nil {
			clearExcludedCount(result.TaxonomyCohort)
			clearTaxonomyLabelAssessments(result.TaxonomyCohort)
			clearContextCount(result.ContextCoverage)
			return result, deadlineErr
		}
		clearTaxonomyLabelAssessments(result.TaxonomyCohort)
		return result, diagnostics.At(err)
	}
	return result, nil
}

func withQueryDeadline(ctx context.Context, result Result, err error) (Result, error) {
	if deadlineErr := queryDeadlineError(ctx, err); deadlineErr != nil {
		result.Cards = []Card{}
		clearExcludedCount(result.TaxonomyCohort)
		clearTaxonomyLabelAssessments(result.TaxonomyCohort)
		clearContextCount(result.ContextCoverage)
		return result, deadlineErr
	}
	return result, diagnostics.At(err)
}

func queryDeadlineError(ctx context.Context, err error) error {
	var pgErr *pgconn.PgError
	statementTimedOut := errors.As(err, &pgErr) && pgErr.Code == "57014" && !errors.Is(ctx.Err(), context.Canceled)
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) && !statementTimedOut {
		return nil
	}
	cause := err
	if cause == nil {
		cause = ctx.Err()
	}
	return fmt.Errorf("%w: %w", ErrQueryTimeout, diagnostics.At(cause))
}

func clearExcludedCount(cohort *TaxonomyCohort) {
	if cohort == nil {
		return
	}
	cohort.ExcludedUnclassifiedDocuments = nil
	cohort.ExcludedDocumentCountAvailable = false
}
func clearTaxonomyLabelAssessments(cohort *TaxonomyCohort) {
	if cohort != nil {
		cohort.LabelAssessments = nil
	}
}
func clearContextCount(coverage *ContextCoverage) {
	if coverage == nil {
		return
	}
	coverage.MissingEmbeddingDocuments = nil
	coverage.MissingEmbeddingCountAvailable = false
}
func validContextEmbedding(profile ContextEmbedding) bool {
	if profile.ProviderType != "ollama" && profile.ProviderType != "openai" || !validEmbeddingSpaceID(profile.EmbeddingSpaceID) || profile.Model == "" || !validText(profile.Model, 200) || strings.TrimSpace(profile.Model) != profile.Model ||
		profile.ModelVersion == "" || !validText(profile.ModelVersion, 200) || strings.TrimSpace(profile.ModelVersion) != profile.ModelVersion || profile.ConfigurationVersion != "segment-content-v1" ||
		(profile.Dimensions != 768 && profile.Dimensions != 1024 && profile.Dimensions != 1536 && profile.Dimensions != 2560) || profile.Metric != "cosine" || len(profile.Vector) != profile.Dimensions {
		return false
	}
	nonzero := false
	for _, value := range profile.Vector {
		if math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > math.MaxFloat32 {
			return false
		}
		if float32(value) != 0 {
			nonzero = true
		}
	}
	return nonzero
}
func validEmbeddingSpaceID(value string) bool {
	if len(value) < 1 || len(value) > 128 || !((value[0] >= 'a' && value[0] <= 'z') || (value[0] >= 'A' && value[0] <= 'Z') || (value[0] >= '0' && value[0] <= '9')) {
		return false
	}
	for i := 1; i < len(value); i++ {
		b := value[i]
		if !((b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '.' || b == '_' || b == ':' || b == '-') {
			return false
		}
	}
	return true
}

func pgVectorLiteral(vector []float64) string {
	values := make([]string, len(vector))
	for i, value := range vector {
		values[i] = strconv.FormatFloat(value, 'g', -1, 64)
	}
	return "[" + strings.Join(values, ",") + "]"
}

const (
	personStatusMatched         = "matched"
	personStatusNoVerifiedMatch = "no_verified_match"
	personStatusUnknown         = "unknown"
)

// Incomplete checks are unknown, never negative matches. Search currently
// rejects any incomplete bounded set before returning cards.
func personEvidenceStatus(matched, complete bool) string {
	if !complete {
		return personStatusUnknown
	}
	if matched {
		return personStatusMatched
	}
	return personStatusNoVerifiedMatch
}

func validMatchingSections(sections []MatchingSection, policy Policy) bool {
	if len(sections) > maxMatchingSections {
		return false
	}
	for _, section := range sections {
		if section.Score < 0 || math.IsNaN(section.Score) || math.IsInf(section.Score, 0) || section.Score > policy.Weights.Feeling.Exact+policy.Weights.Theme.Exact+policy.Weights.Context ||
			len(section.ClassificationSupport) > 26 || len(section.Pages) > 501 || section.SegmentID == uuid.Nil ||
			section.TranscriptionVersionID == uuid.Nil || section.NormalizationVersionID == uuid.Nil ||
			section.SegmentationRunID == uuid.Nil || section.FirstSpanID == uuid.Nil || section.LastSpanID == uuid.Nil {
			return false
		}
		feelingExact, feelingAdjacent, themeExact, themeAdjacent := false, false, false, false
		seen := map[string]bool{}
		for _, support := range section.ClassificationSupport {
			if (support.Criterion != "feeling" && support.Criterion != "theme") || support.Label == "" || (support.Tier != "exact" && support.Tier != "adjacent") {
				return false
			}
			key := support.Criterion + ":" + support.Label
			if seen[key] {
				return false
			}
			seen[key] = true
			if support.Criterion == "feeling" && support.Tier == "exact" {
				feelingExact = true
			} else if support.Criterion == "feeling" {
				feelingAdjacent = true
			} else if support.Tier == "exact" {
				themeExact = true
			} else {
				themeAdjacent = true
			}
		}
		expected := 0.0
		if feelingExact {
			expected += policy.Weights.Feeling.Exact
		} else if feelingAdjacent {
			expected += policy.Weights.Feeling.Adjacent
		}
		if themeExact {
			expected += policy.Weights.Theme.Exact
		} else if themeAdjacent {
			expected += policy.Weights.Theme.Adjacent
		}
		if section.ContextSupport != nil {
			context := section.ContextSupport
			if math.IsNaN(context.Similarity) || math.IsInf(context.Similarity, 0) || context.Similarity <= policy.Context.ProvisionalMinCosineSimilarity || context.Similarity > 1 ||
				math.IsNaN(context.Points) || math.IsInf(context.Points, 0) || context.Points <= 0 || context.Points > policy.Weights.Context {
				return false
			}
			expected += context.Points
		}
		if len(section.ClassificationSupport) == 0 && section.ContextSupport == nil || math.Abs(section.Score-expected) > 1e-8 {
			return false
		}
		for i, page := range section.Pages {
			if page <= 0 || i > 0 && section.Pages[i-1] >= page {
				return false
			}
		}
	}
	return true
}

func boundedCitationSnippet(value string, alreadyTruncated bool) (string, bool) {
	runes := []rune(value)
	if len(runes) > 400 {
		return string(runes[:400]), true
	}
	return value, alreadyTruncated
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func taxonomyAssessmentKeys(emotions, themes []string) map[string]bool {
	keys := make(map[string]bool, len(emotions)+len(themes))
	for _, label := range emotions {
		keys["feeling:"+label] = true
	}
	for _, label := range themes {
		keys["theme:"+label] = true
	}
	return keys
}

func validTaxonomyLabelSummary(items []TaxonomyLabelAssessment, emotions, themes []string) bool {
	want := taxonomyAssessmentKeys(emotions, themes)
	if len(items) != len(want) {
		return false
	}
	seen := make(map[string]bool, len(items))
	var cohortSize *int
	for _, item := range items {
		key := item.Criterion + ":" + item.Label
		if !want[key] || seen[key] || item.MatchedDocuments < 0 || item.VerifiedNonmatchDocuments < 0 || item.UnknownDocuments < 0 {
			return false
		}
		seen[key] = true
		size := item.MatchedDocuments + item.VerifiedNonmatchDocuments + item.UnknownDocuments
		if cohortSize == nil {
			cohortSize = &size
		} else if *cohortSize != size {
			return false
		}
	}
	return true
}

func validCardClassificationAssessments(items []ClassificationLabelAssessment, emotions, themes []string) bool {
	want := taxonomyAssessmentKeys(emotions, themes)
	if len(items) != len(want) {
		return false
	}
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		key := item.Criterion + ":" + item.Label
		if !want[key] || seen[key] || item.Status != personStatusMatched && item.Status != "not_matched" && item.Status != personStatusUnknown {
			return false
		}
		seen[key] = true
	}
	return true
}

// Person-match, classification-document/evidence, context-document, and current
// embedding-segment production are cut off at policy limit plus one before full
// scoring. Taxonomy queries require a complete current processing cohort, but
// assess each selected label independently; same-key positives survive definition
// revisions and unassessed OR alternatives remain unknown. Context hits join
// other supported candidates before top-20 ordering.
const querySQL = `WITH RECURSIVE person_matches_raw AS NOT MATERIALIZED (
    SELECT a.document_id, 'authors.names'::text AS option_key, 'authors.names'::text AS criterion,
           p.id AS person_id, concat_ws(' ',p.first_name,p.last_name) AS person_name, 'author'::text AS role,
           CASE WHEN lower(p.first_name)=ANY(ARRAY(SELECT lower(n.name) FROM unnest($12::text[]) AS n(name))) THEN 'first_name'
                WHEN lower(p.last_name)=ANY(ARRAY(SELECT lower(n.name) FROM unnest($12::text[]) AS n(name))) THEN 'last_name'
                WHEN lower(concat_ws(' ',p.first_name,p.last_name))=ANY(ARRAY(SELECT lower(n.name) FROM unnest($12::text[]) AS n(name))) THEN 'full_name'
                ELSE 'private_alias' END::text AS matched_by,
           NULL::text AS relationship, NULL::uuid AS related_person_id, NULL::text AS related_person_name,
           NULL::uuid AS from_person_id, NULL::uuid AS to_person_id
    FROM persons_documents a
    JOIN documents d ON d.id=a.document_id AND d.upload_state='uploaded'
    JOIN document_permissions da ON da.document_id=d.id AND da.user_id=$2
    JOIN person_permissions pa ON pa.person_id=a.person_id AND pa.user_id=$2
    JOIN persons p ON p.id=a.person_id
    WHERE a.role='author' AND cardinality($12::text[])>0 AND (
      lower(p.first_name)=ANY(ARRAY(SELECT lower(n.name) FROM unnest($12::text[]) AS n(name))) OR
      lower(p.last_name)=ANY(ARRAY(SELECT lower(n.name) FROM unnest($12::text[]) AS n(name))) OR
      lower(concat_ws(' ',p.first_name,p.last_name))=ANY(ARRAY(SELECT lower(n.name) FROM unnest($12::text[]) AS n(name))) OR
      EXISTS (SELECT 1 FROM person_aliases al WHERE al.user_id=$2 AND al.person_id=p.id
              AND lower(al.alias)=ANY(ARRAY(SELECT lower(n.name) FROM unnest($12::text[]) AS n(name))))
    )
    UNION ALL
    SELECT a.document_id, 'authors.relationship_to_user', 'authors.relationship_to_user', p.id,
           concat_ws(' ',p.first_name,p.last_name), 'author', 'user_relationship', $13::text,
           NULL::uuid, NULL::text, NULL::uuid, NULL::uuid
    FROM persons_documents a
    JOIN documents d ON d.id=a.document_id AND d.upload_state='uploaded'
    JOIN document_permissions da ON da.document_id=d.id AND da.user_id=$2
    JOIN person_permissions pa ON pa.person_id=a.person_id AND pa.user_id=$2
    JOIN persons p ON p.id=a.person_id
    JOIN user_person_relationships direct ON direct.user_id=$2 AND direct.person_id=p.id AND direct.relationship=$13
    WHERE a.role='author' AND $13::text<>''
    UNION ALL
    SELECT a.document_id, 'authors.relationship_to_user', 'authors.relationship_to_user', p.id,
           concat_ws(' ',p.first_name,p.last_name), 'author', 'directed_relationship', edge.relationship::text,
           self.person_id, concat_ws(' ',self_person.first_name,self_person.last_name), edge.from_person_id, edge.to_person_id
    FROM persons_documents a
    JOIN documents d ON d.id=a.document_id AND d.upload_state='uploaded'
    JOIN document_permissions da ON da.document_id=d.id AND da.user_id=$2
    JOIN person_permissions pa ON pa.person_id=a.person_id AND pa.user_id=$2
    JOIN persons p ON p.id=a.person_id
    JOIN user_self_persons self ON self.user_id=$2
    JOIN person_permissions self_access ON self_access.person_id=self.person_id AND self_access.user_id=$2
    JOIN persons self_person ON self_person.id=self.person_id
    JOIN person_person_relationships edge ON edge.from_person_id=self.person_id AND edge.to_person_id=p.id AND edge.relationship::text=$13
    WHERE a.role='author' AND $13::text<>''
      AND NOT EXISTS (SELECT 1 FROM user_person_relationships direct WHERE direct.user_id=$2 AND direct.person_id=p.id)
    UNION ALL
    SELECT a.document_id, 'mentions.names', 'mentions.names', p.id, concat_ws(' ',p.first_name,p.last_name), 'mention',
           CASE WHEN lower(p.first_name)=ANY(ARRAY(SELECT lower(n.name) FROM unnest($14::text[]) AS n(name))) THEN 'first_name'
                WHEN lower(p.last_name)=ANY(ARRAY(SELECT lower(n.name) FROM unnest($14::text[]) AS n(name))) THEN 'last_name'
                WHEN lower(concat_ws(' ',p.first_name,p.last_name))=ANY(ARRAY(SELECT lower(n.name) FROM unnest($14::text[]) AS n(name))) THEN 'full_name'
                ELSE 'private_alias' END::text,
           NULL::text, NULL::uuid, NULL::text, NULL::uuid, NULL::uuid
    FROM persons_documents a
    JOIN documents d ON d.id=a.document_id AND d.upload_state='uploaded'
    JOIN document_permissions da ON da.document_id=d.id AND da.user_id=$2
    JOIN person_permissions pa ON pa.person_id=a.person_id AND pa.user_id=$2
    JOIN persons p ON p.id=a.person_id
    WHERE a.role='mention' AND cardinality($14::text[])>0 AND (
      lower(p.first_name)=ANY(ARRAY(SELECT lower(n.name) FROM unnest($14::text[]) AS n(name))) OR
      lower(p.last_name)=ANY(ARRAY(SELECT lower(n.name) FROM unnest($14::text[]) AS n(name))) OR
      lower(concat_ws(' ',p.first_name,p.last_name))=ANY(ARRAY(SELECT lower(n.name) FROM unnest($14::text[]) AS n(name))) OR
      EXISTS (SELECT 1 FROM person_aliases al WHERE al.user_id=$2 AND al.person_id=p.id
              AND lower(al.alias)=ANY(ARRAY(SELECT lower(n.name) FROM unnest($14::text[]) AS n(name))))
    )
    UNION ALL
    SELECT a.document_id, 'mentions.relationships_to_user:'||selected.relationship,
           'mentions.relationships_to_user', p.id, concat_ws(' ',p.first_name,p.last_name), 'mention',
           'user_relationship', selected.relationship, NULL::uuid, NULL::text, NULL::uuid, NULL::uuid
    FROM persons_documents a
    JOIN documents d ON d.id=a.document_id AND d.upload_state='uploaded'
    JOIN document_permissions da ON da.document_id=d.id AND da.user_id=$2
    JOIN person_permissions pa ON pa.person_id=a.person_id AND pa.user_id=$2
    JOIN persons p ON p.id=a.person_id
    CROSS JOIN LATERAL unnest($15::text[]) AS selected(relationship)
    JOIN user_person_relationships direct ON direct.user_id=$2 AND direct.person_id=p.id AND direct.relationship=selected.relationship
    WHERE a.role='mention'
    UNION ALL
    SELECT a.document_id, 'mentions.relationships_to_user:'||selected.relationship,
           'mentions.relationships_to_user', p.id, concat_ws(' ',p.first_name,p.last_name), 'mention',
           'directed_relationship', edge.relationship::text, self.person_id,
           concat_ws(' ',self_person.first_name,self_person.last_name), edge.from_person_id, edge.to_person_id
    FROM persons_documents a
    JOIN documents d ON d.id=a.document_id AND d.upload_state='uploaded'
    JOIN document_permissions da ON da.document_id=d.id AND da.user_id=$2
    JOIN person_permissions pa ON pa.person_id=a.person_id AND pa.user_id=$2
    JOIN persons p ON p.id=a.person_id
    CROSS JOIN LATERAL unnest($15::text[]) AS selected(relationship)
    JOIN user_self_persons self ON self.user_id=$2
    JOIN person_permissions self_access ON self_access.person_id=self.person_id AND self_access.user_id=$2
    JOIN persons self_person ON self_person.id=self.person_id
    JOIN person_person_relationships edge ON edge.from_person_id=self.person_id AND edge.to_person_id=p.id
                                           AND edge.relationship::text=selected.relationship
    WHERE a.role='mention'
      AND NOT EXISTS (SELECT 1 FROM user_person_relationships direct WHERE direct.user_id=$2 AND direct.person_id=p.id)
    UNION ALL
    SELECT mention.document_id, 'mentions.relationship_to_author', 'mentions.relationship_to_author',
           mention_person.id, concat_ws(' ',mention_person.first_name,mention_person.last_name), 'mention',
           'directed_relationship', edge.relationship::text, author_person.id,
           concat_ws(' ',author_person.first_name,author_person.last_name), edge.from_person_id, edge.to_person_id
    FROM persons_documents mention
    JOIN documents d ON d.id=mention.document_id AND d.upload_state='uploaded'
    JOIN document_permissions da ON da.document_id=d.id AND da.user_id=$2
    JOIN person_permissions mention_access ON mention_access.person_id=mention.person_id AND mention_access.user_id=$2
    JOIN persons mention_person ON mention_person.id=mention.person_id
    JOIN persons_documents author ON author.document_id=mention.document_id AND author.role='author'
    JOIN person_permissions author_access ON author_access.person_id=author.person_id AND author_access.user_id=$2
    JOIN persons author_person ON author_person.id=author.person_id
    JOIN person_person_relationships edge ON edge.from_person_id=author.person_id AND edge.to_person_id=mention.person_id
                                           AND edge.relationship::text=$16
    WHERE mention.role='mention' AND $16::text<>''
), classification_documents_raw AS NOT MATERIALIZED (
    SELECT d.id AS document_id,transcription.id AS transcription_version_id,normalized.id AS normalization_version_id,
      segmentation.id AS segmentation_run_id,run.id AS classification_run_id,run.taxonomy_manifest,
      CASE WHEN d.medium='visual' AND run.id IS NOT NULL AND run.emotion_taxonomy_version='emotions-v2' AND run.theme_taxonomy_version IN ('themes-v2','themes-v3')
        AND run.expected_segment_count>0 AND segmentation.expected_segment_count=run.expected_segment_count
        AND stats.segment_count=run.expected_segment_count AND stats.valid_count=run.expected_segment_count
        AND stats.source_count=run.expected_segment_count
        AND (SELECT count(*) FROM segment_classifications all_rows WHERE all_rows.classification_run_id=run.id)=run.expected_segment_count
        THEN false ELSE true END AS is_unknown
    FROM documents d
    JOIN document_permissions access ON access.document_id=d.id AND access.user_id=$2
    LEFT JOIN LATERAL (
      SELECT id FROM transcription_versions t WHERE t.document_id=d.id AND t.status='succeeded'
      ORDER BY t.updated_at DESC,t.id DESC LIMIT 1
    ) transcription ON d.medium='visual'
    LEFT JOIN LATERAL (
      SELECT id FROM normalization_versions n WHERE n.document_id=d.id AND n.status='succeeded'
        AND n.transcription_version_id=transcription.id
      ORDER BY n.updated_at DESC,n.id DESC LIMIT 1
    ) normalized ON d.medium='visual'
    LEFT JOIN LATERAL (
      SELECT id,expected_segment_count FROM segmentation_runs segmentation
      WHERE segmentation.document_id=d.id AND segmentation.normalization_version_id=normalized.id AND segmentation.status='succeeded'
      ORDER BY segmentation.updated_at DESC,segmentation.id DESC LIMIT 1
    ) segmentation ON d.medium='visual'
    LEFT JOIN LATERAL (
      SELECT id,expected_segment_count,emotion_taxonomy_version,theme_taxonomy_version,taxonomy_manifest FROM classification_runs run
      WHERE run.document_id=d.id AND run.segmentation_run_id=segmentation.id AND run.status='succeeded'
      ORDER BY run.updated_at DESC,run.id DESC LIMIT 1
    ) run ON d.medium='visual'
    LEFT JOIN LATERAL (
      SELECT count(seg.id) AS segment_count,
        count(DISTINCT seg.id) FILTER (WHERE sc.content_sha256=encode(sha256(convert_to(seg.content,'UTF8')),'hex')) AS valid_count,
        count(DISTINCT seg.id) FILTER (WHERE first_span.id IS NOT NULL AND last_span.id IS NOT NULL
          AND (first_span.reading_order,first_span.ordinal)<=(last_span.reading_order,last_span.ordinal)) AS source_count
      FROM document_segments seg
      LEFT JOIN segment_classifications sc ON sc.classification_run_id=run.id AND sc.segment_id=seg.id
      LEFT JOIN document_spans first_span ON first_span.id=seg.first_span_id AND first_span.transcription_version_id=transcription.id
      LEFT JOIN document_spans last_span ON last_span.id=seg.last_span_id AND last_span.transcription_version_id=transcription.id
      WHERE seg.segmentation_run_id=segmentation.id
    ) stats ON d.medium='visual'
    WHERE $32::boolean AND d.upload_state='uploaded'
), classification_documents_bounded AS MATERIALIZED (
    SELECT * FROM classification_documents_raw LIMIT $26::int
), classification_census_summary AS MATERIALIZED (
    SELECT count(*)::int AS row_count,count(*) FILTER (WHERE is_unknown)::int AS excluded_count
    FROM classification_documents_bounded
), classification_cohort AS MATERIALIZED (
    SELECT document_id,transcription_version_id,normalization_version_id,segmentation_run_id,classification_run_id,taxonomy_manifest
    FROM classification_documents_bounded
    WHERE NOT is_unknown
), requested_taxonomy_labels AS MATERIALIZED (
    SELECT 'feeling'::text AS criterion,label FROM unnest($22::text[]||$23::text[]) AS selected(label)
    UNION ALL
    SELECT 'theme'::text,label FROM unnest($24::text[]||$25::text[]) AS selected(label)
), classification_coverage AS MATERIALIZED (
    SELECT cohort.document_id,
      NOT EXISTS (SELECT 1 FROM unnest($46::text[]) selected(label)
        WHERE NOT coalesce(cohort.taxonomy_manifest->'complete'->'emotions' ? selected.label,false)) AS feeling_complete,
      NOT EXISTS (SELECT 1 FROM unnest($47::text[]) selected(label)
        WHERE NOT coalesce(cohort.taxonomy_manifest->'complete'->'themes' ? selected.label,false)) AS theme_complete
    FROM classification_cohort cohort
), classification_matches_raw AS NOT MATERIALIZED (
    SELECT cd.document_id,selected.criterion,selected.label,selected.tier,seg.id AS segment_id,seg.ordinal,
      cd.segmentation_run_id,cd.classification_run_id
    FROM classification_cohort cd
    JOIN classification_census_summary census ON census.row_count<$26::int
    JOIN document_segments seg ON seg.segmentation_run_id=cd.segmentation_run_id
    JOIN segment_classifications sc ON sc.classification_run_id=cd.classification_run_id AND sc.segment_id=seg.id
      AND sc.content_sha256=encode(sha256(convert_to(seg.content,'UTF8')),'hex')
    CROSS JOIN LATERAL (
      SELECT 'feeling'::text AS criterion,selected_feeling_exact.label,'exact'::text AS tier
      FROM unnest($22::text[]) AS selected_feeling_exact(label)
      WHERE sc.base_emotions ? selected_feeling_exact.label OR sc.secondary_emotion=selected_feeling_exact.label
      UNION ALL
      SELECT 'feeling',selected_feeling_adjacent.label,'adjacent'
      FROM unnest($23::text[]) AS selected_feeling_adjacent(label)
      WHERE sc.base_emotions ? selected_feeling_adjacent.label OR sc.secondary_emotion=selected_feeling_adjacent.label
      UNION ALL
      SELECT 'theme',selected_theme_exact.label,'exact'
      FROM unnest($24::text[]) AS selected_theme_exact(label)
      WHERE sc.themes ? selected_theme_exact.label
      UNION ALL
      SELECT 'theme',selected_theme_adjacent.label,'adjacent'
      FROM unnest($25::text[]) AS selected_theme_adjacent(label)
      WHERE sc.themes ? selected_theme_adjacent.label
    ) selected
), classification_matches_bounded AS MATERIALIZED (
    SELECT * FROM classification_matches_raw LIMIT $27::int
), classification_evidence_summary AS MATERIALIZED (
    SELECT count(*)::int AS row_count FROM classification_matches_bounded
), classification_label_status AS MATERIALIZED (
    SELECT cohort.document_id,requested.criterion,requested.label,
      CASE WHEN EXISTS (SELECT 1 FROM classification_matches_bounded matched
        WHERE matched.document_id=cohort.document_id AND matched.criterion=requested.criterion AND matched.label=requested.label) THEN 'matched'
        WHEN requested.criterion='feeling' AND coalesce(cohort.taxonomy_manifest->'complete'->'emotions' ? requested.label,false) THEN 'not_matched'
        WHEN requested.criterion='theme' AND coalesce(cohort.taxonomy_manifest->'complete'->'themes' ? requested.label,false) THEN 'not_matched'
        ELSE 'unknown' END AS status
    FROM classification_cohort cohort CROSS JOIN requested_taxonomy_labels requested
), classification_label_summary AS MATERIALIZED (
    SELECT requested.criterion,requested.label,
      count(status.document_id) FILTER (WHERE status.status='matched')::int AS matched_documents,
      count(status.document_id) FILTER (WHERE status.status='not_matched')::int AS verified_nonmatch_documents,
      count(status.document_id) FILTER (WHERE status.status='unknown')::int AS unknown_documents
    FROM requested_taxonomy_labels requested
    LEFT JOIN classification_label_status status USING (criterion,label)
    GROUP BY requested.criterion,requested.label
), classification_label_summary_json AS MATERIALIZED (
    SELECT COALESCE(jsonb_agg(jsonb_build_object('criterion',criterion,'label',label,
      'matched_documents',matched_documents,'verified_nonmatch_documents',verified_nonmatch_documents,
      'unknown_documents',unknown_documents) ORDER BY criterion,label),'[]'::jsonb) AS data
    FROM classification_label_summary
), person_matches_bounded AS MATERIALIZED (
    SELECT pm.* FROM person_matches_raw pm
    WHERE NOT $32::boolean OR EXISTS (SELECT 1 FROM classification_cohort cohort WHERE cohort.document_id=pm.document_id)
    LIMIT $21::int
), person_evidence_summary AS MATERIALIZED (
    SELECT count(*)::int AS row_count FROM person_matches_bounded
), selected_options AS MATERIALIZED (
    SELECT 'authors.names'::text AS option_key, 'author'::text AS option_group,
           $19::float8/NULLIF($17::int,0) AS points WHERE cardinality($12::text[])>0
    UNION ALL
    SELECT 'authors.relationship_to_user', 'author', $19::float8/NULLIF($17::int,0) WHERE $13::text<>''
    UNION ALL
    SELECT 'mentions.names', 'mention', $20::float8/NULLIF($18::int,0) WHERE cardinality($14::text[])>0
    UNION ALL
    SELECT 'mentions.relationship_to_author', 'mention', $20::float8/NULLIF($18::int,0) WHERE $16::text<>''
    UNION ALL
    SELECT 'mentions.relationships_to_user:'||selected.relationship, 'mention', $20::float8/NULLIF($18::int,0)
    FROM unnest($15::text[]) AS selected(relationship)
), metadata_candidates_raw AS (
    SELECT d.id FROM documents d
    JOIN document_permissions da ON da.document_id=d.id AND da.user_id=$2
    WHERE d.upload_state='uploaded' AND (
      ($3::boolean AND d.document_type=$4) OR
      ($5::boolean AND d.document_date IS NOT NULL AND
        (CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,1,1) ELSE d.document_date END) >= COALESCE($6::date,'0001-01-01'::date) AND
        (CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,12,31) ELSE d.document_date END) <= COALESCE($7::date,'9999-12-31'::date))
    )
), metadata_candidates AS MATERIALIZED (
    SELECT m.id FROM metadata_candidates_raw m
    WHERE NOT $32::boolean OR EXISTS (SELECT 1 FROM classification_cohort cohort WHERE cohort.document_id=m.id)
), context_documents_raw AS NOT MATERIALIZED (
    SELECT d.id AS document_id FROM documents d
    JOIN document_permissions access ON access.document_id=d.id AND access.user_id=$2
    WHERE $33::boolean AND d.upload_state='uploaded' AND d.medium='visual'
      AND (NOT $32::boolean OR EXISTS (SELECT 1 FROM classification_cohort cohort WHERE cohort.document_id=d.id))
), context_documents_bounded AS MATERIALIZED (
    SELECT document_id FROM context_documents_raw LIMIT $34::int
), context_segments_raw AS NOT MATERIALIZED (
    SELECT docs.document_id,seg.id AS segment_id,transcription.id AS transcription_version_id,
      normalized.id AS normalization_version_id,segmentation.id AS segmentation_run_id,embedding_run.id AS embedding_run_id,
      segmentation.expected_segment_count,seg.first_span_id,seg.last_span_id,seg.content,embedding_run.provider_type,embedding_run.model,
      embedding_run.model_version,embedding_run.configuration_version,embedding_run.dimensions,embedding_run.metric,
      embedding_run.embedding_space_id,e.id AS embedding_id
    FROM context_documents_bounded docs
    JOIN documents d ON d.id=docs.document_id
    JOIN LATERAL (SELECT id FROM transcription_versions t WHERE t.document_id=d.id AND t.status='succeeded'
      ORDER BY t.updated_at DESC,t.id DESC LIMIT 1) transcription ON true
    JOIN LATERAL (SELECT id FROM normalization_versions n WHERE n.document_id=d.id AND n.status='succeeded'
      AND n.transcription_version_id=transcription.id ORDER BY n.updated_at DESC,n.id DESC LIMIT 1) normalized ON true
    JOIN LATERAL (SELECT id,expected_segment_count FROM segmentation_runs sr WHERE sr.document_id=d.id
      AND sr.normalization_version_id=normalized.id AND sr.status='succeeded'
      ORDER BY sr.updated_at DESC,sr.id DESC LIMIT 1) segmentation ON true
    JOIN document_segments seg ON seg.segmentation_run_id=segmentation.id
    JOIN document_spans first_span ON first_span.id=seg.first_span_id AND first_span.transcription_version_id=transcription.id
    JOIN document_spans last_span ON last_span.id=seg.last_span_id AND last_span.transcription_version_id=transcription.id
      AND (first_span.reading_order,first_span.ordinal)<=(last_span.reading_order,last_span.ordinal)
    JOIN embedding_runs embedding_run ON embedding_run.document_id=d.id AND embedding_run.segmentation_run_id=segmentation.id
      AND embedding_run.status='succeeded' AND embedding_run.expected_segment_count=segmentation.expected_segment_count
    JOIN segment_embeddings e ON e.embedding_run_id=embedding_run.id AND e.segment_id=seg.id AND e.is_current
      AND e.dimensions=embedding_run.dimensions AND vector_dims(e.embedding)=embedding_run.dimensions
      AND e.content_sha256=encode(sha256(convert_to(seg.content,'UTF8')),'hex')
), context_segments_bounded AS MATERIALIZED (
    SELECT * FROM context_segments_raw LIMIT $35::int
), context_segments_counted AS NOT MATERIALIZED (
    SELECT bounded.*,count(*) OVER (PARTITION BY document_id,embedding_run_id,expected_segment_count)::int AS observed_segment_count
    FROM context_segments_bounded bounded
), context_segments_complete AS MATERIALIZED (
    SELECT * FROM context_segments_counted
    WHERE observed_segment_count=expected_segment_count
), context_embedding_summary AS MATERIALIZED (
    SELECT (SELECT count(*)::int FROM context_segments_bounded) AS row_count,count(*)::int AS complete_row_count,
      count(*) FILTER (WHERE source.provider_type=$38::text AND source.model=$39::text AND source.model_version=$40::text
        AND source.configuration_version=$41::text AND source.dimensions=$42::int AND source.metric=$43::text
        AND source.embedding_space_id=$45::text)::int AS profile_count
    FROM context_segments_complete source
), context_matches_raw AS NOT MATERIALIZED (
    SELECT source.*,1.0-(e.embedding <=> NULLIF($44::text,'')::vector) AS similarity
    FROM context_segments_complete source
    JOIN segment_embeddings e ON e.id=source.embedding_id
    WHERE source.provider_type=$38::text AND source.model=$39::text AND source.model_version=$40::text
      AND source.configuration_version=$41::text AND source.dimensions=$42::int AND source.metric=$43::text
      AND source.embedding_space_id=$45::text
), context_best AS MATERIALIZED (
    SELECT DISTINCT ON (document_id) *,
      CASE WHEN similarity>$36::float8 THEN $37::float8*(similarity-$36::float8)/(1.0-$36::float8) ELSE 0::float8 END AS context_points
    FROM context_matches_raw ORDER BY document_id,similarity DESC,segment_id ASC
), context_census_summary AS MATERIALIZED (
    SELECT count(*)::int AS row_count,
      count(*) FILTER (WHERE best.document_id IS NULL)::int AS missing_count
    FROM context_documents_bounded docs LEFT JOIN context_best best ON best.document_id=docs.document_id
), eligible AS MATERIALIZED (
    SELECT candidate.id FROM (
      SELECT id FROM metadata_candidates
      UNION
      SELECT document_id AS id FROM person_matches_bounded
      UNION
      SELECT document_id AS id FROM classification_matches_bounded
      UNION
      SELECT document_id AS id FROM context_best WHERE similarity>$36::float8
    ) candidate LIMIT $1::int
), classification_group_scores AS MATERIALIZED (
    SELECT document_id,
      bool_or(criterion='feeling') AS feeling_matched,
      bool_or(criterion='feeling' AND tier='exact') AS feeling_exact,
      bool_or(criterion='theme') AS theme_matched,
      bool_or(criterion='theme' AND tier='exact') AS theme_exact,
      CASE WHEN bool_or(criterion='feeling' AND tier='exact') THEN $28::float8
        WHEN bool_or(criterion='feeling') THEN $29::float8 ELSE 0::float8 END AS feeling_points,
      CASE WHEN bool_or(criterion='theme' AND tier='exact') THEN $30::float8
        WHEN bool_or(criterion='theme') THEN $31::float8 ELSE 0::float8 END AS theme_points
    FROM classification_matches_bounded GROUP BY document_id
), classification_winning_support AS MATERIALIZED (
    SELECT DISTINCT ON (document_id,criterion) document_id,criterion,label,tier,segment_id,ordinal,
      segmentation_run_id,classification_run_id
    FROM classification_matches_bounded
    ORDER BY document_id,criterion,CASE WHEN tier='exact' THEN 0 ELSE 1 END,ordinal,segment_id,label
), person_option_hits AS (
    SELECT DISTINCT pm.document_id,pm.option_key
    FROM person_evidence_summary checked
    JOIN person_matches_bounded pm ON checked.row_count < $21::int
    JOIN eligible e ON e.id=pm.document_id
), person_scores AS (
    SELECT e.id,
      COALESCE(sum(o.points) FILTER (WHERE o.option_group='author'),0)::float8 AS author_points,
      COALESCE(sum(o.points) FILTER (WHERE o.option_group='mention'),0)::float8 AS mention_points
    FROM person_evidence_summary checked
    JOIN eligible e ON checked.row_count < $21::int
    LEFT JOIN person_option_hits h ON h.document_id=e.id
    LEFT JOIN selected_options o ON o.option_key=h.option_key
    GROUP BY e.id
), scored AS MATERIALIZED (
    SELECT e.id,d.title,
      CASE WHEN $3::boolean AND d.document_type=$4 THEN 'matched' WHEN $3::boolean THEN 'not_matched' ELSE 'not_requested' END AS type_status,
      CASE WHEN NOT $5::boolean THEN 'not_requested' WHEN d.document_date IS NULL THEN 'unknown'
        WHEN (CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,1,1) ELSE d.document_date END) >= COALESCE($6::date,'0001-01-01'::date)
         AND (CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,12,31) ELSE d.document_date END) <= COALESCE($7::date,'9999-12-31'::date) THEN 'in_range'
        WHEN (CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,1,1) ELSE d.document_date END) <= COALESCE($7::date,'9999-12-31'::date)
         AND (CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,12,31) ELSE d.document_date END) >= COALESCE($6::date,'0001-01-01'::date) THEN 'unknown'
        WHEN $6::date IS NOT NULL AND (CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,12,31) ELSE d.document_date END) < $6::date
          AND (CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,12,31) ELSE d.document_date END) >= $6::date-make_interval(years=>$8::int) THEN 'near'
        WHEN $7::date IS NOT NULL AND (CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,1,1) ELSE d.document_date END) > $7::date
          AND (CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,1,1) ELSE d.document_date END) <= $7::date+make_interval(years=>$8::int) THEN 'near'
        ELSE 'out_of_range' END AS date_status,
      CASE WHEN $5::boolean AND (CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,1,1) ELSE d.document_date END) >= COALESCE($6::date,'0001-01-01'::date)
          AND (CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,12,31) ELSE d.document_date END) <= COALESCE($7::date,'9999-12-31'::date) THEN $9::float8 ELSE 0::float8 END AS date_points,
      CASE WHEN $3::boolean AND d.document_type=$4 THEN $10::float8 ELSE 0::float8 END AS type_points,
      ps.author_points,ps.mention_points,
      COALESCE(cgs.feeling_points,0)::float8 AS feeling_points,
      CASE WHEN cardinality($22::text[])>0 OR cardinality($23::text[])>0
        THEN CASE WHEN COALESCE(cgs.feeling_matched,false) THEN 'matched'
          WHEN COALESCE(coverage.feeling_complete,false) THEN 'no_verified_match' ELSE 'unknown' END ELSE 'not_requested' END AS feeling_status,
      COALESCE(cgs.theme_points,0)::float8 AS theme_points,
      CASE WHEN cardinality($24::text[])>0 OR cardinality($25::text[])>0
        THEN CASE WHEN COALESCE(cgs.theme_matched,false) THEN 'matched'
          WHEN COALESCE(coverage.theme_complete,false) THEN 'no_verified_match' ELSE 'unknown' END ELSE 'not_requested' END AS theme_status,
      COALESCE(context.context_points,0)::float8 AS context_points,context.similarity AS context_similarity
    FROM eligible e JOIN documents d ON d.id=e.id JOIN person_scores ps ON ps.id=e.id
    LEFT JOIN classification_group_scores cgs ON cgs.document_id=e.id
    LEFT JOIN classification_coverage coverage ON coverage.document_id=e.id
    LEFT JOIN context_best context ON context.document_id=e.id
), ranked AS MATERIALIZED (
    SELECT *,date_points+type_points+author_points+mention_points+feeling_points+theme_points+context_points AS total_score,count(*) OVER() AS eligible_count
    FROM scored ORDER BY total_score DESC,id ASC LIMIT $11::int
), classification_section_support AS MATERIALIZED (
    SELECT matched.document_id,matched.segment_id,cohort.transcription_version_id,cohort.normalization_version_id,matched.segmentation_run_id,
      bool_or(matched.criterion='feeling') AS feeling_matched,
      bool_or(matched.criterion='feeling' AND matched.tier='exact') AS feeling_exact,
      bool_or(matched.criterion='theme') AS theme_matched,
      bool_or(matched.criterion='theme' AND matched.tier='exact') AS theme_exact,
      jsonb_agg(jsonb_build_object('criterion',matched.criterion,'label',matched.label,'tier',matched.tier)
        ORDER BY matched.criterion,matched.label,CASE WHEN matched.tier='exact' THEN 0 ELSE 1 END) AS labels
    FROM classification_matches_bounded matched
    JOIN ranked result ON result.id=matched.document_id
    JOIN classification_cohort cohort ON cohort.document_id=matched.document_id
    GROUP BY matched.document_id,matched.segment_id,cohort.transcription_version_id,cohort.normalization_version_id,matched.segmentation_run_id
), context_section_support AS MATERIALIZED (
    SELECT DISTINCT ON (matched.document_id,matched.segment_id) matched.document_id,matched.segment_id,
      matched.transcription_version_id,matched.normalization_version_id,matched.segmentation_run_id,matched.embedding_run_id,
      matched.similarity,
      CASE WHEN matched.similarity>$36::float8 THEN $37::float8*(matched.similarity-$36::float8)/(1.0-$36::float8) ELSE 0::float8 END AS points
    FROM context_matches_raw matched JOIN ranked result ON result.id=matched.document_id
    WHERE matched.similarity>$36::float8
    ORDER BY matched.document_id,matched.segment_id,matched.similarity DESC,matched.embedding_run_id ASC
), section_keys AS MATERIALIZED (
    SELECT document_id,segment_id,transcription_version_id,normalization_version_id,segmentation_run_id
    FROM classification_section_support
    UNION
    SELECT document_id,segment_id,transcription_version_id,normalization_version_id,segmentation_run_id
    FROM context_section_support
), section_candidates AS MATERIALIZED (
    SELECT keys.document_id,seg.id AS segment_id,keys.transcription_version_id,keys.normalization_version_id,
      keys.segmentation_run_id,seg.ordinal,seg.content,seg.first_span_id,seg.last_span_id,
      first_span.reading_order AS first_reading_order,first_span.ordinal AS first_ordinal,
      last_span.reading_order AS last_reading_order,last_span.ordinal AS last_ordinal,
      COALESCE(class_support.feeling_matched,false) AS feeling_matched,
      COALESCE(class_support.feeling_exact,false) AS feeling_exact,
      COALESCE(class_support.theme_matched,false) AS theme_matched,
      COALESCE(class_support.theme_exact,false) AS theme_exact,
      COALESCE(class_support.labels,'[]'::jsonb) AS labels,
      context_support.similarity AS context_similarity,context_support.points AS context_points
    FROM section_keys keys
    JOIN document_segments seg ON seg.id=keys.segment_id AND seg.segmentation_run_id=keys.segmentation_run_id
    JOIN document_spans first_span ON first_span.id=seg.first_span_id AND first_span.transcription_version_id=keys.transcription_version_id
    JOIN document_spans last_span ON last_span.id=seg.last_span_id AND last_span.transcription_version_id=keys.transcription_version_id
      AND (first_span.reading_order,first_span.ordinal)<=(last_span.reading_order,last_span.ordinal)
    LEFT JOIN classification_section_support class_support ON class_support.document_id=keys.document_id AND class_support.segment_id=keys.segment_id
      AND class_support.transcription_version_id=keys.transcription_version_id AND class_support.normalization_version_id=keys.normalization_version_id
      AND class_support.segmentation_run_id=keys.segmentation_run_id
    LEFT JOIN context_section_support context_support ON context_support.document_id=keys.document_id AND context_support.segment_id=keys.segment_id
      AND context_support.transcription_version_id=keys.transcription_version_id AND context_support.normalization_version_id=keys.normalization_version_id
      AND context_support.segmentation_run_id=keys.segmentation_run_id
), section_candidates_ranked AS MATERIALIZED (
    SELECT candidates.*,
      CASE WHEN candidates.feeling_exact THEN $28::float8 WHEN candidates.feeling_matched THEN $29::float8 ELSE 0::float8 END
      +CASE WHEN candidates.theme_exact THEN $30::float8 WHEN candidates.theme_matched THEN $31::float8 ELSE 0::float8 END
      +COALESCE(candidates.context_points,0)::float8 AS section_score,
      row_number() OVER (PARTITION BY document_id ORDER BY
        (CASE WHEN candidates.feeling_exact THEN $28::float8 WHEN candidates.feeling_matched THEN $29::float8 ELSE 0::float8 END
        +CASE WHEN candidates.theme_exact THEN $30::float8 WHEN candidates.theme_matched THEN $31::float8 ELSE 0::float8 END
        +COALESCE(candidates.context_points,0)::float8) DESC,
        (candidates.feeling_exact::int+candidates.theme_exact::int) DESC,
        candidates.context_similarity DESC NULLS LAST,candidates.ordinal,candidates.segment_id) AS section_rank
    FROM section_candidates candidates
), section_walk(document_id,section_rank,depth,selected_segment_ids) AS (
    SELECT candidates.document_id,candidates.section_rank,1,ARRAY[candidates.segment_id]::uuid[]
    FROM section_candidates_ranked candidates WHERE candidates.section_rank=1
    UNION ALL
    SELECT walk.document_id,next.section_rank,walk.depth+1,walk.selected_segment_ids||next.segment_id
    FROM section_walk walk
    JOIN LATERAL (
      SELECT candidate.section_rank,candidate.segment_id
      FROM section_candidates_ranked candidate
      WHERE candidate.document_id=walk.document_id AND candidate.section_rank>walk.section_rank
        AND NOT EXISTS (
          SELECT 1 FROM unnest(walk.selected_segment_ids) chosen(segment_id)
          JOIN section_candidates_ranked previous ON previous.document_id=walk.document_id AND previous.segment_id=chosen.segment_id
          WHERE (candidate.first_reading_order,candidate.first_ordinal)<=(previous.last_reading_order,previous.last_ordinal)
            AND (previous.first_reading_order,previous.first_ordinal)<=(candidate.last_reading_order,candidate.last_ordinal)
        )
      ORDER BY candidate.section_rank LIMIT 1
    ) next ON walk.depth<=$48::int
)
SELECT checked.row_count >= $21::int AS person_evidence_limited,
       census.row_count >= $26::int AS classification_documents_limited,
       class_evidence.row_count >= $27::int AS classification_evidence_limited,
       context_census.row_count >= $34::int AS context_documents_limited,
       context_embeddings.row_count >= $35::int AS context_segments_limited,
       context_embeddings.complete_row_count>0 AND context_embeddings.profile_count=0 AS context_profile_incompatible,
       context_census.missing_count AS context_missing_count,
       r.eligible_count,r.id,r.title,r.type_status,r.date_status,r.date_points,r.type_points,
       r.author_points,r.mention_points,r.feeling_points,r.feeling_status,r.theme_points,r.theme_status,r.context_points,r.context_similarity,r.total_score,
       COALESCE(evidence.data,'[]'::jsonb),COALESCE(classification_evidence.data,'[]'::jsonb),context_evidence.data,census.excluded_count,
       COALESCE(card_assessments.data,'[]'::jsonb),label_summary.data,
       COALESCE(matching_sections.data,'[]'::jsonb),COALESCE(matching_sections.truncated,false)
FROM person_evidence_summary checked
CROSS JOIN classification_census_summary census
CROSS JOIN classification_label_summary_json label_summary
CROSS JOIN classification_evidence_summary class_evidence
CROSS JOIN context_embedding_summary context_embeddings
CROSS JOIN context_census_summary context_census
LEFT JOIN ranked r ON checked.row_count < $21::int AND census.row_count < $26::int
  AND class_evidence.row_count < $27::int
  AND context_census.row_count < $34::int AND context_embeddings.row_count < $35::int
  AND NOT (context_embeddings.complete_row_count>0 AND context_embeddings.profile_count=0)
LEFT JOIN LATERAL (
    SELECT jsonb_agg(jsonb_build_object('option',option_key,'points',points,'people',people) ORDER BY option_key) AS data
    FROM (
      SELECT so.option_key,so.points,
        jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
          'person_id',pm.person_id,'person_name',pm.person_name,'role',pm.role,'matched_by',pm.matched_by,
          'relationship',pm.relationship,'related_person_id',pm.related_person_id,
          'related_person_name',pm.related_person_name,'from_person_id',pm.from_person_id,'to_person_id',pm.to_person_id
        )) ORDER BY pm.person_id,pm.related_person_id NULLS FIRST) AS people
      FROM person_matches_bounded pm JOIN selected_options so ON so.option_key=pm.option_key
      WHERE pm.document_id=r.id
      GROUP BY so.option_key,so.points
    ) evidence_options
) evidence ON true
LEFT JOIN LATERAL (
    SELECT COALESCE(jsonb_agg(jsonb_build_object('criterion',criterion,'label',label,'status',status)
      ORDER BY criterion,label),'[]'::jsonb) AS data
    FROM classification_label_status WHERE document_id=r.id
) card_assessments ON true
LEFT JOIN LATERAL (
    SELECT jsonb_agg(jsonb_build_object(
      'criterion',support.criterion,'label',support.label,'tier',support.tier,
      'snippet',left(seg.content,401),'truncated',char_length(seg.content)>400,
      'segment_id',seg.id,'transcription_version_id',checked_classification_document.transcription_version_id,
      'normalization_version_id',checked_classification_document.normalization_version_id,'segmentation_run_id',support.segmentation_run_id,
      'classification_run_id',support.classification_run_id,'first_span_id',seg.first_span_id,'last_span_id',seg.last_span_id,
      'pages',ARRAY(SELECT linked.page_number FROM (
        SELECT DISTINCT page.page_number FROM document_spans span
        JOIN page_spans page_link ON page_link.span_id=span.id
        JOIN pages page ON page.id=page_link.page_id AND page.document_id=r.id
        JOIN classification_documents_bounded cd ON cd.document_id=r.id
        JOIN document_segments source_seg ON source_seg.id=support.segment_id
        JOIN document_spans first_span ON first_span.id=source_seg.first_span_id
        JOIN document_spans last_span ON last_span.id=source_seg.last_span_id
        WHERE span.transcription_version_id=cd.transcription_version_id
          AND (span.reading_order,span.ordinal) BETWEEN (first_span.reading_order,first_span.ordinal)
            AND (last_span.reading_order,last_span.ordinal)
        ORDER BY page.page_number LIMIT 501
      ) linked ORDER BY linked.page_number)
    ) ORDER BY support.criterion) AS data
    FROM classification_winning_support support
    JOIN classification_documents_bounded checked_classification_document ON checked_classification_document.document_id=support.document_id
    JOIN document_segments seg ON seg.id=support.segment_id
      AND seg.segmentation_run_id=support.segmentation_run_id
    WHERE support.document_id=r.id
) classification_evidence ON true
LEFT JOIN LATERAL (
    SELECT COALESCE(jsonb_agg(jsonb_build_object(
      'score',candidate.section_score,'snippet',left(seg.content,401),'truncated',char_length(seg.content)>400,
      'segment_id',seg.id,'transcription_version_id',candidate.transcription_version_id,
      'normalization_version_id',candidate.normalization_version_id,'segmentation_run_id',candidate.segmentation_run_id,
      'first_span_id',seg.first_span_id,'last_span_id',seg.last_span_id,
      'pages',ARRAY(SELECT linked.page_number FROM (
        SELECT DISTINCT page.page_number FROM document_spans span
        JOIN page_spans page_link ON page_link.span_id=span.id
        JOIN pages page ON page.id=page_link.page_id AND page.document_id=r.id
        WHERE span.transcription_version_id=candidate.transcription_version_id
          AND (span.reading_order,span.ordinal) BETWEEN (first_span.reading_order,first_span.ordinal)
            AND (last_span.reading_order,last_span.ordinal)
        ORDER BY page.page_number LIMIT 501
      ) linked ORDER BY linked.page_number),'pages_truncated',false,
      'classification_support',candidate.labels,
      'context_support',CASE WHEN candidate.context_similarity IS NULL THEN NULL
        ELSE jsonb_build_object('similarity',candidate.context_similarity,'points',candidate.context_points) END
    ) ORDER BY walk.depth) FILTER (WHERE walk.depth<=$48::int),'[]'::jsonb) AS data,
      COALESCE(bool_or(walk.depth>$48::int),false) AS truncated
    FROM section_walk walk
    JOIN section_candidates_ranked candidate ON candidate.document_id=walk.document_id AND candidate.section_rank=walk.section_rank
    JOIN document_segments seg ON seg.id=candidate.segment_id AND seg.segmentation_run_id=candidate.segmentation_run_id
    JOIN document_spans first_span ON first_span.id=seg.first_span_id AND first_span.transcription_version_id=candidate.transcription_version_id
    JOIN document_spans last_span ON last_span.id=seg.last_span_id AND last_span.transcription_version_id=candidate.transcription_version_id
    WHERE walk.document_id=r.id
) matching_sections ON true
LEFT JOIN LATERAL (
    SELECT jsonb_build_object(
      'similarity',best.similarity,'points',best.context_points,'snippet',left(seg.content,401),'truncated',char_length(seg.content)>400,
      'segment_id',seg.id,'transcription_version_id',best.transcription_version_id,'normalization_version_id',best.normalization_version_id,
      'segmentation_run_id',best.segmentation_run_id,'embedding_run_id',best.embedding_run_id,
      'first_span_id',seg.first_span_id,'last_span_id',seg.last_span_id,
      'pages',ARRAY(SELECT linked.page_number FROM (
        SELECT DISTINCT page.page_number FROM document_spans span
        JOIN page_spans page_link ON page_link.span_id=span.id
        JOIN pages page ON page.id=page_link.page_id AND page.document_id=r.id
        WHERE span.transcription_version_id=best.transcription_version_id
          AND (span.reading_order,span.ordinal) BETWEEN (first_span.reading_order,first_span.ordinal)
            AND (last_span.reading_order,last_span.ordinal)
        ORDER BY page.page_number LIMIT 501
      ) linked ORDER BY linked.page_number)
    ) AS data
    FROM context_best best JOIN document_segments seg ON seg.id=best.segment_id AND seg.segmentation_run_id=best.segmentation_run_id
    JOIN document_spans first_span ON first_span.id=seg.first_span_id AND first_span.transcription_version_id=best.transcription_version_id
    JOIN document_spans last_span ON last_span.id=seg.last_span_id AND last_span.transcription_version_id=best.transcription_version_id
    WHERE best.document_id=r.id AND best.similarity>$36::float8
) context_evidence ON true
ORDER BY r.total_score DESC,r.id ASC`
