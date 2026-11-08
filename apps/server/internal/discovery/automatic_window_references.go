package discovery

import "github.com/google/uuid"

// automaticWindowReferences is a deliberately private ordered reference list.
// It is NOT persisted, a cursor, a permission grant or a replacement for the
// full current-window recheck. Never put excerpts, titles, query text, Person
// names/aliases, page citations, presigned URLs or credentials in these refs.
// A later multi-instance window schema requires an explicit privacy review.
type automaticWindowReferences struct {
	owner        uuid.UUID
	scoreVersion string
	items        []automaticWindowItemRef
}

type automaticWindowItemRef struct {
	documentID    uuid.UUID
	bestSegmentID uuid.UUID // nil for metadata-only results
	excerptStatus string    // checked_classification, checked_ann, metadata_only, ann_excerpt_unavailable
}

func referencesForAutomaticWindow(w AutomaticTopicWindow) (automaticWindowReferences, error) {
	if w.owner == uuid.Nil || len(w.Items) > MaxStructuredDocuments || len(w.DocumentCriteria) != len(w.Items) {
		return automaticWindowReferences{}, ErrStructuredEvidenceChanged
	}
	refs := automaticWindowReferences{owner: w.owner, scoreVersion: ScoreVersion, items: make([]automaticWindowItemRef, 0, len(w.Items))}
	seen := map[uuid.UUID]bool{}
	for index, item := range w.Items {
		candidate := item.Candidate
		id := candidate.DocumentID
		if id == uuid.Nil || seen[id] || w.DocumentCriteria[index].DocumentID != id || len(w.DocumentCriteria[index].Checks) != len(w.EffectiveCriteria) {
			return automaticWindowReferences{}, ErrStructuredEvidenceChanged
		}
		seen[id] = true
		for position, check := range w.DocumentCriteria[index].Checks {
			if check.CriterionIndex != position {
				return automaticWindowReferences{}, ErrStructuredEvidenceChanged
			}
		}
		switch item.ExcerptStatus {
		case "metadata_only":
			if candidate.BestSegmentID != uuid.Nil || item.Excerpt != nil {
				return automaticWindowReferences{}, ErrStructuredEvidenceChanged
			}
		case "ann_excerpt_unavailable":
			if candidate.BestSegmentID == uuid.Nil || item.Excerpt != nil {
				return automaticWindowReferences{}, ErrStructuredEvidenceChanged
			}
		case "checked_classification", "checked_ann":
			if candidate.BestSegmentID == uuid.Nil || item.Excerpt == nil || item.Excerpt.DocumentID != id || item.Excerpt.SegmentID != candidate.BestSegmentID {
				return automaticWindowReferences{}, ErrStructuredEvidenceChanged
			}
		default:
			return automaticWindowReferences{}, ErrStructuredEvidenceChanged
		}
		refs.items = append(refs.items, automaticWindowItemRef{documentID: id, bestSegmentID: candidate.BestSegmentID, excerptStatus: item.ExcerptStatus})
	}
	return refs, nil
}
