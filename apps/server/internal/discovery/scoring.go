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

// A single reviewed query can request 12 emotions, 16 themes and five
// non-label categories. Raw duplicate proposals are bounded separately.
const MaxScoreRequirements = 33
const MaxScorePassages = MaxAdditionalPassages + 1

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
		// A partial Person role or document type is not evidence. Only
		// calibrated semantic context can be near outside dates/taxonomy.
		return e.Criterion == ScoreContext && e.Strength > 0 && e.Strength < 1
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
	if len(input.Requested) > 2*MaxScoreRequirements || len(input.Metadata) > 2*MaxScoreRequirements || len(input.Passages) > MaxScorePassages {
		return ScoreOutput{}, ErrInvalidScoreInput
	}
	for _, passage := range input.Passages {
		if len(passage) > 2*MaxScoreRequirements {
			return ScoreOutput{}, ErrInvalidScoreInput
		}
	}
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
	if len(order) == 0 || len(order) > MaxScoreRequirements || counts[ScoreEmotion] > 12 || counts[ScoreTheme] > 16 ||
		(counts[ScoreContext]+counts[ScoreEmotion]+counts[ScoreTheme] == 0 && len(input.Passages) != 0) {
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

// RoleMatchCounts are distinct currently permitted, confirmed selected People
// whose role actually matched this document. Relationship-only criteria may
// satisfy a role but cannot prove a second distinct Person. Retrieval, not this
// pure helper, must establish these counts after permission rechecks.
type RoleMatchCounts struct {
	Authors  int
	Mentions int
}

// BetterScoreWithRoles applies the reviewed topical-first OR-within-role order.
// Counts affect ties only, never the percentage. It refuses role counts that
// contradict verified role components; it cannot establish authorization.
func BetterScoreWithRoles(a ScoreOutput, aRoles RoleMatchCounts, aID uuid.UUID, b ScoreOutput, bRoles RoleMatchCounts, bID uuid.UUID) (bool, error) {
	if !validRoleMatchCounts(a, aRoles) || !validRoleMatchCounts(b, bRoles) {
		return false, ErrInvalidScoreInput
	}
	return betterScoreWithRoles(a, aRoles, aID, b, bRoles, bID), nil
}

func validRoleMatchCounts(output ScoreOutput, counts RoleMatchCounts) bool {
	if counts.Authors < 0 || counts.Authors > 12 || counts.Mentions < 0 || counts.Mentions > 12 {
		return false
	}
	matched := map[ScoreCriterion]bool{}
	for _, component := range output.Components {
		if component.Criterion == ScoreAuthor || component.Criterion == ScoreMention {
			matched[component.Criterion] = component.Status == "verified"
		}
	}
	return (counts.Authors > 0) == matched[ScoreAuthor] && (counts.Mentions > 0) == matched[ScoreMention]
}

// BetterScore retains the single-role Phase 0 signature for callers that
// have no independently verified distinct-Person counts. It derives only
// whether each role was verified, never guesses additional People.
func BetterScore(a ScoreOutput, aID uuid.UUID, b ScoreOutput, bID uuid.UUID) bool {
	roles := func(s ScoreOutput) RoleMatchCounts {
		out := RoleMatchCounts{}
		for _, component := range s.Components {
			if component.Criterion == ScoreAuthor && component.Status == "verified" {
				out.Authors = 1
			}
			if component.Criterion == ScoreMention && component.Status == "verified" {
				out.Mentions = 1
			}
		}
		return out
	}
	return betterScoreWithRoles(a, roles(a), aID, b, roles(b), bID)
}

func betterScoreWithRoles(a ScoreOutput, aRoles RoleMatchCounts, aID uuid.UUID, b ScoreOutput, bRoles RoleMatchCounts, bID uuid.UUID) bool {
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
	// Topic strength precedes metadata/person coverage within a tier. An
	// unsupported-topic author cannot bypass the substantive-topic tier.
	if a.TopicScore != b.TopicScore {
		return a.TopicScore > b.TopicScore
	}
	both := func(r RoleMatchCounts) bool { return r.Authors > 0 && r.Mentions > 0 }
	if both(aRoles) != both(bRoles) {
		return both(aRoles)
	}
	if percent(a) != percent(b) {
		return percent(a) > percent(b)
	}
	if aRoles.Authors+aRoles.Mentions != bRoles.Authors+bRoles.Mentions {
		return aRoles.Authors+aRoles.Mentions > bRoles.Authors+bRoles.Mentions
	}
	return bytes.Compare(aID[:], bID[:]) < 0
}
