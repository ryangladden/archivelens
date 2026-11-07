package discovery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
)

const AssemblyVersion = "discovery-review-assembly-v3"

var ErrInvalidAssembly = errors.New("invalid Discovery review assembly")

type ReviewDecision struct {
	Criterion string `json:"criterion"`
	Status    string `json:"status"` // selected, not_requested, needs_review
}

type ReviewedPerson struct {
	Name                 string   `json:"name"`
	PersonID             string   `json:"person_id"`
	RelationshipToUser   []string `json:"relationship_to_user"`
	RelationshipToAuthor []string `json:"relationship_to_author"`
}

type ReviewedDate struct {
	Before string `json:"before"`
	After  string `json:"after"`
	Hard   *bool  `json:"hard"`
	Phrase string `json:"phrase"` // mutually exclusive with absolute bounds
}

type ReviewedMedium struct {
	Phrase   string `json:"phrase"`
	Decision string `json:"decision"`
}

type ReviewedLabel struct {
	RequestedTerm string `json:"requested_term"`
	Label         string `json:"label"`
	Match         string `json:"match"`
}

// The whole inventory is explicit. No response or ID from a previous preview
// is a grant; values here are user-owned edits and must be checked again.
type AssemblyRequest struct {
	Query              string           `json:"query"`
	ReferenceDate      string           `json:"reference_date"`
	Decisions          []ReviewDecision `json:"decisions"`
	Author             *ReviewedPerson  `json:"author"`
	AuthorAlternatives []ReviewedPerson `json:"author_alternatives,omitempty"` // optional extra user-selected authors; old drafts remain valid
	Mentioned          []ReviewedPerson `json:"mentioned"`
	DocumentTypes      []string         `json:"document_types"`
	Date               *ReviewedDate    `json:"date"`
	Medium             *ReviewedMedium  `json:"medium"`
	Emotions           []ReviewedLabel  `json:"emotions"`
	Themes             []ReviewedLabel  `json:"themes"`
	SemanticQuery      string           `json:"semantic_query"`
	ConfirmUserReview  bool             `json:"confirm_user_review"`
}

type AssemblyResult struct {
	ReviewVersion        string                `json:"review_version"`
	ReferenceDate        string                `json:"reference_date"`
	Origin               string                `json:"origin"`
	Decisions            []ReviewDecision      `json:"decisions"`
	ReviewedRelativeDate *ResolvedRelativeDate `json:"reviewed_relative_date,omitempty"` // display only; never a filter
	NeedsReview          bool                  `json:"needs_review"`
	CriterionCoverage    string                `json:"criterion_coverage"`
	SearchReady          bool                  `json:"search_ready"`
}

func ParseAssemblyRequest(data []byte) (AssemblyRequest, error) {
	if len(data) == 0 || len(data) > 12288 || !utf8.Valid(data) {
		return AssemblyRequest{}, ErrInvalidAssembly
	}
	keys, err := rejectDuplicateKeys(data)
	if err != nil || (len(keys) != 12 && len(keys) != 13) || len(keys) == 13 && !keys["author_alternatives"] {
		return AssemblyRequest{}, ErrInvalidAssembly
	}
	for _, key := range []string{"query", "reference_date", "decisions", "author", "mentioned", "document_types", "date", "medium", "emotions", "themes", "semantic_query", "confirm_user_review"} {
		if !keys[key] {
			return AssemblyRequest{}, ErrInvalidAssembly
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	// Pointers distinguish required collections/strings/bools from nulls. Optional
	// author/date/medium are allowed to be null, never inferred from the worker.
	var raw struct {
		Query              *string           `json:"query"`
		ReferenceDate      *string           `json:"reference_date"`
		Decisions          *[]ReviewDecision `json:"decisions"`
		Author             *ReviewedPerson   `json:"author"`
		AuthorAlternatives *[]ReviewedPerson `json:"author_alternatives"`
		Mentioned          *[]ReviewedPerson `json:"mentioned"`
		DocumentTypes      *[]string         `json:"document_types"`
		Date               *ReviewedDate     `json:"date"`
		Medium             *ReviewedMedium   `json:"medium"`
		Emotions           *[]ReviewedLabel  `json:"emotions"`
		Themes             *[]ReviewedLabel  `json:"themes"`
		SemanticQuery      *string           `json:"semantic_query"`
		ConfirmUserReview  *bool             `json:"confirm_user_review"`
	}
	if decoder.Decode(&raw) != nil || decoder.Decode(new(any)) != io.EOF || raw.Query == nil || raw.ReferenceDate == nil || raw.Decisions == nil || raw.Mentioned == nil || raw.DocumentTypes == nil || raw.Emotions == nil || raw.Themes == nil || raw.SemanticQuery == nil || raw.ConfirmUserReview == nil || keys["author_alternatives"] && raw.AuthorAlternatives == nil {
		return AssemblyRequest{}, ErrInvalidAssembly
	}
	authors := []ReviewedPerson(nil)
	if raw.AuthorAlternatives != nil {
		authors = *raw.AuthorAlternatives
	}
	return AssemblyRequest{Query: *raw.Query, ReferenceDate: *raw.ReferenceDate, Decisions: *raw.Decisions, Author: raw.Author, AuthorAlternatives: authors,
		Mentioned: *raw.Mentioned, DocumentTypes: *raw.DocumentTypes, Date: raw.Date, Medium: raw.Medium,
		Emotions: *raw.Emotions, Themes: *raw.Themes, SemanticQuery: *raw.SemanticQuery,
		ConfirmUserReview: *raw.ConfirmUserReview}, nil
}

// ValidateAssembly rejects unmatched edits, missing category decisions, and
// unsupported criteria before any Person query. It never consumes worker
// provenance, persisted edges, arbitrary date bounds or client scores.
func ValidateAssembly(input AssemblyRequest) error {
	if !validText(input.Query, 200) || input.Query == "" || !input.ConfirmUserReview ||
		!validText(input.SemanticQuery, 200) || len(input.Decisions) != 8 || input.Mentioned == nil || input.DocumentTypes == nil || input.Emotions == nil || input.Themes == nil ||
		len(input.Mentioned) > 12 || len(input.AuthorAlternatives) > 11 || len(input.AuthorAlternatives) > 0 && input.Author == nil || len(input.Emotions) > 12 || len(input.Themes) > 16 {
		return ErrInvalidAssembly
	}
	day, err := time.Parse("2006-01-02", input.ReferenceDate)
	if err != nil || day.Year() < 3 || day.Format("2006-01-02") != input.ReferenceDate {
		return ErrInvalidAssembly
	}
	statuses := map[string]string{}
	hasCriterion, hasUnresolved := false, false
	for _, d := range input.Decisions {
		if d.Status != "selected" && d.Status != "not_requested" && d.Status != "needs_review" || statuses[d.Criterion] != "" {
			return ErrInvalidAssembly
		}
		statuses[d.Criterion] = d.Status
		if d.Status == "selected" {
			hasCriterion = true
		}
		if d.Status == "needs_review" {
			hasUnresolved = true
		}
	}
	if !hasCriterion && !hasUnresolved {
		return ErrInvalidAssembly // all-absent is not a meaningful review
	}
	for _, c := range reviewChecklist(Interpretation{}) {
		if statuses[c.Criterion] == "" {
			return ErrInvalidAssembly
		}
	}
	check := func(category string, present bool) bool {
		if present {
			return statuses[category] == "selected"
		}
		return statuses[category] != "selected"
	}
	if !check("author", input.Author != nil) || !check("mentioned_people", len(input.Mentioned) > 0) ||
		!check("document_type", len(input.DocumentTypes) > 0) || !check("date_or_time", input.Date != nil) ||
		!check("emotion", len(input.Emotions) > 0) || !check("theme", len(input.Themes) > 0) ||
		!check("semantic_context", input.SemanticQuery != "") {
		return ErrInvalidAssembly
	}
	// A requested unsupported medium can only remain unresolved. A topic-only
	// correction does not silently add it to the semantic query.
	if input.Medium == nil {
		if statuses["medium"] == "selected" {
			return ErrInvalidAssembly
		}
	} else {
		if !validMediumReview(MediumReviewRequest{Query: input.Query, ReferenceDate: input.ReferenceDate, Phrase: input.Medium.Phrase, Decision: input.Medium.Decision, ConfirmUserEdit: true}) ||
			input.Medium.Decision == "unsupported_medium" && statuses["medium"] != "needs_review" ||
			input.Medium.Decision == "topic_only" && statuses["medium"] != "not_requested" {
			return ErrInvalidAssembly
		}
	}
	if statuses["medium"] == "selected" {
		return ErrInvalidAssembly
	}
	person := func(p ReviewedPerson, author bool) bool {
		if !validText(p.Name, 160) || len(p.RelationshipToUser) > 8 ||
			len(p.RelationshipToAuthor) > 8 || author && len(p.RelationshipToAuthor) > 0 {
			return false
		}
		if p.Name == "" || p.PersonID == "" {
			// A relationship-only request has no Person identity to authorize;
			// do not accept a partial or invented name/ID as a selection.
			if p.Name != "" || p.PersonID != "" || len(p.RelationshipToUser)+len(p.RelationshipToAuthor) == 0 {
				return false
			}
		} else {
			id, err := uuid.Parse(p.PersonID)
			if err != nil || id == uuid.Nil || id.String() != p.PersonID {
				return false
			}
		}
		for _, group := range []struct {
			terms     []string
			direction string
		}{{p.RelationshipToUser, "to_user"}, {p.RelationshipToAuthor, "to_author"}} {
			seenTerms := map[string]bool{}
			for _, term := range group.terms {
				if !validText(term, 80) || term == "" {
					return false
				}
				value := NormalizeRelationship(term, group.direction)
				if value.Status != "exact" && value.Status != "class" || seenTerms[value.Value] {
					return false
				}
				seenTerms[value.Value] = true
			}
		}
		return true
	}
	if input.Author != nil && !person(*input.Author, true) {
		return ErrInvalidAssembly
	}
	for _, p := range input.AuthorAlternatives {
		if !person(p, true) {
			return ErrInvalidAssembly
		}
	}
	// Relationship-only alternatives without a selected Person cannot claim
	// distinct identities merely by repeating a synonym or reordering terms.
	// Direction stays part of the signature; no edge is inferred here.
	relationSignature := func(p ReviewedPerson) string {
		if p.PersonID != "" {
			return ""
		}
		groups := [][]string{append([]string(nil), p.RelationshipToUser...), append([]string(nil), p.RelationshipToAuthor...)}
		for index := range groups {
			direction := "to_user"
			if index == 1 {
				direction = "to_author"
			}
			for term := range groups[index] {
				groups[index][term] = NormalizeRelationship(groups[index][term], direction).Value
			}
			sort.Strings(groups[index])
		}
		return strings.Join(groups[0], "\x00") + "\x01" + strings.Join(groups[1], "\x00")
	}
	seenAuthorTerms := map[string]bool{}
	if input.Author != nil {
		if signature := relationSignature(*input.Author); signature != "" {
			seenAuthorTerms[signature] = true
		}
	}
	for _, p := range input.AuthorAlternatives {
		if signature := relationSignature(p); signature != "" {
			if seenAuthorTerms[signature] {
				return ErrInvalidAssembly
			}
			seenAuthorTerms[signature] = true
		}
	}
	seenMentionTerms := map[string]bool{}
	for _, p := range input.Mentioned {
		if signature := relationSignature(p); signature != "" {
			if seenMentionTerms[signature] {
				return ErrInvalidAssembly
			}
			seenMentionTerms[signature] = true
		}
	}
	seen := map[string]bool{}
	if input.Author != nil && input.Author.PersonID != "" {
		seen[input.Author.PersonID] = true
	}
	for _, p := range input.AuthorAlternatives {
		if p.PersonID != "" && seen[p.PersonID] {
			return ErrInvalidAssembly
		}
		if p.PersonID != "" {
			seen[p.PersonID] = true
		}
	}
	for _, p := range input.Mentioned {
		if !person(p, false) || p.PersonID != "" && seen[p.PersonID] {
			return ErrInvalidAssembly
		}
		if p.PersonID != "" {
			seen[p.PersonID] = true
		}
	}
	if len(input.DocumentTypes) > 2 {
		return ErrInvalidAssembly
	}
	seen = map[string]bool{}
	for _, kind := range input.DocumentTypes {
		if kind != "letter" && kind != "journal" || seen[kind] {
			return ErrInvalidAssembly
		}
		seen[kind] = true
	}
	if input.Date != nil {
		if input.Date.Phrase != "" {
			if input.Date.Before != "" || input.Date.After != "" || input.Date.Hard != nil ||
				!validText(input.Date.Phrase, 80) || !quotedNameInQuery(input.Query, input.Date.Phrase) {
				return ErrInvalidAssembly
			}
			if _, err := ResolveRelativeDate(input.Date.Phrase, day); err != nil {
				return ErrInvalidAssembly
			}
		} else if input.Date.Hard == nil || !validDateBoundsReview(DateBoundsReviewRequest{Query: input.Query, ReferenceDate: input.ReferenceDate, Before: input.Date.Before, After: input.Date.After, Hard: *input.Date.Hard, ConfirmUserEdit: true}) {
			return ErrInvalidAssembly
		}
	}
	emotions, themes, err := jobs.DiscoveryTaxonomyLabels()
	if err != nil {
		return err
	}
	for _, group := range []struct {
		values  []ReviewedLabel
		allowed map[string]bool
	}{{input.Emotions, emotions}, {input.Themes, themes}} {
		seen = map[string]bool{}
		for _, item := range group.values {
			if !validText(item.RequestedTerm, 80) || item.RequestedTerm == "" || !group.allowed[item.Label] ||
				(item.Match != "exact" && item.Match != "adjacent") || seen[item.Label+"\x00"+item.RequestedTerm] {
				return ErrInvalidAssembly
			}
			seen[item.Label+"\x00"+item.RequestedTerm] = true
		}
	}
	return nil
}

// AssembleReview does not persist or grant retrieval. Each selected Person is
// checked at the time this whole review is assembled; saved read/open must
// recheck again. Infrastructure failure never becomes an unknown identity.
func (s Service) AssembleReview(ctx context.Context, user uuid.UUID, input AssemblyRequest) (AssemblyResult, error) {
	return s.validateAssemblyForUser(ctx, user, input, true)
}

func (s Service) validateAssemblyForUser(ctx context.Context, user uuid.UUID, input AssemblyRequest, currentDay bool) (AssemblyResult, error) {
	if user == uuid.Nil || s.Parser == nil || s.Persons == nil {
		return AssemblyResult{}, ErrInvalidAssembly
	}
	if err := ValidateAssembly(input); err != nil {
		return AssemblyResult{}, err
	}
	if currentDay {
		now := time.Now()
		if s.Now != nil {
			now = s.Now()
		}
		if now.IsZero() || now.UTC().Format("2006-01-02") != input.ReferenceDate {
			return AssemblyResult{}, ErrStaleDateReview
		}
	}
	selector, ok := s.Persons.(PersonSelector)
	people := append([]ReviewedPerson{}, input.Mentioned...)
	people = append(people, input.AuthorAlternatives...)
	if input.Author != nil {
		people = append(people, *input.Author)
	}
	for _, person := range people {
		if person.PersonID == "" {
			continue // relationship intent is not a selected Person or edge
		}
		if !ok {
			return AssemblyResult{}, ErrInvalidAssembly
		}
		id, _ := uuid.Parse(person.PersonID) // validated above
		permitted, err := selector.CanSelect(ctx, user, person.Name, id)
		if err != nil {
			return AssemblyResult{}, err
		}
		if !permitted {
			return AssemblyResult{}, ErrInvalidAssembly
		}
	}
	needs := false
	for _, d := range input.Decisions {
		if d.Status == "needs_review" {
			needs = true
		}
	}
	result := AssemblyResult{ReviewVersion: AssemblyVersion, ReferenceDate: input.ReferenceDate, Origin: "user_review",
		Decisions: append([]ReviewDecision{}, input.Decisions...), NeedsReview: needs, CriterionCoverage: "unverified", SearchReady: false}
	if input.Date != nil && input.Date.Phrase != "" {
		frozen, _ := time.Parse("2006-01-02", input.ReferenceDate)    // validated above
		proposal, _ := ResolveRelativeDate(input.Date.Phrase, frozen) // same validated supported phrase
		result.ReviewedRelativeDate = &proposal
	}
	return result, nil
}
