package discoveryquery

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"reflect"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
)

const (
	AssistedCriteriaProposalVersion = "discovery-query-criteria-proposal-v1"
	AssistedExtractionPromptVersion = "discovery-query-extraction-v1"
	AssistedDecisionPromptVersion   = "discovery-query-decisions-v1"
	MaxAssistedQueryCodePoints      = 200
	MaxAssistedInspectionBytes      = 512 << 10
	MaxAssistedModelCalls           = 12
	MaxAssistedQuestions            = 226
	MaxAssistedQuestionsPerCall     = 24
)

var ErrInvalidAssistedProposal = errors.New("invalid Discovery criteria proposal")

// ModelCallInspection contains only the exact provider request payload (no
// endpoint, headers, credentials or provider response envelope) and the
// bounded schema-parsed output captured while making that call.
type ModelCallInspection struct {
	Stage         string          `json:"stage"`
	Batch         int             `json:"batch,omitempty"`
	BatchCount    int             `json:"batch_count,omitempty"`
	Provider      string          `json:"provider"`
	Model         string          `json:"model"`
	ModelVersion  string          `json:"model_version"`
	PromptVersion string          `json:"prompt_version"`
	Input         json.RawMessage `json:"input"`
	Output        json.RawMessage `json:"output"`
}

type AssistedWorkerResult struct {
	discovery.WorkerResult
	AuthorAlternatives []string              `json:"author_alternatives"`
	DecisionComplete   bool                  `json:"decision_complete"`
	Inspection         []ModelCallInspection `json:"inspection"`
}

type AssistedStageProvenance struct {
	Provider      string `json:"provider"`
	Model         string `json:"model"`
	ModelVersion  string `json:"model_version"`
	PromptVersion string `json:"prompt_version"`
}

type AssistedProvenance struct {
	Interpretation AssistedStageProvenance `json:"interpretation"`
	Decision       AssistedStageProvenance `json:"decision"`
}

type AssistedFieldResult struct {
	Field        string `json:"field"`
	Value        string `json:"value,omitempty"`
	SourcePhrase string `json:"source_phrase,omitempty"`
	Status       string `json:"status"` // proposed, rejected, unresolved, unserved
	ReasonCode   string `json:"reason_code"`
}

type AssistedCriteriaProposal struct {
	ProposalVersion  string                `json:"proposal_version"`
	ReferenceDate    string                `json:"reference_date"`
	Query            string                `json:"query"`
	Coverage         string                `json:"criterion_coverage"`
	CoverageNotice   string                `json:"coverage_notice"`
	Provenance       AssistedProvenance    `json:"provenance"`
	ProposedCriteria Criteria              `json:"proposed_criteria"`
	Fields           []AssistedFieldResult `json:"fields"`
	Inspection       []ModelCallInspection `json:"inspection"`
}

type AssistedTranslationOptions struct {
	Policy        Policy
	Emotions      map[string]bool
	Themes        map[string]bool
	Relationships map[string]bool
}

var assistedRelativeDateCue = regexp.MustCompile(`(?i)\b(?:last|next|this)\s+(?:year|month|week|summer|winter|spring|fall|autumn)\b|\b(?:the\s+)?\d{4}s\b`)
var assistedExplicitDateCue = regexp.MustCompile(`(?i)\b(?:before|after|between|from|during|in|on|since|until|through|prior to|earlier than|later than)\s+(?:\d{4}(?:-\d{2}-\d{2})?|the\s+\d{4}s)\b`)
var assistedNegatedDatePrefix = regexp.MustCompile(`(?i)\b(?:not|never|exclude|excluding|except|without|don['’]t)\b[^.;?!]{0,200}$`)
var assistedLooseDateCue = regexp.MustCompile(`(?i)\b(?:(?:around|circa|approximately|roughly|about)\s+)?(?:early|mid|late)\s+\d{4}s?\b|\b(?:around|circa|approximately|roughly|about)\s+\d{4}s?\b`)
var assistedYearToken = regexp.MustCompile(`\b\d{4}s?\b`)
var assistedDateToken = `\d{4}(?:-\d{2}-\d{2})?`
var inclusiveDateRangePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\bfrom\s+(` + assistedDateToken + `)\s+through\s+(` + assistedDateToken + `)\b`),
	regexp.MustCompile(`(?i)\bbetween\s+(` + assistedDateToken + `)\s+and\s+(` + assistedDateToken + `)\s*,?\s+inclusive\b`),
}
var inclusiveSingleDatePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b(?:during|in)\s+(` + assistedDateToken + `)\b`),
	regexp.MustCompile(`(?i)\bon\s+(\d{4}-\d{2}-\d{2})\b`),
}
var unsupportedMediumCue = regexp.MustCompile(`(?i)\b(?:audio|video|interview|podcast|recording|recorded|visual|typed|handwritten|typewritten|script|spoken|voice|film|movie)\b`)
var unsupportedDocumentTypeCue = regexp.MustCompile(`(?i)\b(?:e-?mails?|photographs?|photos?|pictures?|images?|postcards?|telegrams?|memos?|manuscripts?|books?|newspapers?|magazines?)\b`)
var assistedNameAlternativeSeparator = regexp.MustCompile(`(?i)\s+(?:and|or)\s+|,\s*`)
var assistedNameSuffix = regexp.MustCompile(`(?i)^(?:jr\.?|sr\.?|ii|iii|iv)$`)
var nameRoleCues = map[string]*regexp.Regexp{
	"author":  regexp.MustCompile(`(?i)\b(?:by|from)\b`),
	"mention": regexp.MustCompile(`(?i)\b(?:mentioning|mentions|mention|named)\b`),
}

func ValidAssistedQuery(query string) bool { return validAssistedQuery(query) }

func ParseAssistedSuggestionRequest(data []byte) (string, error) {
	if len(data) == 0 || len(data) > 4<<10 || !json.Valid(data) || duplicateJSONKeys(data) != nil {
		return "", ErrInvalidAssistedProposal
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	var input struct {
		Query *string `json:"query"`
	}
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || input.Query == nil || !validAssistedQuery(*input.Query) {
		return "", ErrInvalidAssistedProposal
	}
	return *input.Query, nil
}

func validAssistedQuery(query string) bool {
	if !utf8.ValidString(query) || strings.TrimSpace(query) == "" || utf8.RuneCountInString(query) > MaxAssistedQueryCodePoints {
		return false
	}
	for _, r := range query {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func validAssistedWorkerHeader(result discovery.WorkerResult) bool {
	validModel := func(value string) bool { return value != "" && validText(value, 120) }
	validVersion := func(value string) bool {
		if len(value) != 64 {
			return false
		}
		for _, c := range value {
			if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
				return false
			}
		}
		return true
	}
	validJevVersion := regexp.MustCompile(`^jev-[0-9]+\.[0-9]+\.[0-9]+$`)
	if result.InterpretationVersion != discovery.InterpretationVersion ||
		result.EmotionTaxonomyVersion != "emotions-v2" || result.ThemeTaxonomyVersion != jobs.CurrentThemeTaxonomyVersion ||
		result.TaxonomyHash != jobs.ActiveClassificationTaxonomy().Hash ||
		!validModel(result.Model) || !validModel(result.DecisionModel) ||
		result.GateYesThreshold < 0 || result.GateYesThreshold > 1 {
		return false
	}
	if result.ModelProvider == "openai" && result.DecisionModelProvider == "jev" {
		return result.ModelVersion == "unavailable" && validJevVersion.MatchString(result.DecisionModelVersion)
	}
	return result.ModelProvider == "ollama" && result.DecisionModelProvider == "ollama" &&
		validVersion(result.ModelVersion) && validVersion(result.DecisionModelVersion)
}

func validAssistedInterpretation(input discovery.Interpretation) bool {
	if len(input.Mentioned) > 12 || len(input.Emotions) > 12 || len(input.Themes) > 16 || len(input.DocumentTypes) > 2 ||
		len(input.UnsupportedMediumPhrases) > 4 || len(input.UnresolvedTimePhrases) > 4 || !validText(input.SemanticQuery, 200) {
		return false
	}
	if input.Author != nil && !validAssistedPerson(*input.Author) {
		return false
	}
	for _, person := range input.Mentioned {
		if !validAssistedPerson(person) {
			return false
		}
	}
	for _, item := range append(append([]discovery.TaxonomyIntent{}, input.Emotions...), input.Themes...) {
		if !validText(item.RequestedTerm, 80) || !validText(item.Label, 100) ||
			!validText(item.Match, 16) || !validText(item.Reason, 200) {
			return false
		}
	}
	for _, kind := range input.DocumentTypes {
		if !validText(kind, 80) {
			return false
		}
	}
	for _, phrase := range append(append([]string{}, input.UnsupportedMediumPhrases...), input.UnresolvedTimePhrases...) {
		if !validText(phrase, 80) {
			return false
		}
	}
	if input.SelfAuthorshipPhrase != nil && !validText(*input.SelfAuthorshipPhrase, 80) {
		return false
	}
	if input.Date != nil {
		for _, bound := range []*string{input.Date.Before, input.Date.After} {
			if bound != nil && !validAssistedDateBound(*bound) {
				return false
			}
		}
		if input.Date.Before == nil && input.Date.After == nil {
			return false
		}
	}
	return true
}

func validAssistedPerson(person discovery.PersonIntent) bool {
	if person.Name != nil && (*person.Name == "" || !validText(*person.Name, 160)) {
		return false
	}
	if person.Name == nil && len(person.RelationshipToUser) == 0 && len(person.RelationshipToAuthor) == 0 &&
		len(person.RelationshipToUserMappings) == 0 && len(person.RelationshipToAuthorMappings) == 0 {
		return false
	}
	for _, values := range [][]string{person.RelationshipToUser, person.RelationshipToAuthor} {
		if len(values) > 8 {
			return false
		}
		seen := map[string]bool{}
		for _, value := range values {
			if !validText(value, 100) || value == "" || seen[value] {
				return false
			}
			seen[value] = true
		}
	}
	for _, mappings := range [][]discovery.RelationshipMapping{person.RelationshipToUserMappings, person.RelationshipToAuthorMappings} {
		if len(mappings) > 8 {
			return false
		}
		seen := map[string]bool{}
		for _, mapping := range mappings {
			if !validText(mapping.Raw, 100) || !validText(mapping.Value, 80) || mapping.Raw == "" || mapping.Value == "" || seen[mapping.Raw] {
				return false
			}
			seen[mapping.Raw] = true
		}
	}
	return true
}

func validAssistedDateBound(value string) bool {
	if !validText(value, 10) || len(value) != 4 && len(value) != 10 {
		return false
	}
	layout := "2006"
	if len(value) == 10 {
		layout = "2006-01-02"
	}
	_, err := time.Parse(layout, value)
	return err == nil
}

func isSelfName(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "i", "me", "myself", "self":
		return true
	default:
		return false
	}
}

func isRelationshipPhrase(value string) bool {
	candidates := []string{strings.TrimSpace(value)}
	if strings.HasPrefix(strings.ToLower(candidates[0]), "the ") {
		candidates = append(candidates, strings.TrimSpace(candidates[0][4:]))
	}
	for _, candidate := range candidates {
		for _, direction := range []string{"to_user", "to_author"} {
			term := discovery.NormalizeRelationship(candidate, direction)
			if term.Status == "exact" || term.Status == "class" {
				return true
			}
		}
	}
	return false
}

func makeField(field, value, phrase, status, reason string) AssistedFieldResult {
	return AssistedFieldResult{Field: field, Value: value, SourcePhrase: phrase, Status: status, ReasonCode: reason}
}

func TranslateAssistedProposal(query, referenceDate string, worker AssistedWorkerResult, options AssistedTranslationOptions) (AssistedCriteriaProposal, error) {
	if !validAssistedQuery(query) || len(referenceDate) != 10 {
		return AssistedCriteriaProposal{}, ErrInvalidAssistedProposal
	}
	if parsed, err := time.Parse("2006-01-02", referenceDate); err != nil || parsed.Format("2006-01-02") != referenceDate ||
		!validAssistedWorkerHeader(worker.WorkerResult) || !validAssistedInterpretation(worker.Interpretation) ||
		len(worker.AuthorAlternatives) > options.Policy.Limits.MaxNamesPerRole ||
		!validAssistedInspection(worker.Inspection, query, referenceDate, worker, options) ||
		!validAssistedDecisionEvidence(worker, options) ||
		!worker.DecisionComplete && (len(worker.Interpretation.Emotions) > 0 || len(worker.Interpretation.Themes) > 0) {
		return AssistedCriteriaProposal{}, ErrInvalidAssistedProposal
	}

	criteria := Criteria{
		Authors:  PersonCriteria{Names: []string{}, RelationshipToUser: ""},
		Mentions: MentionCriteria{Names: []string{}, RelationshipToAuthor: "", RelationshipsToUser: []string{}},
		Feelings: TaxonomyCriteria{ExactLabels: []string{}, Adjacent: []string{}},
		Themes:   TaxonomyCriteria{ExactLabels: []string{}, Adjacent: []string{}},
	}
	fields := []AssistedFieldResult{}
	structured := false
	addValue := func(field, value, phrase, status, reason string) {
		fields = append(fields, makeField(field, value, phrase, status, reason))
		if status == "proposed" && field != "context" {
			structured = true
		}
	}
	add := func(field, phrase, status, reason string) { addValue(field, "", phrase, status, reason) }
	appendName := func(role, name string) {
		field := role + ".names"
		if !validText(name, 160) || name == "" {
			add(field, "", "rejected", "invalid_name")
			return
		}
		phrase, quoted := literalPhrase(query, name)
		if quoted && isRelationshipPhrase(name) {
			add(field, phrase, "unresolved", "relationship_phrase_is_not_person_identity")
			return
		}
		if !quoted || !roleNameAnchored(query, name, role) {
			add(field, phrase, "rejected", "name_role_not_anchored")
			return
		}
		if isSelfName(name) {
			add(field, phrase, "unresolved", "self_identity_requires_user_selection")
			return
		}
		names := &criteria.Mentions.Names
		if role == "author" {
			names = &criteria.Authors.Names
		}
		if len(*names) >= options.Policy.Limits.MaxNamesPerRole {
			add(field, phrase, "rejected", "name_selection_limit_exceeded")
			return
		}
		for _, existing := range *names {
			if strings.EqualFold(existing, name) {
				add(field, phrase, "rejected", "duplicate_name")
				return
			}
		}
		*names = append(*names, name)
		addValue(field, name, phrase, "proposed", "quoted_role_name")
	}
	appendAlternatives := func(role, name string) {
		parts := splitAssistedNameAlternatives(name)
		if len(parts) == 0 {
			appendName(role, name)
			return
		}
		for _, part := range parts {
			appendName(role, part)
		}
	}
	if worker.Interpretation.Author != nil && worker.Interpretation.Author.Name != nil {
		appendAlternatives("author", *worker.Interpretation.Author.Name)
	}
	for _, name := range worker.AuthorAlternatives {
		appendAlternatives("author", name)
	}
	for _, mention := range worker.Interpretation.Mentioned {
		if mention.Name != nil {
			appendAlternatives("mention", *mention.Name)
		}
	}

	appendRelationship := func(field, raw, direction, role string) {
		phrase, quoted := literalPhrase(query, raw)
		if !quoted || !relationshipRoleAnchored(query, raw, direction, role) {
			add(field, phrase, "unresolved", "relationship_role_or_direction_unverified")
			return
		}
		term := discovery.NormalizeRelationship(raw, direction)
		if term.Status != "exact" && term.Status != "class" || term.Value == "family" || !options.Relationships[term.Value] {
			add(field, phrase, "unresolved", "relationship_requires_manual_review")
			return
		}
		target := &criteria.Authors.RelationshipToUser
		if field == "mentions.relationship_to_user" {
			target = nil // assigned as the bounded relationship list below
		}
		if field == "mentions.relationship_to_author" {
			target = &criteria.Mentions.RelationshipToAuthor
		}
		if target != nil {
			if *target != "" && *target != term.Value {
				add(field, phrase, "unresolved", "multiple_values_need_manual_review")
				return
			}
			*target = term.Value
		} else {
			if len(criteria.Mentions.RelationshipsToUser) > 0 && criteria.Mentions.RelationshipsToUser[0] != term.Value {
				add(field, phrase, "unresolved", "multiple_values_need_manual_review")
				return
			}
			if len(criteria.Mentions.RelationshipsToUser) == 0 {
				criteria.Mentions.RelationshipsToUser = []string{term.Value}
			}
		}
		addValue(field, term.Value, phrase, "proposed", "quoted_relationship_direction")
	}
	if worker.Interpretation.Author != nil {
		for _, raw := range worker.Interpretation.Author.RelationshipToUser {
			appendRelationship("authors.relationship_to_user", raw, "to_user", "author")
		}
		for _, raw := range worker.Interpretation.Author.RelationshipToAuthor {
			phrase, _ := literalPhrase(query, raw)
			add("authors.relationship_to_user", phrase, "rejected", "invalid_relationship_direction")
		}
	}
	for _, mention := range worker.Interpretation.Mentioned {
		for _, raw := range mention.RelationshipToUser {
			appendRelationship("mentions.relationship_to_user", raw, "to_user", "mention")
		}
		for _, raw := range mention.RelationshipToAuthor {
			appendRelationship("mentions.relationship_to_author", raw, "to_author", "mention")
		}
	}
	// Worker-proposed relationship mappings are not evidence and only known,
	// versioned Go mappings may enter the manual form.
	appendUnappliedMappings := func(person discovery.PersonIntent, field string) {
		for _, mapping := range append(append([]discovery.RelationshipMapping{}, person.RelationshipToUserMappings...), person.RelationshipToAuthorMappings...) {
			phrase, quoted := literalPhrase(query, mapping.Raw)
			if quoted {
				add(field, phrase, "unresolved", "model_relationship_mapping_not_applied")
			} else {
				add(field, "", "rejected", "unquoted_relationship_mapping")
			}
		}
	}
	if worker.Interpretation.Author != nil {
		appendUnappliedMappings(*worker.Interpretation.Author, "authors.relationship_to_user")
	}
	for _, mention := range worker.Interpretation.Mentioned {
		appendUnappliedMappings(mention, "mentions.relationships")
	}

	appendTypes := func() {
		seen := map[string]bool{}
		for _, kind := range worker.Interpretation.DocumentTypes {
			field := "document_type"
			if kind != "letter" && kind != "journal" {
				phrase, quoted := literalPhrase(query, kind)
				if quoted && unsupportedDocumentTypeCue.MatchString(phrase) {
					add(field, phrase, "unserved", "unsupported_document_type")
				} else {
					add(field, phrase, "rejected", "invalid_document_type")
				}
				continue
			}
			if seen[kind] {
				add(field, "", "rejected", "invalid_or_duplicate_document_type")
				continue
			}
			seen[kind] = true
			phrase, anchored := literalTypePhrase(query, kind)
			if !anchored {
				add(field, "", "rejected", "document_type_not_quoted")
				continue
			}
			if criteria.DocumentType != "" && criteria.DocumentType != kind {
				add(field, phrase, "unresolved", "multiple_values_need_manual_review")
				continue
			}
			criteria.DocumentType = kind
			addValue(field, kind, phrase, "proposed", "quoted_document_type")
		}
	}
	appendTypes()
	for _, match := range unsupportedDocumentTypeCue.FindAllString(query, -1) {
		if !hasSourcePhrase(fields, "document_type", match) {
			add("document_type", match, "unserved", "unsupported_document_type")
		}
		structured = true
	}

	appendTaxonomy := func(kind string, items []discovery.TaxonomyIntent, vocabulary map[string]bool, exact, adjacent *[]string) {
		start := len(fields)
		selected := map[string]string{}
		fieldIndex := map[string]int{}
		conflicted := map[string]bool{}
		for _, item := range items {
			match := item.Match
			field := kind + ".selection"
			if match == "exact" || match == "adjacent" {
				field = kind + "." + match + "_labels"
			}
			phrase, quoted := literalPhrase(query, item.RequestedTerm)
			if match != "exact" && match != "adjacent" {
				add(field, phrase, "rejected", "invalid_taxonomy_match")
				continue
			}
			if !vocabulary[item.Label] {
				add(field, phrase, "rejected", "unsupported_taxonomy_label")
				continue
			}
			if !quoted || !taxonomyPhraseAnchored(query, item.RequestedTerm, kind) {
				add(field, phrase, "rejected", "taxonomy_source_not_anchored")
				continue
			}
			if match == "exact" && !approvedExactSuggestion(item.RequestedTerm, item.Label) {
				add(field, phrase, "unresolved", "exact_mapping_requires_manual_review")
				continue
			}
			if previous, exists := selected[item.Label]; exists {
				if previous != match {
					conflicted[item.Label] = true
					previousIndex := fieldIndex[item.Label]
					fields[previousIndex].Status = "rejected"
					fields[previousIndex].ReasonCode = "exact_adjacent_conflict"
					add(field, phrase, "rejected", "exact_adjacent_conflict")
				} else {
					add(field, phrase, "rejected", "duplicate_label")
				}
				continue
			}
			selected[item.Label] = match
			fieldIndex[item.Label] = len(fields)
			if match == "exact" {
				*exact = append(*exact, item.Label)
			} else {
				*adjacent = append(*adjacent, item.Label)
			}
			addValue(field, item.Label, phrase, "proposed", "quoted_taxonomy_intent")
		}
		if len(*exact)+len(*adjacent) > options.Policy.Limits.MaxAdjacentLabelsPerKind+1 {
			*exact, *adjacent = []string{}, []string{}
			for index := start; index < len(fields); index++ {
				if fields[index].Status == "proposed" {
					fields[index].Status = "rejected"
					fields[index].ReasonCode = "taxonomy_selection_limit_exceeded"
				}
			}
		}
		if len(conflicted) > 0 {
			filteredExact, filteredAdjacent := []string{}, []string{}
			for _, label := range *exact {
				if !conflicted[label] {
					filteredExact = append(filteredExact, label)
				}
			}
			for _, label := range *adjacent {
				if !conflicted[label] {
					filteredAdjacent = append(filteredAdjacent, label)
				}
			}
			*exact, *adjacent = filteredExact, filteredAdjacent
		}
	}
	if worker.DecisionComplete {
		appendTaxonomy("feelings", worker.Interpretation.Emotions, options.Emotions, &criteria.Feelings.ExactLabels, &criteria.Feelings.Adjacent)
		appendTaxonomy("themes", worker.Interpretation.Themes, options.Themes, &criteria.Themes.ExactLabels, &criteria.Themes.Adjacent)
	} else {
		add("feelings.selection", "", "unresolved", "decision_stage_incomplete")
		add("themes.selection", "", "unresolved", "decision_stage_incomplete")
	}

	for _, raw := range worker.Interpretation.UnsupportedMediumPhrases {
		phrase, quoted := literalPhrase(query, raw)
		if quoted {
			add("medium", phrase, "unserved", "unsupported_medium")
		} else {
			add("medium", "", "rejected", "unquoted_unsupported_medium")
		}
	}
	dateCues := assistedDateCues(query)
	datePhrase, dateMin, dateMax, inclusiveDate := explicitInclusiveDate(query)
	if inclusiveDate {
		if _, ok, err := parseDateRange(dateMin, dateMax); err == nil && ok {
			criteria.Date = DateCriteria{Min: dateMin, Max: dateMax}
			addValue("date", dateMin+"|"+dateMax, datePhrase, "proposed", "explicit_inclusive_date_range")
		} else {
			inclusiveDate = false
		}
	}
	for _, raw := range worker.Interpretation.UnresolvedTimePhrases {
		phrase, quoted := literalPhrase(query, raw)
		if quoted {
			add("date", phrase, "unresolved", "relative_or_ambiguous_date")
		} else {
			add("date", "", "rejected", "unquoted_date_phrase")
		}
	}
	if worker.Interpretation.Date != nil {
		for _, direction := range []struct {
			name  string
			bound *string
		}{{"before", worker.Interpretation.Date.Before}, {"after", worker.Interpretation.Date.After}} {
			if direction.bound == nil {
				continue
			}
			phrase, quoted := literalPhrase(query, direction.name+" "+*direction.bound)
			if !quoted && inclusiveDate {
				phrase, quoted = datePhrase, true
			}
			if !quoted {
				phrase = ""
			}
			if inclusiveDate {
				add("date", phrase, "rejected", "legacy_exclusive_date_not_used")
			} else {
				add("date", phrase, "unresolved", "exclusive_date_semantics_require_review")
			}
		}
	}
	for _, cue := range dateCues {
		if !inclusiveDate && !hasSourcePhrase(fields, "date", cue) {
			add("date", cue, "unresolved", "date_not_safely_mapped")
		}
	}
	for _, match := range assistedRelativeDateCue.FindAllString(query, -1) {
		if !hasSourcePhrase(fields, "date", match) {
			add("date", match, "unresolved", "relative_or_ambiguous_date")
		}
	}
	for _, phrase := range worker.Interpretation.UnsupportedMediumPhrases {
		if _, ok := literalPhrase(query, phrase); ok {
			structured = true
		}
	}
	if media := unsupportedMediumCue.FindString(query); media != "" && !hasSourcePhrase(fields, "medium", media) {
		add("medium", media, "unserved", "unsupported_medium_needs_review")
		structured = true
	}
	if worker.Interpretation.SelfAuthorshipPhrase != nil {
		phrase, quoted := literalPhrase(query, *worker.Interpretation.SelfAuthorshipPhrase)
		if quoted {
			add("authors.names", phrase, "unresolved", "self_identity_requires_user_selection")
		} else {
			add("authors.names", "", "rejected", "unquoted_self_authorship")
		}
	}

	context := worker.Interpretation.SemanticQuery
	if context != "" {
		phrase, quoted := literalPhrase(query, context)
		containsStructured := structured || len(dateCues) > 0 || assistedRelativeDateCue.MatchString(query) || unsupportedMediumCue.MatchString(query) || unsupportedDocumentTypeCue.MatchString(query)
		contextOverlapsIntent := false
		for _, field := range fields {
			if field.Field != "context" && field.SourcePhrase != "" && strings.Contains(strings.ToLower(context), strings.ToLower(field.SourcePhrase)) {
				contextOverlapsIntent = true
				break
			}
		}
		if !quoted || containsStructured && (strings.EqualFold(strings.TrimSpace(context), strings.TrimSpace(query)) || contextOverlapsIntent) {
			add("context", phrase, "unresolved", "residual_context_requires_manual_review")
		} else {
			criteria.Context = context
			addValue("context", context, phrase, "proposed", "quoted_residual_context")
		}
	}
	proposed := false
	for _, field := range fields {
		if field.Status == "proposed" {
			proposed = true
			break
		}
	}
	if !proposed {
		add("proposal", "", "unserved", "no_serviceable_suggestion")
	}
	_ = structured
	return AssistedCriteriaProposal{
		ProposalVersion: AssistedCriteriaProposalVersion, ReferenceDate: referenceDate, Query: query,
		Coverage: "unverified", CoverageNotice: "Model suggestions may omit clauses. Compare the original query with every suggested, unresolved, and unsupported field before confirming a search.",
		Provenance: AssistedProvenance{
			Interpretation: AssistedStageProvenance{Provider: worker.ModelProvider, Model: worker.Model, ModelVersion: worker.ModelVersion, PromptVersion: AssistedExtractionPromptVersion},
			Decision:       AssistedStageProvenance{Provider: worker.DecisionModelProvider, Model: worker.DecisionModel, ModelVersion: worker.DecisionModelVersion, PromptVersion: AssistedDecisionPromptVersion},
		}, ProposedCriteria: criteria, Fields: fields, Inspection: worker.Inspection,
	}, nil
}

func assistedDateCues(query string) []string {
	covered := make([][2]int, 0, 8)
	cues := make([]string, 0, 4)
	insideCovered := func(location []int) bool {
		for _, span := range covered {
			if location[0] >= span[0] && location[1] <= span[1] {
				return true
			}
		}
		return false
	}
	addMatches := func(pattern *regexp.Regexp, fullSpan bool) {
		for _, location := range pattern.FindAllStringIndex(query, -1) {
			if insideCovered(location) {
				continue
			}
			covered = append(covered, [2]int{location[0], location[1]})
			if fullSpan {
				cues = append(cues, query[location[0]:location[1]])
			}
		}
	}
	for _, pattern := range inclusiveDateRangePatterns {
		addMatches(pattern, true)
	}
	addMatches(assistedExplicitDateCue, true)
	addMatches(assistedLooseDateCue, true)
	addMatches(assistedYearToken, true)
	return cues
}

func explicitInclusiveDate(query string) (phrase, min, max string, ok bool) {
	cues := assistedDateCues(query)
	if len(cues) != 1 || assistedNegatedDatePrefix.MatchString(query[:strings.Index(query, cues[0])]) {
		return "", "", "", false
	}
	for _, pattern := range inclusiveDateRangePatterns {
		location := pattern.FindStringSubmatchIndex(query)
		if location == nil {
			continue
		}
		matches := pattern.FindStringSubmatch(query)
		if len(matches) != 3 || !validAssistedDateBound(matches[1]) || !validAssistedDateBound(matches[2]) {
			return "", "", "", false
		}
		return query[location[0]:location[1]], matches[1], matches[2], true
	}
	for _, pattern := range inclusiveSingleDatePatterns {
		location := pattern.FindStringSubmatchIndex(query)
		if location == nil || assistedNegatedDatePrefix.MatchString(query[:location[0]]) {
			continue
		}
		matches := pattern.FindStringSubmatch(query)
		if len(matches) != 2 || !validAssistedDateBound(matches[1]) {
			return "", "", "", false
		}
		return query[location[0]:location[1]], matches[1], matches[1], true
	}
	return "", "", "", false
}

func hasSourcePhrase(fields []AssistedFieldResult, field, phrase string) bool {
	for _, item := range fields {
		if item.Field == field && item.SourcePhrase == phrase {
			return true
		}
	}
	return false
}

func literalPhrase(query, phrase string) (string, bool) {
	if phrase == "" || !utf8.ValidString(query) || !utf8.ValidString(phrase) {
		return "", false
	}
	for start := 0; start < len(query); {
		_, size := utf8.DecodeRuneInString(query[start:])
		for end := start + size; end <= len(query); {
			if strings.EqualFold(query[start:end], phrase) && assistedBoundary(query, start, end) {
				return query[start:end], true
			}
			_, nextSize := utf8.DecodeRuneInString(query[end:])
			if nextSize == 0 {
				break
			}
			end += nextSize
		}
		start += size
	}
	return "", false
}

func assistedBoundary(value string, start, end int) bool {
	beforeOK := start == 0
	if !beforeOK {
		before, _ := utf8.DecodeLastRuneInString(value[:start])
		beforeOK = !unicode.IsLetter(before) && !unicode.IsNumber(before)
	}
	afterOK := end == len(value)
	if !afterOK {
		after, _ := utf8.DecodeRuneInString(value[end:])
		afterOK = !unicode.IsLetter(after) && !unicode.IsNumber(after)
	}
	return beforeOK && afterOK
}

func splitAssistedNameAlternatives(value string) []string {
	parts := assistedNameAlternativeSeparator.Split(strings.TrimSpace(value), -1)
	if len(parts) < 2 {
		return nil
	}
	for index := range parts {
		parts[index] = strings.Trim(strings.TrimSpace(parts[index]), `"'“”‘’`)
		if parts[index] == "" {
			return nil
		}
	}
	if len(parts) == 2 && assistedNameSuffix.MatchString(parts[1]) {
		return nil
	}
	return parts
}

func roleNameAnchored(query, name, role string) bool {
	phrase, ok := literalPhrase(query, name)
	if !ok {
		return false
	}
	cuePattern := nameRoleCues[role]
	if cuePattern == nil {
		return false
	}
	namePattern := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(phrase))
	for _, nameLocation := range namePattern.FindAllStringIndex(query, -1) {
		if !assistedBoundary(query, nameLocation[0], nameLocation[1]) {
			continue
		}
		prefixStart := nameLocation[0] - 100
		if prefixStart < 0 {
			prefixStart = 0
		}
		prefix := query[prefixStart:nameLocation[0]]
		if punctuation := strings.LastIndexAny(prefix, ".;?!"); punctuation >= 0 {
			prefix = prefix[punctuation+1:]
		}
		locations := cuePattern.FindAllStringIndex(prefix, -1)
		if len(locations) == 0 {
			continue
		}
		cueEnd := locations[len(locations)-1][1]
		afterCue := strings.TrimSpace(prefix[cueEnd:])
		afterCue = strings.Trim(afterCue, `"'“”‘’`)
		if afterCue == "" {
			return true
		}
		// Allow only a simple list of preceding names before an alternative.
		// Kinship/possessive phrases and clauses are not name evidence.
		if regexp.MustCompile(`(?i)\b(?:my|your|his|her|their|author's|wife|husband|mother|father|sister|brother|relative|family|mentioning)\b`).MatchString(afterCue) {
			continue
		}
		if regexp.MustCompile(`(?i)^[\p{L}\p{M}\p{N} .,'’\-]+(?:,\s*|\s+(?:and|or))$`).MatchString(afterCue) {
			return true
		}
	}
	return false
}

func relationshipRoleAnchored(query, raw, direction, role string) bool {
	phrase, ok := literalPhrase(query, raw)
	if !ok {
		return false
	}
	lower := strings.ToLower(phrase)
	cue := "(?:by|from)"
	if role == "mention" {
		cue = "(?:mentioning|mentions|mention|named)"
	}
	if direction == "to_author" {
		lower = strings.TrimPrefix(lower, "the ")
		return regexp.MustCompile(`(?i)\b(?:mentioning|mentions|mention)\s+(?:the\s+)?` + regexp.QuoteMeta(lower) + `\b`).MatchString(query)
	}
	if strings.HasPrefix(lower, "my ") {
		return regexp.MustCompile(`(?i)\b` + cue + `\s+` + regexp.QuoteMeta(lower) + `\b`).MatchString(query)
	}
	if lower == "relative" || lower == "family member" || lower == "family members" {
		return regexp.MustCompile(`(?i)\b` + cue + `\s+(?:a\s+)?` + regexp.QuoteMeta(lower) + `\b`).MatchString(query)
	}
	return false
}

func literalTypePhrase(query, kind string) (string, bool) {
	pattern := `(?i)(?:^|[^\p{L}\p{N}])` + regexp.QuoteMeta(kind) + `s?(?:$|[^\p{L}\p{N}])`
	match := regexp.MustCompile(pattern).FindString(query)
	if match == "" {
		return "", false
	}
	return strings.TrimSpace(match), true
}

func taxonomyPhraseAnchored(query, term, kind string) bool {
	phrase, ok := literalPhrase(query, term)
	if !ok || regexp.MustCompile(`(?i)\b(?:by|from|mentioning|mentions|my|author's|the author's)\b`).MatchString(phrase) {
		return false
	}
	if kind == "themes" {
		return regexp.MustCompile(`(?i)\b(?:about|regarding|concerning|on|in which)\b[^.;?!]{0,100}$`).MatchString(query[:strings.Index(query, phrase)])
	}
	index := strings.Index(query, phrase)
	if index < 0 {
		return false
	}
	prefix, suffix := query[:index], query[index+len(phrase):]
	toneCue := regexp.MustCompile(`(?i)\b(?:with an? |with a |(?:that|which)\s+(?:sound|sounds|read|reads)\s+|(?:letters|journals|documents|diaries)\s+(?:that\s+)?(?:sound|sounds|read|reads|sounding|reading)\s+)[^.;?!]{0,80}$`)
	documentTone := regexp.MustCompile(`(?i)^\s+(?:letters|journals|documents|diaries)\b`)
	explicitTone := regexp.MustCompile(`(?i)^\s+tone\b`)
	return toneCue.MatchString(prefix) || documentTone.MatchString(suffix) || explicitTone.MatchString(suffix)
}

func approvedExactSuggestion(term, label string) bool {
	return strings.EqualFold(term, label) ||
		strings.EqualFold(term, "politics") && label == "political_civic_life" ||
		strings.EqualFold(term, "moving") && label == "moving_relocation" ||
		label == "bereavement" && regexp.MustCompile(`(?i)\bloved one[’']s passing\b`).MatchString(term)
}

func validAssistedInspection(calls []ModelCallInspection, query, referenceDate string, worker AssistedWorkerResult, options AssistedTranslationOptions) bool {
	result := worker.WorkerResult
	if len(calls) < 2 || len(calls) > MaxAssistedModelCalls {
		return false
	}
	encoded, err := json.Marshal(calls)
	if err != nil || len(encoded) > MaxAssistedInspectionBytes {
		return false
	}
	var questionsTotal int
	var decisionBatchCount int
	decisionBatches := map[int]bool{}
	stages := map[string]int{}
	decisionComplete := true
	for index, call := range calls {
		if call.Stage != "interpretation" && call.Stage != "decision_gate" && call.Stage != "decision_labels" ||
			call.Provider == "" || call.Model == "" || call.PromptVersion == "" || len(call.Input) == 0 || len(call.Output) == 0 ||
			!json.Valid(call.Input) || !json.Valid(call.Output) || len(call.Input)+len(call.Output) > MaxAssistedInspectionBytes {
			return false
		}
		if index == 0 && call.Stage != "interpretation" || index == 1 && call.Stage != "decision_gate" || index > 1 && call.Stage != "decision_labels" {
			return false
		}
		stages[call.Stage]++
		var input any
		if json.Unmarshal(call.Input, &input) != nil || containsForbiddenInspectionKey(input) || containsForbiddenInspectionKeyRaw(call.Output) {
			return false
		}
		var payload map[string]json.RawMessage
		if json.Unmarshal(call.Input, &payload) != nil || !validCapturedInspectionQuery(payload, call.Stage, call.Provider, query, referenceDate) {
			return false
		}
		var model string
		if json.Unmarshal(payload["model"], &model) != nil || model != call.Model {
			return false
		}
		if call.Stage == "interpretation" {
			if call.Provider != result.ModelProvider || call.Model != result.Model || call.ModelVersion != result.ModelVersion ||
				call.PromptVersion != AssistedExtractionPromptVersion || call.Batch != 0 || call.BatchCount != 0 ||
				!validProviderPayloadKeys(payload, call.Provider, call.Stage) ||
				!validExtractionInspection(call.Output, worker) {
				return false
			}
			continue
		}
		if call.Provider != result.DecisionModelProvider || call.Model != result.DecisionModel || call.ModelVersion != result.DecisionModelVersion ||
			call.PromptVersion != AssistedDecisionPromptVersion || !validProviderPayloadKeys(payload, call.Provider, call.Stage) {
			return false
		}
		var rawQuestions json.RawMessage
		var batch map[string]json.RawMessage
		if json.Unmarshal(payload["questions"], &rawQuestions) != nil || json.Unmarshal(rawQuestions, &batch) != nil || len(batch) == 0 {
			return false
		}
		questionsTotal += len(batch)
		if call.Stage == "decision_labels" {
			kind := ""
			for label := range batch {
				labelKind := ""
				if options.Themes[label] {
					labelKind = "theme"
				}
				if options.Emotions[label] {
					if labelKind != "" {
						return false
					}
					labelKind = "emotion"
				}
				if labelKind == "" || kind != "" && kind != labelKind {
					return false
				}
				kind = labelKind
			}
		}
		if call.Stage == "decision_gate" {
			if call.Batch != 0 || call.BatchCount != 0 || len(batch) != 2 ||
				len(batch["theme_intent"]) == 0 || batch["theme_intent"][0] != '{' ||
				len(batch["emotion_intent"]) == 0 || batch["emotion_intent"][0] != '{' {
				return false
			}
		} else {
			if call.Batch < 1 || call.BatchCount < call.Batch || call.BatchCount > 10 || len(batch) > MaxAssistedQuestionsPerCall || decisionBatches[call.Batch] {
				return false
			}
			if decisionBatchCount == 0 {
				decisionBatchCount = call.BatchCount
			} else if decisionBatchCount != call.BatchCount {
				return false
			}
			decisionBatches[call.Batch] = true
		}
		complete, valid := validateDecisionInspection(call, batch, result.GateYesThreshold)
		if !valid {
			return false
		}
		if !complete {
			decisionComplete = false
		}
	}
	if stages["interpretation"] != 1 || stages["decision_gate"] != 1 || stages["decision_labels"] > 10 || questionsTotal > MaxAssistedQuestions ||
		decisionBatchCount != len(decisionBatches) || len(decisionBatches) > 0 && !decisionBatches[decisionBatchCount] ||
		worker.DecisionComplete != decisionComplete {
		return false
	}
	for batch := range decisionBatches {
		if batch < 1 || batch > len(decisionBatches) {
			return false
		}
	}
	return true
}

func validAssistedDecisionEvidence(worker AssistedWorkerResult, options AssistedTranslationOptions) bool {
	gate := map[string]float64{}
	labels := map[string]float64{}
	for _, call := range worker.Inspection {
		if call.Stage != "decision_gate" && call.Stage != "decision_labels" {
			continue
		}
		var output inspectedDecisionOutput
		if json.Unmarshal(call.Output, &output) != nil {
			return false
		}
		for _, vote := range output.Votes {
			if vote.Status != "answered" || vote.Signal == nil {
				continue
			}
			if call.Stage == "decision_gate" {
				gate[vote.Key] = *vote.Signal
			} else {
				labels[vote.Key] = *vote.Signal
			}
		}
	}
	if !worker.DecisionComplete {
		return len(worker.Interpretation.Emotions) == 0 && len(worker.Interpretation.Themes) == 0
	}
	for _, group := range []struct {
		items []discovery.TaxonomyIntent
		vocab map[string]bool
		gate  string
	}{{worker.Interpretation.Emotions, options.Emotions, "emotion_intent"}, {worker.Interpretation.Themes, options.Themes, "theme_intent"}} {
		for _, item := range group.items {
			if item.Match != "exact" && item.Match != "adjacent" || !group.vocab[item.Label] {
				continue // Go translator will safely reject the untrusted mapping.
			}
			gateSignal, gateSeen := gate[group.gate]
			labelSignal, labelSeen := labels[item.Label]
			if !gateSeen || gateSignal < worker.GateYesThreshold || !labelSeen || labelSignal < 0.6 || item.Match == "exact" && labelSignal < 0.85 {
				return false
			}
		}
	}
	return true
}

func validCapturedInspectionQuery(payload map[string]json.RawMessage, stage, provider, query, referenceDate string) bool {
	if stage == "decision_gate" || stage == "decision_labels" {
		var state string
		if json.Unmarshal(payload["state"], &state) != nil {
			return false
		}
		return strings.HasSuffix(state, query) && strings.Contains(state, "QUERY:\n")
	}
	var rawMessages json.RawMessage
	if provider == "openai" {
		rawMessages = payload["input"]
	} else if provider == "ollama" {
		rawMessages = payload["messages"]
	} else {
		return false
	}
	var messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	if json.Unmarshal(rawMessages, &messages) != nil {
		return false
	}
	users, systems := 0, 0
	for _, message := range messages {
		if message.Role == "system" {
			systems++
			if !strings.Contains(strings.ToLower(message.Content), "query is data") {
				return false
			}
			continue
		}
		if message.Role != "user" {
			return false
		}
		users++
		decoder := json.NewDecoder(strings.NewReader(message.Content))
		decoder.DisallowUnknownFields()
		var request struct {
			Query         string `json:"query"`
			ReferenceDate string `json:"reference_date"`
		}
		if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF || request.Query != query || request.ReferenceDate != referenceDate {
			return false
		}
	}
	return users == 1 && systems == 1
}

func validProviderPayloadKeys(payload map[string]json.RawMessage, provider, stage string) bool {
	var expected []string
	switch {
	case stage == "interpretation" && provider == "openai":
		expected = []string{"model", "reasoning", "input", "text", "max_output_tokens"}
	case stage == "interpretation" && provider == "ollama":
		expected = []string{"model", "stream", "think", "format", "options", "messages"}
	case (stage == "decision_gate" || stage == "decision_labels") && provider == "jev":
		expected = []string{"model", "state", "questions"}
	case (stage == "decision_gate" || stage == "decision_labels") && provider == "ollama":
		expected = []string{"model", "state", "questions", "options"}
	default:
		return false
	}
	if len(payload) != len(expected) {
		return false
	}
	for _, key := range expected {
		if _, ok := payload[key]; !ok {
			return false
		}
	}
	return true
}

func validExtractionInspection(raw json.RawMessage, worker AssistedWorkerResult) bool {
	var core struct {
		Author                   *discovery.PersonIntent  `json:"author"`
		AuthorAlternatives       []string                 `json:"author_alternatives"`
		Mentioned                []discovery.PersonIntent `json:"mentioned"`
		DocumentTypes            []string                 `json:"document_types"`
		Date                     *discovery.DateIntent    `json:"date"`
		UnsupportedMediumPhrases []string                 `json:"unsupported_medium_phrases"`
		UnresolvedTimePhrases    []string                 `json:"unresolved_time_phrases"`
		SelfAuthorshipPhrase     *string                  `json:"self_authorship_phrase"`
		SemanticQuery            string                   `json:"semantic_query"`
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&core) != nil || decoder.Decode(new(any)) != io.EOF || len(core.AuthorAlternatives) > 12 {
		return false
	}
	if core.Author != nil && core.Author.Name == nil && len(core.Author.RelationshipToUser) == 0 && len(core.Author.RelationshipToAuthor) == 0 {
		core.Author = nil
	}
	if core.Date != nil && core.Date.Before == nil && core.Date.After == nil {
		core.Date = nil
	}
	if !reflect.DeepEqual(core.AuthorAlternatives, worker.AuthorAlternatives) ||
		!reflect.DeepEqual(core.Author, worker.Interpretation.Author) ||
		!reflect.DeepEqual(core.Mentioned, worker.Interpretation.Mentioned) ||
		!reflect.DeepEqual(core.DocumentTypes, worker.Interpretation.DocumentTypes) ||
		!reflect.DeepEqual(core.Date, worker.Interpretation.Date) ||
		!reflect.DeepEqual(core.UnsupportedMediumPhrases, worker.Interpretation.UnsupportedMediumPhrases) ||
		!reflect.DeepEqual(core.UnresolvedTimePhrases, worker.Interpretation.UnresolvedTimePhrases) ||
		!reflect.DeepEqual(core.SelfAuthorshipPhrase, worker.Interpretation.SelfAuthorshipPhrase) ||
		core.SemanticQuery != worker.Interpretation.SemanticQuery {
		return false
	}
	return true
}

type inspectedDecisionVote struct {
	Key    string   `json:"key"`
	Status string   `json:"status"`
	Signal *float64 `json:"signal,omitempty"`
}

type inspectedDecisionOutput struct {
	SignalCalibration      string                  `json:"signal_calibration"`
	Threshold              float64                 `json:"threshold"`
	Votes                  []inspectedDecisionVote `json:"votes"`
	UnrequestedAnswerCount int                     `json:"unrequested_answer_count"`
}

func validateDecisionInspection(call ModelCallInspection, questions map[string]json.RawMessage, gateThreshold float64) (complete, valid bool) {
	decoder := json.NewDecoder(strings.NewReader(string(call.Output)))
	decoder.DisallowUnknownFields()
	var output inspectedDecisionOutput
	if decoder.Decode(&output) != nil || decoder.Decode(new(any)) != io.EOF || output.SignalCalibration != "uncalibrated" ||
		output.UnrequestedAnswerCount < 0 || len(output.Votes) != len(questions) || math.IsNaN(output.Threshold) || math.IsInf(output.Threshold, 0) {
		return false, false
	}
	wantThreshold := 0.6
	if call.Stage == "decision_gate" {
		wantThreshold = gateThreshold
	}
	if output.Threshold != wantThreshold {
		return false, false
	}
	seen := map[string]bool{}
	complete = true
	for _, vote := range output.Votes {
		if _, expected := questions[vote.Key]; !expected || seen[vote.Key] {
			return false, false
		}
		seen[vote.Key] = true
		switch vote.Status {
		case "answered":
			if vote.Signal == nil || math.IsNaN(*vote.Signal) || math.IsInf(*vote.Signal, 0) || *vote.Signal < 0 || *vote.Signal > 1 {
				return false, false
			}
		case "omitted", "invalid":
			if vote.Signal != nil {
				return false, false
			}
			complete = false
		default:
			return false, false
		}
	}
	return complete, true
}

func containsForbiddenInspectionKey(value any) bool {
	forbidden := map[string]bool{"authorization": true, "api_key": true, "token": true, "password": true, "url": true,
		"source_url": true, "person_id": true, "document_id": true, "embedding": true, "vector": true, "credential": true}
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			if containsForbiddenInspectionKey(item) {
				return true
			}
		}
	case map[string]any:
		for key, item := range typed {
			if forbidden[strings.ToLower(key)] || containsForbiddenInspectionKey(item) {
				return true
			}
		}
	}
	return false
}

func containsForbiddenInspectionKeyRaw(raw json.RawMessage) bool {
	var value any
	return json.Unmarshal(raw, &value) != nil || containsForbiddenInspectionKey(value)
}
