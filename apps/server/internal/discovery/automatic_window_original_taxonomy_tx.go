package discovery

import (
	"bytes"
	"context"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// originalTaxonomyRank is only an in-process, taxonomy-only candidate/rank
// decision. No text, Person field, page, score or HTTP card belongs here.
type originalTaxonomyRank struct {
	documentID          uuid.UUID
	selectedSegmentID   uuid.UUID
	segmentationRunID   uuid.UUID
	classificationRunID uuid.UUID
	exactCategories     int
	adjacentCategories  int
	supports            []taxonomyCursorCriterion // current winning segment only; in-memory, never persisted
	fingerprint         [32]byte                  // keyed complete run; never an unkeyed label/content digest
}

// rankOriginalTaxonomyOnlyTx selects the complete permission-scoped candidate
// set and ALL competitors in ONE caller-owned repeatable-read transaction.
// It refuses candidate/work caps instead of pretending the bounded source is
// exhaustive. The caller must commit a checked creation in this SAME snapshot
// before a rank fingerprint could become ORIGINAL evidence; this helper alone
// stores nothing, checks no excerpt/metadata, and grants no public response.
func rankOriginalTaxonomyOnlyTx(ctx context.Context, tx pgx.Tx, owner uuid.UUID, plan AutomaticCriteriaPlan, key []byte) ([]originalTaxonomyRank, error) {
	if tx == nil || owner == uuid.Nil || len(plan.People) != 0 || len(plan.DocumentTypes) != 0 || plan.Date != nil ||
		plan.SemanticQuery != "" || len(plan.Unserved) != 0 || plan.ScopeLimited || plan.SelfAuthorProposal != nil ||
		len(plan.Emotions)+len(plan.Themes) == 0 {
		return nil, ErrAutomaticCriteriaUnserved
	}
	q := ClassificationCandidateQuery{}
	seenEmotions, seenThemes := map[string]bool{}, map[string]bool{}
	for _, criterion := range plan.Emotions {
		if !seenEmotions[criterion.Label] {
			q.Emotions = append(q.Emotions, criterion.Label)
			seenEmotions[criterion.Label] = true
		}
		q.Mappings = append(q.Mappings, StructuredTaxonomyMapping{Criterion: ScoreEmotion,
			RequestedTerm: criterion.RequestedTerm, Label: criterion.Label, Match: criterion.Match})
	}
	for _, criterion := range plan.Themes {
		if !seenThemes[criterion.Label] {
			q.Themes = append(q.Themes, criterion.Label)
			seenThemes[criterion.Label] = true
		}
		q.Mappings = append(q.Mappings, StructuredTaxonomyMapping{Criterion: ScoreTheme,
			RequestedTerm: criterion.RequestedTerm, Label: criterion.Label, Match: criterion.Match})
	}
	if err := q.validate(); err != nil {
		return nil, err
	}
	planDigest, err := fingerprintAutomaticWindow(owner, plan, nil, key)
	if err != nil {
		return nil, err
	}
	var planFingerprint [32]byte
	copy(planFingerprint[:], planDigest)
	ids, err := loadCompleteTaxonomyCandidatesTx(ctx, tx, owner, q)
	if err != nil {
		return nil, err
	}
	mapping, err := canonicalTaxonomyCursorMapping(plan)
	if err != nil {
		return nil, err
	}
	remaining := maxClassifiedWindowRankRows
	out := make([]originalTaxonomyRank, 0, len(ids))
	for _, document := range ids {
		if remaining == 0 {
			return nil, ErrAutomaticCriteriaUnserved
		}
		state, err := loadCompleteCandidateRankStateTx(ctx, tx, owner, document, remaining)
		if err != nil {
			return nil, err
		}
		remaining -= len(state.Rows)
		winner, err := selectCompleteTaxonomyWinner(state, plan.Emotions, plan.Themes)
		if err != nil {
			return nil, err
		}
		fingerprint, err := keyedCompleteRankFingerprint(key, owner, planFingerprint, state)
		if err != nil {
			return nil, err
		}
		supports, err := winningTaxonomySupport(state, winner.id, mapping)
		if err != nil {
			return nil, err
		}
		out = append(out, originalTaxonomyRank{documentID: document, selectedSegmentID: winner.id,
			segmentationRunID: state.SegmentationRunID, classificationRunID: state.ClassificationRunID,
			exactCategories: winner.exact, adjacentCategories: winner.adjacent, supports: supports, fingerprint: fingerprint})
	}
	sortOriginalTaxonomyRanks(out)
	return out, nil
}

// Shared exact/adjacent category and document-ID order; neither the mapping
// path nor the full-plan path may substitute a different ranking rule.
func sortOriginalTaxonomyRanks(out []originalTaxonomyRank) {
	// Taxonomy-only order has no author, date, type or ANN tier. Ties follow
	// the current internal document-ID rule, not the candidate SQL's recency.
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.exactCategories > 0) != (b.exactCategories > 0) {
			return a.exactCategories > 0
		}
		if a.exactCategories != b.exactCategories {
			return a.exactCategories > b.exactCategories
		}
		if a.adjacentCategories != b.adjacentCategories {
			return a.adjacentCategories > b.adjacentCategories
		}
		return bytes.Compare(a.documentID[:], b.documentID[:]) < 0
	})
}
