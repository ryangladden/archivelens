package discoveryquery

import "testing"

func TestTaxonomyLabelAssessmentValidation(t *testing.T) {
	emotions := []string{"joy", "newly_introduced"}
	themes := []string{"family_life"}
	validSummary := []TaxonomyLabelAssessment{
		{Criterion: "feeling", Label: "joy", MatchedDocuments: 1, UnknownDocuments: 1},
		{Criterion: "feeling", Label: "newly_introduced", UnknownDocuments: 2},
		{Criterion: "theme", Label: "family_life", VerifiedNonmatchDocuments: 2},
	}
	if !validTaxonomyLabelSummary(validSummary, emotions, themes) {
		t.Fatal("valid per-label summary with matched, verified nonmatch, and unknown states was rejected")
	}
	mismatchedTotals := append([]TaxonomyLabelAssessment(nil), validSummary...)
	mismatchedTotals[2].UnknownDocuments = 1
	if validTaxonomyLabelSummary(mismatchedTotals, emotions, themes) {
		t.Fatal("per-label summary with inconsistent cohort totals was accepted")
	}
	missingLabel := validSummary[:2]
	if validTaxonomyLabelSummary(missingLabel, emotions, themes) {
		t.Fatal("per-label summary omitting a selected label was accepted")
	}

	validCard := []ClassificationLabelAssessment{
		{Criterion: "feeling", Label: "joy", Status: "matched"},
		{Criterion: "feeling", Label: "newly_introduced", Status: "unknown"},
		{Criterion: "theme", Label: "family_life", Status: "not_matched"},
	}
	if !validCardClassificationAssessments(validCard, emotions, themes) {
		t.Fatal("valid per-card OR-alternative assessments were rejected")
	}
	misreported := append([]ClassificationLabelAssessment(nil), validCard...)
	misreported[1].Status = "no_verified_match"
	if validCardClassificationAssessments(misreported, emotions, themes) {
		t.Fatal("unassessed label was accepted as a verified nonmatch")
	}
}
