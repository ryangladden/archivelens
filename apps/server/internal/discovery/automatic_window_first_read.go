package discovery

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// automaticCreatedMetadataWindow is a PRIVATE handoff, not a response. Its
// references are IDs and keyed fingerprints only. Before any future HTTP use,
// display metadata must be fetched inside the authorization read transaction
// and policy for the first page's response-write boundary must be reviewed.
type automaticCreatedMetadataWindow struct {
	first      automaticCurrentDocumentSlice
	nextTicket string
}

// createCheckedMetadataWindow checks the WHOLE bounded order in the SAME
// transaction that stores it. If permission/metadata changed since ranking,
// insertion and any eviction roll back together. Other evidence-dependent
// shapes are refused. The single permission/metadata SELECT provides the
// read-committed statement snapshot; no other evidence reads follow it.
func (s PostgresAutomaticWindows) createCheckedMetadataWindow(ctx context.Context, refs automaticWindowReferences, plan AutomaticCriteriaPlan, pageSize int) (automaticCreatedMetadataWindow, error) {
	// A valid metadata-only document read cannot make an unsupported clause
	// disappear. Keep partial-choice handling out of this narrow path.
	if plan.ScopeLimited || len(plan.Unserved) > 0 || len(plan.People) > 0 || len(plan.Emotions) > 0 || len(plan.Themes) > 0 || plan.SemanticQuery != "" ||
		refs.personDependent || refs.taxonomyDependent || refs.semanticStatus != "not_requested" {
		return automaticCreatedMetadataWindow{}, ErrAutomaticCriteriaUnserved
	}
	var checked automaticCurrentDocumentSlice
	ticket, err := s.create(ctx, refs, plan, pageSize, func(ctx context.Context, tx pgx.Tx) error {
		current := automaticStoredWindow{owner: refs.owner, pageSize: len(refs.items), items: make([]automaticWindowItemRef, len(refs.items)),
			structuredStatus: refs.structuredStatus, semanticStatus: refs.semanticStatus,
			candidateLimited: refs.candidateLimited, semanticApproximate: refs.semanticApproximate,
			personDependent: refs.personDependent, taxonomyDependent: refs.taxonomyDependent}
		for i, ref := range refs.items {
			fingerprint, err := keyedMetadataFingerprint(s.FingerprintKey, ref.metadataDigest)
			if err != nil {
				return err
			}
			ref.metadataDigest = [32]byte{} // never expose the enumerable in-process digest
			ref.metadataFingerprint = fingerprint
			current.items[i] = ref
		}
		var err error
		checked, err = checkCurrentDocumentSliceTx(ctx, tx, current, s.FingerprintKey)
		if err == nil && len(checked.refs) != len(refs.items) {
			return ErrStructuredEvidenceChanged
		}
		return err
	})
	if err != nil {
		return automaticCreatedMetadataWindow{}, err
	}
	end := pageSize
	if end > len(checked.refs) {
		end = len(checked.refs)
	}
	checked.refs = checked.refs[:end]
	checked.end = end
	return automaticCreatedMetadataWindow{first: checked, nextTicket: ticket}, nil
}
