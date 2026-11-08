package discovery

import (
	"context"
	"errors"
	"reflect"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// StructuredWindowRequest is server-owned reviewed intent, never a worker
// response or a browser-supplied Person ID. Both sources must use identical
// confirmed date bounds. This internal loader is not a public search route.
type StructuredWindowRequest struct {
	Metadata *StructuredCandidateQuery
	// Additional independently permission-filtered mention criteria. They
	// retain the same author/type/date intent but must never exchange one
	// selected Person's alias or directed edges with another's.
	AuthorAlternatives  []StructuredCandidateQuery
	MentionAlternatives []StructuredCandidateQuery
	// Only a validated, bounded automatic author-to-named-mention plan may
	// retrieve every author × mention pair. A partial Cartesian product could
	// silently lose a requested permitted Person or their directed evidence.
	PairAuthorMentions bool
	// Only automatic plans with separately rechecked, DISTINCT clauses
	// may reuse one Person in different mentioned selections. Reviewed selections
	// retain the stricter no-duplicate-identity rule.
	AllowRepeatedMentionIdentity bool
	Taxonomy                     *ClassificationCandidateQuery
	// Explicitly reviewed but not served by this structured lane. Never use
	// either as a filter, score, semantic hit, or evidence of nonmatching.
	UnservedSemantic string
	UnservedRelative *ResolvedRelativeDate
}

type StructuredWindow struct {
	Evidence                  []StructuredEvidence
	MetadataCriteria          []StructuredMetadataCriterion
	Classification            []ClassificationStatus          // unknown is not a verified nonmatch
	Criteria                  []ClassificationCriterionStatus // per-label complete-run status
	Passages                  []ClassifiedDocumentEvidence    // bounded verified current matching segments only
	CandidateLimited          bool
	MetadataUnavailable       bool
	ClassificationUnavailable bool
	// Infrastructure causes are retained internally for classification by a
	// future caller; neither cause is a public error or safe log message.
	metadataCause       error
	classificationCause error
}

func (w StructuredWindow) SourceCauses() (metadata, errorTaxonomy error) {
	return w.metadataCause, w.classificationCause
}

type StructuredEvidenceRevalidator interface {
	RevalidateStructuredEvidence(context.Context, uuid.UUID, []StructuredEvidence) error
}

type StructuredWindowStores struct {
	Metadata    StructuredCandidateStore
	Taxonomy    ClassifiedCandidateSource
	Status      ClassifiedStatusStore
	Criteria    ClassifiedCriteriaStore
	Segments    ClassifiedEvidenceStore
	PassageText StructuredPassageTextStore
	Evidence    StructuredEvidenceStore
	Revalidator StructuredEvidenceRevalidator
	Persons     PersonSelector
}

// NewPostgresStructuredWindowStores only wires the internal readers. It does
// not register an HTTP route or give a draft search authorization.
func NewPostgresStructuredWindowStores(db *pgxpool.Pool) StructuredWindowStores {
	return StructuredWindowStores{Metadata: PostgresStructuredCandidates{DB: db},
		Taxonomy: PostgresClassifiedEvidence{DB: db}, Status: PostgresClassifiedEvidence{DB: db}, Criteria: PostgresClassifiedEvidence{DB: db}, Segments: PostgresClassifiedEvidence{DB: db}, PassageText: PostgresStructuredPassageText{DB: db},
		Evidence: PostgresStructuredEvidence{DB: db}, Revalidator: PostgresStructuredEvidence{DB: db}, Persons: PostgresPersons{DB: db}}
}

func (s StructuredWindowStores) Load(ctx context.Context, user uuid.UUID, q StructuredWindowRequest) (StructuredWindow, error) {
	if user == uuid.Nil {
		return StructuredWindow{}, ErrInvalidCandidate
	}
	if err := validateUnservedStructuredIntent(q); err != nil {
		return StructuredWindow{}, err
	}
	if q.Metadata == nil && q.Taxonomy == nil {
		if q.UnservedSemantic != "" || q.UnservedRelative != nil {
			return StructuredWindow{}, ErrStructuredEvidenceUnavailable
		}
		return StructuredWindow{}, ErrInvalidCandidate
	}
	if q.Metadata != nil {
		if err := q.Metadata.validate(); err != nil {
			return StructuredWindow{}, err
		}
	}
	if err := validateMentionAlternatives(q); err != nil {
		return StructuredWindow{}, err
	}
	if q.Taxonomy != nil {
		if err := q.Taxonomy.validate(); err != nil {
			return StructuredWindow{}, err
		}
	}
	if q.Metadata != nil && q.Taxonomy != nil && !reflect.DeepEqual(q.Metadata.Date, q.Taxonomy.Date) {
		return StructuredWindow{}, ErrInvalidCandidate
	}
	result := StructuredWindow{Evidence: []StructuredEvidence{}, MetadataCriteria: []StructuredMetadataCriterion{}, Classification: []ClassificationStatus{}, Criteria: []ClassificationCriterionStatus{}, Passages: []ClassifiedDocumentEvidence{}}
	var metadata, taxonomy CandidateSelection[uuid.UUID]
	if q.Metadata != nil {
		if s.Metadata == nil {
			result.metadataCause = ErrStructuredEvidenceUnavailable
		} else {
			metadata, result.metadataCause = s.findMentionAlternatives(ctx, user, q)
		}
		result.MetadataUnavailable = result.metadataCause != nil
	}
	if q.Taxonomy != nil {
		if s.Taxonomy == nil {
			result.classificationCause = ErrStructuredEvidenceUnavailable
		} else {
			taxonomy, result.classificationCause = s.Taxonomy.FindClassificationCandidates(ctx, user, *q.Taxonomy)
		}
		result.ClassificationUnavailable = result.classificationCause != nil
	}
	if q.Metadata != nil && result.MetadataUnavailable && (q.Taxonomy == nil || result.ClassificationUnavailable) ||
		q.Taxonomy != nil && result.ClassificationUnavailable && q.Metadata == nil {
		return StructuredWindow{}, errors.Join(ErrStructuredEvidenceUnavailable, result.metadataCause, result.classificationCause)
	}
	selected, err := MergeStructuredSources(metadata, taxonomy)
	if err != nil {
		return StructuredWindow{}, err
	}
	result.CandidateLimited = selected.CandidateLimited
	if len(selected.Items) > 0 {
		if s.Evidence == nil || s.Revalidator == nil {
			return StructuredWindow{}, ErrStructuredEvidenceUnavailable
		}
		result.Evidence, err = s.Evidence.LoadStructuredEvidence(ctx, user, selected.Items)
		if err != nil {
			return StructuredWindow{}, err
		}
		if len(result.Evidence) != len(selected.Items) {
			return StructuredWindow{}, ErrStructuredEvidenceChanged
		}
		var assessment *StructuredCandidateQuery
		var date *DateIntent
		if q.Metadata != nil && !result.MetadataUnavailable {
			assessment = q.Metadata
		}
		if q.Metadata != nil {
			date = q.Metadata.Date
		} else if q.Taxonomy != nil {
			date = q.Taxonomy.Date
		}
		for _, document := range result.Evidence {
			criteria, err := EvaluateStructuredRoleMetadata(document, q, assessment, date)
			if err != nil {
				return StructuredWindow{}, err
			}
			result.MetadataCriteria = append(result.MetadataCriteria, criteria...)
		}
		if err = s.Revalidator.RevalidateStructuredEvidence(ctx, user, result.Evidence); err != nil {
			return StructuredWindow{}, err
		}
	}
	// A selected alias must remain permitted even if the metadata source
	// failed or the document matched through a different criterion.
	if err := s.recheckAllSelectedPersons(ctx, user, q); err != nil {
		return StructuredWindow{}, err
	}
	if q.Taxonomy != nil && !result.ClassificationUnavailable && len(selected.Items) > 0 {
		if s.Status == nil || s.Criteria == nil || s.Segments == nil {
			return StructuredWindow{}, ErrStructuredEvidenceUnavailable
		}
		status, err := s.Status.LoadClassificationStatus(ctx, user, ClassificationEvidenceQuery{
			DocumentIDs: selected.Items, Emotions: q.Taxonomy.Emotions, Themes: q.Taxonomy.Themes})
		if err != nil {
			return StructuredWindow{}, err
		}
		byID := make(map[uuid.UUID]string, len(status))
		for _, item := range status {
			byID[item.DocumentID] = item.Status
		}
		for _, id := range taxonomy.Items {
			if !containsUUID(selected.Items, id) {
				continue
			} // outside the capped merge window
			if byID[id] != "matched" {
				return StructuredWindow{}, ErrStructuredEvidenceChanged
			}
		}
		for _, id := range selected.Items {
			value, ok := byID[id]
			if !ok || value != "matched" && value != "not_matched" && value != "unknown" {
				return StructuredWindow{}, ErrStructuredEvidenceChanged
			}
			result.Classification = append(result.Classification, ClassificationStatus{DocumentID: id, Status: value})
		}
		criteria, err := s.Criteria.LoadClassificationCriteria(ctx, user, ClassificationEvidenceQuery{
			DocumentIDs: selected.Items, Emotions: q.Taxonomy.Emotions, Themes: q.Taxonomy.Themes})
		if err != nil {
			return StructuredWindow{}, err
		}
		result.Criteria, err = checkClassificationCriteria(selected.Items, *q.Taxonomy, byID, criteria)
		if err != nil {
			return StructuredWindow{}, err
		}
		passages, err := s.Segments.LoadClassifiedEvidence(ctx, user, ClassificationEvidenceQuery{
			DocumentIDs: selected.Items, Emotions: q.Taxonomy.Emotions, Themes: q.Taxonomy.Themes})
		if err != nil {
			return StructuredWindow{}, err
		}
		result.Passages, err = checkClassifiedPassages(result.Criteria, result.Classification, passages)
		if err != nil {
			return StructuredWindow{}, err
		}
		// A segment from an earlier run must not survive a revision that occurs
		// after the first coverage check. This is still not an HTTP response lock.
		fresh, err := s.Criteria.LoadClassificationCriteria(ctx, user, ClassificationEvidenceQuery{
			DocumentIDs: selected.Items, Emotions: q.Taxonomy.Emotions, Themes: q.Taxonomy.Themes})
		if err != nil {
			return StructuredWindow{}, err
		}
		checked, err := checkClassificationCriteria(selected.Items, *q.Taxonomy, byID, fresh)
		if err != nil || !sameClassificationCriteria(checked, result.Criteria) {
			return StructuredWindow{}, ErrStructuredEvidenceChanged
		}
	}
	// The evidence and selected names may have changed while current taxonomy
	// and passage checks ran. Re-read permissions/revisions immediately before
	// returning this internal window; this is not an HTTP response lock.
	if len(result.Evidence) > 0 {
		if err := s.Revalidator.RevalidateStructuredEvidence(ctx, user, result.Evidence); err != nil {
			return StructuredWindow{}, err
		}
	}
	if err := s.recheckAllSelectedPersons(ctx, user, q); err != nil {
		return StructuredWindow{}, err
	}
	return result, nil
}

func (s StructuredWindowStores) recheckSelectedPersons(ctx context.Context, user uuid.UUID, q *StructuredCandidateQuery) error {
	if q == nil {
		return nil
	}
	for _, selection := range []struct {
		id   uuid.UUID
		name string
	}{{q.AuthorID, q.AuthorName}, {q.MentionID, q.MentionName}} {
		if selection.id == uuid.Nil {
			continue
		}
		if s.Persons == nil {
			return ErrStructuredEvidenceUnavailable
		}
		permitted, err := s.Persons.CanSelect(ctx, user, selection.name, selection.id)
		if err != nil {
			return err
		}
		if !permitted {
			return ErrStructuredEvidenceChanged
		}
	}
	return nil
}

func containsUUID(items []uuid.UUID, id uuid.UUID) bool {
	for _, item := range items {
		if item == id {
			return true
		}
	}
	return false
}
