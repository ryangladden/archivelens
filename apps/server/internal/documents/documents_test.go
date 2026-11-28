package documents

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	platformstorage "github.com/ryangladden/archivelens/apps/server/internal/platform/storage"
)

func TestValidImageRequiresExtensionAndBothMIMETypesToAgree(t *testing.T) {
	tests := []struct {
		name, filename, declared, stored, detected string
		valid                                      bool
	}{
		{"jpeg", "scan.jpg", "image/jpeg", "image/jpeg", "image/jpeg", true},
		{"png", "scan.png", "image/png", "image/png", "image/png", true},
		{"generic storage content type", "scan.png", "image/png", "application/octet-stream", "image/png", true},
		{"renamed executable", "scan.png", "image/png", "image/png", "application/x-msdownload", false},
		{"extension mismatch", "scan.jpg", "image/png", "image/png", "image/png", false},
		{"stored metadata mismatch", "scan.png", "image/png", "image/jpeg", "image/png", false},
		{"plain text", "notes.txt", "text/plain", "text/plain", "text/plain", true},
		{"markdown detected as text", "notes.md", "text/markdown", "text/markdown", "text/plain", true},
		{"docx zip container", "letter.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "application/zip", true},
		{"odt zip container", "letter.odt", "application/vnd.oasis.opendocument.text", "application/vnd.oasis.opendocument.text", "application/zip", true},
		{"zip cannot pose as text", "notes.txt", "text/plain", "text/plain", "application/zip", false},
		{"unsupported extension", "scan.gif", "image/gif", "image/gif", "image/gif", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := validSource(test.filename, test.declared, test.stored, test.detected); got != test.valid {
				t.Fatalf("validImage() = %v, want %v", got, test.valid)
			}
		})
	}
}

func TestAllowedDocumentTypesAreExplicit(t *testing.T) {
	for _, test := range []struct {
		value string
		want  bool
	}{{"letter", true}, {"journal", true}, {"email", false}, {"", false}} {
		if got := allowedDocumentType(test.value); got != test.want {
			t.Fatalf("allowedDocumentType(%q) = %v, want %v", test.value, got, test.want)
		}
	}
}

type paginationStore struct {
	limit                int
	offset               int
	searchQuery          string
	searchFuzzy          bool
	searchLimit          int
	searchOffset         int
	semanticUser         uuid.UUID
	semanticProfile      QueryEmbedding
	semanticLimit        int
	semanticResults      []SearchResult
	created              *CreateInput
	document             Document
	getUser              uuid.UUID
	getErr               error
	dateUser             uuid.UUID
	dateValue            time.Time
	dateCalls            int
	yearCalls            int
	yearValue            int
	dateErr              error
	locationUser         uuid.UUID
	locationValue        string
	locationCalls        int
	locationErr          error
	typeUser             uuid.UUID
	typeValue            string
	typeCalls            int
	typeErr              error
	canEditErr           error
	canEdit              bool
	originalArtifactsErr error
	originalArtifacts    []Artifact
	pagesUser            uuid.UUID
	pagesErr             error
	artifactUser         uuid.UUID
	artifactErr          error
}

func (s *paginationStore) Create(_ context.Context, _ uuid.UUID, input CreateInput) (Document, error) {
	s.created = &input
	return Document{}, nil
}
func (s *paginationStore) List(_ context.Context, _ uuid.UUID, limit, offset int) ([]Document, int, error) {
	s.limit, s.offset = limit, offset
	return []Document{}, 41, nil
}
func (s *paginationStore) Search(_ context.Context, _ uuid.UUID, query string, fuzzy bool, limit, offset int) ([]SearchResult, int, error) {
	s.searchQuery, s.searchFuzzy, s.searchLimit, s.searchOffset = query, fuzzy, limit, offset
	return []SearchResult{}, 41, nil
}
func (s *paginationStore) SemanticSearch(_ context.Context, userID uuid.UUID, embedding QueryEmbedding, limit int) ([]SearchResult, error) {
	s.semanticUser, s.semanticProfile, s.semanticLimit = userID, embedding, limit
	return s.semanticResults, nil
}
func (s *paginationStore) Get(_ context.Context, userID, _ uuid.UUID) (Document, error) {
	s.getUser = userID
	return s.document, s.getErr
}
func (s *paginationStore) SetDate(_ context.Context, userID, _ uuid.UUID, date time.Time) error {
	s.dateCalls++
	if s.dateErr != nil {
		return s.dateErr
	}
	s.dateUser, s.dateValue = userID, date
	return nil
}
func (s *paginationStore) SetYearDate(_ context.Context, userID, _ uuid.UUID, year int) error {
	s.yearCalls++
	if s.dateErr != nil {
		return s.dateErr
	}
	s.dateUser, s.yearValue = userID, year
	return nil
}
func (s *paginationStore) SetType(_ context.Context, userID, _ uuid.UUID, documentType string) error {
	s.typeCalls++
	if s.typeErr != nil {
		return s.typeErr
	}
	s.typeUser, s.typeValue = userID, documentType
	return nil
}
func (s *paginationStore) SetLocation(_ context.Context, userID, _ uuid.UUID, location string) error {
	s.locationCalls++
	if s.locationErr != nil {
		return s.locationErr
	}
	s.locationUser, s.locationValue = userID, location
	return nil
}

func TestExactWordPatternEscapesSearchTextAndAddsWholeWordBoundaries(t *testing.T) {
	for _, test := range []struct{ input, want string }{
		{"Dear Ada", `\mdear ada\M`},
		{"C++", `\mc\+\+`},
		{"(Ada", `\(ada\M`},
	} {
		if got := exactWordPattern(test.input); got != test.want {
			t.Errorf("exactWordPattern(%q) = %q, want %q", test.input, got, test.want)
		}
	}
}

func TestExactSearchTrimsAndPaginatesAndValidatesQuery(t *testing.T) {
	store := &paginationStore{}
	service := NewService(store, nil, nil, 0)
	result, err := service.Search(context.Background(), uuid.New(), "  dear Ada  ", true, 3, 10)
	if err != nil || result.Page != 3 || result.Limit != 10 || result.Total != 41 || result.TotalPages != 5 {
		t.Fatalf("unexpected exact search page %#v, err=%v", result, err)
	}
	if store.searchQuery != "dear Ada" || !store.searchFuzzy || store.searchLimit != 10 || store.searchOffset != 20 {
		t.Fatalf("search query/pagination not forwarded correctly: %#v", store)
	}
	if _, err := service.Search(context.Background(), uuid.New(), strings.Repeat("x", 201), false, 1, 20); !errors.Is(err, ErrInvalidSearch) {
		t.Fatalf("oversized query error = %v, want ErrInvalidSearch", err)
	}
}

type testQueryEmbedder struct {
	result QueryEmbedding
	err    error
	query  string
}

func (e *testQueryEmbedder) EmbedQuery(_ context.Context, query string) (QueryEmbedding, error) {
	e.query = query
	return e.result, e.err
}

func TestSemanticSearchUsesMatchingEmbeddingProfileAndAccessibleUserScope(t *testing.T) {
	userID := uuid.New()
	store := &paginationStore{semanticResults: []SearchResult{{Title: "A letter", MatchType: "semantic", Similarity: 0.8}}}
	embedder := &testQueryEmbedder{result: QueryEmbedding{
		ProviderType: "ollama", EmbeddingSpaceID: "archive-embed-v1", Model: "nomic-embed-text", ModelVersion: "sha256:model",
		ConfigurationVersion: "segment-content-v1", Dimensions: 768, Metric: "cosine", Embedding: make([]float64, 768),
	}}
	embedder.result.Embedding[0] = 1
	service := NewService(store, nil, nil, 0)
	service.SetQueryEmbedder(embedder)
	result, err := service.SemanticSearch(context.Background(), userID, "  a family letter  ", 20)
	if err != nil || result.Total != 1 || result.Items[0].MatchType != "semantic" {
		t.Fatalf("semantic search failed: result=%#v err=%v", result, err)
	}
	if embedder.query != "a family letter" || store.semanticUser != userID || store.semanticLimit != 20 || store.semanticProfile.ModelVersion != "sha256:model" {
		t.Fatalf("semantic search did not preserve its user/profile scope: embedder=%#v store=%#v", embedder, store)
	}
}

func TestSemanticSearchAcceptsBgeM3Profile(t *testing.T) {
	store := &paginationStore{}
	service := NewService(store, nil, nil, 0)
	profile := QueryEmbedding{ProviderType: "ollama", EmbeddingSpaceID: "archive-embed-v1", Model: "bge-m3", ModelVersion: "sha256:model", ConfigurationVersion: "segment-content-v1", Dimensions: 1024, Metric: "cosine", Embedding: make([]float64, 1024)}
	profile.Embedding[0] = 1
	service.SetQueryEmbedder(&testQueryEmbedder{result: profile})
	if _, err := service.SemanticSearch(context.Background(), uuid.New(), "una carta familiar", 20); err != nil {
		t.Fatalf("multilingual BGE-M3 profile rejected: %v", err)
	}
}

func TestSemanticSearchRejectsUnsupportedProfilesAndProviderFailures(t *testing.T) {
	store := &paginationStore{}
	service := NewService(store, nil, nil, 0)
	service.SetQueryEmbedder(&testQueryEmbedder{result: QueryEmbedding{ProviderType: "ollama", Model: "model", ModelVersion: "v", ConfigurationVersion: "segment-content-v1", Dimensions: 7, Metric: "cosine", Embedding: make([]float64, 7)}})
	if _, err := service.SemanticSearch(context.Background(), uuid.New(), "hello world", 20); !errors.Is(err, ErrSemanticSearchUnavailable) {
		t.Fatalf("unsupported vector profile error = %v", err)
	}
	service.SetQueryEmbedder(&testQueryEmbedder{err: errors.New("provider unavailable")})
	if _, err := service.SemanticSearch(context.Background(), uuid.New(), "hello world", 20); !errors.Is(err, ErrSemanticSearchUnavailable) {
		t.Fatalf("query provider failure error = %v", err)
	}
}

func TestSetTypeAllowsOnlySupportedTypes(t *testing.T) {
	store := &paginationStore{}
	service := NewService(store, nil, nil, 0)
	userID, documentID := uuid.New(), uuid.New()
	if err := service.SetType(context.Background(), userID, documentID, "journal"); err != nil || store.typeValue != "journal" || store.typeUser != userID {
		t.Fatalf("set type = %q, %v", store.typeValue, err)
	}
	if err := service.SetType(context.Background(), userID, documentID, "other"); !errors.Is(err, ErrInvalidType) || store.typeCalls != 1 {
		t.Fatalf("invalid type = %v; calls %d", err, store.typeCalls)
	}
}

func TestSetLocationValidatesAndPreservesAuthorizationFailure(t *testing.T) {
	owner, outsider, documentID := uuid.New(), uuid.New(), uuid.New()
	store := &paginationStore{}
	service := NewService(store, nil, nil, 0)
	if err := service.SetLocation(context.Background(), owner, documentID, "  Denver  "); err != nil {
		t.Fatalf("valid location rejected: %v", err)
	}
	if store.locationUser != owner || store.locationValue != "Denver" || store.locationCalls != 1 {
		t.Fatalf("location not normalized for store: user=%s location=%q calls=%d", store.locationUser, store.locationValue, store.locationCalls)
	}
	for _, invalid := range []string{" ", strings.Repeat("a", 256)} {
		if err := service.SetLocation(context.Background(), owner, documentID, invalid); !errors.Is(err, ErrInvalidLocation) || store.locationCalls != 1 {
			t.Fatalf("invalid location mutated store: err=%v calls=%d", err, store.locationCalls)
		}
	}
	store.locationErr = ErrNotFound
	if err := service.SetLocation(context.Background(), outsider, documentID, "Boulder"); !errors.Is(err, ErrNotFound) || store.locationValue != "Denver" {
		t.Fatalf("unauthorized location update: err=%v location=%q", err, store.locationValue)
	}
}

func TestSetDateRequiresValidDateAndPreservesAuthorizationFailure(t *testing.T) {
	owner, outsider, documentID := uuid.New(), uuid.New(), uuid.New()
	store := &paginationStore{}
	service := NewService(store, nil, nil, 0)
	date := time.Date(1942, time.March, 17, 0, 0, 0, 0, time.UTC)
	if err := service.SetDate(context.Background(), owner, documentID, date); err != nil {
		t.Fatalf("valid date rejected: %v", err)
	}
	if store.dateUser != owner || !store.dateValue.Equal(date) || store.dateCalls != 1 {
		t.Fatalf("date update not passed to store: user=%s date=%s calls=%d", store.dateUser, store.dateValue, store.dateCalls)
	}
	if err := service.SetDate(context.Background(), owner, documentID, time.Time{}); !errors.Is(err, ErrInvalidDate) || store.dateCalls != 1 {
		t.Fatalf("invalid date mutated store: err=%v calls=%d", err, store.dateCalls)
	}
	store.dateErr = ErrNotFound
	if err := service.SetDate(context.Background(), outsider, documentID, date); !errors.Is(err, ErrNotFound) || store.dateValue != date {
		t.Fatalf("unauthorized date update: err=%v date=%s", err, store.dateValue)
	}
}

func TestExplicitDocumentYearPreservesAuthorization(t *testing.T) {
	owner, outsider, documentID := uuid.New(), uuid.New(), uuid.New()
	store := &paginationStore{}
	service := NewService(store, nil, nil, 0)
	for _, year := range []int{0, -1, 10000} {
		if err := service.SetYearDate(context.Background(), owner, documentID, year); !errors.Is(err, ErrInvalidDate) || store.yearCalls != 0 {
			t.Fatalf("invalid year persisted: %d %v", year, err)
		}
	}
	if err := service.SetYearDate(context.Background(), owner, documentID, 1942); err != nil || store.yearValue != 1942 || store.dateUser != owner {
		t.Fatalf("explicit year lost: %d %v", store.yearValue, err)
	}
	store.dateErr = ErrNotFound
	if err := service.SetYearDate(context.Background(), outsider, documentID, 1960); !errors.Is(err, ErrNotFound) || store.yearValue != 1942 {
		t.Fatalf("forbidden year overwrite: %v", err)
	}
}

func TestGetDocumentPreservesPersonVisibilityBoundary(t *testing.T) {
	owner := uuid.New()
	person := DocumentPerson{ID: uuid.New(), FirstName: "Ada", Role: "author"}
	store := &paginationStore{document: Document{Persons: []DocumentPerson{person}}}
	service := NewService(store, nil, nil, 0)
	got, err := service.Get(context.Background(), owner, uuid.New())
	if err != nil || store.getUser != owner || len(got.Persons) != 1 || got.Persons[0] != person {
		t.Fatalf("authorized document Persons: got=%+v user=%s err=%v", got.Persons, store.getUser, err)
	}
	store.getErr = ErrNotFound
	got, err = service.Get(context.Background(), uuid.New(), uuid.New())
	if !errors.Is(err, ErrNotFound) || len(got.Persons) != 0 {
		t.Fatalf("unauthorized document leaked Persons: got=%+v err=%v", got.Persons, err)
	}
}
func (s *paginationStore) CanEdit(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return s.canEdit, s.canEditErr
}
func (s *paginationStore) PrepareOriginalArtifacts(context.Context, uuid.UUID) ([]Artifact, error) {
	return nil, nil
}
func (s *paginationStore) OriginalArtifacts(context.Context, uuid.UUID) ([]Artifact, error) {
	return s.originalArtifacts, s.originalArtifactsErr
}
func (s *paginationStore) ArtifactJob(context.Context, uuid.UUID) (Job, error) { return Job{}, nil }
func (s *paginationStore) CompleteUploadAndCreateJob(context.Context, uuid.UUID, []platformstorage.ObjectInfo, []string) (Job, error) {
	return Job{}, nil
}
func (s *paginationStore) Processing(context.Context, uuid.UUID, uuid.UUID) ([]Job, error) {
	return nil, nil
}
func (s *paginationStore) AvailableArtifact(_ context.Context, userID, _ uuid.UUID, kind string) (Artifact, error) {
	s.artifactUser = userID
	if kind != "continuous_html" {
		return Artifact{}, ErrNotFound
	}
	return Artifact{ObjectKey: "private/continuous.html"}, s.artifactErr
}
func (s *paginationStore) AvailablePages(_ context.Context, userID uuid.UUID, _ uuid.UUID) ([]Artifact, error) {
	s.pagesUser = userID
	return nil, s.pagesErr
}
func (s *paginationStore) Transcription(context.Context, uuid.UUID, uuid.UUID) (Transcription, error) {
	return Transcription{}, nil
}
func (s *paginationStore) Suggestions(context.Context, uuid.UUID, uuid.UUID) ([]Suggestion, error) {
	return nil, nil
}

type artifactURLStorage struct {
	signed      bool
	inspectInfo platformstorage.ObjectInfo
}

func (s *artifactURLStorage) PresignPut(context.Context, string, string) (string, time.Time, error) {
	return "", time.Time{}, nil
}
func (s *artifactURLStorage) PresignGet(context.Context, string) (string, time.Time, error) {
	s.signed = true
	return "https://storage.example/continuous", time.Now(), nil
}
func (s *artifactURLStorage) Inspect(context.Context, string, int64) (platformstorage.ObjectInfo, error) {
	return s.inspectInfo, nil
}

func TestContinuousArtifactURLPreservesUserAuthorization(t *testing.T) {
	userID, documentID := uuid.New(), uuid.New()
	store := &paginationStore{}
	storage := &artifactURLStorage{}
	service := NewService(store, storage, nil, 1)
	url, _, err := service.ArtifactURL(context.Background(), userID, documentID, "continuous_html")
	if err != nil || url == "" || store.artifactUser != userID || !storage.signed {
		t.Fatalf("authorized artifact request failed: url=%q err=%v", url, err)
	}
	store.artifactErr = ErrNotFound
	storage.signed = false
	url, _, err = service.ArtifactURL(context.Background(), uuid.New(), documentID, "continuous_html")
	if !errors.Is(err, ErrNotFound) || url != "" || storage.signed {
		t.Fatalf("denied artifact request signed a URL: url=%q err=%v", url, err)
	}
}

func TestCompleteUploadRejectsOversizedContinuousFileBeforeJobCreation(t *testing.T) {
	store := &paginationStore{
		canEdit:           true,
		document:          Document{UploadState: "pending"},
		originalArtifacts: []Artifact{{ObjectKey: "original/notes.md", Filename: "notes.md", DeclaredMIMEType: "text/markdown"}},
	}
	storage := &artifactURLStorage{inspectInfo: platformstorage.ObjectInfo{Size: (16 << 20) + 1}}
	service := NewService(store, storage, nil, 250<<20)
	if _, err := service.CompleteUpload(context.Background(), uuid.New(), uuid.New()); !errors.Is(err, ErrUploadTooLarge) {
		t.Fatalf("oversized continuous upload should fail before job creation: %v", err)
	}
}

func TestListUsesAllowedPaginationAndReturnsMetadata(t *testing.T) {
	store := &paginationStore{}
	service := NewService(store, nil, nil, 1)
	result, err := service.List(context.Background(), uuid.New(), 2, 20)
	if err != nil {
		t.Fatal(err)
	}
	if store.limit != 20 || store.offset != 20 || result.TotalPages != 3 || result.Total != 41 {
		t.Fatalf("unexpected pagination: store=%+v result=%+v", store, result)
	}

	result, err = service.List(context.Background(), uuid.New(), -1, 25)
	if err != nil {
		t.Fatal(err)
	}
	if store.limit != 20 || store.offset != 0 || result.Page != 1 || result.Limit != 20 {
		t.Fatalf("invalid pagination was not normalized: store=%+v result=%+v", store, result)
	}
}

func TestCreateAcceptsOrderedImagesAndRejectsMixedPDF(t *testing.T) {
	store := &paginationStore{}
	service := NewService(store, nil, nil, 250<<20)
	input := CreateInput{Title: "Album", DocumentType: "journal", Medium: "visual", Sources: []SourceInput{{Filename: "trip/IMG_2.HEIC", DeclaredMIMEType: "image/heic"}, {Filename: "trip/IMG_10.jpg", DeclaredMIMEType: "image/jpeg"}}}
	if _, err := service.Create(context.Background(), uuid.New(), input); err != nil {
		t.Fatal(err)
	}
	if store.created == nil || store.created.Sources[0].Filename != "trip/IMG_2.HEIC" {
		t.Fatalf("source ordering was not preserved: %#v", store.created)
	}
	input.Sources = []SourceInput{{Filename: "scan.pdf", DeclaredMIMEType: "application/pdf"}, {Filename: "page.jpg", DeclaredMIMEType: "image/jpeg"}}
	if _, err := service.Create(context.Background(), uuid.New(), input); err != ErrInvalidUpload {
		t.Fatalf("mixed PDF upload should fail, got %v", err)
	}
	input.Sources = []SourceInput{{Filename: "letter.docx", DeclaredMIMEType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document"}}
	if _, err := service.Create(context.Background(), uuid.New(), input); err != nil {
		t.Fatalf("single typed document should be accepted, got %v", err)
	}
	input.Sources = append(input.Sources, SourceInput{Filename: "page.jpg", DeclaredMIMEType: "image/jpeg"})
	if _, err := service.Create(context.Background(), uuid.New(), input); err != ErrInvalidUpload {
		t.Fatalf("typed documents cannot be mixed with image pages, got %v", err)
	}
}

func TestCreateRejectsUnsafeRelativeSourceName(t *testing.T) {
	service := NewService(&paginationStore{}, nil, nil, 250<<20)
	_, err := service.Create(context.Background(), uuid.New(), CreateInput{Title: "Unsafe", DocumentType: "letter", Medium: "visual", Sources: []SourceInput{{Filename: "../secret.jpg", DeclaredMIMEType: "image/jpeg"}}})
	if err != ErrInvalidUpload {
		t.Fatalf("unsafe filename should fail, got %v", err)
	}
}

func TestPagesPreservesAuthorizationBoundary(t *testing.T) {
	store := &paginationStore{pagesErr: ErrNotFound}
	service := NewService(store, nil, nil, 1)
	userID := uuid.New()
	if _, err := service.Pages(context.Background(), userID, uuid.New()); err != ErrNotFound {
		t.Fatalf("unauthorized page lookup should remain hidden, got %v", err)
	}
	if store.pagesUser != userID {
		t.Fatal("page lookup did not enforce the requesting user")
	}
}

func TestUploadOperationsPreserveCanEditErrors(t *testing.T) {
	canEditErr := errors.New("database unavailable")
	store := &paginationStore{document: Document{UploadState: "pending"}, canEditErr: canEditErr}
	service := NewService(store, nil, nil, 1)
	userID, documentID := uuid.New(), uuid.New()

	if _, err := service.PrepareUpload(context.Background(), userID, documentID); !errors.Is(err, canEditErr) {
		t.Fatalf("prepare upload error = %v, want underlying can-edit error", err)
	}
	if _, err := service.CompleteUpload(context.Background(), userID, documentID); !errors.Is(err, canEditErr) {
		t.Fatalf("complete upload error = %v, want underlying can-edit error", err)
	}
}

func TestCompleteUploadPreservesOriginalArtifactLookupFailure(t *testing.T) {
	lookupErr := errors.New("database unavailable")
	store := &paginationStore{
		document: Document{UploadState: "pending"}, canEdit: true, originalArtifactsErr: lookupErr,
	}
	service := NewService(store, nil, nil, 1)
	_, err := service.CompleteUpload(context.Background(), uuid.New(), uuid.New())
	if !errors.Is(err, lookupErr) || errors.Is(err, ErrInvalidUpload) {
		t.Fatalf("artifact lookup failure = %v, want underlying database error", err)
	}
}

func TestUploadOperationsRejectUnauthorizedEditor(t *testing.T) {
	store := &paginationStore{document: Document{UploadState: "pending"}}
	service := NewService(store, nil, nil, 1)
	userID, documentID := uuid.New(), uuid.New()

	if _, err := service.PrepareUpload(context.Background(), userID, documentID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("prepare upload error = %v, want ErrForbidden", err)
	}
	if _, err := service.CompleteUpload(context.Background(), userID, documentID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("complete upload error = %v, want ErrForbidden", err)
	}
}
