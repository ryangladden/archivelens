package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type checkedANNTextStub struct {
	calls            int
	changed, revoked bool
}

func (s *checkedANNTextStub) LoadANNPassageTexts(_ context.Context, _ uuid.UUID, _ ANNQuery, refs []ANNCandidate) ([]StructuredPassageText, error) {
	s.calls++
	if s.revoked && s.calls > 1 {
		return nil, ErrStructuredEvidenceChanged
	}
	out := make([]StructuredPassageText, 0, len(refs))
	for _, ref := range refs {
		text := "current ANN passage"
		if s.changed && s.calls > 1 {
			text = "updated after excerpt read"
		}
		out = append(out, StructuredPassageText{DocumentID: ref.DocumentID, SegmentID: ref.SegmentID, Snippet: text, Pages: []int{2, 5}})
	}
	return out, nil
}

func TestFusedANNExcerptRequiresProfileCheckedTwiceAndCurrentDocument(t *testing.T) {
	ctx, user, doc := context.Background(), uuid.New(), uuid.New()
	segment := fakeANNCandidate(doc)
	fused := FusedCandidateEvidence{Documents: []StructuredEvidence{{DocumentID: doc}}, Candidates: DiscoveryCandidateFusion{
		Documents: []DiscoveryCandidateDocument{{DocumentID: doc, ANN: true, ANNReferences: []ANNCandidate{segment}}}}}
	refs, err := ReferencesForFusedPassages(fused, StructuredWindow{})
	if err != nil {
		t.Fatal(err)
	}
	groups, err := GroupCurrentPassageRanges(refs, []CurrentSegmentSpanRange{{SpanRangeReference: refs[0], FirstOrdinal: 0, LastOrdinal: 2}})
	if err != nil {
		t.Fatal(err)
	}
	stores := StructuredWindowStores{Revalidator: windowRecheckStub{}}
	missing, err := stores.PrepareFusedBestExcerpts(ctx, user, StructuredWindowRequest{}, StructuredWindow{}, fused, groups, nil)
	if err != nil || len(missing) != 1 || missing[0].Excerpt != nil || missing[0].ExcerptStatus != "ann_excerpt_unavailable" {
		t.Fatal("unconfigured ANN excerpt silently became a snippet", err, missing)
	}
	reader := &checkedANNTextStub{}
	ann := &ANNExcerptSource{Reader: reader, Query: ANNQuery{Embedding: testANNEmbedding(768)}}
	got, err := stores.PrepareFusedBestExcerpts(ctx, user, StructuredWindowRequest{}, StructuredWindow{}, fused, groups, ann)
	if err != nil || reader.calls != 2 || len(got) != 1 || got[0].ExcerptStatus != "checked_ann" ||
		got[0].Excerpt == nil || got[0].Excerpt.Snippet != "current ANN passage" || len(got[0].Excerpt.Pages) != 2 ||
		got[0].Excerpt.Pages[0] != 2 || got[0].Excerpt.Pages[1] != 5 {
		t.Fatal("rechecked ANN-only excerpt was not attached to its best segment", err, got)
	}
	reader.calls = 0
	reader.changed = true
	if out, err := stores.PrepareFusedBestExcerpts(ctx, user, StructuredWindowRequest{}, StructuredWindow{}, fused, groups, ann); !errors.Is(err, ErrStructuredEvidenceChanged) || len(out) != 0 {
		t.Fatal("page/text revision between ANN reads escaped", err, out)
	}
	reader.calls = 0
	reader.changed = false
	reader.revoked = true
	if out, err := stores.PrepareFusedBestExcerpts(ctx, user, StructuredWindowRequest{}, StructuredWindow{}, fused, groups, ann); !errors.Is(err, ErrStructuredEvidenceChanged) || len(out) != 0 {
		t.Fatal("ANN permission loss between reads returned partial result", err, out)
	}
	reader.calls = 0
	reader.revoked = false
	stores.Revalidator = windowRecheckStub{err: ErrStructuredEvidenceChanged}
	if out, err := stores.PrepareFusedBestExcerpts(ctx, user, StructuredWindowRequest{}, StructuredWindow{}, fused, groups, ann); !errors.Is(err, ErrStructuredEvidenceChanged) || len(out) != 0 {
		t.Fatal("document revocation after ANN text read returned partial result", err, out)
	}
	stores.Revalidator = windowRecheckStub{}
	ann.Query.Embedding.ModelVersion = ""
	if out, err := stores.PrepareFusedBestExcerpts(ctx, user, StructuredWindowRequest{}, StructuredWindow{}, fused, groups, ann); !errors.Is(err, ErrANNUnavailable) || len(out) != 0 {
		t.Fatal("invalid embedding profile accepted for ANN excerpt", err, out)
	}
}
