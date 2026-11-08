package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestAutomaticFirstPageSlicesOnlyFreshBoundedCheckedItems(t *testing.T) {
	stores, plan, _, _, embed, ann := automaticTopicFixture()
	user := uuid.New()
	first, err := stores.Load(context.Background(), user, plan)
	if err != nil || len(first.Items) != 2 {
		t.Fatal("missing checked initial window", first, err)
	}
	ann.window.Limited = true
	// A cap change invalidates the old window; it cannot be repaired by
	// silently shrinking the first page or issuing a new cursor.
	if page, err := PrepareAutomaticFirstPage(context.Background(), user, plan, first, stores, 1); !errors.Is(err, ErrStructuredEvidenceChanged) || len(page.items) != 0 {
		t.Fatal("changed candidate cap was used as an authorized page", page, err)
	}
	first, err = stores.Load(context.Background(), user, plan)
	if err != nil {
		t.Fatal(err)
	}
	page, err := PrepareAutomaticFirstPage(context.Background(), user, plan, first, stores, 1)
	if err != nil || len(page.items) != 1 || len(page.checks) != 1 || page.items[0].Candidate.DocumentID != page.checks[0].DocumentID ||
		!page.moreInBoundedWindow || !page.candidateLimited || !page.semanticApproximate || page.structuredStatus != "ok" || page.semanticStatus != "ok" {
		t.Fatal("bounded first page lost checked order, caps or lane states", page, err)
	}
	encoded, err := json.Marshal(page)
	if err != nil || string(encoded) != "{}" {
		t.Fatal("internal first page serialized as an HTTP response", string(encoded), err)
	}
	full, err := PrepareAutomaticFirstPage(context.Background(), user, plan, first, stores, 0)
	if err != nil || len(full.items) != 2 || full.moreInBoundedWindow || !full.candidateLimited {
		t.Fatal("end of bounded window was confused with exhaustive recall", full, err)
	}
	priorCalls := embed.calls
	if rejected, err := PrepareAutomaticFirstPage(context.Background(), user, plan, first, stores, 21); !errors.Is(err, ErrInvalidCandidate) || len(rejected.items) != 0 || embed.calls != priorCalls {
		t.Fatal("overlarge page reached embedding retrieval", rejected, err)
	}
	stores.Structured.Revalidator = windowRecheckStub{err: ErrStructuredEvidenceChanged}
	if withheld, err := PrepareAutomaticFirstPage(context.Background(), user, plan, first, stores, 1); !errors.Is(err, ErrStructuredEvidenceChanged) || len(withheld.items) != 0 || len(withheld.checks) != 0 {
		t.Fatal("revoked document disclosed a partial page", withheld, err)
	}
}
