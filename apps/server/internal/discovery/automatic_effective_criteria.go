package discovery

// AutomaticEffectiveCriterion is an INTERNAL, API-owned summary of one
// criterion attempted by AutomaticTopicStores.Load. Its source status is a
// bounded-lane observation, NOT proof of exhaustive recall, a match, current
// HTTP response authorization, or permission to reveal covered private People.
// All currently permitted People within a supported role remain OR alternatives.
type AutomaticEffectiveCriterion struct {
	Kind              string // document_type, emotion, theme, author, mentioned, semantic_context
	Position          int    // only for author/mentioned; repeated mentioned clauses retain order
	DocumentTypes     []string
	Name              string
	NameStatus        string
	CoveredPeople     []ScopedPerson
	Relationships     []AutomaticRelationCriterion
	DocumentDependent bool // unnamed dependent clause has NO preselected Person
	RequestedTerm     string
	Label             string
	Match             string // exact or adjacent taxonomy mapping, NOT document evidence
	SourceStatus      string // ok, failed; applies only to its independent bounded source
	WindowLimited     bool   // never proof of no match
	Approximate       bool   // semantic ANN remains approximate even when uncapped
}

// Called only on successful internal Load, after current scope/evidence checks.
// This snapshot is not an HTTP response grant: private People must be checked
// again at the eventual response/cursor authorization boundary.
func setAutomaticEffectiveCriteria(out *AutomaticTopicWindow, plan AutomaticCriteriaPlan) {
	criteria := make([]AutomaticEffectiveCriterion, 0, len(plan.People)+len(plan.DocumentTypes)+len(plan.Emotions)+len(plan.Themes)+1)
	if len(plan.DocumentTypes) > 0 {
		criteria = append(criteria, AutomaticEffectiveCriterion{Kind: "document_type", DocumentTypes: append([]string(nil), plan.DocumentTypes...), SourceStatus: out.MetadataStatus, WindowLimited: out.StructuredLimited})
	}
	for _, person := range plan.People {
		relations := make([]AutomaticRelationCriterion, 0, len(person.Relations))
		for _, relation := range person.Relations {
			relation.People = append([]ScopedPerson(nil), relation.People...)
			relations = append(relations, relation)
		}
		criteria = append(criteria, AutomaticEffectiveCriterion{Kind: person.Role, Position: person.Position, Name: person.Name, NameStatus: person.NameStatus,
			CoveredPeople: append([]ScopedPerson(nil), person.People...), Relationships: relations, DocumentDependent: person.DocumentDependent,
			SourceStatus: out.MetadataStatus, WindowLimited: out.StructuredLimited})
	}
	for _, group := range []struct {
		kind  string
		items []AutomaticTaxonomyCriterion
	}{{"emotion", plan.Emotions}, {"theme", plan.Themes}} {
		for _, item := range group.items {
			criteria = append(criteria, AutomaticEffectiveCriterion{Kind: group.kind, RequestedTerm: item.RequestedTerm, Label: item.Label, Match: item.Match,
				SourceStatus: out.TaxonomyStatus, WindowLimited: out.StructuredLimited})
		}
	}
	if plan.SemanticQuery != "" {
		criteria = append(criteria, AutomaticEffectiveCriterion{Kind: "semantic_context", RequestedTerm: plan.SemanticQuery,
			SourceStatus: out.SemanticStatus, WindowLimited: out.ANNLimited, Approximate: out.SemanticApproximate})
	}
	out.EffectiveCriteria = criteria
}
