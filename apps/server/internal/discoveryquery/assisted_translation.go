package discoveryquery

import (
	"strings"
	"time"

	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// invalidAssistedTranslation records the failing Go branch, not worker content.
// Skip the helper frame to retain the first useful validation call site.
func invalidAssistedTranslation(stage, reason string) error {
	return &diagnostics.ValidationFailure{Stage: stage, Reason: reason,
		Cause: diagnostics.AtWithSkip(ErrInvalidAssistedProposal, 1)}
}

// TranslateAssistedProposal mechanically validates and maps the worker's
// model-owned form interpretation. It does not infer requested concepts from
// query wording; all semantic decisions arrive as editable worker proposals.
func TranslateAssistedProposal(query, referenceDate string, worker AssistedWorkerResult, options AssistedTranslationOptions) (AssistedCriteriaProposal, error) {
	if !validAssistedQuery(query) || !validAssistedCriteriaIntent(worker.AssistedCriteria) {
		return AssistedCriteriaProposal{}, invalidAssistedTranslation("assisted_intent", "invalid_shape")
	}
	parsedDate, err := time.Parse("2006-01-02", referenceDate)
	if err != nil || parsedDate.Format("2006-01-02") != referenceDate {
		return AssistedCriteriaProposal{}, invalidAssistedTranslation("assisted_provenance", "invalid_reference_date")
	}
	if !validAssistedWorkerHeader(worker.WorkerResult) {
		return AssistedCriteriaProposal{}, invalidAssistedTranslation("assisted_provenance", "invalid_worker_header")
	}
	if !validAssistedInterpretation(worker.Interpretation) {
		return AssistedCriteriaProposal{}, invalidAssistedTranslation("assisted_interpretation", "invalid_shape")
	}
	if !validAssistedInspection(worker.Inspection, query, referenceDate, worker, options) {
		return AssistedCriteriaProposal{}, invalidAssistedTranslation("assisted_inspection", "invalid_inspection")
	}

	criteria := Criteria{
		Authors:  PersonCriteria{Names: []string{}, RelationshipToUser: ""},
		Mentions: MentionCriteria{Names: []string{}, RelationshipToAuthor: "", RelationshipsToUser: []string{}},
		Feelings: TaxonomyCriteria{ExactLabels: []string{}, Adjacent: []string{}},
		Themes:   TaxonomyCriteria{ExactLabels: []string{}, Adjacent: []string{}},
	}
	fields := []AssistedFieldResult{}
	add := func(field, value, phrase, status, reason, note string) {
		fields = append(fields, AssistedFieldResult{Field: field, Value: value, SourcePhrase: phrase, Status: status, ReasonCode: reason, Note: note})
	}
	addNameList := func(field string, proposals []AssistedValueProposal, target *[]string) {
		seen := map[string]bool{}
		for _, item := range proposals {
			if !validText(item.Value, 160) || strings.TrimSpace(item.Value) == "" {
				add(field, "", item.SourcePhrase, "rejected", "invalid_name", "")
				continue
			}
			if seen[strings.ToLower(item.Value)] {
				add(field, item.Value, item.SourcePhrase, "rejected", "duplicate_name", "")
				continue
			}
			seen[strings.ToLower(item.Value)] = true
			if len(*target) >= options.Policy.Limits.MaxNamesPerRole {
				add(field, item.Value, item.SourcePhrase, "rejected", "name_selection_limit_exceeded", "")
				continue
			}
			*target = append(*target, item.Value)
			add(field, item.Value, item.SourcePhrase, "proposed", "model_interpretation", "")
		}
	}
	addNameList("authors.names", worker.AssistedCriteria.AuthorNames, &criteria.Authors.Names)
	addNameList("mentions.names", worker.AssistedCriteria.MentionedNames, &criteria.Mentions.Names)

	relationshipGroups := map[string][]AssistedRelationshipProposal{}
	for _, item := range worker.AssistedCriteria.Relationships {
		switch item.Field {
		case "authors.relationship_to_user", "mentions.relationship_to_user", "mentions.relationship_to_author":
		default:
			return AssistedCriteriaProposal{}, invalidAssistedTranslation("assisted_mapping", "invalid_relationship_field")
		}
		relationshipGroups[item.Field] = append(relationshipGroups[item.Field], item)
	}
	for _, field := range []string{"authors.relationship_to_user", "mentions.relationship_to_user", "mentions.relationship_to_author"} {
		items := relationshipGroups[field]
		if len(items) == 0 {
			continue
		}
		seen := map[string]bool{}
		valid := make([]AssistedRelationshipProposal, 0, len(items))
		for _, item := range items {
			if !validText(item.Value, 80) || item.Value == "" || !validText(item.SourcePhrase, 100) {
				return AssistedCriteriaProposal{}, invalidAssistedTranslation("assisted_mapping", "invalid_relationship_value")
			}
			if seen[item.Value] {
				add(field, item.Value, item.SourcePhrase, "rejected", "duplicate_relationship", "")
				continue
			}
			seen[item.Value] = true
			if !options.Relationships[item.Value] {
				add(field, item.Value, item.SourcePhrase, "unresolved", "unsupported_relationship_value", "")
				continue
			}
			valid = append(valid, item)
		}
		if len(valid) > 1 {
			for _, item := range valid {
				add(field, item.Value, item.SourcePhrase, "unresolved", "multiple_values_need_manual_review", "")
			}
			continue
		}
		if len(valid) == 1 {
			item := valid[0]
			switch field {
			case "authors.relationship_to_user":
				criteria.Authors.RelationshipToUser = item.Value
			case "mentions.relationship_to_user":
				criteria.Mentions.RelationshipsToUser = []string{item.Value}
			case "mentions.relationship_to_author":
				criteria.Mentions.RelationshipToAuthor = item.Value
			}
			add(field, item.Value, item.SourcePhrase, "proposed", "model_interpretation", "")
		}
	}

	type typeCandidate struct{ item AssistedValueProposal }
	validTypes := []typeCandidate{}
	seenTypes := map[string]bool{}
	for _, item := range worker.AssistedCriteria.DocumentTypes {
		if !validText(item.Value, 80) || item.Value == "" || !validText(item.SourcePhrase, 100) {
			return AssistedCriteriaProposal{}, invalidAssistedTranslation("assisted_mapping", "invalid_document_type")
		}
		if seenTypes[item.Value] {
			add("document_type", item.Value, item.SourcePhrase, "rejected", "invalid_or_duplicate_document_type", "")
			continue
		}
		seenTypes[item.Value] = true
		if item.Value != "letter" && item.Value != "journal" {
			add("document_type", item.Value, item.SourcePhrase, "unserved", "unsupported_document_type", "")
			continue
		}
		validTypes = append(validTypes, typeCandidate{item})
	}
	if len(validTypes) > 1 {
		for _, candidate := range validTypes {
			add("document_type", candidate.item.Value, candidate.item.SourcePhrase, "unresolved", "multiple_values_need_manual_review", "")
		}
	} else if len(validTypes) == 1 {
		criteria.DocumentType = validTypes[0].item.Value
		add("document_type", criteria.DocumentType, validTypes[0].item.SourcePhrase, "proposed", "model_interpretation", "")
	}

	if dateIntent := worker.AssistedCriteria.Date; dateIntent != nil {
		min, max := "", ""
		if dateIntent.Min != nil {
			min = *dateIntent.Min
		}
		if dateIntent.Max != nil {
			max = *dateIntent.Max
		}
		if _, selected, dateErr := parseDateRange(min, max); dateErr != nil || !selected || !validText(dateIntent.SourcePhrase, 100) {
			return AssistedCriteriaProposal{}, invalidAssistedTranslation("assisted_mapping", "invalid_date_range")
		}
		criteria.Date = DateCriteria{Min: min, Max: max}
		add("date", min+"|"+max, dateIntent.SourcePhrase, "proposed", "inclusive_date_range", "")
	}

	appendTaxonomy := func(kind string, items []discovery.TaxonomyIntent, vocabulary map[string]bool, exact, adjacent *[]string) {
		start := len(fields)
		selected := map[string]string{}
		fieldIndex := map[string]int{}
		conflicted := map[string]bool{}
		for _, item := range items {
			field := kind + ".selection"
			if item.Match == "exact" || item.Match == "adjacent" {
				field = kind + "." + item.Match + "_labels"
			}
			if item.Match != "exact" && item.Match != "adjacent" {
				add(field, item.Label, "", "rejected", "invalid_taxonomy_match", "")
				continue
			}
			if !vocabulary[item.Label] {
				add(field, item.Label, "", "rejected", "unsupported_taxonomy_label", "")
				continue
			}
			if previous, exists := selected[item.Label]; exists {
				if previous != item.Match {
					conflicted[item.Label] = true
					fields[fieldIndex[item.Label]].Status = "rejected"
					fields[fieldIndex[item.Label]].ReasonCode = "exact_adjacent_conflict"
					add(field, item.Label, "", "rejected", "exact_adjacent_conflict", "")
				} else {
					add(field, item.Label, "", "rejected", "duplicate_label", "")
				}
				continue
			}
			selected[item.Label] = item.Match
			fieldIndex[item.Label] = len(fields)
			if item.Match == "exact" {
				*exact = append(*exact, item.Label)
			} else {
				*adjacent = append(*adjacent, item.Label)
			}
			add(field, item.Label, "", "proposed", "model_taxonomy_proposal", "")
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
			filter := func(values []string) []string {
				out := []string{}
				for _, value := range values {
					if !conflicted[value] {
						out = append(out, value)
					}
				}
				return out
			}
			*exact, *adjacent = filter(*exact), filter(*adjacent)
		}
	}
	if worker.DecisionComplete {
		appendTaxonomy("feelings", worker.Interpretation.Emotions, options.Emotions, &criteria.Feelings.ExactLabels, &criteria.Feelings.Adjacent)
		appendTaxonomy("themes", worker.Interpretation.Themes, options.Themes, &criteria.Themes.ExactLabels, &criteria.Themes.Adjacent)
	} else {
		add("feelings.selection", "", "", "unresolved", "decision_stage_incomplete", "")
		add("themes.selection", "", "", "unresolved", "decision_stage_incomplete", "")
	}

	if context := worker.AssistedCriteria.SemanticQuery; context != "" {
		if !validText(context, options.Policy.Limits.MaxContextChars) {
			add("context", "", "", "rejected", "invalid_context", "")
		} else {
			criteria.Context = context
			add("context", context, "", "proposed", "model_interpretation", "")
		}
	}
	for _, note := range worker.AssistedCriteria.Unresolved {
		field := note.Field
		if field == "other" {
			field = "unresolved"
		}
		add(field, "", note.SourcePhrase, note.Status, "model_uncertainty", note.Note)
	}
	proposed := false
	for _, field := range fields {
		if field.Status == "proposed" {
			proposed = true
			break
		}
	}
	if !proposed {
		add("proposal", "", "", "unserved", "no_serviceable_suggestion", "")
	}
	return AssistedCriteriaProposal{
		ProposalVersion: AssistedCriteriaProposalVersion,
		ReferenceDate:   referenceDate,
		Query:           query,
		Coverage:        "unverified",
		CoverageNotice:  "Model suggestions may omit clauses. Compare the original query with every suggested, unresolved, and unsupported field before confirming a search.",
		Provenance: AssistedProvenance{
			Interpretation: AssistedStageProvenance{Provider: worker.ModelProvider, Model: worker.Model, ModelVersion: worker.ModelVersion, PromptVersion: AssistedExtractionPromptVersion},
			Decision:       AssistedStageProvenance{Provider: worker.DecisionModelProvider, Model: worker.DecisionModel, ModelVersion: worker.DecisionModelVersion, PromptVersion: AssistedDecisionPromptVersion},
		},
		ProposedCriteria: criteria,
		Fields:           fields,
		Inspection:       worker.Inspection,
	}, nil
}

func validAssistedCriteriaIntent(intent AssistedCriteriaIntent) bool {
	if intent.AuthorNames == nil || intent.MentionedNames == nil || intent.Relationships == nil ||
		intent.DocumentTypes == nil || intent.Unresolved == nil ||
		len(intent.AuthorNames) > 12 || len(intent.MentionedNames) > 12 || len(intent.Relationships) > 24 ||
		len(intent.DocumentTypes) > 4 || len(intent.Unresolved) > 16 || !validText(intent.SemanticQuery, 200) {
		return false
	}
	for _, item := range append(append([]AssistedValueProposal{}, intent.AuthorNames...), intent.MentionedNames...) {
		if !validText(item.Value, 160) || strings.TrimSpace(item.Value) == "" || !validText(item.SourcePhrase, 100) {
			return false
		}
	}
	for _, item := range intent.DocumentTypes {
		if !validText(item.Value, 80) || item.Value == "" || !validText(item.SourcePhrase, 100) {
			return false
		}
	}
	for _, item := range intent.Relationships {
		if !validText(item.Field, 64) || !validText(item.Value, 80) || item.Value == "" || !validText(item.SourcePhrase, 100) {
			return false
		}
	}
	for _, item := range intent.Unresolved {
		if !validText(item.Field, 32) || !validText(item.SourcePhrase, 100) || !validText(item.Note, 200) || item.Note == "" ||
			(item.Status != "unresolved" && item.Status != "unserved") {
			return false
		}
		switch item.Field {
		case "authors.names", "mentions.names", "relationships", "date", "document_type", "feelings", "themes", "medium", "context", "other":
		default:
			return false
		}
	}
	if intent.Date != nil {
		if !validText(intent.Date.SourcePhrase, 100) {
			return false
		}
		for _, bound := range []*string{intent.Date.Min, intent.Date.Max} {
			if bound != nil && !validAssistedDateBound(*bound) {
				return false
			}
		}
	}
	return true
}
