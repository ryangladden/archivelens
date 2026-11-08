package discovery

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
)

func TestInternalEffectiveCriteriaKeepIndependentSourceAndApproximationStates(t *testing.T) {
	stores, plan, _, _, embed, source := automaticTopicFixture()
	source.window.Limited = true
	result, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(result.EffectiveCriteria) != 2 || result.SemanticProvenance == nil ||
		result.SemanticProvenance.ModelVersion != "digest" || result.SemanticProvenance.QueryVectorSHA256 == "" {
		t.Fatal("missing attempted taxonomy or semantic source", result, err)
	}
	taxonomy, semantic := result.EffectiveCriteria[0], result.EffectiveCriteria[1]
	if len(result.DocumentCriteria) != 2 || !result.DocumentCriteria[0].CandidateLimited || !result.DocumentCriteria[1].CandidateLimited ||
		!result.DocumentCriteria[0].SemanticApproximate || !result.DocumentCriteria[1].SemanticApproximate ||
		result.DocumentCriteria[1].Checks[0].Status != "not_checked" || result.DocumentCriteria[1].Checks[1].Status != "unverified" {
		t.Fatal("bounded or approximate source was presented as complete per-document coverage", result.DocumentCriteria)
	}
	if taxonomy.Kind != "emotion" || taxonomy.RequestedTerm != "joy" || taxonomy.Label != "joy" || taxonomy.Match != "exact" || taxonomy.SourceStatus != "ok" || taxonomy.Approximate ||
		semantic.Kind != "semantic_context" || semantic.RequestedTerm != "moving" || semantic.SourceStatus != "ok" || !semantic.Approximate || !semantic.WindowLimited || taxonomy.WindowLimited {
		t.Fatal("effective criteria mistook approximate ANN for verified taxonomy", result.EffectiveCriteria)
	}
	plan.Emotions[0].RequestedTerm = "mutated by caller"
	if result.EffectiveCriteria[0].RequestedTerm != "joy" {
		t.Fatal("snapshot borrowed caller's taxonomy slice")
	}
	stores, plan, _, _, embed, _ = automaticTopicFixture()
	embed.err = ErrANNUnavailable
	degraded, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(degraded.EffectiveCriteria) != 2 || degraded.EffectiveCriteria[0].SourceStatus != "ok" ||
		degraded.EffectiveCriteria[1].SourceStatus != "failed" || !degraded.EffectiveCriteria[1].Approximate ||
		len(degraded.DocumentCriteria) != 1 || degraded.DocumentCriteria[0].Checks[1].Status != "unavailable" ||
		!degraded.DocumentCriteria[0].SemanticApproximate || degraded.SemanticProvenance != nil {
		t.Fatal("failed semantic source disappeared as a nonmatch", degraded, err)
	}
	stores, plan, _, _, _, source = automaticTopicFixture()
	stores.Structured.Taxonomy = windowTaxonomyStub{}
	source.window = ANNWindow{}
	empty, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(empty.Items) != 0 || len(empty.DocumentCriteria) != 0 || len(empty.EffectiveCriteria) != 2 || empty.EffectiveCriteria[1].SourceStatus != "ok" || !empty.EffectiveCriteria[1].Approximate {
		t.Fatal("empty approximate window became exhaustive or omitted criteria", empty, err)
	}
}
func TestInternalEffectiveCriteriaListWholePermittedRoleButNeverInferUnnamedIdentity(t *testing.T) {
	user, doc := uuid.New(), uuid.New()
	a, b := ScopedPerson{ID: uuid.New(), Name: "Ana A", MatchedBy: "first_name"}, ScopedPerson{ID: uuid.New(), Name: "Bea B", MatchedBy: "private_alias"}
	people := []ScopedPerson{a, b}
	scope := &automaticTwoScopes{byName: map[string][]ScopedPerson{"Ana": people}, calls: map[string]int{}}
	source := &automaticRelativeCandidates{ids: []uuid.UUID{doc}}
	stores := AutomaticTopicStores{People: scope, SpanRanges: automaticRangeStub{}, Structured: StructuredWindowStores{Metadata: source,
		Evidence:    automaticRoleEvidence{byDoc: map[uuid.UUID]StructuredEvidence{doc: {DocumentID: doc, People: []ConfirmedAssociation{{PersonID: a.ID, Role: "mention"}}}}},
		Revalidator: windowRecheckStub{}, Persons: windowPersonStub{allowed: true}}}
	plan := AutomaticCriteriaPlan{Query: "letters or journals mentioning Ana", DocumentTypes: []string{"letter", "journal"}, People: []AutomaticPersonCriterion{{Role: "mentioned", Name: "Ana", NameStatus: "quoted", NamePeople: people, People: people}}}
	got, err := stores.Load(context.Background(), user, plan)
	if err != nil || len(got.EffectiveCriteria) != 2 || got.EffectiveCriteria[0].Kind != "document_type" ||
		!slices.Equal(got.EffectiveCriteria[0].DocumentTypes, []string{"letter", "journal"}) || got.EffectiveCriteria[0].SourceStatus != "ok" ||
		got.EffectiveCriteria[1].Kind != "mentioned" || got.EffectiveCriteria[1].SourceStatus != "ok" || !slices.Equal(got.EffectiveCriteria[1].CoveredPeople, people) ||
		got.Items[0].Candidate.MentionStatus != "verified" || got.Items[0].Candidate.MentionMatches != 1 {
		t.Fatal("a permitted name alternative was dropped or inferred as a document hit", got, err)
	}
	plan.People[0].People[0].Name = "tampered"
	if got.EffectiveCriteria[1].CoveredPeople[0].Name != "Ana A" {
		t.Fatal("effective Person scope borrowed mutable plan data")
	}
	unnamed := authorRelativePlan()
	stores.People = &automaticScopeStub{}
	got, err = stores.Load(context.Background(), user, unnamed)
	if err != nil || len(got.EffectiveCriteria) != 1 || !got.EffectiveCriteria[0].DocumentDependent ||
		len(got.EffectiveCriteria[0].CoveredPeople) != 0 || got.EffectiveCriteria[0].Relationships[0].Direction != "to_author" {
		t.Fatal("unnamed author-relative phrase fabricated a Person", got, err)
	}
}
func TestInternalEffectiveCriteriaKeepUnavailablePrivateScopeAndRefuseUnservedPlans(t *testing.T) {
	stores, plan, _, _, _, _ := automaticTopicFixture()
	stores.People = &automaticScopeStub{}
	stores.Structured.Metadata = automaticMentionOutage{}
	plan.People = authorRelativePlan().People
	plan.Query = "letters mentioning the author's sister about moving"
	got, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(got.EffectiveCriteria) != 3 || got.EffectiveCriteria[0].SourceStatus != "failed" ||
		got.EffectiveCriteria[1].SourceStatus != "ok" || got.EffectiveCriteria[2].SourceStatus != "ok" || !got.EffectiveCriteria[2].Approximate {
		t.Fatal("failed metadata lane was presented as serving a Person criterion", got, err)
	}
	plan.Unserved = append(plan.Unserved, "unresolved_date")
	rejected, err := stores.Load(context.Background(), uuid.New(), plan)
	if !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(rejected.EffectiveCriteria) != 0 || len(rejected.Items) != 0 {
		t.Fatal("unserved date silently disappeared into effective criteria", rejected, err)
	}
}
