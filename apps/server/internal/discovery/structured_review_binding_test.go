package discovery

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func selectedReview(input *AssemblyRequest, criterion string) {
	for i := range input.Decisions {
		if input.Decisions[i].Criterion == criterion {
			input.Decisions[i].Status = "selected"
			return
		}
	}
}

func TestBindReviewedStructuredIntentRechecksSelectionsAndPreservesOnlySupportedIntent(t *testing.T) {
	user, author := uuid.New(), uuid.New()
	selector := &personStub{people: map[string][]uuid.UUID{"Private Ada": {author}}}
	input := assembledFixture(author)
	input.Author.Name = "Private Ada"
	input.Author.RelationshipToUser = []string{"my family member"}
	input.Mentioned = []ReviewedPerson{{RelationshipToUser: []string{"my sister"}, RelationshipToAuthor: []string{"author's wife"}}}
	selectedReview(&input, "mentioned_people")
	input.Date = &ReviewedDate{Before: "1970", Hard: boolPointer(true)}
	selectedReview(&input, "date_or_time")
	input.Emotions = []ReviewedLabel{{RequestedTerm: "joy", Label: "joy", Match: "exact"}, {RequestedTerm: "delight", Label: "joy", Match: "exact"}}
	input.Themes = []ReviewedLabel{{RequestedTerm: "family", Label: "family_life", Match: "exact"}}
	selectedReview(&input, "emotion")
	selectedReview(&input, "theme")
	result, err := BindReviewedStructuredIntent(context.Background(), user, selector, input)
	if err != nil || result.Metadata == nil || result.Taxonomy == nil {
		t.Fatal("supported reviewed criteria were discarded", err)
	}
	if result.Metadata.AuthorID != author || result.Metadata.AuthorName != "Private Ada" || result.Metadata.AuthorRelationship != "family" ||
		result.Metadata.MentionID != uuid.Nil || result.Metadata.MentionRelationshipToUser != "sister" || result.Metadata.MentionRelationshipToAuthor != "wife" ||
		result.Metadata.RelationshipClassVersion != RelationshipClassVersion || result.Metadata.DocumentType != "letter" ||
		result.Metadata.Date == nil || result.Metadata.Date.Before == nil || *result.Metadata.Date.Before != "1970" || !result.Metadata.Date.Hard ||
		result.Taxonomy.Date != result.Metadata.Date || len(result.Taxonomy.Emotions) != 1 || result.Taxonomy.Emotions[0] != "joy" ||
		len(result.Taxonomy.Themes) != 1 || result.Taxonomy.Themes[0] != "family_life" || len(selector.selected) != 1 || selector.user != user {
		t.Fatalf("reviewed roles/aliases/class/date were dropped or invented: %+v %+v", result, selector)
	}
	input.Date.Before = "1980"
	if *result.Metadata.Date.Before != "1970" {
		t.Fatal("returned query aliases mutable review input")
	}
	selector.people["Private Ada"] = nil
	if _, err = BindReviewedStructuredIntent(context.Background(), user, selector, input); !errors.Is(err, ErrStructuredIdentityChanged) {
		t.Fatal("revoked private alias survived binding", err)
	}
}

func TestBindReviewedStructuredIntentPreservesTwoReviewedTypes(t *testing.T) {
	user, author := uuid.New(), uuid.New()
	selector := &personStub{people: map[string][]uuid.UUID{"Ada": {author}}}
	input := assembledFixture(author)
	input.DocumentTypes = []string{"letter", "journal"}
	bound, err := BindReviewedStructuredIntent(context.Background(), user, selector, input)
	if err != nil || bound.Metadata == nil || bound.Metadata.DocumentType != "" || len(bound.Metadata.DocumentTypes) != 2 ||
		bound.Metadata.DocumentTypes[0] != "letter" || bound.Metadata.DocumentTypes[1] != "journal" {
		t.Fatalf("reviewed disjunction was dropped: %+v %v", bound, err)
	}
	input.DocumentTypes[0] = "journal"
	if bound.Metadata.DocumentTypes[0] != "letter" {
		t.Fatal("reviewed type list aliases mutable input")
	}
}

func TestBindReviewedStructuredIntentPreservesAdjacentReviewedTerms(t *testing.T) {
	user, author := uuid.New(), uuid.New()
	selector := &personStub{people: map[string][]uuid.UUID{"Ada": {author}}}
	input := assembledFixture(author)
	input.Emotions = []ReviewedLabel{{RequestedTerm: "happy", Label: "joy", Match: "adjacent"}, {RequestedTerm: "joy", Label: "joy", Match: "exact"}}
	selectedReview(&input, "emotion")
	q, err := BindReviewedStructuredIntent(context.Background(), user, selector, input)
	if err != nil || q.Taxonomy == nil || len(q.Taxonomy.Emotions) != 1 || q.Taxonomy.Emotions[0] != "joy" || len(q.Taxonomy.Mappings) != 2 ||
		q.Taxonomy.Mappings[0].RequestedTerm != "happy" || q.Taxonomy.Mappings[0].Match != "adjacent" || q.Taxonomy.Mappings[1].Match != "exact" {
		t.Fatalf("adjacent phrase silently became an exact label: %+v %v", q, err)
	}
	input.Emotions[0].RequestedTerm = "changed"
	if q.Taxonomy.Mappings[0].RequestedTerm != "happy" {
		t.Fatal("reviewed label aliases mutable input")
	}
}

func TestBindReviewedStructuredIntentPreservesDirectedRelationshipAlternatives(t *testing.T) {
	user, author := uuid.New(), uuid.New()
	selector := &personStub{people: map[string][]uuid.UUID{"Ada": {author}}}
	input := assembledFixture(author)
	input.Author.RelationshipToUser = []string{"wife", "my family member"}
	input.Mentioned = []ReviewedPerson{{RelationshipToUser: []string{"sister", "wife"}, RelationshipToAuthor: []string{"author's daughter", "author's sister"}}}
	selectedReview(&input, "mentioned_people")
	bound, err := BindReviewedStructuredIntent(context.Background(), user, selector, input)
	if err != nil || bound.Metadata == nil || len(bound.Metadata.AuthorRelationships) != 2 || bound.Metadata.AuthorRelationships[0] != "wife" || bound.Metadata.AuthorRelationships[1] != "family" ||
		len(bound.Metadata.MentionRelationshipsToUser) != 2 || len(bound.Metadata.MentionRelationshipsToAuthor) != 2 || bound.Metadata.RelationshipClassVersion != RelationshipClassVersion {
		t.Fatalf("directed reviewed alternatives discarded or conflated: %+v %v", bound, err)
	}
	input.Author.RelationshipToUser[0] = "husband"
	if bound.Metadata.AuthorRelationships[0] != "wife" {
		t.Fatal("review alternatives alias mutable input")
	}
}

func TestBindReviewedStructuredIntentKeepsMultipleAuthorsAndDirectedMentions(t *testing.T) {
	user, ada, bea, cy := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	selector := &personStub{people: map[string][]uuid.UUID{"Ada": {ada}, "Private Bea": {bea}, "Cy": {cy}}}
	input := assembledFixture(ada)
	input.AuthorAlternatives = []ReviewedPerson{{Name: "Private Bea", PersonID: bea.String()}}
	input.Mentioned = []ReviewedPerson{{Name: "Cy", PersonID: cy.String(), RelationshipToAuthor: []string{"author's sister"}}}
	selectedReview(&input, "mentioned_people")
	bound, err := BindReviewedStructuredIntent(context.Background(), user, selector, input)
	if err != nil || bound.Metadata == nil || bound.Metadata.AuthorID != ada || len(bound.AuthorAlternatives) != 1 ||
		bound.AuthorAlternatives[0].AuthorID != bea || bound.AuthorAlternatives[0].MentionID != cy ||
		len(selector.selected) != 3 {
		t.Fatalf("selected authors or mention pairing lost: %+v %v", bound, err)
	}
	selector.people["Private Bea"] = nil
	if _, err := BindReviewedStructuredIntent(context.Background(), user, selector, input); !errors.Is(err, ErrStructuredIdentityChanged) {
		t.Fatal("revoked additional author survived binding", err)
	}
}

func TestBindReviewedStructuredIntentKeepsMultipleSelectedMentionsSeparate(t *testing.T) {
	user, author, bea, cy := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	selector := &personStub{people: map[string][]uuid.UUID{"Ada": {author}, "Private Bea": {bea}, "Private Cy": {cy}}}
	input := assembledFixture(author)
	input.Mentioned = []ReviewedPerson{
		{Name: "Private Bea", PersonID: bea.String(), RelationshipToUser: []string{"wife"}},
		{Name: "Private Cy", PersonID: cy.String(), RelationshipToAuthor: []string{"author's sister"}},
	}
	selectedReview(&input, "mentioned_people")
	q, err := BindReviewedStructuredIntent(context.Background(), user, selector, input)
	if err != nil || q.Metadata == nil || q.Metadata.MentionID != bea || q.Metadata.MentionRelationshipToUser != "wife" ||
		len(q.MentionAlternatives) != 1 || q.MentionAlternatives[0].MentionID != cy || q.MentionAlternatives[0].MentionRelationshipToAuthor != "sister" ||
		q.MentionAlternatives[0].MentionRelationshipToUser != "" || len(selector.selected) != 3 {
		t.Fatalf("selected identities or directed edges were merged: %+v %v", q, err)
	}
	selector.people["Private Cy"] = nil
	if _, err := BindReviewedStructuredIntent(context.Background(), user, selector, input); !errors.Is(err, ErrStructuredIdentityChanged) {
		t.Fatal("second private alias survived binding", err)
	}
}

func TestBindReviewedRelativeDateAfterExplicitAbsoluteReview(t *testing.T) {
	user, author := uuid.New(), uuid.New()
	selector := &personStub{people: map[string][]uuid.UUID{"Ada": {author}}}
	input := assembledFixture(author)
	input.Query = "letters by Ada last year"
	input.Date = &ReviewedDate{Phrase: "last year"}
	selectedReview(&input, "date_or_time")
	pending, err := BindReviewedStructuredIntent(context.Background(), user, selector, input)
	if err != nil || pending.Metadata == nil || pending.Metadata.Date != nil || pending.UnservedRelative == nil || pending.UnservedRelative.Phrase != "last year" {
		t.Fatalf("display-only relative date was filtered or discarded: %+v %v", pending, err)
	}
	frozen, _ := time.Parse("2006-01-02", input.ReferenceDate)
	proposal, err := ResolveRelativeDate(input.Date.Phrase, frozen)
	if err != nil || proposal.Intent.After == nil || proposal.Intent.Before == nil {
		t.Fatal("frozen UTC suggestion not available for explicit correction", err)
	}
	input.Date = &ReviewedDate{Before: *proposal.Intent.Before, After: *proposal.Intent.After, Hard: boolPointer(false)}
	q, err := BindReviewedStructuredIntent(context.Background(), user, selector, input)
	if err != nil || q.Metadata == nil || q.Metadata.Date == nil || q.Metadata.Date.Hard || *q.Metadata.Date.After != "2024" || *q.Metadata.Date.Before != "2026" {
		t.Fatalf("explicitly reviewed calendar bounds did not enter structured retrieval: %+v %v", q, err)
	}
}

func TestBindReviewedStructuredIntentKeepsUnavailableIntentExplicit(t *testing.T) {
	user, author := uuid.New(), uuid.New()
	selector := &personStub{people: map[string][]uuid.UUID{"Ada": {author}}}
	base := assembledFixture(author)
	base.Query = "letters by Ada last year"
	for name, change := range map[string]func(*AssemblyRequest){
		"semantic": func(a *AssemblyRequest) {
			a.SemanticQuery = "around the farmhouse"
			selectedReview(a, "semantic_context")
		},
		"relative display only": func(a *AssemblyRequest) {
			a.Date = &ReviewedDate{Phrase: "last year"}
			selectedReview(a, "date_or_time")
		},
	} {
		t.Run(name, func(t *testing.T) {
			input := base
			input.Decisions = append([]ReviewDecision(nil), base.Decisions...)
			if base.Author != nil {
				authorCopy := *base.Author
				input.Author = &authorCopy
			}
			change(&input)
			if err := ValidateAssembly(input); err != nil {
				t.Fatal("test case is not an otherwise valid review", err)
			}
			result, err := BindReviewedStructuredIntent(context.Background(), user, selector, input)
			if err != nil || result.Metadata == nil || result.Metadata.Date != nil || result.UnservedSemantic == "" && result.UnservedRelative == nil {
				t.Fatalf("unserved criterion silently dropped or applied: %+v %v", result, err)
			}
		})
	}
	unresolved := assembledFixture(author)
	unresolved.Decisions[0].Status = "needs_review"
	unresolved.Author = nil
	if err := ValidateAssembly(unresolved); err != nil {
		t.Fatal(err)
	}
	if _, err := BindReviewedStructuredIntent(context.Background(), user, selector, unresolved); !errors.Is(err, ErrStructuredReviewIncomplete) {
		t.Fatal("unresolved review was treated as search-ready", err)
	}
	bare := assembledFixture(author)
	bare.Author = nil
	bare.DocumentTypes = []string{}
	bare.SemanticQuery = "farmhouse"
	selectedReview(&bare, "semantic_context")
	for i := range bare.Decisions {
		if bare.Decisions[i].Criterion == "author" || bare.Decisions[i].Criterion == "document_type" {
			bare.Decisions[i].Status = "not_requested"
		}
	}
	if _, err := BindReviewedStructuredIntent(context.Background(), user, selector, bare); !errors.Is(err, ErrStructuredEvidenceUnavailable) {
		t.Fatal("semantic-only request returned empty structured results", err)
	}
	if _, err := BindReviewedStructuredIntent(context.Background(), uuid.Nil, selector, base); !errors.Is(err, ErrInvalidAssembly) {
		t.Fatal("missing user bound review", err)
	}
}

type failingReviewSelector struct{ cause error }

func (s failingReviewSelector) CanSelect(context.Context, uuid.UUID, string, uuid.UUID) (bool, error) {
	return false, s.cause
}
func TestBindReviewedStructuredIntentPreservesPersonInfrastructureCause(t *testing.T) {
	cause := errors.New("private store down")
	_, err := BindReviewedStructuredIntent(context.Background(), uuid.New(), failingReviewSelector{cause}, assembledFixture(uuid.New()))
	if !errors.Is(err, cause) || errors.Is(err, ErrStructuredIdentityChanged) {
		t.Fatal("infrastructure failure became an absent Person", err)
	}
}
