package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestAutomaticPrivateOrdinalSlicesPreserveCheckedOrderWithoutCursor(t *testing.T) {
	stores, plan, _, _, embed, source := automaticTopicFixture()
	user := uuid.New()
	earlier, err := stores.Load(context.Background(), user, plan)
	if err != nil || len(earlier.Items) != 2 {
		t.Fatal("missing bounded checked window", earlier, err)
	}
	first, err := prepareAutomaticBoundedSlice(context.Background(), user, plan, earlier, stores, 0, 1)
	if err != nil || len(first.items) != 1 || first.nextConsumed != 1 || !first.moreInBoundedWindow || !first.semanticApproximate {
		t.Fatal("initial slice lost ordinal or lane status", first, err)
	}
	second, err := prepareAutomaticBoundedSlice(context.Background(), user, plan, earlier, stores, first.nextConsumed, 1)
	if err != nil || len(second.items) != 1 || second.nextConsumed != 2 || second.moreInBoundedWindow ||
		first.items[0].Candidate.DocumentID == second.items[0].Candidate.DocumentID ||
		first.checks[0].DocumentID != first.items[0].Candidate.DocumentID || second.checks[0].DocumentID != second.items[0].Candidate.DocumentID {
		t.Fatal("private ordinal duplicated or skipped a checked document", first, second, err)
	}
	repeat, err := prepareAutomaticBoundedSlice(context.Background(), user, plan, earlier, stores, first.nextConsumed, 1)
	if err != nil || len(repeat.items) != 1 || repeat.items[0].Candidate.DocumentID != second.items[0].Candidate.DocumentID {
		t.Fatal("same private ordinal changed without a revision", repeat, err)
	}
	exhausted, err := prepareAutomaticBoundedSlice(context.Background(), user, plan, earlier, stores, second.nextConsumed, 1)
	if err != nil || len(exhausted.items) != 0 || exhausted.nextConsumed != 2 || exhausted.moreInBoundedWindow || !exhausted.semanticApproximate {
		t.Fatal("end of bounded ANN window was reported as archive completeness", exhausted, err)
	}
	calls := embed.calls
	otherUser := uuid.New() // could independently see the same documents
	if foreign, err := prepareAutomaticBoundedSlice(context.Background(), otherUser, plan, earlier, stores, 1, 1); !errors.Is(err, ErrInvalidCandidate) ||
		len(foreign.items) != 0 || embed.calls != calls {
		t.Fatal("another user's window became an internal pagination grant", foreign, err)
	}
	for _, position := range []int{-1, 3} {
		invalid, err := prepareAutomaticBoundedSlice(context.Background(), user, plan, earlier, stores, position, 1)
		if !errors.Is(err, ErrInvalidCandidate) || len(invalid.items) != 0 || embed.calls != calls {
			t.Fatal("invalid ordinal reached source or disclosed a card", invalid, err)
		}
	}
	source.window.Limited = true
	if withheld, err := prepareAutomaticBoundedSlice(context.Background(), user, plan, earlier, stores, 1, 1); !errors.Is(err, ErrStructuredEvidenceChanged) || len(withheld.items) != 0 {
		t.Fatal("changed ANN cap silently repaired page two", withheld, err)
	}
	source.window.Limited = false
	stores.Structured.Criteria = windowCriteriaStub{status: "unknown"}
	if withheld, err := prepareAutomaticBoundedSlice(context.Background(), user, plan, earlier, stores, 1, 1); !errors.Is(err, ErrStructuredEvidenceChanged) || len(withheld.items) != 0 {
		t.Fatal("changed classified evidence silently repaired page two", withheld, err)
	}
	stores.Structured.Criteria = windowCriteriaStub{status: "matched"}
	stores.Structured.Revalidator = windowRecheckStub{err: ErrStructuredEvidenceChanged}
	if withheld, err := prepareAutomaticBoundedSlice(context.Background(), user, plan, earlier, stores, 1, 1); !errors.Is(err, ErrStructuredEvidenceChanged) || len(withheld.items) != 0 || len(withheld.checks) != 0 {
		t.Fatal("revocation between slices disclosed old page two", withheld, err)
	}
}
