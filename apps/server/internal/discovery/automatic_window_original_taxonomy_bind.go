package discovery

import "github.com/google/uuid"

// originalCheckedTaxonomyItem is in-process only. The keyed rank witness must
// not be silently dropped by the older generic, shape-only window store.
type originalCheckedTaxonomyItem struct {
	ref             automaticWindowItemRef
	rankFingerprint [32]byte
	supports        []taxonomyCursorCriterion // in-memory current winner only
}

// bindOriginalTaxonomyEvidence checks alignment of metadata, selected source
// and excerpt with the already ranked order. Its caller MUST load all three
// in the SAME original-ranking transaction. This pure binder does not verify
// database authorization or persist a window, and is not a page grant.
func bindOriginalTaxonomyEvidence(owner uuid.UUID, ranks []originalTaxonomyRank, docs []StructuredEvidence,
	sources []ClassifiedSegment, excerpts []StructuredPassageText) ([]originalCheckedTaxonomyItem, error) {
	if owner == uuid.Nil || len(ranks) == 0 || len(ranks) > MaxStructuredDocuments ||
		len(ranks) != len(docs) || len(ranks) != len(sources) || len(ranks) != len(excerpts) {
		return nil, ErrStructuredEvidenceChanged
	}
	out := make([]originalCheckedTaxonomyItem, 0, len(ranks))
	seen := make(map[uuid.UUID]bool, len(ranks))
	for index, ranked := range ranks {
		doc, source, excerpt := docs[index], sources[index], excerpts[index]
		if ranked.documentID == uuid.Nil || seen[ranked.documentID] || ranked.selectedSegmentID == uuid.Nil ||
			ranked.classificationRunID == uuid.Nil || ranked.segmentationRunID == uuid.Nil || ranked.fingerprint == ([32]byte{}) ||
			ranked.exactCategories < 0 || ranked.adjacentCategories < 0 ||
			ranked.exactCategories+ranked.adjacentCategories < 1 || ranked.exactCategories+ranked.adjacentCategories > 2 ||
			doc.DocumentID != ranked.documentID || doc.Title == "" || doc.UpdatedAt.IsZero() ||
			source.DocumentID != ranked.documentID || source.SegmentID != ranked.selectedSegmentID ||
			source.ClassificationRunID != ranked.classificationRunID || source.SegmentationRunID != ranked.segmentationRunID ||
			source.FirstSpanID == uuid.Nil || source.LastSpanID == uuid.Nil ||
			excerpt.DocumentID != ranked.documentID || excerpt.SegmentID != ranked.selectedSegmentID {
			return nil, ErrStructuredEvidenceChanged
		}
		seen[ranked.documentID] = true
		if index > 0 {
			previous := ranks[index-1]
			if (previous.exactCategories > 0) != (ranked.exactCategories > 0) && ranked.exactCategories > 0 ||
				previous.exactCategories < ranked.exactCategories ||
				previous.exactCategories == ranked.exactCategories && previous.adjacentCategories < ranked.adjacentCategories ||
				previous.exactCategories == ranked.exactCategories && previous.adjacentCategories == ranked.adjacentCategories &&
					previous.documentID.String() >= ranked.documentID.String() {
				return nil, ErrStructuredEvidenceChanged
			}
		}
		witness, err := excerptWitness(excerpt)
		if err != nil {
			return nil, err
		}
		out = append(out, originalCheckedTaxonomyItem{ref: automaticWindowItemRef{
			documentID: doc.DocumentID, documentRevision: doc.UpdatedAt, metadataDigest: metadataSnapshotDigest(doc),
			bestSegmentID: ranked.selectedSegmentID, excerptStatus: "checked_classification",
			classifiedSource: classifiedSourceReference{classificationRunID: source.ClassificationRunID,
				segmentationRunID: source.SegmentationRunID, firstSpanID: source.FirstSpanID, lastSpanID: source.LastSpanID},
			classifiedWitness: witness,
		}, rankFingerprint: ranked.fingerprint, supports: ranked.supports})
	}
	return out, nil
}
