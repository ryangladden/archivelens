package discovery

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
)

var ErrTaxonomyWorkLimit = errors.New("taxonomy work limit exceeded")
var ErrTaxonomyUnsupported = errors.New("unsupported taxonomy criteria")
var ErrTaxonomyEvidenceUnavailable = errors.New("taxonomy evidence unavailable")

type TaxonomyLeadSupport struct {
	Kind   string `json:"kind"`
	Label  string `json:"label"`
	Tier   string `json:"tier"`
	Reason string `json:"reason"`
}
type TaxonomyLead struct {
	DocumentID uuid.UUID             `json:"document_id"`
	Title      string                `json:"title"`
	Snippet    string                `json:"snippet"`
	Pages      []int                 `json:"pages"`
	SourceURL  string                `json:"source_url"`
	Support    []TaxonomyLeadSupport `json:"support"`
}
type TaxonomySearchPage struct {
	Scope      string         `json:"scope"`
	Notice     string         `json:"notice"`
	Order      string         `json:"order"`
	Leads      []TaxonomyLead `json:"leads"`
	NextCursor *string        `json:"next_cursor"`
}

func taxonomyPage() TaxonomySearchPage {
	return TaxonomySearchPage{Scope: "limited_taxonomy_evidence", Notice: "Classifier-labelled passages in currently accessible, completely classified visual documents. Not natural-language story discovery, semantic relevance, a generated narrative, or an exhaustive archive result.", Order: "More requested categories supported by the same selected passage first; document ID breaks ties. No relevance percentage.", Leads: []TaxonomyLead{}}
}
func projectTaxonomyPage(docs []StructuredEvidence, excerpts []StructuredPassageText, supports [][]taxonomyCursorCriterion, next string) (TaxonomySearchPage, error) {
	result := taxonomyPage()
	if len(docs) != len(excerpts) || len(docs) != len(supports) {
		return TaxonomySearchPage{}, ErrTaxonomyEvidenceUnavailable
	}
	for i, doc := range docs {
		excerpt := excerpts[i]
		if doc.DocumentID == uuid.Nil || doc.Title == "" || excerpt.DocumentID != doc.DocumentID || excerpt.Snippet == "" || excerpt.PagesLimited || len(supports[i]) == 0 {
			return TaxonomySearchPage{}, ErrTaxonomyEvidenceUnavailable
		}
		lead := TaxonomyLead{DocumentID: doc.DocumentID, Title: doc.Title, Snippet: excerpt.Snippet, Pages: append([]int{}, excerpt.Pages...), SourceURL: fmt.Sprintf("/documents/%s", doc.DocumentID), Support: []TaxonomyLeadSupport{}}
		if len(excerpt.Pages) > 0 {
			lead.SourceURL = fmt.Sprintf("/documents/%s#page=%d", doc.DocumentID, excerpt.Pages[0])
		}
		for _, s := range supports[i] {
			if s.Match != "exact" || s.Label == "" || (s.Kind != ScoreEmotion && s.Kind != ScoreTheme) {
				return TaxonomySearchPage{}, ErrTaxonomyEvidenceUnavailable
			}
			lead.Support = append(lead.Support, TaxonomyLeadSupport{Kind: string(s.Kind), Label: s.Label, Tier: "exact", Reason: "The current classifier assigned this label to the selected passage."})
		}
		result.Leads = append(result.Leads, lead)
	}
	if next != "" {
		result.NextCursor = &next
	}
	return result, nil
}

// SearchExactTaxonomy never invokes the interpreter; only one explicit label
// per deployed category is accepted. The first empty checked snapshot stores
// no window. Any failure returns no projected page or ticket.
func (s PostgresAutomaticWindows) SearchExactTaxonomy(ctx context.Context, owner uuid.UUID, theme, emotion string, pageSize int) (TaxonomySearchPage, error) {
	if owner == uuid.Nil || pageSize < 1 || pageSize > MaxResultPageSize || theme == "" && emotion == "" {
		return TaxonomySearchPage{}, ErrTaxonomyUnsupported
	}
	emotions, themes, err := jobs.DiscoveryTaxonomyLabels()
	if err != nil {
		return TaxonomySearchPage{}, ErrTaxonomyEvidenceUnavailable
	}
	if theme != "" && !themes[theme] || emotion != "" && !emotions[emotion] {
		return TaxonomySearchPage{}, ErrTaxonomyUnsupported
	}
	plan := AutomaticCriteriaPlan{Query: "explicit-taxonomy-exact-v1"}
	if theme != "" {
		plan.Themes = []AutomaticTaxonomyCriterion{{RequestedTerm: theme, Label: theme, Match: "exact"}}
	}
	if emotion != "" {
		plan.Emotions = []AutomaticTaxonomyCriterion{{RequestedTerm: emotion, Label: emotion, Match: "exact"}}
	}
	created, err := s.createOriginalTaxonomyWindow(ctx, owner, plan, pageSize)
	if err != nil {
		return TaxonomySearchPage{}, err
	}
	if len(created.first.items) == 0 {
		return taxonomyPage(), nil
	}
	supports := make([][]taxonomyCursorCriterion, 0, len(created.first.items))
	for _, item := range created.first.items {
		supports = append(supports, item.supports)
	}
	return projectTaxonomyPage(created.first.metadata, created.first.excerpts, supports, created.nextTicket)
}
func (s PostgresAutomaticWindows) ContinueExactTaxonomy(ctx context.Context, owner uuid.UUID, ticket string) (TaxonomySearchPage, error) {
	page, err := s.readCurrentTaxonomyPage(ctx, owner, ticket)
	if err != nil {
		return TaxonomySearchPage{}, err
	}
	return projectTaxonomyPage(page.metadata, page.excerpts, page.supports, page.nextTicket)
}
