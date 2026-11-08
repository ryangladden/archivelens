package discovery

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestAutomaticSoftDateAssessesCurrentBoundedStructuredAndANNDocsWithoutFallback(t *testing.T) {
	stores, plan, classified, semantic, embed, source := automaticTopicFixture()
	before := "1970"
	plan.Query = "joy before 1970 about moving"
	plan.Date = &DateIntent{Before: &before}
	inRange := time.Date(1965, 1, 1, 0, 0, 0, 0, time.UTC)
	outside := time.Date(1974, 6, 1, 0, 0, 0, 0, time.UTC)
	stores.Structured.Evidence = automaticRoleEvidence{byDoc: map[uuid.UUID]StructuredEvidence{
		classified: {DocumentID: classified, DocumentDate: &inRange, DatePrecision: "year"},
		semantic:   {DocumentID: semantic, DocumentDate: &outside, DatePrecision: "day"},
	}}
	result, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(result.Items) != 2 || len(result.DateChecks) != 2 || result.DateFallbackStatus != "unavailable" ||
		result.DateChecks[0].DocumentID != classified || result.DateChecks[0].Status != "verified" ||
		result.DateChecks[1].DocumentID != semantic || result.DateChecks[1].Status != "near" ||
		len(result.EffectiveCriteria) != 3 || result.EffectiveCriteria[1].Kind != "date" || result.EffectiveCriteria[1].SourceStatus != "checked_fused_window" ||
		result.EffectiveCriteria[1].Date == nil || *result.EffectiveCriteria[1].Date.Before != "1970" || !result.EffectiveCriteria[1].Approximate ||
		embed.calls != 1 || source.q.Date == nil || source.q.Date.Hard || *source.q.Date.Before != "1970" {
		t.Fatal("soft date filtered ANN or claimed complete fallback", result, source.q, err)
	}
	before = "1990"
	if *result.EffectiveCriteria[1].Date.Before != "1970" {
		t.Fatal("effective soft bound changed with caller's plan")
	}
	// A year straddling an exclusive day boundary cannot prove a date match.
	day := "1965-06-01"
	plan.Date = &DateIntent{Before: &day}
	plan.Query = "joy before 1965-06-01 about moving"
	result, err = stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(result.DateChecks) != 2 || result.DateChecks[0].Status != "unknown" || result.DateFallbackStatus != "unavailable" {
		t.Fatal("partial year invented an in-range day", result, err)
	}
}
func TestAutomaticSoftDateEmptyOrFailedLaneCannotAuthorizeFallback(t *testing.T) {
	stores, plan, _, _, _, source := automaticTopicFixture()
	before := "1970"
	plan.Date = &DateIntent{Before: &before}
	plan.Query = "joy before 1970 about moving"
	stores.Structured.Taxonomy = windowTaxonomyStub{}
	source.window = ANNWindow{}
	empty, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(empty.Items) != 0 || len(empty.DateChecks) != 0 || empty.DateFallbackStatus != "unavailable" ||
		len(empty.EffectiveCriteria) != 3 || empty.EffectiveCriteria[1].SourceStatus != "not_checked" || !empty.EffectiveCriteria[1].Approximate {
		t.Fatal("empty approximate source proved no in-range match", empty, err)
	}
	stores, plan, _, semantic, embed, _ := automaticTopicFixture()
	plan.Date = &DateIntent{Before: &before}
	plan.Query = "joy before 1970 about moving"
	stores.Structured.Taxonomy = windowTaxonomyStub{err: ErrStructuredEvidenceUnavailable}
	stores.Structured.Evidence = automaticRoleEvidence{byDoc: map[uuid.UUID]StructuredEvidence{semantic: {DocumentID: semantic}}}
	failed, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || failed.StructuredStatus != "failed" || failed.SemanticStatus != "ok" || len(failed.DateChecks) != 1 ||
		failed.DateChecks[0].Status != "unknown" || failed.DateFallbackStatus != "unavailable" || embed.calls != 1 {
		t.Fatal("failed structured lane was treated as a complete date check", failed, err)
	}
}
func TestAutomaticSoftDateRefusesStrictUnquotedAndDateOnlyBeforeRetrieval(t *testing.T) {
	stores, plan, _, _, embed, source := automaticTopicFixture()
	before := "1970"
	plan.Date = &DateIntent{Before: &before}
	plan.Query = "joy before 1970 about moving"
	for _, change := range []func(*AutomaticCriteriaPlan){
		func(p *AutomaticCriteriaPlan) { p.Date.Hard = true },                                    // model-only strict exclusion
		func(p *AutomaticCriteriaPlan) { p.Query = "only letters before 1970 about joy moving" }, // worker omitted explicit strictness
		func(p *AutomaticCriteriaPlan) {
			after := "1960"
			p.Date.After = &after
			p.Date.Hard = true
			p.Query = "only letters after 1960 and before 1970"
		}, // second bound unconfirmed
		func(p *AutomaticCriteriaPlan) { p.Query = "joy around 1970 about moving" },
		func(p *AutomaticCriteriaPlan) { p.Unserved = append(p.Unserved, "hard_date_requires_confirmation") },
		func(p *AutomaticCriteriaPlan) {
			p.Emotions = nil
			p.SemanticQuery = ""
			p.Unserved = nil
			p.Query = "before 1970"
		},
	} {
		copyPlan := plan
		date := *plan.Date
		copyPlan.Date = &date
		change(&copyPlan)
		result, err := stores.Load(context.Background(), uuid.New(), copyPlan)
		if !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(result.Items) != 0 || len(result.DateChecks) != 0 || len(result.EffectiveCriteria) != 0 {
			t.Fatal("unsupported date became a weaker search", result, err)
		}
	}
	if embed.calls != 0 || source.called {
		t.Fatal("unsupported date reached semantic retrieval")
	}
}
