package discovery

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/documents"
)

// ErrAutomaticCriteriaUnserved means the effective plan cannot be executed in
// full by this narrow internal path. A future public request needs an explicit
// partial-search choice rather than silently dropping these clauses.
var ErrAutomaticCriteriaUnserved = errors.New("Discovery automatic criteria not fully served")

// AutomaticTopicWindow is an INTERNAL single bounded page for document types,
// taxonomy and residual context, not a public result, calibrated score,
// exhaustive ANN nonmatch, cursor or response-time grant.
// Source status and caps must survive even when one lane supplied candidates.
type AutomaticTopicWindow struct {
	DocumentTypes       []string
	People              []AutomaticPersonCriterion    // current scope, NOT a response grant
	MentionPositions    []int                         // flat MentionCriteria selection index -> requested mentioned clause position
	EffectiveCriteria   []AutomaticEffectiveCriterion // internal, bounded-source observation; NOT public authorization
	DocumentTopicChecks []AutomaticDocumentTopicCheck // best-segment taxonomy checks; not overall document coverage
	DocumentCriteria    []AutomaticDocumentCriteria   // per-document checked statuses, not overall query coverage
	DateChecks          []AutomaticDateCheck          // current bounded documents, no proof of no in-range results
	DateFallbackStatus  string                        // unavailable for soft dates until complete in-range proof exists
	Emotions            []AutomaticTaxonomyCriterion
	Themes              []AutomaticTaxonomyCriterion
	SemanticQuery       string
	Items               []FusedBestExcerpt
	StructuredStatus    string // ok, partial, failed, not_requested
	MetadataStatus      string // ok, failed, not_requested
	TaxonomyStatus      string // ok, failed, not_requested
	SemanticStatus      string // ok, failed, not_requested
	StructuredLimited   bool
	ANNLimited          bool
	SemanticApproximate bool                         // ANN is approximate even when its window is not full
	SemanticProvenance  *AutomaticSemanticProvenance // exact successful query embedding identity; never a relevance percentage
	structuredCause     error                        // internal only; never returned in a public response/log
	semanticCause       error
	owner               uuid.UUID // internal window binding, never a credential or HTTP cursor
}

func (w AutomaticTopicWindow) SourceCauses() (structured, semantic error) {
	return w.structuredCause, w.semanticCause
}

type AutomaticTopicStores struct {
	Structured StructuredWindowStores
	ANN        ANNCandidateStore
	ANNText    ANNPassageTextStore
	Embedder   documents.QueryEmbedder
	SpanRanges CurrentSpanRangeStore
	People     AutomaticPeopleStore
}

// AutomaticTopicWindow supports only bounded letter/journal OR, deployed
// exact/adjacent taxonomy labels, and query-only residual semantic wording.
// At most one author and twelve ordered mentioned alternatives are supported;
// up to two narrowly supported author-to-mention clauses may use document-
// specific directed evidence. Unproved soft-date fallback, unsafe date intent,
// other dependent shapes, scope caps and unresolved clauses
// require a future partial-search decision.
// It never interprets the query, trusts a browser-selected Person, invents a
// percentage or exposes documents through HTTP. A pre-validated internal plan
// from PlanAutomaticCriteria is required; the validator below is defense in
// depth, not an independent interpretation of the user's original wording.
func (s AutomaticTopicStores) Load(ctx context.Context, user uuid.UUID, plan AutomaticCriteriaPlan) (AutomaticTopicWindow, error) {
	if user == uuid.Nil || !validText(plan.Query, 200) || plan.Query == "" {
		return AutomaticTopicWindow{}, ErrInvalidCandidate
	}
	if plan.ScopeLimited || len(plan.People) > 13 {
		return AutomaticTopicWindow{}, ErrAutomaticCriteriaUnserved
	}
	if plan.Date != nil {
		if !validDateIntent(*plan.Date) {
			return AutomaticTopicWindow{}, ErrInvalidCandidate
		}
		if plan.Date.Hard != explicitHardDateCue(plan.Query, plan.Date) ||
			!dateBoundsQuoted(plan.Query, plan.Date) || !dateBoundsCoverQuery(plan.Query, plan.Date) {
			return AutomaticTopicWindow{}, ErrAutomaticCriteriaUnserved
		}
		if !plan.Date.Hard && len(plan.DocumentTypes)+len(plan.People)+len(plan.Emotions)+len(plan.Themes) == 0 && plan.SemanticQuery == "" {
			return AutomaticTopicWindow{}, ErrAutomaticCriteriaUnserved // no complete soft date-first candidate source yet
		}
	}
	requestedANN := plan.SemanticQuery != ""
	if requestedANN && (!validText(plan.SemanticQuery, 200) || !hasUnservedCode(plan.Unserved, "semantic_lane_unavailable")) ||
		!requestedANN && hasUnservedCode(plan.Unserved, "semantic_lane_unavailable") {
		return AutomaticTopicWindow{}, ErrInvalidCandidate
	}
	for _, code := range plan.Unserved {
		if code != "semantic_lane_unavailable" {
			return AutomaticTopicWindow{}, ErrAutomaticCriteriaUnserved
		}
	}
	out := AutomaticTopicWindow{DocumentTypes: append([]string(nil), plan.DocumentTypes...), owner: user,
		People:   append([]AutomaticPersonCriterion(nil), plan.People...),
		Emotions: append([]AutomaticTaxonomyCriterion(nil), plan.Emotions...),
		Themes:   append([]AutomaticTaxonomyCriterion(nil), plan.Themes...), SemanticQuery: plan.SemanticQuery,
		Items: []FusedBestExcerpt{}, StructuredStatus: "not_requested", MetadataStatus: "not_requested",
		TaxonomyStatus: "not_requested", SemanticStatus: "not_requested", SemanticApproximate: requestedANN}
	for _, criterion := range plan.People {
		if criterion.Role == "mentioned" {
			if criterion.DocumentDependent && len(criterion.People) == 0 {
				out.MentionPositions = append(out.MentionPositions, criterion.Position)
			} else {
				for range criterion.People {
					out.MentionPositions = append(out.MentionPositions, criterion.Position)
				}
			}
		}
	}
	q := StructuredWindowRequest{}
	if len(plan.DocumentTypes) > 0 {
		metadata := StructuredCandidateQuery{}
		if len(plan.DocumentTypes) == 1 {
			metadata.DocumentType = plan.DocumentTypes[0]
		} else {
			metadata.DocumentTypes = append([]string(nil), plan.DocumentTypes...)
		}
		if err := metadata.validate(); err != nil {
			return AutomaticTopicWindow{}, err
		}
		q.Metadata = &metadata
	}
	if len(plan.People) > 0 {
		var err error
		q, err = bindAutomaticRoles(ctx, user, plan, s.People, q)
		if err != nil {
			return AutomaticTopicWindow{}, err
		}
	}
	if plan.Date != nil {
		date := cloneAutomaticDate(plan.Date)
		out.DateFallbackStatus = "unavailable" // a bounded/ANN window cannot prove no in-range match
		if plan.Date.Hard {
			out.DateFallbackStatus = "not_applicable" // strict exclusions never have a fallback
			if q.Metadata == nil && len(plan.Emotions)+len(plan.Themes) == 0 && !requestedANN {
				q.Metadata = &StructuredCandidateQuery{} // date-only hard SQL source filters before its limit
			}
		}
		if q.Metadata != nil {
			q.Metadata.Date = date
		}
		for i := range q.AuthorAlternatives {
			q.AuthorAlternatives[i].Date = date
		}
		for i := range q.MentionAlternatives {
			q.MentionAlternatives[i].Date = date
		}
	}
	if len(plan.Emotions)+len(plan.Themes) > 0 {
		class := ClassificationCandidateQuery{}
		seenEmotion, seenTheme := map[string]bool{}, map[string]bool{}
		for _, item := range plan.Emotions {
			if !seenEmotion[item.Label] {
				class.Emotions = append(class.Emotions, item.Label)
				seenEmotion[item.Label] = true
			}
			class.Mappings = append(class.Mappings, StructuredTaxonomyMapping{Criterion: ScoreEmotion, RequestedTerm: item.RequestedTerm, Label: item.Label, Match: item.Match})
		}
		for _, item := range plan.Themes {
			if !seenTheme[item.Label] {
				class.Themes = append(class.Themes, item.Label)
				seenTheme[item.Label] = true
			}
			class.Mappings = append(class.Mappings, StructuredTaxonomyMapping{Criterion: ScoreTheme, RequestedTerm: item.RequestedTerm, Label: item.Label, Match: item.Match})
		}
		if plan.Date != nil {
			class.Date = cloneAutomaticDate(plan.Date)
		}
		if err := class.validate(); err != nil {
			return AutomaticTopicWindow{}, err
		}
		q.Taxonomy = &class
	}
	if q.Metadata == nil && q.Taxonomy == nil && !requestedANN {
		return AutomaticTopicWindow{}, ErrAutomaticCriteriaUnserved
	}
	w := StructuredWindow{}
	if q.Metadata != nil || q.Taxonomy != nil {
		var err error
		w, err = s.Structured.Load(ctx, user, q)
		if err != nil {
			if !errors.Is(err, ErrStructuredEvidenceUnavailable) {
				return AutomaticTopicWindow{}, err
			}
			out.StructuredStatus = "failed"
			out.structuredCause = err
			w = StructuredWindow{Evidence: []StructuredEvidence{}, MetadataCriteria: []StructuredMetadataCriterion{},
				MetadataUnavailable: q.Metadata != nil, ClassificationUnavailable: q.Taxonomy != nil}
		} else {
			out.StructuredStatus = "ok"
			if w.MetadataUnavailable || w.ClassificationUnavailable {
				out.StructuredStatus = "partial"
				out.structuredCause = errors.Join(w.metadataCause, w.classificationCause)
			}
		}
		if q.Metadata != nil {
			out.MetadataStatus = "ok"
			if w.MetadataUnavailable {
				out.MetadataStatus = "failed"
			}
		}
		if q.Taxonomy != nil {
			out.TaxonomyStatus = "ok"
			if w.ClassificationUnavailable {
				out.TaxonomyStatus = "failed"
			}
		}
	}
	var ann ANNWindow
	var annQuery *ANNQuery
	if requestedANN {
		if s.Embedder == nil || s.ANN == nil {
			out.SemanticStatus = "failed"
			out.semanticCause = ErrANNUnavailable
		} else {
			window, query, err := RetrieveDiscoveryANN(ctx, user, plan, s.Embedder, s.ANN)
			if err != nil {
				if !errors.Is(err, ErrANNUnavailable) {
					return AutomaticTopicWindow{}, err
				}
				out.SemanticStatus = "failed"
				out.semanticCause = err
			} else {
				provenance, err := automaticSemanticProvenance(query)
				if err != nil {
					return AutomaticTopicWindow{}, err
				}
				ann = window
				annQuery = &query
				out.SemanticProvenance = &provenance
				out.SemanticStatus = "ok"
			}
		}
	}
	if out.StructuredStatus == "failed" && (out.SemanticStatus == "failed" || out.SemanticStatus == "not_requested") ||
		out.SemanticStatus == "failed" && out.StructuredStatus == "not_requested" {
		return AutomaticTopicWindow{}, errors.Join(ErrStructuredEvidenceUnavailable, out.structuredCause, out.semanticCause)
	}
	input := DiscoveryFusionInput{StructuredRequested: q.Metadata != nil || q.Taxonomy != nil, ANNRequested: requestedANN,
		StructuredUnavailable: out.StructuredStatus == "failed", ANNUnavailable: out.SemanticStatus == "failed"}
	if out.StructuredStatus == "ok" || out.StructuredStatus == "partial" {
		for _, doc := range w.Evidence {
			input.Structured.Items = append(input.Structured.Items, doc.DocumentID)
		}
		input.Structured.CandidateLimited = w.CandidateLimited
	}
	if out.SemanticStatus == "ok" {
		input.ANN = &ann
	}
	fusion, err := ShapeDiscoveryCandidateFusion(input)
	if err != nil {
		return AutomaticTopicWindow{}, err
	}
	out.StructuredLimited, out.ANNLimited = fusion.StructuredLimited, fusion.ANNLimited
	if len(fusion.Documents) == 0 {
		for _, criterion := range plan.People {
			if criterion.DocumentDependent && len(criterion.People) == 0 {
				continue
			} // current directed evidence is rechecked in the structured window
			var err error
			if criterion.DocumentDependent {
				err = recheckAutomaticNamedRelative(ctx, user, criterion, s.People)
			} else {
				err = recheckAutomaticSingleRole(ctx, user, criterion, s.People)
			}
			if err != nil {
				return AutomaticTopicWindow{}, err
			}
		}
		setAutomaticEffectiveCriteria(&out, plan)
		return out, nil
	} // bounded/approximate empty, NOT proof of complete recall
	checked, err := (DiscoveryFusionStores{Evidence: s.Structured.Evidence, Revalidator: s.Structured.Revalidator, ANN: s.ANN}).
		RecheckFusedCandidates(ctx, user, fusion, annQuery)
	if err != nil {
		return AutomaticTopicWindow{}, err
	}
	groups, err := LoadFusedPassageOverlap(ctx, user, checked, w, s.SpanRanges)
	if err != nil {
		return AutomaticTopicWindow{}, err
	}
	var excerpts *ANNExcerptSource
	if annQuery != nil && s.ANNText != nil {
		excerpts = &ANNExcerptSource{Reader: s.ANNText, Query: *annQuery}
	}
	out.Items, err = s.Structured.PrepareFusedBestExcerpts(ctx, user, q, w, checked, groups, excerpts)
	if err != nil {
		return AutomaticTopicWindow{}, err
	}
	for _, criterion := range plan.People {
		if criterion.DocumentDependent && len(criterion.People) == 0 {
			continue
		} // no selected Person scope; current document/edge evidence was rechecked
		var err error
		if criterion.DocumentDependent {
			err = recheckAutomaticNamedRelative(ctx, user, criterion, s.People)
		} else {
			err = recheckAutomaticSingleRole(ctx, user, criterion, s.People)
		}
		if err != nil {
			return AutomaticTopicWindow{}, err
		}
	}
	if err := setAutomaticWindowDateChecks(&out, plan.Date, checked.Documents); err != nil {
		return AutomaticTopicWindow{}, err
	}
	setAutomaticEffectiveCriteria(&out, plan)
	if err := setAutomaticDocumentTopicChecks(&out, w); err != nil {
		return AutomaticTopicWindow{}, err
	}
	if err := setAutomaticDocumentCriteria(&out); err != nil {
		return AutomaticTopicWindow{}, err
	}
	return out, nil
}
