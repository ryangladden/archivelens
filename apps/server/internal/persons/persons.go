package persons

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
	platformstorage "github.com/ryangladden/archivelens/apps/server/internal/platform/storage"
)

var (
	ErrNotFound         = errors.New("person not found")
	ErrForbidden        = errors.New("person access forbidden")
	ErrInvalid          = errors.New("invalid person")
	ErrInvalidPortrait  = errors.New("invalid portrait")
	ErrPortraitTooLarge = errors.New("portrait is too large")
)

type Person struct {
	ID                       uuid.UUID  `json:"id"`
	FirstName                string     `json:"first_name"`
	LastName                 string     `json:"last_name"`
	DateOfBirth              *time.Time `json:"date_of_birth,omitempty"`
	DateOfDeath              *time.Time `json:"date_of_death,omitempty"`
	PortraitFilename         string     `json:"portrait_filename,omitempty"`
	PortraitMIMEType         string     `json:"portrait_mime_type,omitempty"`
	PortraitState            string     `json:"portrait_state"`
	Gender                   string     `json:"gender"`
	RelationshipToYou        string     `json:"relationship_to_you,omitempty"`
	DerivedRelationshipToYou string     `json:"derived_relationship_to_you,omitempty"`
	IsSelf                   bool       `json:"is_self"`
	Aliases                  []string   `json:"aliases,omitempty"`
	CreatedAt                time.Time  `json:"created_at"`
	UpdatedAt                time.Time  `json:"updated_at"`
}

type Input struct {
	FirstName         string
	LastName          string
	DateOfBirth       *time.Time
	DateOfDeath       *time.Time
	PortraitFilename  string
	PortraitMIMEType  string
	Gender            string
	RelationshipToYou string
}

type Page struct {
	Items      []Person `json:"items"`
	Page       int      `json:"page"`
	Limit      int      `json:"limit"`
	Total      int      `json:"total"`
	TotalPages int      `json:"total_pages"`
}

type PersonMention struct {
	ID            uuid.UUID `json:"id"`
	SpanID        uuid.UUID `json:"span_id"`
	PageNumber    int       `json:"page_number"`
	Text          string    `json:"text"`
	Excerpt       string    `json:"excerpt"`
	ContentOffset int       `json:"content_offset"`
}

type DocumentAssociation struct {
	DocumentID   uuid.UUID       `json:"document_id"`
	Title        string          `json:"title"`
	Role         string          `json:"role"`
	MentionCount int             `json:"mention_count"`
	Mentions     []PersonMention `json:"mentions"`
}

type Relationship struct {
	ID            uuid.UUID `json:"id"`
	GroupID       uuid.UUID `json:"group_id"`
	PersonID      uuid.UUID `json:"person_id"`
	FirstName     string    `json:"first_name"`
	LastName      string    `json:"last_name"`
	Gender        string    `json:"gender"`
	PortraitState string    `json:"portrait_state"`
	Relationship  string    `json:"relationship"`
	CreatedAt     time.Time `json:"created_at"`
}

type Store interface {
	Create(context.Context, uuid.UUID, Input) (Person, error)
	List(context.Context, uuid.UUID, string, int, int) ([]Person, int, error)
	Get(context.Context, uuid.UUID, uuid.UUID) (Person, error)
	CanEdit(context.Context, uuid.UUID, uuid.UUID) (bool, error)
	Update(context.Context, uuid.UUID, uuid.UUID, Input) (Person, error)
	Delete(context.Context, uuid.UUID, uuid.UUID) error
	PreparePortrait(context.Context, uuid.UUID, uuid.UUID, string) error
	CancelPortrait(context.Context, uuid.UUID, uuid.UUID) (Person, error)
	PortraitObjectKey(context.Context, uuid.UUID, uuid.UUID, bool) (string, error)
	CompletePortrait(context.Context, uuid.UUID, uuid.UUID) error
	AssociateDocument(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string) error
	RemoveDocument(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error
	ListDocuments(context.Context, uuid.UUID, uuid.UUID) ([]DocumentAssociation, error)
	ListRelationships(context.Context, uuid.UUID, uuid.UUID) ([]Relationship, error)
	CreateRelationship(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string, string) error
	DeleteRelationship(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error
	SetSelf(context.Context, uuid.UUID, uuid.UUID) error
	ClearSelf(context.Context, uuid.UUID, uuid.UUID) error
	SetRelationshipToYou(context.Context, uuid.UUID, uuid.UUID, string) error
}

type Storage interface {
	PresignPut(context.Context, string, string) (string, time.Time, error)
	PresignGet(context.Context, string) (string, time.Time, error)
	PresignInternalGet(context.Context, string) (string, time.Time, error)
	Inspect(context.Context, string, int64) (platformstorage.ObjectInfo, error)
}

type PortraitValidator interface {
	Validate(context.Context, string, int) error
}

type Service struct {
	store         Store
	storage       Storage
	validator     PortraitValidator
	maximumUpload int64
}

func NewService(store Store, storage Storage, validator PortraitValidator, maximumUpload int64) *Service {
	const maximumPortraitBytes = int64(2 << 20)
	if maximumUpload <= 0 || maximumUpload > maximumPortraitBytes {
		maximumUpload = maximumPortraitBytes
	}
	return &Service{store: store, storage: storage, validator: validator, maximumUpload: maximumUpload}
}

func (s *Service) Create(ctx context.Context, ownerID uuid.UUID, input Input) (Person, error) {
	input = normalize(input)
	if !validInput(input, false) || !validOptionalPortrait(input) || (input.RelationshipToYou != "" && (!validRelationship(input.RelationshipToYou) || !relationshipAllowedForGender(input.RelationshipToYou, input.Gender))) {
		return Person{}, ErrInvalid
	}
	return s.store.Create(ctx, ownerID, input)
}

func (s *Service) Update(ctx context.Context, userID, personID uuid.UUID, input Input) (Person, error) {
	input = normalize(input)
	if !validInput(input, false) {
		return Person{}, ErrInvalid
	}
	return s.store.Update(ctx, userID, personID, input)
}

func (s *Service) List(ctx context.Context, userID uuid.UUID, query string, page, limit int) (Page, error) {
	if page < 1 {
		page = 1
	}
	if !allowedPageSize(limit) {
		limit = 20
	}
	query = strings.TrimSpace(query)
	items, total, err := s.store.List(ctx, userID, query, limit, (page-1)*limit)
	if err != nil {
		return Page{}, diagnostics.At(err)
	}
	totalPages := 0
	if total > 0 {
		totalPages = (total + limit - 1) / limit
	}
	return Page{Items: items, Page: page, Limit: limit, Total: total, TotalPages: totalPages}, nil
}

func (s *Service) Get(ctx context.Context, userID, personID uuid.UUID) (Person, error) {
	return s.store.Get(ctx, userID, personID)
}
func (s *Service) CanReportPortrait(ctx context.Context, userID, personID uuid.UUID) (bool, error) {
	return s.store.CanEdit(ctx, userID, personID)
}
func (s *Service) Delete(ctx context.Context, userID, personID uuid.UUID) error {
	return s.store.Delete(ctx, userID, personID)
}

func (s *Service) PreparePortrait(ctx context.Context, userID, personID uuid.UUID) (string, string, time.Time, error) {
	person, err := s.store.Get(ctx, userID, personID)
	if err != nil {
		return "", "", time.Time{}, err
	}
	if person.PortraitFilename == "" || person.PortraitMIMEType == "" {
		return "", "", time.Time{}, ErrInvalid
	}
	key := fmt.Sprintf("persons/%s/portrait/%s", personID, person.PortraitFilename)
	if err := s.store.PreparePortrait(ctx, userID, personID, key); err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) {
			return "", "", time.Time{}, err
		}
		return "", "", time.Time{}, portraitFailure("prepare_portrait_state", "", "database_unavailable", 0, diagnostics.At(err))
	}
	portraitURL, expiresAt, err := s.storage.PresignPut(ctx, key, person.PortraitMIMEType)
	if err != nil {
		return "", "", time.Time{}, portraitFailure("presign_portrait_put", "portrait", "storage_unavailable", 0, diagnostics.At(err))
	}
	thumbnailURL, _, err := s.storage.PresignPut(ctx, thumbnailKey(personID), person.PortraitMIMEType)
	if err != nil {
		return "", "", time.Time{}, portraitFailure("presign_portrait_put", "thumbnail", "storage_unavailable", 0, diagnostics.At(err))
	}
	return portraitURL, thumbnailURL, expiresAt, nil
}

func (s *Service) CancelPortrait(ctx context.Context, userID, personID uuid.UUID) (Person, error) {
	return s.store.CancelPortrait(ctx, userID, personID)
}

func (s *Service) CompletePortrait(ctx context.Context, userID, personID uuid.UUID) error {
	person, err := s.store.Get(ctx, userID, personID)
	if err != nil {
		return err
	}
	allowed, err := s.store.CanEdit(ctx, userID, personID)
	if err != nil {
		return portraitFailure("check_portrait_permission", "", "database_unavailable", 0, diagnostics.At(err))
	}
	if !allowed {
		return ErrForbidden
	}
	key, err := s.store.PortraitObjectKey(ctx, userID, personID, false)
	if err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) {
			return err
		}
		return portraitFailure("load_portrait_object", "", "database_unavailable", 0, diagnostics.At(err))
	}
	info, err := s.storage.Inspect(ctx, key, 512)
	if err != nil {
		if platformstorage.ObjectFailureDetails(err).Missing {
			return portraitFailure("inspect_portrait", "portrait", "missing_object", 0, errors.Join(ErrInvalidPortrait, diagnostics.At(err)))
		}
		return portraitFailure("inspect_portrait", "portrait", "storage_unavailable", 0, diagnostics.At(err))
	}
	if info.Size <= 0 {
		return ErrInvalidPortrait
	}
	if info.Size > s.maximumUpload {
		return ErrPortraitTooLarge
	}
	detected := strings.ToLower(strings.Split(http.DetectContentType(info.Prefix), ";")[0])
	if !validImage(person.PortraitFilename, person.PortraitMIMEType, info.ContentType, detected) {
		return ErrInvalidPortrait
	}
	validationURL, _, err := s.storage.PresignInternalGet(ctx, key)
	if err != nil {
		return portraitFailure("presign_portrait_validation", "portrait", "storage_unavailable", 0, diagnostics.At(err))
	}
	if s.validator == nil {
		return portraitFailure("validate_portrait", "portrait", "validator_unavailable", 0, diagnostics.At(errors.New("portrait validator is unavailable")))
	}
	if err := s.validator.Validate(ctx, validationURL, 512); err != nil {
		if errors.Is(err, ErrInvalidPortrait) {
			return err
		}
		var failure *ValidatorCallError
		status := 0
		if errors.As(err, &failure) {
			status = failure.Status
		}
		return portraitFailure("validate_portrait", "portrait", "validator_unavailable", status, diagnostics.At(err))
	}
	thumbnail := thumbnailKey(personID)
	thumbnailInfo, err := s.storage.Inspect(ctx, thumbnail, 512)
	if err != nil {
		if platformstorage.ObjectFailureDetails(err).Missing {
			return portraitFailure("inspect_portrait", "thumbnail", "missing_object", 0, errors.Join(ErrInvalidPortrait, diagnostics.At(err)))
		}
		return portraitFailure("inspect_portrait", "thumbnail", "storage_unavailable", 0, diagnostics.At(err))
	}
	if thumbnailInfo.Size <= 0 || thumbnailInfo.Size > s.maximumUpload {
		return ErrInvalidPortrait
	}
	thumbnailDetected := strings.ToLower(strings.Split(http.DetectContentType(thumbnailInfo.Prefix), ";")[0])
	if !validImage("thumbnail.webp", "image/webp", thumbnailInfo.ContentType, thumbnailDetected) {
		return ErrInvalidPortrait
	}
	thumbnailValidationURL, _, err := s.storage.PresignInternalGet(ctx, thumbnail)
	if err != nil {
		return portraitFailure("presign_portrait_validation", "thumbnail", "storage_unavailable", 0, diagnostics.At(err))
	}
	if err := s.validator.Validate(ctx, thumbnailValidationURL, 48); err != nil {
		if errors.Is(err, ErrInvalidPortrait) {
			return err
		}
		var failure *ValidatorCallError
		status := 0
		if errors.As(err, &failure) {
			status = failure.Status
		}
		return portraitFailure("validate_portrait", "thumbnail", "validator_unavailable", status, diagnostics.At(err))
	}
	if err := s.store.CompletePortrait(ctx, userID, personID); err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) {
			return err
		}
		return portraitFailure("complete_portrait_state", "", "database_unavailable", 0, diagnostics.At(err))
	}
	return nil
}

func (s *Service) PortraitURL(ctx context.Context, userID, personID uuid.UUID, thumbnail bool) (string, time.Time, error) {
	key, err := s.store.PortraitObjectKey(ctx, userID, personID, true)
	if err != nil {
		return "", time.Time{}, err
	}
	if thumbnail {
		key = thumbnailKey(personID)
	}
	return s.storage.PresignGet(ctx, key)
}

func (s *Service) AssociateDocument(ctx context.Context, userID, personID, documentID uuid.UUID, role string) error {
	if role != "author" && role != "mention" {
		return ErrInvalid
	}
	return s.store.AssociateDocument(ctx, userID, personID, documentID, role)
}
func (s *Service) RemoveDocument(ctx context.Context, userID, personID, documentID uuid.UUID) error {
	return s.store.RemoveDocument(ctx, userID, personID, documentID)
}
func (s *Service) ListDocuments(ctx context.Context, userID, personID uuid.UUID) ([]DocumentAssociation, error) {
	return s.store.ListDocuments(ctx, userID, personID)
}

func (s *Service) ListRelationships(ctx context.Context, userID, personID uuid.UUID) ([]Relationship, error) {
	return s.store.ListRelationships(ctx, userID, personID)
}

func (s *Service) CreateRelationship(ctx context.Context, userID, personID, relatedPersonID uuid.UUID, relationship string) error {
	if personID == relatedPersonID || !validRelationship(relationship) {
		return ErrInvalid
	}
	person, err := s.store.Get(ctx, userID, personID)
	if err != nil {
		return err
	}
	related, err := s.store.Get(ctx, userID, relatedPersonID)
	if err != nil {
		return err
	}
	if !relationshipAllowedForGender(relationship, related.Gender) {
		return ErrInvalid
	}
	return s.store.CreateRelationship(ctx, userID, personID, relatedPersonID, relationship, inverseRelationship(relationship, person.Gender))
}

func (s *Service) DeleteRelationship(ctx context.Context, userID, personID, relationshipID uuid.UUID) error {
	return s.store.DeleteRelationship(ctx, userID, personID, relationshipID)
}

func normalize(input Input) Input {
	input.FirstName = strings.TrimSpace(input.FirstName)
	input.LastName = strings.TrimSpace(input.LastName)
	input.PortraitFilename = strings.TrimSpace(input.PortraitFilename)
	if input.PortraitFilename != "" {
		input.PortraitFilename = filepath.Base(input.PortraitFilename)
	}
	input.PortraitMIMEType = strings.ToLower(strings.TrimSpace(strings.Split(input.PortraitMIMEType, ";")[0]))
	input.Gender = strings.ToLower(strings.TrimSpace(input.Gender))
	input.RelationshipToYou = strings.ToLower(strings.TrimSpace(input.RelationshipToYou))
	if input.Gender == "" {
		input.Gender = "unspecified"
	}
	return input
}
func validGender(value string) bool {
	switch value {
	case "unspecified", "female", "male", "other":
		return true
	}
	return false
}
func validRelationship(value string) bool { _, ok := relationshipLabels[value]; return ok }

// SupportedRelationshipTerms is the public, non-user-specific vocabulary
// shared with the service-only Discovery interpreter. It contains no Persons,
// private aliases, stored edges, or permission-scoped candidates.
func SupportedRelationshipTerms() []string {
	terms := make([]string, 0, len(relationshipLabels))
	for value := range relationshipLabels {
		terms = append(terms, value)
	}
	sort.Strings(terms)
	return terms
}

// CanonicalRelationshipTerm accepts an exact supported relationship label in
// display spelling or snake_case. It does not infer classes or Person identity.
func CanonicalRelationshipTerm(value string) (string, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.ReplaceAll(value, "-", "_")
	value = strings.Join(strings.Fields(value), "_")
	switch value {
	case "fiancé":
		value = "fiance"
	case "fiancée":
		value = "fiancee"
	}
	return value, validRelationship(value)
}

var maleRelationshipTerms = map[string]bool{
	"husband": true, "fiance": true, "boyfriend": true, "ex_husband": true,
	"father": true, "stepfather": true, "foster_father": true, "adoptive_father": true,
	"son": true, "stepson": true, "foster_son": true, "adopted_son": true,
	"brother": true, "stepbrother": true, "half_brother": true, "foster_brother": true,
	"grandfather": true, "grandson": true, "great_grandfather": true, "great_grandson": true,
	"uncle": true, "nephew": true, "great_uncle": true, "great_nephew": true,
	"father_in_law": true, "son_in_law": true, "brother_in_law": true,
}
var femaleRelationshipTerms = map[string]bool{
	"wife": true, "fiancee": true, "girlfriend": true, "ex_wife": true,
	"mother": true, "stepmother": true, "foster_mother": true, "adoptive_mother": true,
	"daughter": true, "stepdaughter": true, "foster_daughter": true, "adopted_daughter": true,
	"sister": true, "stepsister": true, "half_sister": true, "foster_sister": true,
	"grandmother": true, "granddaughter": true, "great_grandmother": true, "great_granddaughter": true,
	"aunt": true, "niece": true, "great_aunt": true, "great_niece": true,
	"mother_in_law": true, "daughter_in_law": true, "sister_in_law": true,
}

func relationshipAllowedForGender(relationship, gender string) bool {
	if !validRelationship(relationship) {
		return false
	}
	switch gender {
	case "male":
		return !femaleRelationshipTerms[relationship]
	case "female":
		return !maleRelationshipTerms[relationship]
	case "other":
		return !maleRelationshipTerms[relationship] && !femaleRelationshipTerms[relationship]
	default:
		return true
	}
}

var relationshipLabels = map[string]string{
	"husband": "Husband", "wife": "Wife", "spouse": "Spouse", "partner": "Partner", "fiance": "Fiancé", "fiancee": "Fiancée", "boyfriend": "Boyfriend", "girlfriend": "Girlfriend", "ex_husband": "Ex-husband", "ex_wife": "Ex-wife", "former_spouse": "Former spouse", "ex_partner": "Ex-partner",
	"mother": "Mother", "father": "Father", "parent": "Parent", "stepmother": "Stepmother", "stepfather": "Stepfather", "stepparent": "Stepparent", "foster_mother": "Foster mother", "foster_father": "Foster father", "foster_parent": "Foster parent", "adoptive_mother": "Adoptive mother", "adoptive_father": "Adoptive father", "adoptive_parent": "Adoptive parent",
	"son": "Son", "daughter": "Daughter", "child": "Child", "stepson": "Stepson", "stepdaughter": "Stepdaughter", "stepchild": "Stepchild", "foster_son": "Foster son", "foster_daughter": "Foster daughter", "foster_child": "Foster child", "adopted_son": "Adopted son", "adopted_daughter": "Adopted daughter", "adopted_child": "Adopted child",
	"brother": "Brother", "sister": "Sister", "sibling": "Sibling", "stepbrother": "Stepbrother", "stepsister": "Stepsister", "stepsibling": "Stepsibling", "half_brother": "Half-brother", "half_sister": "Half-sister", "half_sibling": "Half-sibling", "foster_brother": "Foster brother", "foster_sister": "Foster sister", "foster_sibling": "Foster sibling",
	"grandmother": "Grandmother", "grandfather": "Grandfather", "grandparent": "Grandparent", "grandson": "Grandson", "granddaughter": "Granddaughter", "grandchild": "Grandchild", "great_grandmother": "Great-grandmother", "great_grandfather": "Great-grandfather", "great_grandparent": "Great-grandparent", "great_grandson": "Great-grandson", "great_granddaughter": "Great-granddaughter", "great_grandchild": "Great-grandchild",
	"aunt": "Aunt", "uncle": "Uncle", "aunt_or_uncle": "Aunt or uncle", "niece": "Niece", "nephew": "Nephew", "niece_or_nephew": "Niece or nephew", "great_aunt": "Great-aunt", "great_uncle": "Great-uncle", "great_aunt_or_uncle": "Great-aunt or uncle", "great_niece": "Great-niece", "great_nephew": "Great-nephew", "great_niece_or_nephew": "Great-niece or nephew",
	"mother_in_law": "Mother-in-law", "father_in_law": "Father-in-law", "parent_in_law": "Parent-in-law", "son_in_law": "Son-in-law", "daughter_in_law": "Daughter-in-law", "child_in_law": "Child-in-law", "brother_in_law": "Brother-in-law", "sister_in_law": "Sister-in-law", "sibling_in_law": "Sibling-in-law",
	"guardian": "Guardian", "ward": "Ward", "friend": "Friend", "best_friend": "Best friend", "family_friend": "Family friend", "childhood_friend": "Childhood friend", "acquaintance": "Acquaintance", "roommate": "Roommate", "neighbor": "Neighbor", "coworker": "Coworker", "boss": "Boss", "employee": "Employee", "business_partner": "Business partner", "client": "Client", "service_provider": "Service provider", "teacher": "Teacher", "professor": "Professor", "student": "Student", "classmate": "Classmate", "mentor": "Mentor", "mentee": "Mentee", "coach": "Coach", "athlete": "Athlete", "teammate": "Teammate", "caregiver": "Caregiver", "care_recipient": "Care recipient", "religious_leader": "Religious leader", "congregant": "Congregant", "landlord": "Landlord", "tenant": "Tenant",
}

func gendered(gender, female, male, neutral string) string {
	if gender == "female" {
		return female
	}
	if gender == "male" {
		return male
	}
	return neutral
}
func inverseRelationship(relationship, relatedGender string) string {
	switch relationship {
	case "mother", "father", "parent":
		return gendered(relatedGender, "daughter", "son", "child")
	case "stepmother", "stepfather", "stepparent":
		return gendered(relatedGender, "stepdaughter", "stepson", "stepchild")
	case "foster_mother", "foster_father", "foster_parent":
		return gendered(relatedGender, "foster_daughter", "foster_son", "foster_child")
	case "adoptive_mother", "adoptive_father", "adoptive_parent":
		return gendered(relatedGender, "adopted_daughter", "adopted_son", "adopted_child")
	case "son", "daughter", "child":
		return gendered(relatedGender, "mother", "father", "parent")
	case "stepson", "stepdaughter", "stepchild":
		return gendered(relatedGender, "stepmother", "stepfather", "stepparent")
	case "foster_son", "foster_daughter", "foster_child":
		return gendered(relatedGender, "foster_mother", "foster_father", "foster_parent")
	case "adopted_son", "adopted_daughter", "adopted_child":
		return gendered(relatedGender, "adoptive_mother", "adoptive_father", "adoptive_parent")
	case "grandmother", "grandfather", "grandparent":
		return gendered(relatedGender, "granddaughter", "grandson", "grandchild")
	case "grandson", "granddaughter", "grandchild":
		return gendered(relatedGender, "grandmother", "grandfather", "grandparent")
	case "great_grandmother", "great_grandfather", "great_grandparent":
		return gendered(relatedGender, "great_granddaughter", "great_grandson", "great_grandchild")
	case "great_grandson", "great_granddaughter", "great_grandchild":
		return gendered(relatedGender, "great_grandmother", "great_grandfather", "great_grandparent")
	case "aunt", "uncle", "aunt_or_uncle":
		return gendered(relatedGender, "niece", "nephew", "niece_or_nephew")
	case "niece", "nephew", "niece_or_nephew":
		return gendered(relatedGender, "aunt", "uncle", "aunt_or_uncle")
	case "great_aunt", "great_uncle", "great_aunt_or_uncle":
		return gendered(relatedGender, "great_niece", "great_nephew", "great_niece_or_nephew")
	case "great_niece", "great_nephew", "great_niece_or_nephew":
		return gendered(relatedGender, "great_aunt", "great_uncle", "great_aunt_or_uncle")
	case "mother_in_law", "father_in_law", "parent_in_law":
		return gendered(relatedGender, "daughter_in_law", "son_in_law", "child_in_law")
	case "son_in_law", "daughter_in_law", "child_in_law":
		return gendered(relatedGender, "mother_in_law", "father_in_law", "parent_in_law")
	case "brother", "sister", "sibling":
		return gendered(relatedGender, "sister", "brother", "sibling")
	case "stepbrother", "stepsister", "stepsibling":
		return gendered(relatedGender, "stepsister", "stepbrother", "stepsibling")
	case "half_brother", "half_sister", "half_sibling":
		return gendered(relatedGender, "half_sister", "half_brother", "half_sibling")
	case "foster_brother", "foster_sister", "foster_sibling":
		return gendered(relatedGender, "foster_sister", "foster_brother", "foster_sibling")
	case "husband", "wife", "spouse":
		return gendered(relatedGender, "wife", "husband", "spouse")
	case "fiance", "fiancee":
		return gendered(relatedGender, "fiancee", "fiance", "partner")
	case "boyfriend", "girlfriend":
		return gendered(relatedGender, "girlfriend", "boyfriend", "partner")
	case "ex_husband", "ex_wife", "former_spouse":
		return gendered(relatedGender, "ex_wife", "ex_husband", "former_spouse")
	case "brother_in_law", "sister_in_law", "sibling_in_law":
		return gendered(relatedGender, "sister_in_law", "brother_in_law", "sibling_in_law")
	case "boss":
		return "employee"
	case "employee":
		return "boss"
	case "client":
		return "service_provider"
	case "service_provider":
		return "client"
	case "teacher", "professor":
		return "student"
	case "student":
		return "teacher"
	case "mentor":
		return "mentee"
	case "mentee":
		return "mentor"
	case "coach":
		return "athlete"
	case "athlete":
		return "coach"
	case "guardian":
		return "ward"
	case "ward":
		return "guardian"
	case "caregiver":
		return "care_recipient"
	case "care_recipient":
		return "caregiver"
	case "religious_leader":
		return "congregant"
	case "congregant":
		return "religious_leader"
	case "landlord":
		return "tenant"
	case "tenant":
		return "landlord"
	}
	return relationship
}
func validInput(input Input, portraitRequired bool) bool {
	if input.FirstName == "" || !validGender(input.Gender) {
		return false
	}
	if input.DateOfBirth != nil && input.DateOfDeath != nil && input.DateOfDeath.Before(*input.DateOfBirth) {
		return false
	}
	if !portraitRequired {
		return true
	}
	wanted, ok := allowedImageTypes()[strings.ToLower(filepath.Ext(input.PortraitFilename))]
	return ok && wanted == input.PortraitMIMEType
}
func validOptionalPortrait(input Input) bool {
	if input.PortraitFilename == "" && input.PortraitMIMEType == "" {
		return true
	}
	if input.PortraitFilename == "" || input.PortraitMIMEType == "" {
		return false
	}
	wanted, ok := allowedImageTypes()[strings.ToLower(filepath.Ext(input.PortraitFilename))]
	return ok && wanted == input.PortraitMIMEType
}
func thumbnailKey(personID uuid.UUID) string {
	return fmt.Sprintf("persons/%s/portrait/thumbnail.webp", personID)
}
func allowedImageTypes() map[string]string {
	return map[string]string{".webp": "image/webp"}
}
func allowedPageSize(value int) bool {
	switch value {
	case 10, 20, 30, 50, 75, 100:
		return true
	}
	return false
}
func validImage(filename, declared, stored, detected string) bool {
	wanted, ok := allowedImageTypes()[strings.ToLower(filepath.Ext(filename))]
	if !ok || declared != wanted || detected != wanted {
		return false
	}
	if stored == "" || stored == "application/octet-stream" {
		return true
	}
	storedType, _, err := mime.ParseMediaType(stored)
	return err == nil && strings.ToLower(storedType) == wanted
}
