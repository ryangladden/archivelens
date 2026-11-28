package discovery

import (
	"context"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type ClassificationCandidateQuery struct {
	Emotions []string
	Themes   []string
	Mappings []StructuredTaxonomyMapping // optional reviewed phrase/match provenance; never SQL evidence
	Date     *DateIntent                 // optional hard exclusion applied before the source limit
}

const classificationCandidateSQL = classificationStatusRelation + `
        SELECT id FROM status_relation WHERE status='matched'
        ORDER BY updated_at DESC,id DESC LIMIT $8`

// FindClassificationCandidates is an independent taxonomy-only source. Its
// SQL applies document authorization and full current-run completeness BEFORE
// limiting results. This internal source is not a public search or score.
func (s PostgresClassifiedEvidence) FindClassificationCandidates(ctx context.Context, user uuid.UUID, q ClassificationCandidateQuery) (CandidateSelection[uuid.UUID], error) {
	if user == uuid.Nil {
		return CandidateSelection[uuid.UUID]{}, ErrInvalidCandidate
	}
	if err := q.validate(); err != nil {
		return CandidateSelection[uuid.UUID]{}, err
	}
	hard, before, after, dateErr := structuredHardDateBounds(q.Date)
	if dateErr != nil {
		return CandidateSelection[uuid.UUID]{}, dateErr
	}
	if s.DB == nil {
		return CandidateSelection[uuid.UUID]{}, ErrStructuredEvidenceUnavailable
	}
	requireV3, err := (ClassificationEvidenceQuery{Themes: q.Themes}).requiresV3Theme()
	if err != nil {
		return CandidateSelection[uuid.UUID]{}, err
	}
	rows, err := s.DB.Query(ctx, classificationCandidateSQL,
		user, []uuid.UUID{}, len(q.Emotions) > 0, q.Emotions, len(q.Themes) > 0, q.Themes, true, MaxStructuredDocuments+1, hard, before, after, requireV3)
	if err != nil {
		return CandidateSelection[uuid.UUID]{}, diagnostics.At(err)
	}
	result := CandidateSelection[uuid.UUID]{Items: []uuid.UUID{}}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return CandidateSelection[uuid.UUID]{}, diagnostics.At(err)
		}
		if len(result.Items) == MaxStructuredDocuments {
			result.CandidateLimited = true
			continue
		}
		result.Items = append(result.Items, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return CandidateSelection[uuid.UUID]{}, diagnostics.At(err)
	}
	return result, nil
}
