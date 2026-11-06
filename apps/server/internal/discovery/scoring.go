package discovery

import (
	"bytes"
	"errors"
	"math"

	"github.com/google/uuid"
)

// Initial deterministic contract, not a calibrated probability or a public
// search implementation. Retrieval must supply only authorized, current
// evidence; this package does not query data or determine permissions.
const ScoreVersion = "discovery-score-v2"
const AdjacentTaxonomyStrength = 0.20 // related evidence, not an exact-theme substitute
const TopicalFloor = 0.25
const MaxResultPageSize = 20
const MaxAdditionalPassages = 4
const MaxSnippetRunes = 400
const MaxStructuredDocuments = 200
const PreferredAuthorDocumentQuota = 100
const MaxSemanticSegments = 600
const PreferredAuthorSegmentQuota = 300
const MaxSemanticDocuments = 200
const MaxSavedDocuments = 200

var ErrInvalidScoreInput = errors.New("invalid Discovery score input")

type ScoreCriterion string

const (
	ScoreContext ScoreCriterion = "context"
	ScoreEmotion ScoreCriterion = "emotion"
	ScoreTheme   ScoreCriterion = "theme"
	ScoreAuthor  ScoreCriterion = "author"
	ScoreMention ScoreCriterion = "mention"
	ScoreType    ScoreCriterion = "type"
	ScoreDate    ScoreCriterion = "date"
)

var scoreWeights = map[ScoreCriterion]float64{
	ScoreContext: 40, ScoreEmotion: 15, ScoreTheme: 15,
	ScoreAuthor: 15, ScoreMention: 10, ScoreType: 5, ScoreDate: 5,
}

type ScoreRequirement struct {
	Criterion ScoreCriterion
	Key       string // normalized label for emotion/theme; empty for other criteria
}

type ScoreEvidence struct {
	ScoreRequirement
	Status   string  // verified, near, unverified, unknown, unavailable, not_matched
	Strength float64 // [0,1]; only near uses a fractional value
}

type ScoreInput struct {
	Requested []ScoreRequirement
	Metadata  []ScoreEvidence
	Passages  [][]ScoreEvidence // one list per coherent passage, never pooled across passages
}

type ScoreComponent struct {
	ScoreRequirement
	Status   string
	Earned   float64
	Possible float64
}

type ScoreOutput struct {
	Percentage       *int
	Components       []ScoreComponent
	BestPassageIndex int // -1 for metadata-only/no eligible passage
	AuthorTier       string
	TopicTier        string
	TopicScore       float64 // best-passage topical fraction, not a probability
}

func topical(kind ScoreCriterion) bool {
	return kind == ScoreContext || kind == ScoreEmotion || kind == ScoreTheme
}

func validEvidence(e ScoreEvidence) bool {
	if math.IsNaN(e.Strength) || math.IsInf(e.Strength, 0) || e.Strength < 0 || e.Strength > 1 {
		return false
	}
	switch e.Status {
	case "verified":
		return e.Strength == 1
	case "near":
		if e.Criterion == ScoreEmotion || e.Criterion == ScoreTheme {
			return e.Strength == AdjacentTaxonomyStrength // related mapping, never exact credit
		}
		if e.Criterion == ScoreDate {
			return e.Strength > 0 && e.Strength <= 0.49
		}
		return e.Strength > 0 && e.Strength < 1
	case "unverified", "unknown", "unavailable", "not_matched":
		return e.Strength == 0
	default:
		return false
	}
}

// DateNearStrength is an initial versioned soft-date curve, not a probability.
// Distance is the nonnegative number of calendar days beyond a strict bound.
func DateNearStrength(days int) (float64, error) {
	if days < 0 {
		return 0, ErrInvalidScoreInput
	}
	return 0.49 / (1 + float64(days)/365), nil
}

// ScoreDocument gives topical credit from exactly one coherent passage.
// Multiple overlapping or disjoint hits never add to a document's score.
// Relationship evidence is part of the author/mention requirement supplied by
// authorized retrieval, not another independently weighted Person component.
func ScoreDocument(input ScoreInput) (ScoreOutput, error) {
	result := ScoreOutput{Components: []ScoreComponent{}, BestPassageIndex: -1, AuthorTier: "not_applicable", TopicTier: "not_applicable"}
	requested := map[ScoreRequirement]bool{}
	counts := map[ScoreCriterion]int{}
	order := []ScoreRequirement{}
	for _, req := range input.Requested {
		if _, ok := scoreWeights[req.Criterion]; !ok ||
			((req.Criterion == ScoreEmotion || req.Criterion == ScoreTheme) != (req.Key != "")) {
			return ScoreOutput{}, ErrInvalidScoreInput
		}
		if !requested[req] {
			requested[req] = true
			order = append(order, req)
			counts[req.Criterion]++
		}
	}
	if len(order) == 0 || (counts[ScoreContext]+counts[ScoreEmotion]+counts[ScoreTheme] == 0 && len(input.Passages) != 0) {
		return ScoreOutput{}, ErrInvalidScoreInput
	}
	selectEvidence := func(items []ScoreEvidence, allowTopical bool) (map[ScoreRequirement]ScoreEvidence, error) {
		selected := map[ScoreRequirement]ScoreEvidence{}
		for _, e := range items {
			if !requested[e.ScoreRequirement] || topical(e.Criterion) != allowTopical || !validEvidence(e) {
				return nil, ErrInvalidScoreInput
			}
			old, found := selected[e.ScoreRequirement]
			if !found || e.Strength > old.Strength {
				selected[e.ScoreRequirement] = e
			}
		}
		return selected, nil
	}
	metadata, err := selectEvidence(input.Metadata, false)
	if err != nil {
		return ScoreOutput{}, err
	}
	var best map[ScoreRequirement]ScoreEvidence
	bestEarned := -1.0
	for index, passage := range input.Passages {
		if len(passage) == 0 {
			return ScoreOutput{}, ErrInvalidScoreInput
		}
		evidence, err := selectEvidence(passage, true)
		if err != nil {
			return ScoreOutput{}, err
		}
		points := 0.0
		for req, item := range evidence {
			points += scoreWeights[req.Criterion] / float64(counts[req.Criterion]) * item.Strength
		}
		if points > bestEarned {
			bestEarned, best, result.BestPassageIndex = points, evidence, index
		}
	}
	possible, earned, topicPossible, topicEarned := 0.0, 0.0, 0.0, 0.0
	for _, req := range order {
		weight := scoreWeights[req.Criterion] / float64(counts[req.Criterion])
		item, found := metadata[req]
		if topical(req.Criterion) {
			item, found = best[req]
			topicPossible += weight
		}
		component := ScoreComponent{ScoreRequirement: req, Status: "unknown", Possible: weight}
		if found {
			component.Status = item.Status
			component.Earned = weight * item.Strength
		}
		if topical(req.Criterion) {
			topicEarned += component.Earned
		}
		possible += weight
		earned += component.Earned
		result.Components = append(result.Components, component)
	}
	if possible > 0 {
		percentage := int(math.Round(100 * earned / possible))
		result.Percentage = &percentage
	}
	if topicPossible > 0 {
		result.TopicScore = topicEarned / topicPossible
		result.TopicTier = "unsupported"
		if result.TopicScore >= TopicalFloor {
			result.TopicTier = "substantive"
		}
	}
	if requested[ScoreRequirement{Criterion: ScoreAuthor}] {
		result.AuthorTier = "ordinary"
		if author, ok := metadata[ScoreRequirement{Criterion: ScoreAuthor}]; ok && author.Status == "verified" &&
			(result.TopicTier == "not_applicable" || result.TopicTier == "substantive") {
			result.AuthorTier = "preferred"
		}
	}
	return result, nil
}

// BetterScore sorts cards within one authorized query/window. Unsupported
// topical author matches cannot outrank substantively topical alternatives.
// Never compare scores from different interpretation/score versions.
func BetterScore(a ScoreOutput, aID uuid.UUID, b ScoreOutput, bID uuid.UUID) bool {
	rank := func(s ScoreOutput) int {
		if s.TopicTier == "not_applicable" {
			if s.AuthorTier == "preferred" {
				return 0
			}
			return 1
		}
		if s.TopicTier == "substantive" {
			if s.AuthorTier == "preferred" {
				return 0
			}
			return 1
		}
		return 2
	}
	if rank(a) != rank(b) {
		return rank(a) < rank(b)
	}
	percent := func(s ScoreOutput) int {
		if s.Percentage == nil {
			return -1
		}
		return *s.Percentage
	}
	if percent(a) != percent(b) {
		return percent(a) > percent(b)
	}
	if a.TopicScore != b.TopicScore {
		return a.TopicScore > b.TopicScore
	}
	return bytes.Compare(aID[:], bID[:]) < 0
}
