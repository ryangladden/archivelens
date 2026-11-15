package discovery

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

var ErrPersonSearchUnsupported = errors.New("unsupported reviewed Person search")
var ErrPersonSearchScopeChanged = errors.New("reviewed Person is no longer accessible")
var ErrPersonSearchLimit = errors.New("Person search work bound exceeded")
var ErrPersonSearchUnavailable = errors.New("Person search database unavailable")

// Only the top 20 of at most 128 checked matches are returned. The 129th
// permitted result refuses the whole response rather than hiding overflow.
const personFirstPageLimit = 20
const personWorkLimit = 128

type PersonLead struct {
	DocumentID uuid.UUID         `json:"document_id"`
	Title      string            `json:"title"`
	SourceURL  string            `json:"source_url"`
	Role       string            `json:"role"`
	Reason     string            `json:"reason"`
	ExactLabel *PersonExactLabel `json:"exact_label,omitempty"`
	Snippet    string            `json:"snippet,omitempty"`
	Pages      []int             `json:"pages,omitempty"`
}
type PersonExactLabel struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
	Tier  string `json:"tier"`
}
type PersonFirstPage struct {
	Scope               string       `json:"scope"`
	Notice              string       `json:"notice"`
	Order               string       `json:"order"`
	Leads               []PersonLead `json:"leads"`
	MoreInBoundedWindow bool         `json:"more_in_bounded_window"`
}

type PostgresPersonFirstPage struct{ DB *pgxpool.Pool }

// Search consumes the entire, explicit reviewed inventory, never a bare client ID.
// A committed repeatable-read snapshot is the response authorization boundary;
// a later revocation is observed on the next fresh request, not retroactively.
func (s PostgresPersonFirstPage) Search(ctx context.Context, owner uuid.UUID, input AssemblyRequest) (PersonFirstPage, error) {
	if owner == uuid.Nil || ValidateAssembly(input) != nil {
		return PersonFirstPage{}, ErrPersonSearchUnsupported
	}
	if len(input.AuthorAlternatives) > 0 || len(input.DocumentTypes) > 0 || input.Date != nil || input.Medium != nil || input.SemanticQuery != "" || len(input.Emotions)+len(input.Themes) > 1 {
		return PersonFirstPage{}, ErrPersonSearchUnsupported
	}
	var exact *PersonExactLabel
	if len(input.Emotions) == 1 {
		if input.Emotions[0].Match != "exact" {
			return PersonFirstPage{}, ErrPersonSearchUnsupported
		}
		exact = &PersonExactLabel{Kind: "emotion", Label: input.Emotions[0].Label, Tier: "exact"}
	}
	if len(input.Themes) == 1 {
		if input.Themes[0].Match != "exact" {
			return PersonFirstPage{}, ErrPersonSearchUnsupported
		}
		exact = &PersonExactLabel{Kind: "theme", Label: input.Themes[0].Label, Tier: "exact"}
	}
	for _, decision := range input.Decisions {
		if decision.Status == "needs_review" {
			return PersonFirstPage{}, ErrPersonSearchUnsupported
		}
	}
	var selection ReviewedPerson
	role := ""
	switch {
	case input.Author != nil && len(input.Mentioned) == 0:
		selection = *input.Author
		role = "author"
	case input.Author == nil && len(input.Mentioned) == 1:
		selection = input.Mentioned[0]
		role = "mention"
	default:
		return PersonFirstPage{}, ErrPersonSearchUnsupported
	}
	if selection.PersonID == "" || selection.Name == "" || len(selection.RelationshipToUser) > 0 || len(selection.RelationshipToAuthor) > 0 {
		return PersonFirstPage{}, ErrPersonSearchUnsupported
	}
	personID, err := uuid.Parse(selection.PersonID)
	if err != nil {
		return PersonFirstPage{}, ErrPersonSearchUnsupported
	}
	if s.DB == nil {
		return PersonFirstPage{}, ErrPersonSearchUnavailable
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return PersonFirstPage{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	// The supplied identity is merely a request: check current permission and the
	// exact canonical or owner-private alias in this SAME snapshot as every card.
	var permitted bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM persons p JOIN person_permissions pp ON pp.person_id=p.id AND pp.user_id=$1
 WHERE p.id=$2 AND (lower(p.first_name)=lower($3) OR lower(p.last_name)=lower($3)
 OR lower(concat_ws(' ',p.first_name,p.last_name))=lower($3)
 OR EXISTS(SELECT 1 FROM person_aliases a WHERE a.person_id=p.id AND a.user_id=$1 AND lower(a.alias)=lower($3))))`, owner, personID, selection.Name).Scan(&permitted)
	if err != nil {
		return PersonFirstPage{}, diagnostics.At(err)
	}
	if !permitted {
		return PersonFirstPage{}, ErrPersonSearchScopeChanged
	}
	rows, err := tx.Query(ctx, `SELECT d.id,d.title FROM documents d
 JOIN document_permissions access ON access.document_id=d.id AND access.user_id=$1
 JOIN persons_documents pd ON pd.document_id=d.id AND pd.person_id=$2 AND pd.role::text=$3
 WHERE d.upload_state='uploaded' AND d.medium='visual'
 ORDER BY d.id LIMIT $4`, owner, personID, role, personWorkLimit+1)
	if err != nil {
		return PersonFirstPage{}, diagnostics.At(err)
	}
	page := PersonFirstPage{Scope: "reviewed_person_first_page", Notice: "Checked current Person and document associations; results are bounded, not an exhaustive archive search.", Order: "Equal verified role evidence; deterministic document ID tie-break, not a relevance ranking.", Leads: []PersonLead{}}
	for rows.Next() {
		var id uuid.UUID
		var title string
		if err = rows.Scan(&id, &title); err != nil {
			break
		}
		if len(page.Leads) == personWorkLimit {
			err = ErrPersonSearchLimit
			break
		}
		page.Leads = append(page.Leads, PersonLead{DocumentID: id, Title: title, SourceURL: "/documents/" + id.String(), Role: role, Reason: "Confirmed permitted " + role + " association"})
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		if errors.Is(err, ErrPersonSearchLimit) {
			return PersonFirstPage{}, err
		}
		return PersonFirstPage{}, diagnostics.At(err)
	}
	if exact != nil {
		page.Leads, err = checkedPersonExactLabelTx(ctx, tx, owner, page.Leads, *exact)
		if err != nil {
			return PersonFirstPage{}, err
		}
		page.Scope = "reviewed_person_exact_label_first_page"
		page.Notice = "Only documents with both a checked Person role and exact selected-passage label support are shown; this bounded result is not exhaustive."
		page.Order = "Equal verified Person and exact-label evidence; deterministic document ID tie-break, not a calibrated relevance ranking."
	}
	if len(page.Leads) > personFirstPageLimit {
		page.MoreInBoundedWindow = true
		page.Leads = page.Leads[:personFirstPageLimit]
	}
	if err = tx.Commit(ctx); err != nil {
		return PersonFirstPage{}, diagnostics.At(err)
	}
	return page, nil
}
