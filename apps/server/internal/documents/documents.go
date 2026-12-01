package documents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
	platformqueue "github.com/ryangladden/archivelens/apps/server/internal/platform/queue"
	platformstorage "github.com/ryangladden/archivelens/apps/server/internal/platform/storage"
)

var (
	ErrNotFound                  = errors.New("document not found")
	ErrForbidden                 = errors.New("document access forbidden")
	ErrInvalidDate               = errors.New("invalid document date")
	ErrInvalidLocation           = errors.New("invalid document location")
	ErrInvalidType               = errors.New("invalid document type")
	ErrInvalidSearch             = errors.New("invalid document search")
	ErrSemanticSearchUnavailable = errors.New("semantic search unavailable")
	ErrInvalidUpload             = errors.New("invalid upload")
	ErrUploadTooLarge            = errors.New("upload is too large")
)

type Document struct {
	ID                            uuid.UUID        `json:"id"`
	Permission                    string           `json:"permission,omitempty"`
	Title                         string           `json:"title"`
	DocumentType                  string           `json:"document_type"`
	Medium                        string           `json:"medium"`
	Date                          *time.Time       `json:"date,omitempty"`
	DatePrecision                 string           `json:"date_precision,omitempty"` // day or explicit year; absent when undated
	Location                      *string          `json:"location,omitempty"`
	OriginalFilename              string           `json:"original_filename"`
	DeclaredMIMEType              string           `json:"declared_mime_type"`
	UploadState                   string           `json:"upload_state"`
	ArtifactProcessingState       string           `json:"artifact_processing_state"`
	TranscriptionProcessingState  string           `json:"transcription_processing_state"`
	NormalizationProcessingState  string           `json:"normalization_processing_state"`
	SegmentationProcessingState   string           `json:"segmentation_processing_state"`
	ClassificationProcessingState string           `json:"classification_processing_state"`
	EmbeddingProcessingState      string           `json:"embedding_processing_state"`
	CreatedAt                     time.Time        `json:"created_at"`
	UpdatedAt                     time.Time        `json:"updated_at"`
	Authors                       []DocumentAuthor `json:"authors"`
	Persons                       []DocumentPerson `json:"persons"`
}

type DocumentPerson struct {
	ID            uuid.UUID `json:"id"`
	FirstName     string    `json:"first_name"`
	LastName      string    `json:"last_name"`
	PortraitState string    `json:"portrait_state"`
	Role          string    `json:"role"`
}

type DocumentAuthor struct {
	ID            uuid.UUID `json:"id"`
	FirstName     string    `json:"first_name"`
	LastName      string    `json:"last_name"`
	PortraitState string    `json:"portrait_state"`
}

type CreateInput struct {
	Title            string        `json:"title"`
	DocumentType     string        `json:"document_type"`
	Medium           string        `json:"medium"`
	Date             *time.Time    `json:"date,omitempty"`
	Location         *string       `json:"location,omitempty"`
	OriginalFilename string        `json:"original_filename"`
	DeclaredMIMEType string        `json:"declared_mime_type"`
	Sources          []SourceInput `json:"sources,omitempty"`
}

type SourceInput struct {
	Filename         string `json:"filename"`
	DeclaredMIMEType string `json:"declared_mime_type"`
}

type UploadRequest struct {
	PageNumber int               `json:"page_number"`
	Filename   string            `json:"filename"`
	Method     string            `json:"method"`
	URL        string            `json:"url"`
	Headers    map[string]string `json:"headers"`
}

type PreparedUpload struct {
	Items     []UploadRequest `json:"items"`
	ExpiresAt time.Time       `json:"expires_at"`
}

type PreviewPage struct {
	PageNumber int       `json:"page_number"`
	URL        string    `json:"url"`
	ExpiresAt  time.Time `json:"expires_at"`
}

type Page struct {
	Items      []Document `json:"items"`
	Page       int        `json:"page"`
	Limit      int        `json:"limit"`
	Total      int        `json:"total"`
	TotalPages int        `json:"total_pages"`
}

type SearchResult struct {
	DocumentID         uuid.UUID  `json:"document_id"`
	SegmentID          *uuid.UUID `json:"segment_id,omitempty"`
	Title              string     `json:"title"`
	SpanID             uuid.UUID  `json:"span_id"`
	PageNumber         int        `json:"page_number"`
	Snippet            string     `json:"snippet"`
	MatchOffset        int        `json:"match_offset"`
	SnippetMatchOffset int        `json:"snippet_match_offset"`
	MatchType          string     `json:"match_type"`
	Similarity         float64    `json:"similarity"`
}

type SearchPage struct {
	Items      []SearchResult `json:"items"`
	Page       int            `json:"page"`
	Limit      int            `json:"limit"`
	Total      int            `json:"total"`
	TotalPages int            `json:"total_pages"`
}

type QueryEmbedding struct {
	ProviderType         string    `json:"provider_type"`
	EmbeddingSpaceID     string    `json:"embedding_space_id"`
	Model                string    `json:"model"`
	ModelVersion         string    `json:"model_version"`
	ConfigurationVersion string    `json:"configuration_version"`
	Dimensions           int       `json:"dimensions"`
	Metric               string    `json:"metric"`
	Embedding            []float64 `json:"embedding"`
}

type QueryEmbedder interface {
	EmbedQuery(context.Context, string) (QueryEmbedding, error)
}

type semanticSearchStore interface {
	SemanticSearch(context.Context, uuid.UUID, QueryEmbedding, int) ([]SearchResult, error)
}

type Artifact struct {
	ID               uuid.UUID `json:"id"`
	DocumentID       uuid.UUID `json:"document_id"`
	Kind             string    `json:"kind"`
	ObjectKey        string    `json:"object_key,omitempty"`
	MIMEType         string    `json:"mime_type,omitempty"`
	ByteSize         int64     `json:"byte_size,omitempty"`
	ETag             string    `json:"etag,omitempty"`
	State            string    `json:"state"`
	PageNumber       int       `json:"page_number"`
	Filename         string    `json:"filename,omitempty"`
	DeclaredMIMEType string    `json:"declared_mime_type,omitempty"`
}

type InferenceModel struct {
	ProviderType         string `json:"provider_type"`
	Model                string `json:"model"`
	ModelVersion         string `json:"model_version"`
	ConfigurationVersion string `json:"configuration_version"`
}

type Transcription struct {
	ID                     uuid.UUID           `json:"id"`
	NormalizationVersionID *uuid.UUID          `json:"normalization_version_id,omitempty"`
	Normalization          *InferenceModel     `json:"normalization,omitempty"`
	Method                 string              `json:"method"`
	ProviderType           string              `json:"provider_type"`
	Model                  string              `json:"model"`
	ModelVersion           string              `json:"model_version"`
	ConfigurationVersion   string              `json:"configuration_version"`
	Status                 string              `json:"status"`
	Spans                  []TranscriptionSpan `json:"spans"`
}

type TranscriptionSpan struct {
	ID                    uuid.UUID       `json:"id"`
	Ordinal               int             `json:"ordinal"`
	SpanType              string          `json:"span_type"`
	OriginalTranscription string          `json:"original_transcription"`
	Content               string          `json:"content"`
	NormalizedContent     *string         `json:"normalized_content,omitempty"`
	Confidence            *float64        `json:"confidence,omitempty"`
	PageNumber            int             `json:"page_number"`
	SourceGeometry        json.RawMessage `json:"source_geometry,omitempty"`
}

type SuggestionOption struct {
	Text   string `json:"text"`
	Source string `json:"source"`
}

type Suggestion struct {
	ID            uuid.UUID          `json:"id"`
	SpanID        uuid.UUID          `json:"span_id"`
	Type          string             `json:"type"`
	Source        string             `json:"source"`
	SourceOffset  *int               `json:"source_offset"`
	SourceLength  *int               `json:"source_length"`
	ContentOffset *int               `json:"content_offset"`
	ContentLength *int               `json:"content_length"`
	OriginalText  string             `json:"original_text"`
	SuggestedText string             `json:"suggested_text"`
	Options       []SuggestionOption `json:"options"`
	Confidence    *float64           `json:"confidence"`
	State         string             `json:"state"`
	PersonID      *uuid.UUID         `json:"person_id,omitempty"`
}

type Job struct {
	ID                   uuid.UUID  `json:"id"`
	DocumentID           uuid.UUID  `json:"document_id"`
	Type                 string     `json:"job_type"`
	State                string     `json:"state"`
	CurrentAttemptID     uuid.UUID  `json:"current_attempt_id"`
	AttemptNumber        int        `json:"attempt_number"`
	LastHeartbeatAt      *time.Time `json:"last_heartbeat_at,omitempty"`
	ErrorCode            *string    `json:"error_code,omitempty"`
	ErrorMessage         *string    `json:"error_message,omitempty"`
	ProviderType         string     `json:"provider_type,omitempty"`
	Model                string     `json:"model,omitempty"`
	ModelVersion         string     `json:"model_version,omitempty"`
	ConfigurationVersion string     `json:"configuration_version,omitempty"`
}

type Store interface {
	Create(context.Context, uuid.UUID, CreateInput) (Document, error)
	List(context.Context, uuid.UUID, int, int) ([]Document, int, error)
	Search(context.Context, uuid.UUID, string, bool, int, int) ([]SearchResult, int, error)
	Get(context.Context, uuid.UUID, uuid.UUID) (Document, error)
	SetDate(context.Context, uuid.UUID, uuid.UUID, time.Time) error
	SetYearDate(context.Context, uuid.UUID, uuid.UUID, int) error
	SetLocation(context.Context, uuid.UUID, uuid.UUID, string) error
	SetType(context.Context, uuid.UUID, uuid.UUID, string) error
	CanEdit(context.Context, uuid.UUID, uuid.UUID) (bool, error)
	PrepareOriginalArtifacts(context.Context, uuid.UUID) ([]Artifact, error)
	OriginalArtifacts(context.Context, uuid.UUID) ([]Artifact, error)
	ArtifactJob(context.Context, uuid.UUID) (Job, error)
	CompleteUploadAndCreateJob(context.Context, uuid.UUID, []platformstorage.ObjectInfo, []string) (Job, error)
	Processing(context.Context, uuid.UUID, uuid.UUID) ([]Job, error)
	AvailableArtifact(context.Context, uuid.UUID, uuid.UUID, string) (Artifact, error)
	AvailablePages(context.Context, uuid.UUID, uuid.UUID) ([]Artifact, error)
	Transcription(context.Context, uuid.UUID, uuid.UUID) (Transcription, error)
	Suggestions(context.Context, uuid.UUID, uuid.UUID) ([]Suggestion, error)
}

func (s *Service) Suggestions(ctx context.Context, userID, documentID uuid.UUID) ([]Suggestion, error) {
	return s.store.Suggestions(ctx, userID, documentID)
}

type Storage interface {
	PresignPut(context.Context, string, string) (string, time.Time, error)
	PresignGet(context.Context, string) (string, time.Time, error)
	Inspect(context.Context, string, int64) (platformstorage.ObjectInfo, error)
}

type Queue interface {
	EnqueueArtifact(context.Context, platformqueue.ArtifactJob) error
}

type Service struct {
	store         Store
	storage       Storage
	queue         Queue
	maximumUpload int64
	queryEmbedder QueryEmbedder
}

func NewService(store Store, storage Storage, queue Queue, maximumUpload int64) *Service {
	return &Service{store: store, storage: storage, queue: queue, maximumUpload: maximumUpload}
}

func (s *Service) SetQueryEmbedder(embedder QueryEmbedder) { s.queryEmbedder = embedder }

func (s *Service) Create(ctx context.Context, ownerID uuid.UUID, input CreateInput) (Document, error) {
	input.Title = strings.TrimSpace(input.Title)
	if len(input.Sources) == 0 && input.OriginalFilename != "" {
		input.Sources = []SourceInput{{Filename: input.OriginalFilename, DeclaredMIMEType: input.DeclaredMIMEType}}
	}
	if input.Title == "" || !allowedDocumentType(input.DocumentType) || input.Medium != "visual" || len(input.Sources) < 1 || len(input.Sources) > 100 {
		return Document{}, ErrInvalidUpload
	}
	nonImageCount := 0
	for index := range input.Sources {
		source := &input.Sources[index]
		source.Filename = strings.TrimSpace(strings.ReplaceAll(source.Filename, "\\", "/"))
		if source.Filename == "" || path.IsAbs(source.Filename) || strings.Contains(source.Filename, "../") || len(source.Filename) > 512 {
			return Document{}, ErrInvalidUpload
		}
		source.DeclaredMIMEType = strings.ToLower(strings.TrimSpace(strings.Split(source.DeclaredMIMEType, ";")[0]))
		wanted, ok := allowedSourceTypes()[strings.ToLower(filepath.Ext(source.Filename))]
		if !ok || !equivalentMIME(source.DeclaredMIMEType, wanted) {
			return Document{}, ErrInvalidUpload
		}
		if !strings.HasPrefix(wanted, "image/") {
			nonImageCount++
		}
	}
	// Multi-file documents are ordered image pages. PDF and typed documents
	// have their own internal page model and must be uploaded individually.
	if nonImageCount > 1 || (nonImageCount == 1 && len(input.Sources) != 1) {
		return Document{}, ErrInvalidUpload
	}
	input.OriginalFilename = input.Sources[0].Filename
	input.DeclaredMIMEType = input.Sources[0].DeclaredMIMEType
	return s.store.Create(ctx, ownerID, input)
}

func (s *Service) List(ctx context.Context, userID uuid.UUID, page, limit int) (Page, error) {
	if page < 1 {
		page = 1
	}
	if !allowedPageSize(limit) {
		limit = 20
	}
	items, total, err := s.store.List(ctx, userID, limit, (page-1)*limit)
	if err != nil {
		return Page{}, diagnostics.At(err)
	}
	totalPages := 0
	if total > 0 {
		totalPages = (total + limit - 1) / limit
	}
	return Page{Items: items, Page: page, Limit: limit, Total: total, TotalPages: totalPages}, nil
}

func (s *Service) Search(ctx context.Context, userID uuid.UUID, query string, fuzzy bool, page, limit int) (SearchPage, error) {
	query = strings.TrimSpace(query)
	if query == "" || len([]rune(query)) > 200 || strings.IndexFunc(query, unicode.IsControl) >= 0 {
		return SearchPage{}, ErrInvalidSearch
	}
	if page < 1 {
		page = 1
	}
	if !allowedPageSize(limit) {
		limit = 20
	}
	items, total, err := s.store.Search(ctx, userID, query, fuzzy, limit, (page-1)*limit)
	if err != nil {
		return SearchPage{}, diagnostics.At(err)
	}
	totalPages := 0
	if total > 0 {
		totalPages = (total + limit - 1) / limit
	}
	return SearchPage{Items: items, Page: page, Limit: limit, Total: total, TotalPages: totalPages}, nil
}

// ValidEmbeddingSpaceID accepts only the bounded, non-secret profile identifier syntax.
func ValidEmbeddingSpaceID(value string) bool {
	if len(value) < 1 || len(value) > 128 || !isASCIIAlphaNumeric(value[0]) {
		return false
	}
	for i := 1; i < len(value); i++ {
		b := value[i]
		if !isASCIIAlphaNumeric(b) && b != '.' && b != '_' && b != ':' && b != '-' {
			return false
		}
	}
	return true
}

func isASCIIAlphaNumeric(value byte) bool {
	return value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' || value >= '0' && value <= '9'
}

func (s *Service) SemanticSearch(ctx context.Context, userID uuid.UUID, query string, limit int) (SearchPage, error) {
	query = strings.TrimSpace(query)
	if query == "" || len([]rune(query)) > 200 || strings.IndexFunc(query, unicode.IsControl) >= 0 {
		return SearchPage{}, ErrInvalidSearch
	}
	if !allowedPageSize(limit) {
		limit = 20
	}
	store, ok := s.store.(semanticSearchStore)
	if !ok || s.queryEmbedder == nil {
		return SearchPage{}, ErrSemanticSearchUnavailable
	}
	embedding, err := s.queryEmbedder.EmbedQuery(ctx, query)
	if err != nil {
		return SearchPage{}, fmt.Errorf("%w: %w", ErrSemanticSearchUnavailable, err)
	}
	if (embedding.ProviderType != "ollama" && embedding.ProviderType != "openai") || !ValidEmbeddingSpaceID(embedding.EmbeddingSpaceID) || embedding.Model == "" ||
		embedding.ModelVersion == "" || embedding.ConfigurationVersion != "segment-content-v1" || embedding.Metric != "cosine" ||
		(embedding.Dimensions != 768 && embedding.Dimensions != 1024 && embedding.Dimensions != 1536) || len(embedding.Embedding) != embedding.Dimensions {
		return SearchPage{}, ErrSemanticSearchUnavailable
	}
	normSquared := 0.0
	for _, value := range embedding.Embedding {
		if math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > math.MaxFloat32 {
			return SearchPage{}, ErrSemanticSearchUnavailable
		}
		normSquared += value * value
	}
	if normSquared == 0 {
		return SearchPage{}, ErrSemanticSearchUnavailable
	}
	items, err := store.SemanticSearch(ctx, userID, embedding, limit)
	if err != nil {
		return SearchPage{}, diagnostics.At(err)
	}
	totalPages := 0
	if len(items) > 0 {
		totalPages = 1
	}
	return SearchPage{Items: items, Page: 1, Limit: limit, Total: len(items), TotalPages: totalPages}, nil
}

func (s *Service) Get(ctx context.Context, userID, documentID uuid.UUID) (Document, error) {
	document, err := s.store.Get(ctx, userID, documentID)
	if err != nil {
		return Document{}, err
	}
	return document, nil
}

func (s *Service) SetDate(ctx context.Context, userID, documentID uuid.UUID, date time.Time) error {
	if date.IsZero() {
		return ErrInvalidDate
	}
	return s.store.SetDate(ctx, userID, documentID, date)
}

// SetYearDate records user-confirmed year precision. It cannot be inferred
// from January 1, from OCR, or from a model-proposed interval.
func (s *Service) SetYearDate(ctx context.Context, userID, documentID uuid.UUID, year int) error {
	if year < 1 || year > 9999 {
		return ErrInvalidDate
	}
	return s.store.SetYearDate(ctx, userID, documentID, year)
}

func (s *Service) SetType(ctx context.Context, userID, documentID uuid.UUID, documentType string) error {
	if !allowedDocumentType(documentType) {
		return ErrInvalidType
	}
	return s.store.SetType(ctx, userID, documentID, documentType)
}

func (s *Service) SetLocation(ctx context.Context, userID, documentID uuid.UUID, location string) error {
	location = strings.TrimSpace(location)
	if location == "" || len([]rune(location)) > 255 {
		return ErrInvalidLocation
	}
	return s.store.SetLocation(ctx, userID, documentID, location)
}

// CanReportUpload checks current edit permission without changing upload or job state.
func (s *Service) CanReportUpload(ctx context.Context, userID, documentID uuid.UUID) (bool, error) {
	return s.store.CanEdit(ctx, userID, documentID)
}

func (s *Service) PrepareUpload(ctx context.Context, userID, documentID uuid.UUID) (PreparedUpload, error) {
	document, err := s.store.Get(ctx, userID, documentID)
	if err != nil {
		return PreparedUpload{}, err
	}
	if document.UploadState != "created" && document.UploadState != "pending" {
		return PreparedUpload{}, ErrInvalidUpload
	}
	allowed, err := s.store.CanEdit(ctx, userID, documentID)
	if err != nil {
		return PreparedUpload{}, err
	}
	if !allowed {
		return PreparedUpload{}, ErrForbidden
	}
	artifacts, err := s.store.PrepareOriginalArtifacts(ctx, documentID)
	if err != nil {
		return PreparedUpload{}, err
	}
	if len(artifacts) == 0 {
		return PreparedUpload{}, ErrInvalidUpload
	}
	prepared := PreparedUpload{Items: make([]UploadRequest, 0, len(artifacts))}
	for _, artifact := range artifacts {
		url, expires, err := s.storage.PresignPut(ctx, artifact.ObjectKey, artifact.DeclaredMIMEType)
		if err != nil {
			return PreparedUpload{}, err
		}
		if expires.After(prepared.ExpiresAt) {
			prepared.ExpiresAt = expires
		}
		prepared.Items = append(prepared.Items, UploadRequest{PageNumber: artifact.PageNumber, Filename: artifact.Filename, Method: "PUT", URL: url, Headers: map[string]string{"Content-Type": artifact.DeclaredMIMEType}})
	}
	return prepared, nil
}

func (s *Service) CompleteUpload(ctx context.Context, userID, documentID uuid.UUID) (Job, error) {
	document, err := s.store.Get(ctx, userID, documentID)
	if err != nil {
		return Job{}, err
	}
	allowed, err := s.store.CanEdit(ctx, userID, documentID)
	if err != nil {
		return Job{}, err
	}
	if !allowed {
		return Job{}, ErrForbidden
	}
	if document.UploadState == "uploaded" {
		job, err := s.store.ArtifactJob(ctx, documentID)
		if err != nil {
			return Job{}, err
		}
		if document.ArtifactProcessingState == "queued" {
			err = s.enqueueArtifact(ctx, job)
		}
		return job, err
	}
	if document.UploadState != "pending" {
		return Job{}, ErrInvalidUpload
	}
	artifacts, err := s.store.OriginalArtifacts(ctx, documentID)
	if err != nil {
		return Job{}, err
	}
	if len(artifacts) == 0 {
		return Job{}, ErrInvalidUpload
	}
	infos := make([]platformstorage.ObjectInfo, 0, len(artifacts))
	detectedTypes := make([]string, 0, len(artifacts))
	var total int64
	for _, artifact := range artifacts {
		info, inspectErr := s.storage.Inspect(ctx, artifact.ObjectKey, 512)
		if inspectErr != nil {
			// Only a classified missing object is invalid user input. A denied
			// HEAD, failing GET, timeout or storage outage leaves the upload pending.
			if platformstorage.ObjectFailureDetails(inspectErr).Missing {
				// Keep the SDK cause available for classification while the HTTP
				// boundary treats this recognized absence as invalid input.
				return Job{}, fmt.Errorf("%w: %w", ErrInvalidUpload, inspectErr)
			}
			return Job{}, inspectErr
		}
		total += info.Size
		if info.Size <= 0 || total > s.maximumUpload || (isContinuousSourceName(artifact.Filename) && info.Size > 16<<20) {
			return Job{}, ErrUploadTooLarge
		}
		detected := detectSourceType(info.Prefix)
		if !validSource(artifact.Filename, artifact.DeclaredMIMEType, info.ContentType, detected) {
			return Job{}, ErrInvalidUpload
		}
		infos = append(infos, info)
		detectedTypes = append(detectedTypes, detected)
	}
	job, err := s.store.CompleteUploadAndCreateJob(ctx, documentID, infos, detectedTypes)
	if err != nil {
		return Job{}, err
	}
	err = s.enqueueArtifact(ctx, job)
	return job, err
}

func (s *Service) enqueueArtifact(ctx context.Context, job Job) error {
	return diagnostics.At(s.queue.EnqueueArtifact(ctx, platformqueue.ArtifactJob{
		JobID: job.ID, AttemptID: job.CurrentAttemptID, DocumentID: job.DocumentID,
	}))
}

func (s *Service) Processing(ctx context.Context, userID, documentID uuid.UUID) ([]Job, error) {
	return s.store.Processing(ctx, userID, documentID)
}

func (s *Service) ArtifactURL(ctx context.Context, userID, documentID uuid.UUID, kind string) (string, time.Time, error) {
	artifact, err := s.store.AvailableArtifact(ctx, userID, documentID, kind)
	if err != nil {
		return "", time.Time{}, err
	}
	return s.storage.PresignGet(ctx, artifact.ObjectKey)
}

func (s *Service) Pages(ctx context.Context, userID, documentID uuid.UUID) ([]PreviewPage, error) {
	artifacts, err := s.store.AvailablePages(ctx, userID, documentID)
	if err != nil {
		return nil, err
	}
	result := make([]PreviewPage, 0, len(artifacts))
	for _, artifact := range artifacts {
		url, expires, signErr := s.storage.PresignGet(ctx, artifact.ObjectKey)
		if signErr != nil {
			return nil, signErr
		}
		result = append(result, PreviewPage{PageNumber: artifact.PageNumber, URL: url, ExpiresAt: expires})
	}
	return result, nil
}

func (s *Service) Transcription(ctx context.Context, userID, documentID uuid.UUID) (Transcription, error) {
	return s.store.Transcription(ctx, userID, documentID)
}

func allowedSourceTypes() map[string]string {
	return map[string]string{
		".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png",
		".webp": "image/webp", ".tif": "image/tiff", ".tiff": "image/tiff",
		".bmp": "image/bmp", ".heic": "image/heic", ".heif": "image/heif",
		".pdf": "application/pdf",
		".txt": "text/plain", ".md": "text/markdown", ".markdown": "text/markdown",
		".rtf": "application/rtf", ".doc": "application/msword",
		".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		".odt":  "application/vnd.oasis.opendocument.text",
		".fodt": "application/vnd.oasis.opendocument.text-flat-xml",
	}
}

func isContinuousSourceName(filename string) bool {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".txt", ".md", ".markdown", ".rtf":
		return true
	default:
		return false
	}
}

func allowedDocumentType(value string) bool {
	return value == "letter" || value == "journal"
}

func allowedPageSize(value int) bool {
	switch value {
	case 10, 20, 30, 50, 75, 100:
		return true
	default:
		return false
	}
}

func validSource(filename, declared, stored, detected string) bool {
	wanted, ok := allowedSourceTypes()[strings.ToLower(filepath.Ext(filename))]
	if !ok || !equivalentMIME(declared, wanted) || !detectedSourceMatches(detected, wanted) {
		return false
	}
	if stored == "" || stored == "application/octet-stream" {
		return true
	}
	storedType, _, err := mime.ParseMediaType(stored)
	return err == nil && equivalentMIME(strings.ToLower(storedType), wanted)
}

func detectedSourceMatches(detected, wanted string) bool {
	if equivalentMIME(detected, wanted) {
		return true
	}
	if detected == "application/zip" && (wanted == "application/vnd.openxmlformats-officedocument.wordprocessingml.document" || wanted == "application/vnd.oasis.opendocument.text") {
		return true
	}
	if (detected == "text/xml" || detected == "application/xml") && wanted == "application/vnd.oasis.opendocument.text-flat-xml" {
		// The complete document and ODF namespace are validated by the worker.
		return true
	}
	return detected == "text/plain" && wanted == "text/markdown"
}

func equivalentMIME(left, right string) bool {
	if left == right || ((left == "image/heic" || left == "image/heif") && (right == "image/heic" || right == "image/heif")) {
		return true
	}
	aliases := map[string]string{
		"application/x-rtf": "application/rtf", "text/rtf": "application/rtf",
		"text/x-markdown": "text/markdown",
	}
	return aliases[left] == right || aliases[right] == left
}

func detectSourceType(prefix []byte) string {
	if len(prefix) >= 12 && string(prefix[:4]) == "%PDF" {
		return "application/pdf"
	}
	if len(prefix) >= 12 && string(prefix[:4]) == "RIFF" && string(prefix[8:12]) == "WEBP" {
		return "image/webp"
	}
	if len(prefix) >= 4 && ((prefix[0] == 'I' && prefix[1] == 'I' && prefix[2] == 42 && prefix[3] == 0) || (prefix[0] == 'M' && prefix[1] == 'M' && prefix[2] == 0 && prefix[3] == 42)) {
		return "image/tiff"
	}
	if len(prefix) >= 2 && string(prefix[:2]) == "BM" {
		return "image/bmp"
	}
	if len(prefix) >= 8 && string(prefix[:8]) == "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1" {
		return "application/msword"
	}
	trimmed := strings.TrimSpace(string(prefix))
	if strings.HasPrefix(trimmed, "{\\rtf") {
		return "application/rtf"
	}
	if strings.HasPrefix(trimmed, "<?xml") && strings.Contains(trimmed, "opendocument") {
		return "application/vnd.oasis.opendocument.text-flat-xml"
	}
	if len(prefix) >= 4 && string(prefix[:4]) == "PK\x03\x04" {
		// ZIP is the container for both DOCX and ODT. The worker inspects the
		// complete archive before accepting the processing attempt.
		return "application/zip"
	}
	if len(prefix) >= 12 && string(prefix[4:8]) == "ftyp" {
		brand := string(prefix[8:12])
		if brand == "heic" || brand == "heix" || brand == "hevc" || brand == "hevx" || brand == "mif1" || brand == "msf1" {
			if brand == "heif" {
				return "image/heif"
			}
			return "image/heic"
		}
	}
	detected := strings.ToLower(strings.Split(http.DetectContentType(prefix), ";")[0])
	return detected
}
