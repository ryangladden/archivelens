package discovery

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestExplicitHardDateOnlyUsesBoundedMetadataAndNeverInventsPassages(t *testing.T) {
	user, doc := uuid.New(), uuid.New()
	before := "1970"
	day := time.Date(1965, 6, 1, 0, 0, 0, 0, time.UTC)
	source := &automaticRelativeCandidates{ids: []uuid.UUID{doc}}
	evidence := automaticRoleEvidence{byDoc: map[uuid.UUID]StructuredEvidence{doc: {DocumentID: doc, DocumentDate: &day, DatePrecision: "day"}}}
	stores := AutomaticTopicStores{SpanRanges: automaticRangeStub{}, Structured: StructuredWindowStores{Metadata: source, Evidence: evidence, Revalidator: windowRecheckStub{}}}
	plan := AutomaticCriteriaPlan{Query: "only before 1970", Date: &DateIntent{Before: &before, Hard: true}}
	got, err := stores.Load(context.Background(), user, plan)
	if err != nil || len(got.Items) != 1 || len(got.DateChecks) != 1 || got.DateChecks[0].Status != "verified" ||
		got.Items[0].Candidate.DateStatus != "verified" || got.Items[0].Excerpt != nil || got.DateFallbackStatus != "not_applicable" ||
		len(got.EffectiveCriteria) != 1 || got.EffectiveCriteria[0].Kind != "date" || !got.EffectiveCriteria[0].Date.Hard ||
		len(source.queries) != 1 || source.queries[0].Date == nil || !source.queries[0].Date.Hard {
		t.Fatal("hard date-only candidate was omitted or became a passage", got, err)
	}
	// Even if a broken candidate reader supplies an out-of-bound document,
	// checked metadata cannot promote it as a strict match.
	out := time.Date(1975, 1, 1, 0, 0, 0, 0, time.UTC)
	stores.Structured.Evidence = automaticRoleEvidence{byDoc: map[uuid.UUID]StructuredEvidence{doc: {DocumentID: doc, DocumentDate: &out, DatePrecision: "day"}}}
	if rejected, err := stores.Load(context.Background(), user, plan); !errors.Is(err, ErrStructuredEvidenceChanged) || len(rejected.Items) != 0 {
		t.Fatal("out-of-range source candidate bypassed hard recheck", rejected, err)
	}
	year := time.Date(1969, 1, 1, 0, 0, 0, 0, time.UTC)
	bound := "1969-10-10"
	plan.Query = "only before 1969-10-10"
	plan.Date.Before = &bound
	stores.Structured.Evidence = automaticRoleEvidence{byDoc: map[uuid.UUID]StructuredEvidence{doc: {DocumentID: doc, DocumentDate: &year, DatePrecision: "year"}}}
	if rejected, err := stores.Load(context.Background(), user, plan); !errors.Is(err, ErrStructuredEvidenceChanged) || len(rejected.Items) != 0 {
		t.Fatal("straddling stored year bypassed exclusive hard bound", rejected, err)
	}
	source.ids = nil
	empty, err := stores.Load(context.Background(), user, plan)
	if err != nil || len(empty.Items) != 0 || len(empty.DateChecks) != 0 || empty.DateFallbackStatus != "not_applicable" ||
		len(empty.EffectiveCriteria) != 1 || empty.EffectiveCriteria[0].SourceStatus != "not_checked" {
		t.Fatal("bounded empty hard source became a verified date or a fallback", empty, err)
	}
}
func TestExplicitHardDateRejectsMissingOrInconsistentCueBeforeSources(t *testing.T) {
	stores, plan, _, _, embed, source := automaticTopicFixture()
	before := "1970"
	after := "1960"
	plan.Date = &DateIntent{Before: &before, Hard: true}
	plan.Query = "joy before 1970 about moving"
	for _, change := range []func(*AutomaticCriteriaPlan){
		func(p *AutomaticCriteriaPlan) { p.Query = "only letters, before 1970 about joy moving" },
		func(p *AutomaticCriteriaPlan) {
			p.Date.After = &after
			p.Query = "only letters after 1960 and before 1970 about joy moving"
		},
		func(p *AutomaticCriteriaPlan) { p.Unserved = append(p.Unserved, "hard_date_requires_confirmation") },
	} {
		input := plan
		date := *plan.Date
		input.Date = &date
		change(&input)
		got, err := stores.Load(context.Background(), uuid.New(), input)
		if !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(got.Items) != 0 {
			t.Fatal("incomplete strict cue reached a weaker source", got, err)
		}
	}
	if embed.calls != 0 || source.called {
		t.Fatal("unconfirmed hard date contacted embedding source")
	}
}
