package discovery

import (
	"bytes"
	"reflect"
	"sort"
	"time"

	"github.com/google/uuid"
)

// This version identifies the narrow internal checked ordering policy, not
// the separately reviewed but uncalibrated discovery-score-v2 percentages.
const AutomaticOrderVersion = "discovery-internal-order-v1"

// FusedTopicalCandidate is an INTERNAL ordering diagnostic for one checked
// candidate window. It is not a relevance percentage, final author/date rank,
// search result or authorization to disclose document or Person fields.
type FusedTopicalCandidate struct {
	DocumentID           uuid.UUID
	DocumentUpdatedAt    time.Time // current checked document revision, never a ranking input
	metadataDigest       [32]byte  // ephemeral unkeyed snapshot; NEVER persist this value
	BestSegmentID        uuid.UUID // nil on metadata-only candidates
	TopicTier            string    // exact, adjacent, semantic_candidate, unsupported
	TopicReasonCode      string    // Go-owned; never model-provided prose
	ExactCategories      int       // at most emotion + theme from the SAME segment
	AdjacentCategories   int
	ClassificationStatus string  // matched, not_matched, unknown, unavailable, not_checked, not_requested
	TypeStatus           string  // verified, unknown, not_matched, unavailable, not_requested
	DateStatus           string  // verified, near, unknown, not_requested; current stored precision only
	DatePreference       float64 // internal soft-date ordering only, NOT a percentage or calibrated relevance
	StructuredSelected   bool
	ANNSelected          bool
	CandidateLimited     bool                             // a cap/preview is never evidence of nonmatching
	AuthorTier           string                           // preferred only for a checked author plus exact topic or metadata-only query
	AuthorStatus         string                           // verified, unknown, unavailable, not_checked, not_requested
	MentionStatus        string                           // verified, unknown, unavailable, not_checked, not_requested
	MentionCriteria      []StructuredCriterionExplanation // checked positional alternatives; no inferred Person identity
	AuthorMatches        int                              // checked distinct permitted People; ties only, never additive points
	MentionMatches       int
}

// OrderFusedTopicalCandidates orders only what current checked segment
// classifications can establish: verified exact categories before adjacent
// support, then uncalibrated semantic candidates, then unsupported documents.
// Verified author/mention roles are consulted ONLY from the checked structured
// window. Author preference applies after topical strength and only when exact
// topical evidence exists (or the query is metadata-only). Extra permitted
// People break comparable ties, never add points. An independently checked
// requested document type breaks otherwise comparable ties. Calibrated date
// scores, five-year fallback, semantic percentages and final response-time
// authorization are deliberately NOT decided here. Soft-date preference is a
// tie-break among comparable checked candidates;
// it neither filters near dates nor proves eligibility for a five-year fallback.
func OrderFusedTopicalCandidates(q StructuredWindowRequest, w StructuredWindow,
	fused FusedCandidateEvidence, groups []PassageOverlapGroup) ([]FusedTopicalCandidate, error) {
	best, err := SelectFusedBestPassages(q, w, fused, groups)
	if err != nil {
		return nil, err
	}
	roles := map[uuid.UUID]StructuredRolePriority{}
	roleChecks := map[uuid.UUID][]StructuredCriterionExplanation{}
	var requestedDate *DateIntent
	if q.Metadata != nil {
		requestedDate = q.Metadata.Date
	}
	if q.Taxonomy != nil {
		if q.Metadata != nil && !reflect.DeepEqual(requestedDate, q.Taxonomy.Date) {
			return nil, ErrInvalidCandidate
		}
		if requestedDate == nil {
			requestedDate = q.Taxonomy.Date
		}
	}
	if q.Metadata != nil {
		explained, err := ExplainStructuredWindow(q, w)
		if err != nil {
			return nil, err
		}
		checked, err := PrioritizeStructuredRoleEvidence(q, w, explained)
		if err != nil {
			return nil, err
		}
		for _, item := range checked {
			roles[item.DocumentID] = item
		}
		for _, doc := range explained.Documents {
			for _, criterion := range doc.Criteria {
				if criterion.Criterion == ScoreMention {
					roleChecks[doc.DocumentID] = append(roleChecks[doc.DocumentID], criterion)
				}
			}
		}
	}
	requestedAuthor, requestedMention := len(q.AuthorAlternatives) > 0, len(q.MentionAlternatives) > 0
	metadataOnly := q.Taxonomy == nil && q.UnservedSemantic == ""
	for _, candidate := range fused.Candidates.Documents {
		if candidate.ANN {
			metadataOnly = false
		}
	}
	if q.Metadata != nil {
		for _, criterion := range requestedMetadataCriteria(q.Metadata) {
			if criterion == ScoreAuthor {
				requestedAuthor = true
			}
			if criterion == ScoreMention {
				requestedMention = true
			}
		}
	}
	statuses := map[uuid.UUID]string{}
	if q.Taxonomy != nil && !w.ClassificationUnavailable {
		for _, item := range w.Classification {
			if item.DocumentID == uuid.Nil || statuses[item.DocumentID] != "" {
				return nil, ErrStructuredEvidenceChanged
			}
			statuses[item.DocumentID] = item.Status
		}
	}
	previewLimited := map[uuid.UUID]bool{}
	for _, doc := range w.Passages {
		previewLimited[doc.DocumentID] = doc.Limited
	}
	out := make([]FusedTopicalCandidate, 0, len(best))
	for index, selected := range best {
		if index >= len(fused.Documents) || index >= len(fused.Candidates.Documents) || fused.Documents[index].DocumentID != selected.DocumentID {
			return nil, ErrStructuredEvidenceChanged
		}
		candidate := fused.Candidates.Documents[index]
		if !candidate.Structured && !candidate.ANN || candidate.ANN && len(candidate.ANNReferences) == 0 ||
			!candidate.ANN && len(candidate.ANNReferences) != 0 {
			return nil, ErrStructuredEvidenceChanged
		}
		item := FusedTopicalCandidate{DocumentID: selected.DocumentID, DocumentUpdatedAt: fused.Documents[index].UpdatedAt, metadataDigest: metadataSnapshotDigest(fused.Documents[index]), BestSegmentID: selected.SegmentID,
			AuthorTier: "not_applicable", AuthorStatus: "not_requested", MentionStatus: "not_requested", TypeStatus: "not_requested", DateStatus: "not_requested",
			TopicTier: selected.TopicTier, ExactCategories: selected.ExactCategories, AdjacentCategories: selected.AdjacentCategories,
			StructuredSelected: candidate.Structured, ANNSelected: candidate.ANN,
			CandidateLimited: fused.Candidates.Limited || fused.Candidates.StructuredLimited || fused.Candidates.ANNLimited || w.CandidateLimited || candidate.ANNPassagesLimited || previewLimited[selected.DocumentID]}
		switch selected.TopicTier {
		case "exact":
			item.TopicReasonCode = "single_segment_exact_classification"
		case "adjacent":
			item.TopicReasonCode = "single_segment_adjacent_classification"
		case "semantic_candidate":
			item.TopicReasonCode = "uncalibrated_semantic_candidate"
		default:
			item.TopicReasonCode = "no_verified_topical_passage"
		}
		switch {
		case q.Taxonomy == nil:
			item.ClassificationStatus = "not_requested"
		case w.ClassificationUnavailable:
			item.ClassificationStatus = "unavailable"
		case statuses[selected.DocumentID] != "":
			item.ClassificationStatus = statuses[selected.DocumentID]
		default:
			item.ClassificationStatus = "not_checked" // outside bounded structured window, NOT a nonmatch
		}
		if checked, ok := roles[selected.DocumentID]; ok {
			item.AuthorMatches, item.MentionMatches = checked.AuthorMatches, checked.MentionMatches
		}
		roleStatus := func(requested bool, matches int) string {
			switch {
			case !requested:
				return "not_requested"
			case w.MetadataUnavailable:
				return "unavailable"
			case roles[selected.DocumentID].DocumentID == uuid.Nil:
				return "not_checked"
			case matches > 0:
				return "verified"
			default:
				return "unknown"
			}
		}
		if q.Metadata != nil && len(q.Metadata.selectedDocumentTypes()) > 0 {
			item.TypeStatus = "unavailable"
			if !w.MetadataUnavailable {
				typeQ := StructuredCandidateQuery{}
				types := q.Metadata.selectedDocumentTypes()
				if len(types) == 1 {
					typeQ.DocumentType = types[0]
				} else {
					typeQ.DocumentTypes = append([]string(nil), types...)
				}
				checks, err := EvaluateStructuredMetadata(fused.Documents[index], &typeQ, nil)
				if err != nil {
					return nil, err
				}
				if len(checks) != 1 || checks[0].Criterion != ScoreType {
					return nil, ErrStructuredEvidenceChanged
				}
				item.TypeStatus = checks[0].Status
			}
		}
		if requestedDate != nil {
			doc := fused.Documents[index]
			if doc.DocumentID != selected.DocumentID {
				return nil, ErrStructuredEvidenceChanged
			}
			match, err := EvaluateStoredDateWithPrecision(requestedDate, doc.DocumentDate, doc.DatePrecision)
			if err != nil || !match.Eligible {
				return nil, ErrStructuredEvidenceChanged
			}
			item.DateStatus = match.Status
			if !requestedDate.Hard {
				item.DatePreference = match.Strength
			}
		}
		item.AuthorStatus = roleStatus(requestedAuthor, item.AuthorMatches)
		item.MentionStatus = roleStatus(requestedMention, item.MentionMatches)
		if requestedMention {
			count := 1 + len(q.MentionAlternatives)
			if _, ok := roles[selected.DocumentID]; ok {
				checks := roleChecks[selected.DocumentID]
				if len(checks) != count {
					return nil, ErrStructuredEvidenceChanged
				}
				for position, check := range checks {
					if check.SelectionIndex != position {
						return nil, ErrStructuredEvidenceChanged
					}
				}
				item.MentionCriteria = append([]StructuredCriterionExplanation(nil), checks...)
			} else {
				status, reason := "not_checked", "outside_bounded_structured_window"
				if w.MetadataUnavailable {
					status, reason = "unavailable", "metadata_source_unavailable"
				}
				for position := 0; position < count; position++ {
					item.MentionCriteria = append(item.MentionCriteria, StructuredCriterionExplanation{
						Criterion: ScoreMention, SelectionIndex: position, Status: status, ReasonCode: reason})
				}
			}
		}
		if requestedAuthor {
			item.AuthorTier = "ordinary"
			if item.AuthorStatus == "verified" &&
				(item.TopicTier == "exact" || metadataOnly) {
				item.AuthorTier = "preferred"
			}
		}
		out = append(out, item)
	}
	tier := func(s string) int {
		switch s {
		case "exact":
			return 3
		case "adjacent":
			return 2
		case "semantic_candidate":
			return 1
		}
		return 0
	}
	// A deterministic document-ID tie-break avoids source-order changes on
	// equal checked candidates. This is not a cursor or a recall guarantee.
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if tier(a.TopicTier) != tier(b.TopicTier) {
			return tier(a.TopicTier) > tier(b.TopicTier)
		}
		if a.ExactCategories != b.ExactCategories {
			return a.ExactCategories > b.ExactCategories
		}
		if a.AdjacentCategories != b.AdjacentCategories {
			return a.AdjacentCategories > b.AdjacentCategories
		}
		if a.AuthorTier != b.AuthorTier {
			return a.AuthorTier == "preferred"
		}
		if (a.TypeStatus == "verified") != (b.TypeStatus == "verified") {
			return a.TypeStatus == "verified"
		}
		both := func(item FusedTopicalCandidate) bool { return item.AuthorMatches > 0 && item.MentionMatches > 0 }
		if both(a) != both(b) {
			return both(a)
		}
		any := func(item FusedTopicalCandidate) bool { return item.AuthorMatches > 0 || item.MentionMatches > 0 }
		if any(a) != any(b) {
			return any(a)
		}
		dateTier := func(status string) int {
			switch status {
			case "verified":
				return 3
			case "near":
				return 2
			case "unknown":
				return 1
			}
			return 0
		}
		if requestedDate != nil && !requestedDate.Hard {
			if dateTier(a.DateStatus) != dateTier(b.DateStatus) {
				return dateTier(a.DateStatus) > dateTier(b.DateStatus)
			}
			if a.DateStatus == "near" && a.DatePreference != b.DatePreference {
				return a.DatePreference > b.DatePreference
			}
		}
		if a.AuthorMatches+a.MentionMatches != b.AuthorMatches+b.MentionMatches {
			return a.AuthorMatches+a.MentionMatches > b.AuthorMatches+b.MentionMatches
		}
		return bytes.Compare(a.DocumentID[:], b.DocumentID[:]) < 0
	})
	return out, nil
}
