package discovery

import "github.com/google/uuid"

// checkClassifiedPassages attaches a capped preview only when a full current
// run independently verifies at least one requested label. A label missing
// from the preview is NEVER converted into a nonmatch; per-label completeness
// comes from checkClassificationCriteria, not this preview.
func checkClassifiedPassages(criteria []ClassificationCriterionStatus, documents []ClassificationStatus, read []ClassifiedDocumentEvidence) ([]ClassifiedDocumentEvidence, error) {
	statuses := make(map[uuid.UUID]string, len(documents))
	for _, item := range documents {
		statuses[item.DocumentID] = item.Status
	}
	runs := make(map[uuid.UUID][2]uuid.UUID, len(documents))
	matchedLabels := make(map[classificationCriterionKey]bool)
	for _, item := range criteria {
		if item.Status == "matched" {
			runs[item.DocumentID] = [2]uuid.UUID{item.ClassificationRunID, item.SegmentationRunID}
			matchedLabels[classificationCriterionKey{item.DocumentID, item.Criterion, item.Label}] = true
		}
	}
	result := []ClassifiedDocumentEvidence{}
	seenDocuments := make(map[uuid.UUID]bool, len(read))
	for _, doc := range read {
		if seenDocuments[doc.DocumentID] {
			return nil, ErrStructuredEvidenceChanged
		}
		seenDocuments[doc.DocumentID] = true
		// The standalone excerpt reader can see a partial run even when
		// coverage is unknown. Never disclose that as verified evidence.
		status, expected := statuses[doc.DocumentID]
		if !expected {
			return nil, ErrStructuredEvidenceChanged
		}
		if status != "matched" {
			continue
		}
		if len(doc.Segments) == 0 || len(doc.Segments) > maxClassifiedSegmentsPerDocument {
			return nil, ErrStructuredEvidenceChanged
		}
		seenSegments := map[uuid.UUID]bool{}
		for _, segment := range doc.Segments {
			if segment.DocumentID != doc.DocumentID || segment.SegmentID == uuid.Nil || seenSegments[segment.SegmentID] ||
				segment.ClassificationRunID != runs[doc.DocumentID][0] || segment.SegmentationRunID != runs[doc.DocumentID][1] ||
				segment.FirstSpanID == uuid.Nil || segment.LastSpanID == uuid.Nil ||
				len(segment.Emotions)+len(segment.Themes) == 0 {
				return nil, ErrStructuredEvidenceChanged
			}
			seenSegments[segment.SegmentID] = true
			for _, label := range segment.Emotions {
				if !matchedLabels[classificationCriterionKey{doc.DocumentID, ScoreEmotion, label}] {
					return nil, ErrStructuredEvidenceChanged
				}
			}
			for _, label := range segment.Themes {
				if !matchedLabels[classificationCriterionKey{doc.DocumentID, ScoreTheme, label}] {
					return nil, ErrStructuredEvidenceChanged
				}
			}
		}
		result = append(result, doc)
	}
	for _, item := range documents {
		if item.Status == "matched" && !seenDocuments[item.DocumentID] {
			return nil, ErrStructuredEvidenceChanged
		}
	}
	return result, nil
}
