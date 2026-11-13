package discovery

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// loadCompleteTaxonomyCandidatesTx is the narrow, permission-filtered first
// stage for an ORIGINAL taxonomy-only ranking snapshot. It uses the existing
// current-run candidate predicate and refuses the 201st authorized match;
// a truncated order cannot receive a continuation or imply a nonmatch.
// Its caller must rank these documents and capture complete-run witnesses in
// this SAME repeatable-read transaction. No public route invokes this helper.
func loadCompleteTaxonomyCandidatesTx(ctx context.Context, tx pgx.Tx, owner uuid.UUID, q ClassificationCandidateQuery) ([]uuid.UUID, error) {
	if tx == nil || owner == uuid.Nil || q.Date != nil || len(q.Emotions)+len(q.Themes) == 0 {
		return nil, ErrInvalidCandidate
	}
	if err := q.validate(); err != nil {
		return nil, err
	}
	var isolation string
	if err := tx.QueryRow(ctx, `SHOW transaction_isolation`).Scan(&isolation); err != nil {
		return nil, diagnostics.At(err)
	}
	if isolation != "repeatable read" && isolation != "serializable" {
		return nil, ErrInvalidCandidate
	}
	rows, err := tx.Query(ctx, classificationCandidateSQL, owner, []uuid.UUID{}, len(q.Emotions) > 0, q.Emotions,
		len(q.Themes) > 0, q.Themes, true, MaxStructuredDocuments+1, false, nil, nil)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	ids := make([]uuid.UUID, 0, MaxStructuredDocuments)
	seen := make(map[uuid.UUID]bool)
	for rows.Next() {
		var id uuid.UUID
		if err = rows.Scan(&id); err != nil {
			break
		}
		if id == uuid.Nil || seen[id] {
			err = ErrStructuredEvidenceChanged
			break
		}
		if len(ids) == MaxStructuredDocuments {
			err = ErrAutomaticCriteriaUnserved
			break
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		if err == ErrStructuredEvidenceChanged || err == ErrAutomaticCriteriaUnserved {
			return nil, err
		}
		return nil, diagnostics.At(err)
	}
	return ids, nil
}
