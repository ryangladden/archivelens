package discovery

import (
	"time"

	"github.com/google/uuid"
)

// automaticWindowReferences is a deliberately private in-process handoff.
// The PostgreSQL store persists only bounded IDs, revisions and keyed digests
// derived from it, never its unkeyed metadata intermediates. Neither shape is
// a cursor, permission grant or replacement for a full current-window recheck.
// Never put excerpts, titles, query text, Person names/aliases, page citations,
// presigned URLs or credentials in these refs.
type automaticWindowReferences struct {
	owner               uuid.UUID
	scoreVersion        string
	orderVersion        string
	semanticProvenance  *AutomaticSemanticProvenance // exact successful profile and query-vector digest, never a percentage
	structuredStatus    string
	semanticStatus      string
	candidateLimited    bool
	semanticApproximate bool
	personDependent     bool // author/mentioned ranking needs a later Person authorization check
	taxonomyDependent   bool // requested taxonomy needs a later segment/classification check
	items               []automaticWindowItemRef
}

// classifiedSourceReference is non-text, attempt-independent provenance for
// one selected classified segment. It is NOT a complete taxonomy/page witness.
type classifiedSourceReference struct {
	classificationRunID uuid.UUID
	segmentationRunID   uuid.UUID
	firstSpanID         uuid.UUID
	lastSpanID          uuid.UUID
}

func (r classifiedSourceReference) complete() bool {
	return r.classificationRunID != uuid.Nil && r.segmentationRunID != uuid.Nil && r.firstSpanID != uuid.Nil && r.lastSpanID != uuid.Nil
}

type automaticWindowItemRef struct {
	documentID                uuid.UUID
	documentRevision          time.Time                 // checked documents.updated_at; no text or Person field
	metadataDigest            [32]byte                  // ephemeral unkeyed source; MUST be HMAC'd before storage
	metadataFingerprint       [32]byte                  // keyed fingerprint on lookup, never the source digest
	bestSegmentID             uuid.UUID                 // nil for metadata-only results
	excerptStatus             string                    // checked_classification, checked_ann, metadata_only, ann_excerpt_unavailable
	classifiedSource          classifiedSourceReference // empty unless checked_classification
	classifiedWitness         classifiedExcerptWitness  // ephemeral unkeyed intermediates, NEVER persisted
	classifiedFingerprint     [32]byte                  // keyed excerpt digest from the stored row
	classifiedRankFingerprint [32]byte                  // optional keyed complete-run digest; never a cursor grant by itself
}

func referencesForAutomaticWindow(w AutomaticTopicWindow) (automaticWindowReferences, error) {
	if w.owner == uuid.Nil || len(w.Items) > MaxStructuredDocuments || len(w.DocumentCriteria) != len(w.Items) {
		return automaticWindowReferences{}, ErrStructuredEvidenceChanged
	}
	if (w.SemanticStatus == "ok") != (w.SemanticProvenance != nil) {
		return automaticWindowReferences{}, ErrStructuredEvidenceChanged
	}
	refs := automaticWindowReferences{owner: w.owner, scoreVersion: ScoreVersion, orderVersion: AutomaticOrderVersion,
		structuredStatus: w.StructuredStatus, semanticStatus: w.SemanticStatus,
		candidateLimited: w.StructuredLimited || w.ANNLimited, semanticApproximate: w.SemanticApproximate,
		items: make([]automaticWindowItemRef, 0, len(w.Items))}
	if w.SemanticProvenance != nil {
		profile := *w.SemanticProvenance
		refs.semanticProvenance = &profile
	}
	for _, criterion := range w.EffectiveCriteria {
		if criterion.Kind == "author" || criterion.Kind == "mentioned" {
			refs.personDependent = true
		}
		if criterion.Kind == "emotion" || criterion.Kind == "theme" {
			refs.taxonomyDependent = true
		}
	}
	seen := map[uuid.UUID]bool{}
	for index, item := range w.Items {
		candidate := item.Candidate
		id := candidate.DocumentID
		if id == uuid.Nil || seen[id] || w.DocumentCriteria[index].DocumentID != id || len(w.DocumentCriteria[index].Checks) != len(w.EffectiveCriteria) {
			return automaticWindowReferences{}, ErrStructuredEvidenceChanged
		}
		seen[id] = true
		refs.candidateLimited = refs.candidateLimited || candidate.CandidateLimited // includes per-document passage caps
		for position, check := range w.DocumentCriteria[index].Checks {
			if check.CriterionIndex != position {
				return automaticWindowReferences{}, ErrStructuredEvidenceChanged
			}
		}
		if item.ExcerptStatus != "checked_classification" && item.classifiedSource != (classifiedSourceReference{}) {
			return automaticWindowReferences{}, ErrStructuredEvidenceChanged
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
			if item.ExcerptStatus == "checked_classification" && !item.classifiedSource.complete() {
				return automaticWindowReferences{}, ErrStructuredEvidenceChanged
			}
		default:
			return automaticWindowReferences{}, ErrStructuredEvidenceChanged
		}
		ref := automaticWindowItemRef{documentID: id, documentRevision: candidate.DocumentUpdatedAt, metadataDigest: candidate.metadataDigest,
			bestSegmentID: candidate.BestSegmentID, excerptStatus: item.ExcerptStatus, classifiedSource: item.classifiedSource}
		if item.ExcerptStatus == "checked_classification" {
			var err error
			ref.classifiedWitness, err = excerptWitness(*item.Excerpt)
			if err != nil {
				return automaticWindowReferences{}, err
			}
		}
		refs.items = append(refs.items, ref)
	}
	return refs, nil
}
