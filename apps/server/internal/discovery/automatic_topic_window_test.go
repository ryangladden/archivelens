package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type automaticRangeStub struct {
	ranges map[uuid.UUID]CurrentSegmentSpanRange
}

func (s automaticRangeStub) LoadCurrentSegmentSpanRanges(_ context.Context, _ uuid.UUID, refs []SpanRangeReference) ([]CurrentSegmentSpanRange, error) {
	out := make([]CurrentSegmentSpanRange, 0, len(refs))
	for _, ref := range refs {
		item, ok := s.ranges[ref.SegmentID]
		if !ok || item.SpanRangeReference != ref {
			return nil, ErrStructuredEvidenceChanged
		}
		out = append(out, item)
	}
	return out, nil
}

func automaticTopicFixture() (AutomaticTopicStores, AutomaticCriteriaPlan, uuid.UUID, uuid.UUID, *queryEmbeddingStub, *annSourceStub) {
	structuredID, semanticID := uuid.New(), uuid.New()
	segment := ClassifiedSegment{DocumentID: structuredID, SegmentID: uuid.New(), SegmentationRunID: windowStubSeg,
		ClassificationRunID: windowStubRun, FirstSpanID: uuid.New(), LastSpanID: uuid.New(), Emotions: []string{"joy"}}
	ann := fakeANNCandidate(semanticID)
	refs := []CurrentSegmentSpanRange{
		{SpanRangeReference: SpanRangeReference{structuredID, segment.SegmentID, segment.SegmentationRunID, segment.FirstSpanID, segment.LastSpanID}, FirstOrdinal: 0, LastOrdinal: 2},
		{SpanRangeReference: SpanRangeReference{ann.DocumentID, ann.SegmentID, ann.SegmentationRunID, ann.FirstSpanID, ann.LastSpanID}, FirstOrdinal: 1, LastOrdinal: 3},
	}
	embed := &queryEmbeddingStub{embedding: testANNEmbedding(768)}
	source := &annSourceStub{window: ANNWindow{Segments: []ANNCandidate{ann}}}
	stores := AutomaticTopicStores{Structured: StructuredWindowStores{
		Taxonomy: windowTaxonomyStub{ids: []uuid.UUID{structuredID}}, Status: windowStatusStub{status: "matched"},
		Criteria: windowCriteriaStub{status: "matched"}, Segments: stableBestClassifiedSegments{passage: ClassifiedDocumentEvidence{DocumentID: structuredID, Segments: []ClassifiedSegment{segment}}},
		Evidence: windowEvidenceStub{}, Revalidator: windowRecheckStub{}, PassageText: fixedCitedText{},
	}, ANN: source, ANNText: &checkedANNTextStub{}, Embedder: embed, SpanRanges: automaticRangeStub{ranges: map[uuid.UUID]CurrentSegmentSpanRange{
		segment.SegmentID: refs[0], ann.SegmentID: refs[1],
	}}}
	plan := AutomaticCriteriaPlan{Query: "a happy letter about moving", Emotions: []AutomaticTaxonomyCriterion{{RequestedTerm: "joy", Label: "joy", Match: "exact"}},
		SemanticQuery: "moving", Unserved: []string{"semantic_lane_unavailable"}}
	return stores, plan, structuredID, semanticID, embed, source
}

func TestAutomaticTopicWindowConnectsBothLanesWithoutReembeddingOrMakingUpPercentages(t *testing.T) {
	stores, plan, structuredID, semanticID, embed, source := automaticTopicFixture()
	out, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || out.StructuredStatus != "ok" || out.SemanticStatus != "ok" || !out.SemanticApproximate ||
		len(out.Items) != 2 || out.Items[0].Candidate.DocumentID != structuredID || out.Items[0].Candidate.TopicTier != "exact" ||
		out.Items[0].ExcerptStatus != "checked_classification" || out.Items[1].Candidate.DocumentID != semanticID ||
		out.Items[1].Candidate.ClassificationStatus != "not_checked" || out.Items[1].ExcerptStatus != "checked_ann" ||
		embed.query != "moving" || embed.calls != 1 || !source.called || len(out.Emotions) != 1 || out.Emotions[0].RequestedTerm != "joy" {
		t.Fatalf("effective taxonomy, independent ANN, or best checked excerpts lost: %+v %v", out, err)
	}
}

func TestAutomaticTopicWindowSupportsSingleRequestedLaneWithoutInventingTheOther(t *testing.T) {
	stores, plan, classified, semantic, embed, source := automaticTopicFixture()
	plan.SemanticQuery = ""
	plan.Unserved = nil
	result, err := stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || result.StructuredStatus != "ok" || result.SemanticStatus != "not_requested" || len(result.Items) != 1 ||
		result.Items[0].Candidate.DocumentID != classified || result.SemanticApproximate || embed.query != "" || embed.calls != 0 || source.called {
		t.Fatal("taxonomy-only search inferred an ANN request", err, result)
	}
	stores, plan, _, semantic, embed, source = automaticTopicFixture()
	plan.Emotions = nil
	result, err = stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || result.StructuredStatus != "not_requested" || result.SemanticStatus != "ok" || len(result.Items) != 1 ||
		result.Items[0].Candidate.DocumentID != semantic || result.Items[0].ExcerptStatus != "checked_ann" || embed.query != "moving" || embed.calls != 1 || !source.called {
		t.Fatal("semantic-only request invented classification or was dropped", err, result)
	}
}

func TestAutomaticTopicWindowNeverSilentlyOmitsUnsupportedClauses(t *testing.T) {
	stores, plan, _, _, embed, source := automaticTopicFixture()
	for _, change := range []func(*AutomaticCriteriaPlan){
		func(p *AutomaticCriteriaPlan) { p.People = []AutomaticPersonCriterion{{Role: "author", Name: "Ada"}} },
		func(p *AutomaticCriteriaPlan) { p.DocumentTypes = []string{"letter"} },
		func(p *AutomaticCriteriaPlan) { p.Unserved = append(p.Unserved, "unsupported_medium") },
		func(p *AutomaticCriteriaPlan) { p.ScopeLimited = true },
		func(p *AutomaticCriteriaPlan) { before := "1970"; p.Date = &DateIntent{Before: &before} },
	} {
		copyPlan := plan
		change(&copyPlan)
		if result, err := stores.Load(context.Background(), uuid.New(), copyPlan); !errors.Is(err, ErrAutomaticCriteriaUnserved) || len(result.Items) != 0 {
			t.Fatal("unsupported automatic clause was silently searched as a subset", err, result)
		}
	}
	if embed.query != "" || embed.calls != 0 || source.called {
		t.Fatal("unsupported plan reached the embedder or ANN source")
	}
}

func TestAutomaticTopicWindowKeepsLaneFailureAndApproximateEmptyExplicit(t *testing.T) {
	stores, plan, _, _, embed, source := automaticTopicFixture()
	stores.Structured.Taxonomy = windowTaxonomyStub{err: errors.New("taxonomy unavailable")}
	result, err := stores.Load(context.Background(), uuid.New(), plan)
	structuredCause, semanticCause := result.SourceCauses()
	if err != nil || result.StructuredStatus != "failed" || result.SemanticStatus != "ok" || len(result.Items) != 1 ||
		structuredCause == nil || semanticCause != nil ||
		result.Items[0].Candidate.TopicTier != "semantic_candidate" || result.Items[0].Candidate.ClassificationStatus != "unavailable" {
		t.Fatal("classification outage became a nonmatch or exact evidence", err, result)
	}
	stores, plan, _, _, embed, source = automaticTopicFixture()
	embed.err = errors.New("provider unavailable")
	result, err = stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || result.StructuredStatus != "ok" || result.SemanticStatus != "failed" || len(result.Items) != 1 ||
		result.Items[0].ExcerptStatus != "checked_classification" {
		t.Fatal("embedding outage dropped checked taxonomy evidence", err, result)
	}
	stores.Structured.Taxonomy = windowTaxonomyStub{err: errors.New("taxonomy unavailable")}
	if result, err = stores.Load(context.Background(), uuid.New(), plan); !errors.Is(err, ErrStructuredEvidenceUnavailable) || len(result.Items) != 0 {
		t.Fatal("two failed lanes became empty success", err, result)
	}
	stores, plan, _, _, _, source = automaticTopicFixture()
	stores.Structured.Taxonomy = windowTaxonomyStub{}
	source.window = ANNWindow{}
	result, err = stores.Load(context.Background(), uuid.New(), plan)
	if err != nil || len(result.Items) != 0 || !result.SemanticApproximate || result.StructuredStatus != "ok" || result.SemanticStatus != "ok" {
		t.Fatal("empty bounded/approximate ANN window was represented as complete recall", err, result)
	}
}
