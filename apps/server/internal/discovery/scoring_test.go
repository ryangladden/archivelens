package discovery

import (
	"errors"
	"fmt"
	"math"
	"testing"

	"github.com/google/uuid"
)

func req(kind ScoreCriterion, key string) ScoreRequirement {
	return ScoreRequirement{Criterion: kind, Key: key}
}
func evidence(kind ScoreCriterion, key, status string, strength float64) ScoreEvidence {
	return ScoreEvidence{ScoreRequirement: req(kind, key), Status: status, Strength: strength}
}

func TestScoreUsesOneBestPassageNotHitCountOrScatteredEvidence(t *testing.T) {
	input := ScoreInput{
		Requested: []ScoreRequirement{req(ScoreContext, ""), req(ScoreEmotion, "angry")},
		Passages: [][]ScoreEvidence{
			{evidence(ScoreContext, "", "near", 0.8)},
			{evidence(ScoreEmotion, "angry", "verified", 1)},
		},
	}
	got, err := ScoreDocument(input)
	if err != nil || got.Percentage == nil || *got.Percentage != 58 || got.BestPassageIndex != 0 {
		t.Fatalf("scattered evidence was summed: %#v %v", got, err)
	}
	input.Passages = append(input.Passages, input.Passages[0], input.Passages[0])
	duplicate, err := ScoreDocument(input)
	if err != nil || *duplicate.Percentage != *got.Percentage || duplicate.BestPassageIndex != 0 {
		t.Fatal("additional matching passages boosted document score")
	}
}

func TestScoreNormalizesCriteriaAndDoesNotMultiplySynonyms(t *testing.T) {
	input := ScoreInput{
		Requested: []ScoreRequirement{req(ScoreEmotion, "angry"), req(ScoreEmotion, "angry"), req(ScoreEmotion, "sad")},
		Passages:  [][]ScoreEvidence{{evidence(ScoreEmotion, "angry", "verified", 1), evidence(ScoreEmotion, "angry", "verified", 1)}},
	}
	got, err := ScoreDocument(input)
	if err != nil || got.Percentage == nil || *got.Percentage != 50 || len(got.Components) != 2 {
		t.Fatalf("repeated label increased category weight: %#v %v", got, err)
	}
}

func TestScoreAuthorPriorityNeedsTopicButNotForMetadataOnly(t *testing.T) {
	meta := ScoreInput{Requested: []ScoreRequirement{req(ScoreAuthor, "")},
		Metadata: []ScoreEvidence{evidence(ScoreAuthor, "", "verified", 1)}}
	got, err := ScoreDocument(meta)
	if err != nil || got.Percentage == nil || *got.Percentage != 100 || got.BestPassageIndex != -1 ||
		got.AuthorTier != "preferred" || got.TopicTier != "not_applicable" {
		t.Fatalf("metadata-only card fabricated topical evidence: %#v %v", got, err)
	}
	meta.Requested = append(meta.Requested, req(ScoreContext, ""))
	meta.Passages = [][]ScoreEvidence{{evidence(ScoreContext, "", "near", 0.1)}}
	got, err = ScoreDocument(meta)
	if err != nil || got.AuthorTier != "ordinary" || got.TopicTier != "unsupported" {
		t.Fatalf("irrelevant author received priority: %#v %v", got, err)
	}
	meta.Passages[0][0].Strength = 0.5
	got, err = ScoreDocument(meta)
	if err != nil || got.AuthorTier != "preferred" || got.TopicTier != "substantive" {
		t.Fatalf("substantive author lost priority: %#v %v", got, err)
	}
}

func TestScoreUnavailableStaysInDenominatorAndNearIsNotVerified(t *testing.T) {
	input := ScoreInput{Requested: []ScoreRequirement{req(ScoreContext, ""), req(ScoreDate, "")},
		Metadata: []ScoreEvidence{evidence(ScoreDate, "", "near", 0.4)},
		Passages: [][]ScoreEvidence{{evidence(ScoreContext, "", "unavailable", 0)}},
	}
	got, err := ScoreDocument(input)
	if err != nil || got.Percentage == nil || *got.Percentage != 4 || got.Components[0].Status != "unavailable" ||
		got.Components[1].Status != "near" || got.Components[1].Earned != 2 {
		t.Fatalf("unavailable evidence inflated score: %#v %v", got, err)
	}
}

func TestAdjacentThemeIsVisibleButCannotPassTopicalFloorAlone(t *testing.T) {
	input := ScoreInput{Requested: []ScoreRequirement{req(ScoreTheme, "political_civic_life")},
		Passages: [][]ScoreEvidence{{evidence(ScoreTheme, "political_civic_life", "near", AdjacentTaxonomyStrength)}}}
	related, err := ScoreDocument(input)
	if err != nil || related.Percentage == nil || *related.Percentage != 20 || related.TopicTier != "unsupported" ||
		related.Components[0].Status != "near" {
		t.Fatal("adjacent-only theme received exact-tier credit", err)
	}
	input.Passages[0][0] = evidence(ScoreTheme, "political_civic_life", "verified", 1)
	exact, err := ScoreDocument(input)
	if err != nil || exact.Percentage == nil || *exact.Percentage != 100 ||
		!BetterScore(exact, uuid.New(), related, uuid.New()) {
		t.Fatal("expressed theme did not outrank adjacent-only evidence", err)
	}
}

func TestScoreRejectsUnboundedOrUnsupportedEvidence(t *testing.T) {
	base := ScoreInput{Requested: []ScoreRequirement{req(ScoreDate, "")}}
	tooManyRaw := make([]ScoreRequirement, 2*MaxScoreRequirements+1)
	for i := range tooManyRaw {
		tooManyRaw[i] = req(ScoreDate, "")
	}
	tooManyLabels := make([]ScoreRequirement, 13)
	for i := range tooManyLabels {
		tooManyLabels[i] = req(ScoreEmotion, fmt.Sprintf("label%d", i))
	}
	tooManyPassages := make([][]ScoreEvidence, MaxScorePassages+1)
	for i := range tooManyPassages {
		tooManyPassages[i] = []ScoreEvidence{evidence(ScoreContext, "", "near", 0.5)}
	}
	for _, bad := range []ScoreInput{
		{},
		{Requested: []ScoreRequirement{req("unsupported", "")}},
		{Requested: []ScoreRequirement{req(ScoreAuthor, "not-a-label")}},
		{Requested: []ScoreRequirement{req(ScoreContext, "duplicate-context")}},
		{Requested: []ScoreRequirement{req(ScoreEmotion, "")}},
		{Requested: base.Requested, Passages: [][]ScoreEvidence{{evidence(ScoreContext, "", "near", 0.2)}}},
		{Requested: base.Requested, Metadata: []ScoreEvidence{evidence(ScoreDate, "", "near", math.NaN())}},
		{Requested: base.Requested, Metadata: []ScoreEvidence{evidence(ScoreDate, "", "verified", 0.5)}},
		{Requested: base.Requested, Metadata: []ScoreEvidence{evidence(ScoreDate, "", "unknown", 1)}},
		{Requested: base.Requested, Metadata: []ScoreEvidence{evidence(ScoreDate, "", "near", 0.9)}},
		{Requested: base.Requested, Passages: [][]ScoreEvidence{{evidence(ScoreDate, "", "verified", 1)}}},
		{Requested: []ScoreRequirement{req(ScoreAuthor, "")}, Metadata: []ScoreEvidence{evidence(ScoreAuthor, "", "near", 0.9)}},
		{Requested: []ScoreRequirement{req(ScoreMention, "")}, Metadata: []ScoreEvidence{evidence(ScoreMention, "", "near", 0.5)}},
		{Requested: []ScoreRequirement{req(ScoreType, "")}, Metadata: []ScoreEvidence{evidence(ScoreType, "", "near", 0.8)}},
		{Requested: []ScoreRequirement{req(ScoreContext, "")}, Passages: [][]ScoreEvidence{{}}},
		{Requested: tooManyRaw},
		{Requested: tooManyLabels},
		{Requested: []ScoreRequirement{req(ScoreContext, "")}, Passages: tooManyPassages},
	} {
		if _, err := ScoreDocument(bad); !errors.Is(err, ErrInvalidScoreInput) {
			t.Fatalf("invalid evidence accepted: %#v", bad)
		}
	}
}

func TestScoreOrderingPrefersSupportedAuthorThenStrongAlternative(t *testing.T) {
	author := ScoreInput{Requested: []ScoreRequirement{req(ScoreAuthor, ""), req(ScoreContext, "")},
		Metadata: []ScoreEvidence{evidence(ScoreAuthor, "", "verified", 1)},
		Passages: [][]ScoreEvidence{{evidence(ScoreContext, "", "near", 0.1)}}}
	weak, err := ScoreDocument(author)
	if err != nil {
		t.Fatal(err)
	}
	alternative := author
	alternative.Metadata = nil
	alternative.Passages = [][]ScoreEvidence{{evidence(ScoreContext, "", "near", 0.85)}}
	strong, err := ScoreDocument(alternative)
	if err != nil || !BetterScore(strong, uuid.Nil, weak, uuid.Max) {
		t.Fatal("irrelevant author outranked substantive alternative", err)
	}
	author.Passages[0][0].Strength = 0.5
	preferred, err := ScoreDocument(author)
	if err != nil || !BetterScore(preferred, uuid.Max, strong, uuid.Nil) {
		t.Fatal("substantive preferred author did not lead", err)
	}
	if !BetterScore(strong, uuid.Nil, strong, uuid.Max) || BetterScore(strong, uuid.Max, strong, uuid.Nil) {
		t.Fatal("document UUID did not break exact ties deterministically")
	}
}

func TestPhase0MultipleRoleAlternativesAreOneORComponentNotPoints(t *testing.T) {
	input := ScoreInput{Requested: []ScoreRequirement{req(ScoreAuthor, ""), req(ScoreMention, "")},
		Metadata: []ScoreEvidence{evidence(ScoreAuthor, "", "unknown", 0), evidence(ScoreAuthor, "", "verified", 1),
			evidence(ScoreAuthor, "", "verified", 1), evidence(ScoreMention, "", "unknown", 0), evidence(ScoreMention, "", "verified", 1)}}
	one, err := ScoreDocument(input)
	if err != nil || one.Percentage == nil || *one.Percentage != 100 || len(one.Components) != 2 {
		t.Fatal("author/mention alternatives were scored as separate Person criteria", one, err)
	}
	input.Metadata = append(input.Metadata, evidence(ScoreAuthor, "", "verified", 1), evidence(ScoreMention, "", "verified", 1))
	many, err := ScoreDocument(input)
	if err != nil || many.Percentage == nil || *many.Percentage != *one.Percentage {
		t.Fatal("extra role associations boosted numeric score", many, err)
	}
}

func TestPhase0OrderingIsTopicalFirstThenBothRolesThenScoreThenDistinctPeople(t *testing.T) {
	contextQuery := ScoreInput{Requested: []ScoreRequirement{req(ScoreAuthor, ""), req(ScoreMention, ""), req(ScoreContext, "")},
		Metadata: []ScoreEvidence{evidence(ScoreAuthor, "", "verified", 1)}, Passages: [][]ScoreEvidence{{evidence(ScoreContext, "", "near", 0.75)}}}
	higherTopic, err := ScoreDocument(contextQuery)
	if err != nil {
		t.Fatal(err)
	}
	contextQuery.Metadata = append(contextQuery.Metadata, evidence(ScoreMention, "", "verified", 1))
	contextQuery.Passages[0][0].Strength = 0.55
	lowerTopic, err := ScoreDocument(contextQuery)
	if err != nil || *higherTopic.Percentage >= *lowerTopic.Percentage || !BetterScore(higherTopic, uuid.Max, lowerTopic, uuid.Nil) {
		t.Fatal("higher metadata score or both-role count displaced stronger coherent topic", err)
	}
	base := ScoreInput{Requested: []ScoreRequirement{req(ScoreAuthor, ""), req(ScoreMention, ""), req(ScoreEmotion, "sad")},
		Metadata: []ScoreEvidence{evidence(ScoreAuthor, "", "verified", 1)},
		Passages: [][]ScoreEvidence{{evidence(ScoreEmotion, "sad", "verified", 1)}}}
	strong, err := ScoreDocument(base)
	if err != nil {
		t.Fatal(err)
	}
	base.Metadata = append(base.Metadata, evidence(ScoreMention, "", "verified", 1))
	base.Passages[0][0] = evidence(ScoreEmotion, "sad", "near", AdjacentTaxonomyStrength)
	weak, err := ScoreDocument(base)
	if err != nil {
		t.Fatal(err)
	}
	// Same substantive tier requires distinct intensity; a weaker label
	// (near only) falls below the floor even if both People are verified.
	if !BetterScore(strong, uuid.Max, weak, uuid.Nil) {
		t.Fatal("extra People overrode verified topical evidence")
	}
	base.Passages[0][0] = evidence(ScoreEmotion, "sad", "verified", 1)
	both, err := ScoreDocument(base)
	if err != nil {
		t.Fatal(err)
	}
	if !BetterScore(both, uuid.Max, strong, uuid.Nil) {
		t.Fatal("both verified roles did not lead among equally topical documents")
	}
	many, err := BetterScoreWithRoles(both, RoleMatchCounts{Authors: 2, Mentions: 2}, uuid.Max, both, RoleMatchCounts{Authors: 1, Mentions: 1}, uuid.Nil)
	if err != nil || !many {
		t.Fatal("extra distinct permitted People did not break an exact score tie", err)
	}
	if _, err := BetterScoreWithRoles(strong, RoleMatchCounts{Authors: 2, Mentions: 1}, uuid.Nil, both, RoleMatchCounts{Authors: 1, Mentions: 1}, uuid.Max); !errors.Is(err, ErrInvalidScoreInput) {
		t.Fatal("an unverified mentioned Person manufactured coverage", err)
	}
	if _, err := BetterScoreWithRoles(both, RoleMatchCounts{Authors: 13, Mentions: 1}, uuid.Nil, both, RoleMatchCounts{Authors: 1, Mentions: 1}, uuid.Max); !errors.Is(err, ErrInvalidScoreInput) {
		t.Fatal("unbounded Person count was accepted", err)
	}
	base.Passages[0][0] = evidence(ScoreEmotion, "sad", "near", 0.5) // invalid adjacent strength
	if _, err := ScoreDocument(base); !errors.Is(err, ErrInvalidScoreInput) {
		t.Fatal("unreviewed adjacent strength was accepted", err)
	}
}

func TestScoreV2BudgetsRemainBoundedAndPartitioned(t *testing.T) {
	if ScoreVersion != "discovery-score-v2" || AdjacentTaxonomyStrength != 0.20 || TopicalFloor != 0.25 ||
		MaxResultPageSize != 20 || MaxAdditionalPassages != 4 || MaxSnippetRunes != 400 ||
		MaxStructuredDocuments != 200 || PreferredAuthorDocumentQuota != 100 ||
		MaxSemanticSegments != 600 || PreferredAuthorSegmentQuota != 300 ||
		MaxSemanticDocuments != 200 || MaxSavedDocuments != 200 || MaxScoreRequirements != 33 || MaxScorePassages != 5 {
		t.Fatal("score-v2 quotas changed without a versioned contract review")
	}
}

func TestScoreDateCurveIsBoundedAndFallsWithCalendarDistance(t *testing.T) {
	atBoundary, err := DateNearStrength(0)
	if err != nil || atBoundary != 0.49 {
		t.Fatal("unexpected soft date boundary credit", err)
	}
	yearLater, err := DateNearStrength(365)
	if err != nil || yearLater >= atBoundary || yearLater <= 0 {
		t.Fatal("soft date credit did not fall")
	}
	if _, err := DateNearStrength(-1); !errors.Is(err, ErrInvalidScoreInput) {
		t.Fatal("negative distance accepted")
	}
	input := ScoreInput{Requested: []ScoreRequirement{req(ScoreEmotion, "angry")},
		Passages: [][]ScoreEvidence{{evidence(ScoreEmotion, "angry", "near", AdjacentTaxonomyStrength)}}}
	result, err := ScoreDocument(input)
	if err != nil || *result.Percentage != 20 || result.Components[0].Status != "near" {
		t.Fatal("adjacent classification treated as verified")
	}
	input.Passages[0][0].Strength = 0.8
	if _, err := ScoreDocument(input); !errors.Is(err, ErrInvalidScoreInput) {
		t.Fatal("adjacent label received unsupported credit")
	}
}
