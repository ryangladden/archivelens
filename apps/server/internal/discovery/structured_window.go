package discovery

import "github.com/google/uuid"

// MergeStructuredSources shapes two independently permission-filtered,
// independently bounded SQL windows. It does not rank, prove criterion
// coverage, authorize a document, or perform a final revision check. Reserve
// up to 100 metadata slots (including any preferred-author quota) and 50
// taxonomy-only slots before filling from either source. The caller must
// reload and revalidate every returned document and every selected identity.
func MergeStructuredSources(metadata, taxonomy CandidateSelection[uuid.UUID]) (CandidateSelection[uuid.UUID], error) {
	if len(metadata.Items) > MaxStructuredDocuments || len(taxonomy.Items) > MaxStructuredDocuments {
		return CandidateSelection[uuid.UUID]{}, ErrInvalidCandidate
	}
	for _, source := range [][]uuid.UUID{metadata.Items, taxonomy.Items} {
		sourceSeen := make(map[uuid.UUID]bool, len(source))
		for _, id := range source {
			if id == uuid.Nil || sourceSeen[id] {
				return CandidateSelection[uuid.UUID]{}, ErrInvalidCandidate
			}
			sourceSeen[id] = true
		}
	}
	result := CandidateSelection[uuid.UUID]{Items: []uuid.UUID{}, CandidateLimited: metadata.CandidateLimited || taxonomy.CandidateLimited}
	seen := make(map[uuid.UUID]bool, MaxStructuredDocuments)
	appendUntil := func(items []uuid.UUID, quota int) {
		added := 0
		for _, id := range items {
			if seen[id] {
				continue
			}
			if len(result.Items) == MaxStructuredDocuments || added == quota {
				break
			}
			seen[id] = true
			result.Items = append(result.Items, id)
			added++
		}
	}
	appendUntil(metadata.Items, PreferredAuthorDocumentQuota)
	appendUntil(taxonomy.Items, 50)
	appendUntil(metadata.Items, MaxStructuredDocuments)
	appendUntil(taxonomy.Items, MaxStructuredDocuments)
	// Unique documents across sources can exceed the cap even if neither
	// individual source is truncated.
	for _, source := range [][]uuid.UUID{metadata.Items, taxonomy.Items} {
		for _, id := range source {
			if !seen[id] {
				result.CandidateLimited = true
			}
		}
	}
	return result, nil
}
