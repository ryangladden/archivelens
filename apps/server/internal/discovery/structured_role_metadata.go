package discovery

// EvaluateStructuredRoleMetadata keeps each explicitly reviewed author and
// mention distinct. OR is satisfied by any verified permitted role; a mention
// directed to an author may use any explicitly selected author, but only the
// same document's permitted, confirmed author-to-mention edge proves it. No
// capped or hidden Person can prove a negative.
func EvaluateStructuredRoleMetadata(e StructuredEvidence, q StructuredWindowRequest, assessment *StructuredCandidateQuery, date *DateIntent) ([]StructuredMetadataCriterion, error) {
	result, err := EvaluateStructuredMetadata(e, assessment, date)
	if err != nil || assessment == nil {
		return result, err
	}
	for index, alt := range q.AuthorAlternatives {
		checked, err := EvaluateStructuredMetadata(e, &alt, date)
		if err != nil {
			return nil, err
		}
		for _, item := range checked {
			if item.Criterion == ScoreAuthor {
				item.SelectionIndex = index + 1
				result = append(result, item)
			}
		}
	}
	for index, alt := range q.MentionAlternatives {
		checked, err := EvaluateStructuredMetadata(e, &alt, date)
		if err != nil {
			return nil, err
		}
		for _, item := range checked {
			if item.Criterion == ScoreMention {
				item.SelectionIndex = index + 1
				result = append(result, item)
			}
		}
	}
	if len(q.AuthorAlternatives) == 0 {
		return result, nil
	}
	for i := range result {
		item := &result[i]
		if item.Criterion != ScoreMention || item.Status == "verified" {
			continue
		}
		mention := *assessment
		if item.SelectionIndex > 0 {
			mention = q.MentionAlternatives[item.SelectionIndex-1]
		}
		for _, author := range q.AuthorAlternatives {
			withAuthor := mention
			withAuthor.AuthorID, withAuthor.AuthorName = author.AuthorID, author.AuthorName
			withAuthor.AuthorRelationship = author.AuthorRelationship
			withAuthor.AuthorRelationships = author.AuthorRelationships
			withAuthor.RelationshipClassVersion = ""
			for _, term := range append(append(append([]string(nil), withAuthor.authorTerms()...), withAuthor.mentionUserTerms()...), withAuthor.mentionAuthorTerms()...) {
				if term == "family" {
					withAuthor.RelationshipClassVersion = RelationshipClassVersion
				}
			}
			checks, err := EvaluateStructuredMetadata(e, &withAuthor, date)
			if err != nil {
				return nil, err
			}
			for _, candidate := range checks {
				if candidate.Criterion == ScoreMention && candidate.Status == "verified" {
					item.Status = "verified"
					break
				}
			}
			if item.Status == "verified" {
				break
			}
		}
	}
	return result, nil
}
