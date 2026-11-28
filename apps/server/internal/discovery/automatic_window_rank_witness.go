package discovery

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"

	"github.com/google/uuid"
)

// classifiedRankRow is one complete-run classification row, including
// competitors not selected for a displayed excerpt. It is ephemeral; no row,
// label, score or unsalted content hash belongs in a result-window table.
type classifiedRankRow struct {
	SegmentID        uuid.UUID
	ClassificationID uuid.UUID
	ContentSHA256    string
	BaseEmotions     []string
	SecondaryEmotion string
	Themes           []string
}

type classifiedRankState struct {
	DocumentID          uuid.UUID
	SegmentationRunID   uuid.UUID
	ClassificationRunID uuid.UUID
	SegmentationCount   int
	ClassificationCount int
	EmotionTaxonomy     string
	ThemeTaxonomy       string
	Configuration       string
	Rows                []classifiedRankRow
}

// keyedCompleteRankFingerprint is a canonical, private equality primitive,
// NOT a proof that rows are complete, current, permission-checked or captured
// in the original ranking snapshot. A future caller must establish all of
// those facts in ONE consistent transaction while choosing the original rank,
// enforce a whole-window work bound, then persist only this keyed result.
// Never call it on today's rows to bless an earlier result window.
func keyedCompleteRankFingerprint(key []byte, owner uuid.UUID, planFingerprint [32]byte, state classifiedRankState) ([32]byte, error) {
	var empty [32]byte
	if len(key) < 32 || owner == uuid.Nil || planFingerprint == empty || state.DocumentID == uuid.Nil ||
		state.SegmentationRunID == uuid.Nil || state.ClassificationRunID == uuid.Nil ||
		state.SegmentationCount < 1 || state.SegmentationCount > maxClassifiedWindowRunSegments ||
		state.ClassificationCount != state.SegmentationCount || len(state.Rows) != state.ClassificationCount ||
		state.EmotionTaxonomy != "emotions-v2" || (state.ThemeTaxonomy != "themes-v2" && state.ThemeTaxonomy != "themes-v3") || state.Configuration == "" {
		return empty, ErrStructuredEvidenceChanged
	}
	// The JSON encoding uses only fixed structs, not maps or caller-defined
	// serialization. Sort copied rows and label sets so source SQL row order and
	// JSON array ordering do not create different witnesses for the same rank.
	rows := make([]classifiedRankRow, len(state.Rows))
	copy(rows, state.Rows)
	sort.Slice(rows, func(i, j int) bool { return rows[i].SegmentID.String() < rows[j].SegmentID.String() })
	seenClassification := make(map[uuid.UUID]bool, len(rows))
	for i := range rows {
		r := &rows[i]
		if r.SegmentID == uuid.Nil || r.ClassificationID == uuid.Nil || seenClassification[r.ClassificationID] ||
			i > 0 && rows[i-1].SegmentID == r.SegmentID ||
			len(r.ContentSHA256) != 64 || !lowerHexDigest(r.ContentSHA256) {
			return empty, ErrStructuredEvidenceChanged
		}
		seenClassification[r.ClassificationID] = true
		var ok bool
		r.BaseEmotions, ok = canonicalLabels(r.BaseEmotions)
		if !ok {
			return empty, ErrStructuredEvidenceChanged
		}
		r.Themes, ok = canonicalLabels(r.Themes)
		if !ok {
			return empty, ErrStructuredEvidenceChanged
		}
		// A secondary emotion is a label but may be absent. Preserve it as a
		// distinct field because the scorer treats it as emotion evidence.
		if r.SecondaryEmotion != "" && !validRankLabel(r.SecondaryEmotion) {
			return empty, ErrStructuredEvidenceChanged
		}
	}
	payload, err := json.Marshal(struct {
		Domain string
		Owner  uuid.UUID
		Plan   [32]byte
		State  classifiedRankState
	}{"discovery-classified-complete-rank-v1", owner, planFingerprint, classifiedRankState{
		DocumentID: state.DocumentID, SegmentationRunID: state.SegmentationRunID,
		ClassificationRunID: state.ClassificationRunID, SegmentationCount: state.SegmentationCount,
		ClassificationCount: state.ClassificationCount, EmotionTaxonomy: state.EmotionTaxonomy,
		ThemeTaxonomy: state.ThemeTaxonomy, Configuration: state.Configuration, Rows: rows,
	}})
	if err != nil {
		return empty, ErrStructuredEvidenceChanged
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(payload)
	var result [32]byte
	copy(result[:], mac.Sum(nil))
	return result, nil
}

func lowerHexDigest(s string) bool {
	decoded, err := hex.DecodeString(s)
	if err != nil || len(decoded) != 32 {
		return false
	}
	return hex.EncodeToString(decoded) == s
}

func canonicalLabels(labels []string) ([]string, bool) {
	copyLabels := append([]string{}, labels...)
	sort.Strings(copyLabels)
	for i, label := range copyLabels {
		if !validRankLabel(label) || i > 0 && copyLabels[i-1] == label {
			return nil, false
		}
	}
	return copyLabels, true
}

func validRankLabel(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for _, c := range s {
		if c < 'a' || c > 'z' {
			if c < '0' || c > '9' {
				if c != '_' {
					return false
				}
			}
		}
	}
	return true
}
