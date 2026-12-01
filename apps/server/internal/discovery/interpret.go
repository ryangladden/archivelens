package discovery

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
	"github.com/ryangladden/archivelens/apps/server/internal/persons"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

const InterpretationVersion = "discovery-interpretation-v8"

var jevServingVersion = regexp.MustCompile(`^jev-[0-9]+\.[0-9]+\.[0-9]+$`)

var ErrInvalidInterpretation = errors.New("invalid Discovery interpretation")
var ErrInvalidQuery = errors.New("invalid Discovery query")

// RelationshipMapping is only a worker proposal. Go independently checks the
// source phrase, role/direction and its own versioned normalization vocabulary.
type RelationshipMapping struct {
	Raw   string `json:"raw"`
	Value string `json:"value"`
}

type PersonIntent struct {
	Name                         *string               `json:"name"`
	RelationshipToUser           []string              `json:"relationship_to_user"`
	RelationshipToAuthor         []string              `json:"relationship_to_author"`
	RelationshipToUserMappings   []RelationshipMapping `json:"relationship_to_user_mappings,omitempty"`
	RelationshipToAuthorMappings []RelationshipMapping `json:"relationship_to_author_mappings,omitempty"`
}

type TaxonomyIntent struct {
	RequestedTerm string `json:"requested_term"`
	Label         string `json:"label"`
	Match         string `json:"match"`
	Reason        string `json:"reason"`
}

type DateIntent struct {
	Before *string `json:"before"`
	After  *string `json:"after"`
	Hard   bool    `json:"hard"`
}

type Interpretation struct {
	Author                   *PersonIntent    `json:"author"`
	Mentioned                []PersonIntent   `json:"mentioned"`
	Emotions                 []TaxonomyIntent `json:"emotions"`
	Themes                   []TaxonomyIntent `json:"themes"`
	DocumentTypes            []string         `json:"document_types"`
	Date                     *DateIntent      `json:"date"`
	UnsupportedMediumPhrases []string         `json:"unsupported_medium_phrases"`
	UnresolvedTimePhrases    []string         `json:"unresolved_time_phrases"`
	SelfAuthorshipPhrase     *string          `json:"self_authorship_phrase"`
	SemanticQuery            string           `json:"semantic_query"`
}

type WorkerResult struct {
	InterpretationVersion  string         `json:"interpretation_version"`
	EmotionTaxonomyVersion string         `json:"emotion_taxonomy_version"`
	ThemeTaxonomyVersion   string         `json:"theme_taxonomy_version"`
	TaxonomyHash           string         `json:"taxonomy_hash"`
	ModelProvider          string         `json:"model_provider"`
	Model                  string         `json:"model"`
	ModelVersion           string         `json:"model_version"`
	DecisionModelProvider  string         `json:"decision_model_provider"`
	DecisionModel          string         `json:"decision_model"`
	DecisionModelVersion   string         `json:"decision_model_version"`
	GateYesThreshold       float64        `json:"gate_yes_threshold"`
	Interpretation         Interpretation `json:"interpretation"`
}

type PersonMatch struct {
	Name     string     `json:"name"`
	Status   string     `json:"status"` // absent, unresolved, ambiguous, resolved
	PersonID *uuid.UUID `json:"person_id,omitempty"`
}

type Result struct {
	WorkerResult
	RelationshipNormalizationVersion string                `json:"relationship_normalization_version"`
	RelationshipClassVersion         string                `json:"relationship_class_version"`
	TaxonomyMappingVersion           string                `json:"taxonomy_mapping_version"`
	AuthorMatch                      *PersonMatch          `json:"author_match,omitempty"`
	AuthorRelationships              *PersonRelationships  `json:"author_relationships,omitempty"`
	MentionMatches                   []PersonMatch         `json:"mention_matches"`
	MentionRelationships             []PersonRelationships `json:"mention_relationships"`
	Clarifications                   []Clarification       `json:"clarifications"`
	ClarificationRequired            bool                  `json:"clarification_required"`
	// Model/Go validation cannot prove that every requested criterion was extracted.
	// A preview is never authorization to retrieve, even with no clarifications.
	CriterionCoverage       string                 `json:"criterion_coverage"` // unverified
	SearchReady             bool                   `json:"search_ready"`       // always false in Phase 1
	ReviewContractVersion   string                 `json:"review_contract_version"`
	ReviewChecklist         []ReviewCriterion      `json:"review_checklist"`
	ReferenceDate           string                 `json:"reference_date"` // captured UTC date, not user input
	ResolvedTimeSuggestions []ResolvedRelativeDate `json:"resolved_time_suggestions"`
}

type Parser interface {
	Parse(context.Context, string, string) (WorkerResult, error)
}
type PersonResolver interface {
	Candidates(context.Context, uuid.UUID, string) ([]uuid.UUID, error)
}

type Service struct {
	Parser  Parser
	Persons PersonResolver
	Drafts  AssemblyDraftStore // optional; only configured under the preview gate
	Now     func() time.Time   // optional UTC reference clock for deterministic tests
}

func validText(value string, maximum int) bool {
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > maximum || strings.TrimSpace(value) != value {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) {
			return false
		}
	}
	return true
}

func validPerson(p PersonIntent, isAuthor bool) bool {
	if p.Name != nil && (!validText(*p.Name, 160) || *p.Name == "") {
		return false
	}
	if len(p.RelationshipToUser) > 8 || len(p.RelationshipToAuthor) > 8 || isAuthor && len(p.RelationshipToAuthor) > 0 {
		return false
	}
	if p.Name == nil && len(p.RelationshipToUser) == 0 && len(p.RelationshipToAuthor) == 0 {
		return false
	}
	for _, group := range []struct {
		phrases   []string
		mappings  []RelationshipMapping
		direction string
	}{
		{p.RelationshipToUser, p.RelationshipToUserMappings, "to_user"},
		{p.RelationshipToAuthor, p.RelationshipToAuthorMappings, "to_author"},
	} {
		if len(group.mappings) > len(group.phrases) {
			return false
		}
		for _, phrase := range group.phrases {
			if !validText(phrase, 100) || phrase == "" {
				return false
			}
		}
		seen := map[string]bool{}
		for _, mapping := range group.mappings {
			if !validText(mapping.Raw, 100) || !validText(mapping.Value, 80) || seen[mapping.Raw] {
				return false
			}
			seen[mapping.Raw] = true
			found := false
			for _, phrase := range group.phrases {
				found = found || phrase == mapping.Raw
			}
			// Known terms cannot be silently remapped. Unknown quoted terms
			// may carry a bounded, canonical MODEL proposal, never an edge.
			normalized := NormalizeRelationship(mapping.Raw, group.direction)
			canonical, allowed := persons.CanonicalRelationshipTerm(mapping.Value)
			if !found || normalized.Status == "direction_conflict" ||
				(normalized.Status == "exact" || normalized.Status == "class") && normalized.Value != mapping.Value ||
				normalized.Status == "unresolved" && (!allowed || canonical != mapping.Value) {
				return false
			}
		}
	}
	return true
}

func validDigest(version string) bool {
	if len(version) != 64 {
		return false
	}
	for _, c := range version {
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return false
		}
	}
	return true
}

func validBound(bound *string) bool {
	if bound == nil {
		return true
	}
	if !validText(*bound, 10) {
		return false
	}
	layout := "2006"
	if len(*bound) == 10 {
		layout = "2006-01-02"
	}
	if len(*bound) != 4 && len(*bound) != 10 {
		return false
	}
	parsed, err := time.Parse(layout, *bound)
	return err == nil && parsed.Year() > 0
}

// dateBoundary converts a year-only bound into the outer limit of that year.
// Before YYYY means before January 1 of YYYY; after YYYY means after December
// 31 of YYYY. Day bounds are exclusive on the specified day.
func dateBoundary(bound string, after bool) time.Time {
	if len(bound) == 4 {
		year, _ := time.Parse("2006", bound) // already validated by validBound
		if after {
			return year.AddDate(1, 0, -1)
		}
		return year
	}
	day, _ := time.Parse("2006-01-02", bound)
	return day
}

func validDateIntent(d DateIntent) bool {
	if (d.Before == nil && d.After == nil) || !validBound(d.Before) || !validBound(d.After) {
		return false
	}
	if d.Before != nil && d.After != nil {
		// There must be at least one whole calendar day strictly between bounds.
		return dateBoundary(*d.After, true).AddDate(0, 0, 1).Before(dateBoundary(*d.Before, false))
	}
	return true
}

// Validate rechecks all untrusted worker fields against the Go deployment's
// classification catalog. It never treats names or raw relationship phrases as IDs.
func Validate(result WorkerResult) error {
	if !validWorkerProvenance(result) {
		return ErrInvalidInterpretation
	}
	return ValidateEditedInterpretation(result.Interpretation)
}

func validWorkerProvenance(result WorkerResult) bool {
	return result.InterpretationVersion == InterpretationVersion &&
		result.EmotionTaxonomyVersion == "emotions-v2" && result.ThemeTaxonomyVersion == jobs.CurrentThemeTaxonomyVersion &&
		result.TaxonomyHash == jobs.ActiveClassificationTaxonomy().Hash &&
		validText(result.Model, 120) && result.Model != "" &&
		validText(result.DecisionModel, 120) && result.DecisionModel != "" &&
		result.GateYesThreshold > 0 && result.GateYesThreshold <= 1 &&
		(result.ModelProvider == "openai" && result.DecisionModelProvider == "jev" &&
			result.ModelVersion == "unavailable" && jevServingVersion.MatchString(result.DecisionModelVersion) ||
			result.ModelProvider == "ollama" && result.DecisionModelProvider == "ollama" &&
				validDigest(result.ModelVersion) && validDigest(result.DecisionModelVersion))
}

// ValidateEditedInterpretation applies the same deployed vocabulary and
// direction/date checks to a user edit, without accepting model provenance or
// a client-supplied Person ID. Identity resolution still requires the user.
func ValidateEditedInterpretation(q Interpretation) error {
	allowedEmotions, allowedThemes, err := jobs.DiscoveryTaxonomyLabels()
	if err != nil {
		return err
	}
	if q.Author != nil && !validPerson(*q.Author, true) {
		return ErrInvalidInterpretation
	}
	if len(q.Mentioned) > 12 || len(q.Emotions) > 12 || len(q.Themes) > 16 || len(q.DocumentTypes) > 2 ||
		len(q.UnsupportedMediumPhrases) > 4 || len(q.UnresolvedTimePhrases) > 4 ||
		!validText(q.SemanticQuery, 200) ||
		(!hasSearchCriterion(q) && len(q.UnsupportedMediumPhrases) == 0 &&
			len(q.UnresolvedTimePhrases) == 0 && q.SelfAuthorshipPhrase == nil) {
		return ErrInvalidInterpretation
	}
	for _, phrases := range [][]string{q.UnsupportedMediumPhrases, q.UnresolvedTimePhrases} {
		seen := map[string]bool{}
		for _, phrase := range phrases {
			if !validText(phrase, 80) || phrase == "" || seen[phrase] {
				return ErrInvalidInterpretation
			}
			seen[phrase] = true
		}
	}
	if q.SelfAuthorshipPhrase != nil && (!validText(*q.SelfAuthorshipPhrase, 80) || *q.SelfAuthorshipPhrase == "") {
		return ErrInvalidInterpretation
	}
	for _, person := range q.Mentioned {
		if !validPerson(person, false) {
			return ErrInvalidInterpretation
		}
	}
	for _, group := range []struct {
		items   []TaxonomyIntent
		allowed map[string]bool
	}{
		{q.Emotions, allowedEmotions}, {q.Themes, allowedThemes},
	} {
		for _, item := range group.items {
			if !group.allowed[item.Label] || item.Match != "exact" && item.Match != "adjacent" ||
				!validText(item.RequestedTerm, 80) || item.RequestedTerm == "" ||
				!validText(item.Reason, 200) || item.Reason == "" {
				return ErrInvalidInterpretation
			}
		}
	}
	seenTypes := map[string]bool{}
	for _, kind := range q.DocumentTypes {
		if kind != "letter" && kind != "journal" || seenTypes[kind] {
			return ErrInvalidInterpretation
		}
		seenTypes[kind] = true
	}
	if q.Date != nil && !validDateIntent(*q.Date) {
		return ErrInvalidInterpretation
	}
	return nil
}

func hasSearchCriterion(q Interpretation) bool {
	return q.Author != nil || len(q.Mentioned) > 0 || len(q.Emotions) > 0 || len(q.Themes) > 0 ||
		len(q.DocumentTypes) > 0 || q.Date != nil || q.SemanticQuery != ""
}

func (s Service) Interpret(ctx context.Context, userID uuid.UUID, query string) (Result, error) {
	query = strings.TrimSpace(query)
	if !validText(query, 200) || query == "" {
		return Result{}, ErrInvalidQuery
	}
	if userID == uuid.Nil || s.Parser == nil || s.Persons == nil {
		return Result{}, ErrInvalidInterpretation
	}
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	if now.IsZero() || now.UTC().Year() < 3 || now.UTC().Year() > 9999 {
		return Result{}, ErrInvalidInterpretation
	}
	reference := now.UTC().Format("2006-01-02")
	parsed, err := s.Parser.Parse(ctx, query, reference)
	if err != nil {
		return Result{}, err
	}
	if !validWorkerProvenance(parsed) {
		return Result{}, &diagnostics.ValidationFailure{Stage: "legacy_provenance", Reason: "invalid_worker_header", Cause: diagnostics.At(ErrInvalidInterpretation)}
	}
	if err := ValidateEditedInterpretation(parsed.Interpretation); err != nil {
		if errors.Is(err, ErrInvalidInterpretation) {
			return Result{}, &diagnostics.ValidationFailure{Stage: "legacy_criteria", Reason: "invalid_criteria", Cause: diagnostics.At(err)}
		}
		return Result{}, err
	}
	for _, phrase := range append(append([]string{}, parsed.Interpretation.UnsupportedMediumPhrases...), parsed.Interpretation.UnresolvedTimePhrases...) {
		if !quotedNameInQuery(query, phrase) {
			return Result{}, &diagnostics.ValidationFailure{Stage: "legacy_anchor", Reason: "unquoted_phrase", Cause: diagnostics.At(ErrInvalidInterpretation)} // warning must quote this query
		}
	}
	if parsed.Interpretation.SelfAuthorshipPhrase != nil &&
		!quotedNameInQuery(query, *parsed.Interpretation.SelfAuthorshipPhrase) {
		return Result{}, &diagnostics.ValidationFailure{Stage: "legacy_anchor", Reason: "unquoted_phrase", Cause: diagnostics.At(ErrInvalidInterpretation)}
	}
	if parsed.Interpretation.Date != nil {
		// Do not mutate a parser-owned result when downgrading an unconfirmed
		// hard filter. A parser stub/cache may reuse this same value.
		date := *parsed.Interpretation.Date
		parsed.Interpretation.Date = &date
	}
	blockAuthorResolution := parsed.Interpretation.SelfAuthorshipPhrase != nil ||
		len(parsed.Interpretation.UnsupportedMediumPhrases) > 0
	result := Result{WorkerResult: parsed, RelationshipNormalizationVersion: RelationshipNormalizationVersion,
		RelationshipClassVersion: RelationshipClassVersion, TaxonomyMappingVersion: TaxonomyMappingVersion,
		MentionMatches: []PersonMatch{}, MentionRelationships: []PersonRelationships{},
		CriterionCoverage: "unverified", SearchReady: false,
		ReviewContractVersion: ReviewContractVersion, ReferenceDate: reference,
		ResolvedTimeSuggestions: []ResolvedRelativeDate{}}
	for _, phrase := range result.Interpretation.UnresolvedTimePhrases {
		if resolved, err := ResolveRelativeDate(phrase, now); err == nil {
			result.ResolvedTimeSuggestions = append(result.ResolvedTimeSuggestions, resolved)
		}
	}
	if parsed.Interpretation.Author != nil {
		relationships := resolveRelationships(*parsed.Interpretation.Author)
		anchorRelationships(&relationships, query)
		result.AuthorRelationships = &relationships
		for _, relation := range relationships.ToUser {
			if isSelfRelation(relation.Raw) {
				blockAuthorResolution = true
			}
		}
		if parsed.Interpretation.Author.Name != nil && isSelfName(*parsed.Interpretation.Author.Name) {
			blockAuthorResolution = true
		}
		if blockAuthorResolution {
			match := PersonMatch{Status: "absent"}
			if parsed.Interpretation.Author.Name != nil {
				match = PersonMatch{Name: *parsed.Interpretation.Author.Name, Status: "unresolved"}
			}
			result.AuthorMatch = &match
		} else {
			match, err := s.resolve(ctx, userID, query, parsed.Interpretation.Author.Name, "author")
			if err != nil {
				return Result{}, err
			}
			result.AuthorMatch = &match
		}
		if !blockAuthorResolution {
			if candidate, err := s.resolveUserRelationship(ctx, userID, query, *parsed.Interpretation.Author, relationships, "author"); err != nil {
				return Result{}, err
			} else if candidate != nil {
				result.AuthorMatch = candidate
			}
		}
	}
	// Self is an explicit user-owned Person selection, not a stored relationship
	// label. Offer it only when the worker reported self-authorship, the query
	// itself has an author cue, and no conflicting author name/relationship was
	// proposed. A proposal still requires an explicit review choice.
	selfProposed := parsed.Interpretation.SelfAuthorshipPhrase != nil
	compatibleAuthor := true
	if author := parsed.Interpretation.Author; author != nil {
		if author.Name != nil {
			selfProposed = selfProposed || isSelfName(*author.Name)
			compatibleAuthor = isSelfName(*author.Name)
		}
		for _, relation := range author.RelationshipToUser {
			selfProposed = selfProposed || isSelfRelation(relation)
			if !isSelfRelation(relation) {
				compatibleAuthor = false
			}
		}
	}
	if selfProposed && compatibleAuthor && len(parsed.Interpretation.UnsupportedMediumPhrases) == 0 &&
		selfAuthorshipCue.MatchString(query) {
		if resolver, ok := s.Persons.(interface {
			SelfPerson(context.Context, uuid.UUID) (*PersonMatch, error)
		}); ok {
			self, err := resolver.SelfPerson(ctx, userID)
			if err != nil {
				return Result{}, err
			}
			if self != nil {
				result.AuthorMatch = self
			}
		}
	}
	if selfProposed && result.AuthorMatch == nil {
		result.AuthorMatch = &PersonMatch{Status: "absent"}
	}
	for _, mention := range parsed.Interpretation.Mentioned {
		relationships := resolveRelationships(mention)
		anchorRelationships(&relationships, query)
		result.MentionRelationships = append(result.MentionRelationships, relationships)
		match, err := s.resolve(ctx, userID, query, mention.Name, "mentioned")
		if err != nil {
			return Result{}, err
		}
		if candidate, err := s.resolveUserRelationship(ctx, userID, query, mention, relationships, "mentioned"); err != nil {
			return Result{}, err
		} else if candidate != nil {
			match = *candidate
		}
		result.MentionMatches = append(result.MentionMatches, match)
	}
	droppedType, droppedTaxonomy, downgradedMapping := anchorRequestedCriteria(&result.Interpretation, query)
	result.Clarifications = interpretationClarifications(result)
	seen := map[string]bool{}
	if droppedType {
		seen["unanchored_document_type"] = true
	}
	if droppedTaxonomy {
		seen["unanchored_taxonomy_term"] = true
	}
	if downgradedMapping {
		seen["taxonomy_mapping_requires_review"] = true
	}
	for _, clarification := range result.Clarifications {
		seen[clarification.Code] = true
	}
	if !dateBoundsQuoted(query, result.Interpretation.Date) || !dateBoundsCoverQuery(query, result.Interpretation.Date) {
		seen["date_requires_clarification"] = true
	}
	if len(result.Interpretation.UnresolvedTimePhrases) > 0 {
		seen["unresolved_time_requires_review"] = true
	}
	if seen["date_requires_clarification"] || seen["unresolved_time_requires_review"] {
		// No model-guessed clock or inferred bound becomes a validated filter.
		result.Interpretation.Date = nil
	} else if result.Interpretation.Date != nil {
		userRequestedHard := explicitHardDateCue(query, result.Interpretation.Date)
		if result.Interpretation.Date.Hard && !userRequestedHard {
			// Hard exclusion requires a date-scoped cue, not a nearby "only"
			// for a different criterion or the model's confidence.
			result.Interpretation.Date.Hard = false
			seen["hard_date_requires_confirmation"] = true
		} else if userRequestedHard && !result.Interpretation.Date.Hard {
			// Do not silently elevate a soft model output to hard, either.
			seen["hard_date_requires_confirmation"] = true
		}
	}
	result.Clarifications = orderedClarifications(seen)
	result.ClarificationRequired = len(result.Clarifications) > 0
	result.ReviewChecklist = reviewChecklist(result.Interpretation)
	return result, nil
}

// One exact, role-anchored relationship may offer an accessible Person from
// the user's confirmed self edge. It is a suggestion, never a selected ID.
func (s Service) resolveUserRelationship(ctx context.Context, userID uuid.UUID, query string, person PersonIntent, relations PersonRelationships, role string) (*PersonMatch, error) {
	if person.Name != nil || len(relations.ToAuthor) > 0 || len(relations.ToUser) != 1 ||
		relations.ToUser[0].Status != "exact" || !roleRelationshipQuoted(query, relations.ToUser[0].Raw, role) {
		return nil, nil
	}
	resolver, ok := s.Persons.(interface {
		RelationshipPerson(context.Context, uuid.UUID, string, string) (*PersonMatch, error)
	})
	if !ok {
		return nil, nil
	}
	return resolver.RelationshipPerson(ctx, userID, relations.ToUser[0].Value, relations.ToUser[0].Raw)
}

func (s Service) resolve(ctx context.Context, userID uuid.UUID, query string, name *string, role string) (PersonMatch, error) {
	if name == nil {
		return PersonMatch{Status: "absent"}, nil
	}
	match := PersonMatch{Name: *name, Status: "unresolved"}
	if !roleNameQuoted(query, *name, role) {
		return match, nil // model may not invent a name or swap author/mention roles
	}
	candidates, err := s.Persons.Candidates(ctx, userID, *name)
	if err != nil {
		return PersonMatch{}, err
	}
	if len(candidates) > 1 {
		match.Status = "ambiguous"
	}
	if len(candidates) == 1 {
		match.Status = "resolved"
		match.PersonID = &candidates[0]
	}
	return match, nil
}
