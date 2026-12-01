package jobs

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
	platformstorage "github.com/ryangladden/archivelens/apps/server/internal/platform/storage"
)

var (
	ErrNotFound          = errors.New("job not found")
	ErrStaleAttempt      = errors.New("attempt is no longer current")
	ErrInvalidState      = errors.New("invalid job state")
	ErrInvalidArtifact   = errors.New("invalid artifact")
	ErrInvalidSuggestion = errors.New("invalid suggestion review")
	ErrInvalidProposal   = errors.New("invalid suggestion proposal")
	ErrProposalConflict  = errors.New("selected normalized text has changed")
	ErrForbidden         = errors.New("document edit permission required")
	ErrQueueUnavailable  = errors.New("queue unavailable")
	ErrRetryExhausted    = errors.New("job retry limit exhausted")
	ErrProcessingActive  = errors.New("document processing is already active")
)

type StateUpdate struct {
	AttemptID    uuid.UUID `json:"attempt_id"`
	State        string    `json:"state"`
	WorkerID     string    `json:"worker_id,omitempty"`
	Retryable    *bool     `json:"retryable,omitempty"`
	ErrorCode    string    `json:"error_code,omitempty"`
	ErrorMessage string    `json:"error_message,omitempty"`
}

type ArtifactInput struct {
	Kind       string `json:"kind"`
	ObjectKey  string `json:"object_key"`
	MIMEType   string `json:"mime_type"`
	PageNumber int    `json:"page_number"`
}

type ArtifactOutputInput struct {
	Kind       string `json:"kind"`
	PageNumber int    `json:"page_number"`
}

type TranscriptionInput struct {
	JobID                uuid.UUID                `json:"job_id"`
	AttemptID            uuid.UUID                `json:"attempt_id"`
	Method               string                   `json:"method"`
	ProviderType         string                   `json:"provider_type"`
	Model                string                   `json:"model"`
	ModelVersion         string                   `json:"model_version"`
	ConfigurationVersion string                   `json:"configuration_version"`
	TotalSpans           int                      `json:"total_spans"`
	Spans                []TranscriptionSpanInput `json:"spans"`
}

type TranscriptionSpanInput struct {
	Ordinal               int      `json:"ordinal"`
	SpanType              string   `json:"span_type"`
	OriginalTranscription string   `json:"original_transcription"`
	Confidence            *float64 `json:"confidence,omitempty"`
	PageNumber            int      `json:"page_number,omitempty"`
	SourceGeometry        any      `json:"source_geometry,omitempty"`
}

type TextSpan struct {
	ID         uuid.UUID `json:"id"`
	Ordinal    int       `json:"ordinal"`
	Content    string    `json:"content"`
	PageNumber *int      `json:"page_number,omitempty"`
}

type ProcessingInput struct {
	DocumentID   uuid.UUID  `json:"document_id"`
	VersionID    uuid.UUID  `json:"version_id"`
	SourceMethod string     `json:"source_method"`
	Spans        []TextSpan `json:"spans"`
}

type SuggestionOption struct {
	Text   string `json:"text"`
	Source string `json:"source"`
}

type SuggestionInput struct {
	Type          string             `json:"type"`
	SourceOffset  int                `json:"source_offset"`
	SourceLength  int                `json:"source_length"`
	ContentOffset int                `json:"content_offset"`
	ContentLength int                `json:"content_length"`
	OriginalText  string             `json:"original_text"`
	SuggestedText string             `json:"suggested_text"`
	Confidence    float64            `json:"confidence"`
	Options       []SuggestionOption `json:"options,omitempty"`
}

type NormalizedSpanInput struct {
	SpanID            uuid.UUID         `json:"span_id"`
	NormalizedContent string            `json:"normalized_content"`
	Suggestions       []SuggestionInput `json:"suggestions"`
}

type NormalizationInput struct {
	JobID                uuid.UUID             `json:"job_id"`
	AttemptID            uuid.UUID             `json:"attempt_id"`
	ProviderType         string                `json:"provider_type"`
	Model                string                `json:"model"`
	ModelVersion         string                `json:"model_version"`
	ConfigurationVersion string                `json:"configuration_version"`
	PromptVersion        string                `json:"prompt_version"`
	TotalSpans           int                   `json:"total_spans"`
	Spans                []NormalizedSpanInput `json:"spans"`
}

type SegmentInput struct {
	Ordinal             int       `json:"ordinal"`
	FirstSpanID         uuid.UUID `json:"first_span_id"`
	LastSpanID          uuid.UUID `json:"last_span_id"`
	Content             string    `json:"content"`
	EstimatedTokenCount int       `json:"estimated_token_count"`
}

type SegmentationInput struct {
	JobID                uuid.UUID      `json:"job_id"`
	AttemptID            uuid.UUID      `json:"attempt_id"`
	ConfigurationVersion string         `json:"configuration_version"`
	TargetTokenCount     int            `json:"target_token_count"`
	OverlapTokenCount    int            `json:"overlap_token_count"`
	TotalSegments        int            `json:"total_segments"`
	Segments             []SegmentInput `json:"segments"`
}

type EmbeddingSegment struct {
	ID      uuid.UUID `json:"id"`
	Ordinal int       `json:"ordinal"`
	Content string    `json:"content"`
}

type EmbeddingInput struct {
	DocumentID        uuid.UUID          `json:"document_id"`
	SegmentationRunID uuid.UUID          `json:"segmentation_run_id"`
	Segments          []EmbeddingSegment `json:"segments"`
}

type SegmentEmbedding struct {
	SegmentID     uuid.UUID `json:"segment_id"`
	ContentSHA256 string    `json:"content_sha256"`
	Embedding     []float64 `json:"embedding"`
}

type EmbeddingBatch struct {
	JobID                uuid.UUID          `json:"job_id"`
	AttemptID            uuid.UUID          `json:"attempt_id"`
	SegmentationRunID    uuid.UUID          `json:"segmentation_run_id"`
	ProviderType         string             `json:"provider_type"`
	Model                string             `json:"model"`
	ModelVersion         string             `json:"model_version"`
	ConfigurationVersion string             `json:"configuration_version"`
	EmbeddingSpaceID     string             `json:"embedding_space_id"`
	Dimensions           int                `json:"dimensions"`
	Metric               string             `json:"metric"`
	TotalSegments        int                `json:"total_segments"`
	Segments             []SegmentEmbedding `json:"segments"`
}

type DispatchDetails struct {
	JobID      uuid.UUID       `json:"job_id"`
	AttemptID  uuid.UUID       `json:"attempt_id"`
	DocumentID uuid.UUID       `json:"document_id"`
	JobType    string          `json:"job_type"`
	State      string          `json:"state"`
	Source     *SignedRequest  `json:"source,omitempty"`
	Sources    []SignedRequest `json:"sources,omitempty"`
	Outputs    []SignedRequest `json:"outputs"`
}

type QueuedJob struct {
	JobID      uuid.UUID `json:"job_id"`
	AttemptID  uuid.UUID `json:"attempt_id"`
	DocumentID uuid.UUID `json:"document_id"`
	JobType    string    `json:"job_type"`
	State      string    `json:"state,omitempty"`
}

type SuggestionReviewInput struct {
	Action          string     `json:"action"`
	ReplacementText string     `json:"replacement_text,omitempty"`
	OptionText      string     `json:"option_text,omitempty"`
	PersonID        *uuid.UUID `json:"person_id,omitempty"`
}

type SuggestionProposalInput struct {
	PersonID               *uuid.UUID `json:"person_id,omitempty"`
	NormalizationVersionID uuid.UUID  `json:"normalization_version_id"`
	SpanID                 uuid.UUID  `json:"span_id"`
	Type                   string     `json:"type"`
	ContentOffset          int        `json:"content_offset"`
	OriginalText           string     `json:"original_text"`
	SuggestedText          string     `json:"suggested_text"`
}

type TextUpdateInput struct {
	NormalizationVersionID uuid.UUID `json:"normalization_version_id"`
	SpanID                 uuid.UUID `json:"span_id"`
	ContentOffset          int       `json:"content_offset"`
	OriginalText           string    `json:"original_text"`
	ReplacementText        string    `json:"replacement_text"`
}

type TextUpdateResult struct {
	Content                      string     `json:"content"`
	ContentChanged               bool       `json:"content_changed"`
	SegmentationJob              *QueuedJob `json:"segmentation_job,omitempty"`
	SegmentationDispatchDeferred bool       `json:"segmentation_dispatch_deferred,omitempty"`
}

type SuggestionProposalResult struct {
	ID    uuid.UUID `json:"id"`
	State string    `json:"state"`
}

type SuggestionReviewResult struct {
	SuggestionID                 uuid.UUID  `json:"suggestion_id"`
	Action                       string     `json:"action"`
	State                        string     `json:"state"`
	Content                      string     `json:"content"`
	ContentChanged               bool       `json:"content_changed"`
	SegmentationJob              *QueuedJob `json:"segmentation_job,omitempty"`
	SegmentationDispatchDeferred bool       `json:"segmentation_dispatch_deferred,omitempty"`
}

func canReviewSuggestion(permission string) bool {
	return permission == "edit" || permission == "own"
}

func canProposeSuggestion(permission string) bool {
	return permission == "read" || permission == "edit" || permission == "share" || permission == "own"
}

func validSuggestionProposal(input SuggestionProposalInput) bool {
	if input.PersonID != nil && (*input.PersonID == uuid.Nil || input.Type != "person" || input.OriginalText != input.SuggestedText || strings.TrimSpace(input.OriginalText) == "" || len([]rune(input.OriginalText)) > 200 || strings.ContainsAny(input.OriginalText, "\r\n")) {
		return false
	}
	if input.NormalizationVersionID == uuid.Nil || input.SpanID == uuid.Nil || input.ContentOffset < 0 ||
		input.OriginalText == "" || strings.TrimSpace(input.SuggestedText) == "" ||
		(input.PersonID == nil && input.OriginalText == input.SuggestedText) || len([]rune(input.OriginalText)) > 2000 ||
		len([]rune(input.SuggestedText)) > 2000 {
		return false
	}
	switch input.Type {
	case "transcription_correction", "person", "relationship", "location":
		return true
	default:
		return false
	}
}

func validTextUpdate(input TextUpdateInput) bool {
	return input.NormalizationVersionID != uuid.Nil && input.SpanID != uuid.Nil && input.ContentOffset >= 0 &&
		input.OriginalText != "" && strings.TrimSpace(input.ReplacementText) != "" &&
		input.OriginalText != input.ReplacementText && len([]rune(input.OriginalText)) <= 2000 &&
		len([]rune(input.ReplacementText)) <= 2000
}

// QueueDispatchError identifies a durable retry that could not be dispatched.
// The wrapped error remains available to errors.Is and errors.As.
type DispatchFailure struct {
	DocumentID uuid.UUID
	JobID      uuid.UUID
	AttemptID  uuid.UUID
	Cause      error `json:"-"` // never serialized or logged as text; preserves each failed enqueue origin
}

type QueueDispatchError struct {
	DocumentID     uuid.UUID
	JobID          uuid.UUID
	AttemptID      uuid.UUID
	Retried        int
	FailedAttempts []DispatchFailure
	Err            error `json:"-"`
}

func (e *QueueDispatchError) Error() string { return "queue dispatch unavailable" }
func (e *QueueDispatchError) Unwrap() error { return e.Err }

type AdminJob struct {
	ID            uuid.UUID `json:"id"`
	DocumentID    uuid.UUID `json:"document_id"`
	DocumentTitle string    `json:"document_title"`
	JobType       string    `json:"job_type"`
	State         string    `json:"state"`
	AttemptID     uuid.UUID `json:"attempt_id"`
	AttemptNumber int       `json:"attempt_number"`
	Retryable     bool      `json:"retryable"`
	ErrorMessage  *string   `json:"error_message,omitempty"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type JobStatistic struct {
	JobType string `json:"job_type"`
	State   string `json:"state"`
	Count   int    `json:"count"`
}
type AdminDashboard struct {
	Jobs       []AdminJob     `json:"jobs"`
	Statistics []JobStatistic `json:"statistics"`
}

type SignedRequest struct {
	Kind       string            `json:"kind"`
	Method     string            `json:"method"`
	URL        string            `json:"url"`
	Headers    map[string]string `json:"headers,omitempty"`
	ObjectKey  string            `json:"object_key"`
	PageNumber int               `json:"page_number,omitempty"`
	Filename   string            `json:"filename,omitempty"`
}

type DispatchSource struct {
	ObjectKey, Kind, Filename string
	PageNumber                int
}

type Store interface {
	DispatchSources(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, string, string, []DispatchSource, error)
	JobType(context.Context, uuid.UUID, uuid.UUID) (string, error)
	UpdateState(context.Context, uuid.UUID, StateUpdate) error
	Heartbeat(context.Context, uuid.UUID, uuid.UUID) error
	JobDocument(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, error)
	CompletionDocument(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, error)
	RecordArtifact(context.Context, uuid.UUID, uuid.UUID, ArtifactInput, platformstorage.ObjectInfo) error
	RequiredArtifacts(context.Context, uuid.UUID, uuid.UUID) (map[string]string, error)
	CompleteArtifactJob(context.Context, uuid.UUID, uuid.UUID) (QueuedJob, error)
	RecordTranscription(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, TranscriptionInput) error
	CompleteTranscription(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (QueuedJob, error)
	ProcessingInput(context.Context, uuid.UUID, uuid.UUID) (ProcessingInput, error)
	RecordNormalization(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, NormalizationInput) error
	CompleteNormalization(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (QueuedJob, error)
	RecordSegmentation(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, SegmentationInput) error
	CompleteSegmentation(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) ([]QueuedJob, error)
	EmbeddingInput(context.Context, uuid.UUID, uuid.UUID) (EmbeddingInput, error)
	RecordEmbeddings(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, EmbeddingBatch) error
	CompleteEmbedding(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error
	ClassificationInput(context.Context, uuid.UUID, uuid.UUID) (ClassificationInput, error)
	RecordClassification(context.Context, uuid.UUID, ClassificationBatch) error
	CompleteClassification(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error
	DocumentClassifications(context.Context, uuid.UUID, uuid.UUID) (ClassificationView, error)
	StartReclassification(context.Context, uuid.UUID, uuid.UUID) (QueuedJob, error)
	RetryFailed(context.Context, uuid.UUID, uuid.UUID) (QueuedJob, error)
	RestartFailed(context.Context, uuid.UUID, uuid.UUID) (QueuedJob, error)
	ExpireTimedOut(context.Context) ([]QueuedJob, error)
	PendingJobs(context.Context) ([]QueuedJob, error)
	AdminJobs(context.Context, int) ([]AdminJob, error)
	JobStatistics(context.Context) ([]JobStatistic, error)
	RetryCandidate(context.Context, uuid.UUID) (uuid.UUID, error)
	RetryCandidates(context.Context, string) ([]QueuedJob, error)
	StartRetranscription(context.Context, uuid.UUID, uuid.UUID, bool) (QueuedJob, error)
	ReviewSuggestion(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, SuggestionReviewInput) (SuggestionReviewResult, error)
	ProposeSuggestion(context.Context, uuid.UUID, uuid.UUID, SuggestionProposalInput) (SuggestionProposalResult, error)
	UpdateSpanText(context.Context, uuid.UUID, uuid.UUID, TextUpdateInput) (TextUpdateResult, error)
}

func (s *Service) AdminDashboard(ctx context.Context) (AdminDashboard, error) {
	items, err := s.store.AdminJobs(ctx, 1000)
	if err != nil {
		return AdminDashboard{}, diagnostics.At(err)
	}
	statistics, err := s.store.JobStatistics(ctx)
	if err != nil {
		return AdminDashboard{}, diagnostics.At(err)
	}
	return AdminDashboard{Jobs: items, Statistics: statistics}, nil
}

// StartRetranscription creates a new durable transcription attempt. Enqueue failure
// does not roll it back: reconciliation can dispatch the pending job later.
func (s *Service) StartRetranscription(ctx context.Context, userID, documentID uuid.UUID, keepRecoveredLines bool) (QueuedJob, error) {
	queued, err := s.store.StartRetranscription(ctx, userID, documentID, keepRecoveredLines)
	if err != nil {
		return QueuedJob{}, err
	}
	if err := s.queue.EnqueueJob(ctx, queued); err != nil {
		return queued, &QueueDispatchError{JobID: queued.JobID, AttemptID: queued.AttemptID, DocumentID: queued.DocumentID, Err: fmt.Errorf("%w: re-transcribe: %w", ErrQueueUnavailable, diagnostics.At(err))}
	}
	return queued, nil
}

func (s *Service) RetryJob(ctx context.Context, jobID uuid.UUID) error {
	attemptID, err := s.store.RetryCandidate(ctx, jobID)
	if err != nil {
		return err
	}
	queued, err := s.store.RetryFailed(ctx, jobID, attemptID)
	if errors.Is(err, ErrRetryExhausted) {
		queued, err = s.store.RestartFailed(ctx, jobID, attemptID)
	}
	if err != nil {
		return err
	}
	if err := s.queue.EnqueueJob(ctx, queued); err != nil {
		return &QueueDispatchError{DocumentID: queued.DocumentID, JobID: queued.JobID, AttemptID: queued.AttemptID, Err: fmt.Errorf("%w: retry job: %w", ErrQueueUnavailable, diagnostics.At(err))}
	}
	return nil
}

func (s *Service) RetryJobs(ctx context.Context, jobType string) (int, error) {
	if jobType != "all" && jobType != "artifacts" && jobType != "transcription" && jobType != "normalization" && jobType != "segmentation" && jobType != "classification" && jobType != "embedding" {
		return 0, ErrInvalidState
	}
	candidates, err := s.store.RetryCandidates(ctx, jobType)
	if err != nil {
		return 0, err
	}
	retried := 0
	for _, candidate := range candidates {
		queued, retryErr := s.store.RetryFailed(ctx, candidate.JobID, candidate.AttemptID)
		if errors.Is(retryErr, ErrRetryExhausted) {
			queued, retryErr = s.store.RestartFailed(ctx, candidate.JobID, candidate.AttemptID)
		}
		if errors.Is(retryErr, ErrStaleAttempt) {
			continue
		}
		if retryErr != nil {
			return retried, retryErr
		}
		retried++
		if queueErr := s.queue.EnqueueJob(ctx, queued); queueErr != nil {
			return retried, &QueueDispatchError{JobID: queued.JobID, AttemptID: queued.AttemptID, Retried: retried, DocumentID: queued.DocumentID, Err: fmt.Errorf("%w: retry jobs: %w", ErrQueueUnavailable, diagnostics.At(queueErr))}
		}
	}
	return retried, nil
}

type Storage interface {
	PresignInternalPut(context.Context, string, string) (string, time.Time, error)
	PresignInternalGet(context.Context, string) (string, time.Time, error)
	Inspect(context.Context, string, int64) (platformstorage.ObjectInfo, error)
	Exists(context.Context, string) error
}

type Queue interface {
	EnqueueTranscription(context.Context, QueuedJob) error
	EnqueueJob(context.Context, QueuedJob) error
}

type Service struct {
	store   Store
	storage Storage
	queue   Queue
}

func NewService(store Store, storage Storage, queue Queue) *Service {
	return &Service{store: store, storage: storage, queue: queue}
}

func (s *Service) JobType(ctx context.Context, jobID, attemptID uuid.UUID) (string, error) {
	return s.store.JobType(ctx, jobID, attemptID)
}

func (s *Service) DispatchDetails(ctx context.Context, jobID, attemptID uuid.UUID) (DispatchDetails, error) {
	documentID, jobType, state, sources, err := s.store.DispatchSources(ctx, jobID, attemptID)
	if err != nil {
		return DispatchDetails{}, err
	}
	details := DispatchDetails{
		JobID: jobID, AttemptID: attemptID, DocumentID: documentID, JobType: jobType, State: state,
		Outputs: []SignedRequest{},
	}
	if jobType == "normalization" || jobType == "segmentation" || jobType == "classification" || jobType == "embedding" {
		return details, nil
	}
	for _, source := range sources {
		sourceURL, _, signErr := s.storage.PresignInternalGet(ctx, source.ObjectKey)
		if signErr != nil {
			return DispatchDetails{}, signErr
		}
		details.Sources = append(details.Sources, SignedRequest{Kind: source.Kind, Method: "GET", URL: sourceURL, ObjectKey: source.ObjectKey, PageNumber: source.PageNumber, Filename: source.Filename})
	}
	if len(details.Sources) > 0 {
		details.Source = &details.Sources[0]
	}
	if jobType != "artifacts" {
		return details, nil
	}
	return details, nil
}

func (s *Service) PrepareArtifactOutputs(ctx context.Context, jobID, attemptID uuid.UUID, outputs []ArtifactOutputInput) ([]SignedRequest, error) {
	documentID, jobType, _, sources, err := s.store.DispatchSources(ctx, jobID, attemptID)
	if err != nil {
		return nil, err
	}
	if jobType != "artifacts" || len(outputs) < 2 || len(outputs) > 202 {
		return nil, ErrInvalidArtifact
	}
	seen := map[string]bool{}
	pageKinds := map[int]map[string]bool{}
	for _, output := range outputs {
		if pageKinds[output.PageNumber] == nil {
			pageKinds[output.PageNumber] = map[string]bool{}
		}
		pageKinds[output.PageNumber][output.Kind] = true
	}
	if !pageKinds[1]["thumbnail"] {
		return nil, ErrInvalidArtifact
	}
	isContinuous := len(sources) == 1 && isContinuousDocumentKey(sources[0].ObjectKey)
	requiresNormalizedPDF := len(sources) == 1 && isTypedDocumentKey(sources[0].ObjectKey) && !isContinuous
	if requiresNormalizedPDF != pageKinds[1]["normalized_pdf"] {
		return nil, ErrInvalidArtifact
	}
	if isContinuous != pageKinds[1]["continuous_html"] {
		return nil, ErrInvalidArtifact
	}
	usesExtractedText := pageKinds[1]["extracted_text"]
	expectedExtractedOutputs := 2
	if requiresNormalizedPDF || isContinuous {
		expectedExtractedOutputs++
	}
	if isContinuous && !usesExtractedText {
		return nil, ErrInvalidArtifact
	}
	if usesExtractedText && len(outputs) != expectedExtractedOutputs {
		return nil, ErrInvalidArtifact
	}
	if usesExtractedText {
		isPDFSource := len(sources) == 1 && strings.EqualFold(path.Ext(sources[0].ObjectKey), ".pdf")
		if (!isPDFSource && !requiresNormalizedPDF && !isContinuous) || len(pageKinds) != 1 || pageKinds[1]["preview"] || pageKinds[1]["transcription_source"] {
			return nil, ErrInvalidArtifact
		}
	}
	pageCount := 0
	for pageCount < 100 {
		page := pageCount + 1
		kinds := pageKinds[page]
		if !kinds["preview"] && !kinds["transcription_source"] {
			break
		}
		if !kinds["preview"] || !kinds["transcription_source"] {
			return nil, ErrInvalidArtifact
		}
		pageCount++
	}
	if pageCount == 0 && !usesExtractedText {
		return nil, ErrInvalidArtifact
	}
	for page, kinds := range pageKinds {
		textArtifactPage := usesExtractedText && page == 1 && kinds["extracted_text"]
		if (page > pageCount && !textArtifactPage) || (page != 1 && kinds["thumbnail"]) {
			return nil, ErrInvalidArtifact
		}
	}
	result := make([]SignedRequest, 0, len(outputs))
	types := map[string][2]string{"thumbnail": {"image/webp", "webp"}, "preview": {"image/webp", "webp"}, "transcription_source": {"image/png", "png"}, "normalized_pdf": {"application/pdf", "pdf"}, "extracted_text": {"text/plain", "txt"}, "continuous_html": {"text/html", "html"}}
	for _, output := range outputs {
		kindType := types[output.Kind]
		mime, ext := kindType[0], kindType[1]
		if mime == "" || output.PageNumber < 1 || output.PageNumber > 100 {
			return nil, ErrInvalidArtifact
		}
		keyID := fmt.Sprintf("%s:%d", output.Kind, output.PageNumber)
		if seen[keyID] {
			return nil, ErrInvalidArtifact
		}
		seen[keyID] = true
		if (output.Kind == "thumbnail" || output.Kind == "normalized_pdf" || output.Kind == "extracted_text" || output.Kind == "continuous_html") && output.PageNumber != 1 {
			return nil, ErrInvalidArtifact
		}
		key := fmt.Sprintf("documents/%s/derived/%s/%s-%04d.%s", documentID, attemptID, output.Kind, output.PageNumber, ext)
		url, _, signErr := s.storage.PresignInternalPut(ctx, key, mime)
		if signErr != nil {
			return nil, signErr
		}
		result = append(result, SignedRequest{Kind: output.Kind, PageNumber: output.PageNumber, Method: "PUT", URL: url, ObjectKey: key, Headers: map[string]string{"Content-Type": mime}})
	}
	return result, nil
}

func (s *Service) RecordTranscription(ctx context.Context, documentID, jobID, attemptID uuid.UUID, input TranscriptionInput) error {
	if input.JobID != jobID || input.AttemptID != attemptID || input.TotalSpans < 1 || len(input.Spans) == 0 {
		return ErrInvalidArtifact
	}
	if input.Method == "" || input.ProviderType == "" || input.Model == "" || input.ModelVersion == "" || input.ConfigurationVersion == "" {
		return ErrInvalidArtifact
	}
	for _, span := range input.Spans {
		if span.Ordinal < 0 || span.Ordinal >= input.TotalSpans || (span.SpanType != "visual_line" && span.SpanType != "text_block") || span.OriginalTranscription == "" {
			return ErrInvalidArtifact
		}
		if span.PageNumber < 1 {
			return ErrInvalidArtifact
		}
	}
	return callbackStoreCause(s.store.RecordTranscription(ctx, documentID, jobID, attemptID, input))
}

func (s *Service) CompleteTranscription(ctx context.Context, documentID, jobID, attemptID uuid.UUID) (QueuedJob, error) {
	queued, err := s.store.CompleteTranscription(ctx, documentID, jobID, attemptID)
	if err != nil {
		return QueuedJob{}, err
	}
	if err := s.queue.EnqueueJob(ctx, queued); err != nil {
		return queued, fmt.Errorf("%w: queue normalization: %w", ErrQueueUnavailable, diagnostics.At(err))
	}
	return queued, nil
}

func (s *Service) ProcessingInput(ctx context.Context, jobID, attemptID uuid.UUID) (ProcessingInput, error) {
	return s.store.ProcessingInput(ctx, jobID, attemptID)
}

func (s *Service) RecordNormalization(ctx context.Context, documentID, jobID, attemptID uuid.UUID, input NormalizationInput) error {
	if input.JobID != jobID || input.AttemptID != attemptID || input.TotalSpans < 1 || len(input.Spans) == 0 ||
		input.ProviderType == "" || input.Model == "" || input.ModelVersion == "" || input.ConfigurationVersion == "" || input.PromptVersion == "" {
		return ErrInvalidArtifact
	}
	validTypes := map[string]bool{"transcription_correction": true, "person": true, "relationship": true, "location": true}
	for _, span := range input.Spans {
		if span.SpanID == uuid.Nil || span.NormalizedContent == "" {
			return ErrInvalidArtifact
		}
		for _, suggestion := range span.Suggestions {
			if !validTypes[suggestion.Type] || suggestion.SourceOffset < 0 || suggestion.SourceLength < 1 ||
				suggestion.ContentOffset < 0 || suggestion.ContentLength < 1 ||
				suggestion.OriginalText == "" || suggestion.SuggestedText == "" || suggestion.Confidence < 0 || suggestion.Confidence > 1 ||
				len(suggestion.Options) > 8 || (len(suggestion.Options) > 0 && (suggestion.Type != "transcription_correction" || suggestion.Options[0].Text != suggestion.SuggestedText)) {
				return ErrInvalidArtifact
			}
			seen := map[string]bool{}
			for _, option := range suggestion.Options {
				if strings.TrimSpace(option.Text) == "" || len([]rune(option.Text)) > 2000 ||
					option.Text == suggestion.OriginalText || seen[option.Text] ||
					(option.Source != "spellcheck" && option.Source != "llm" && option.Source != "both") {
					return ErrInvalidArtifact
				}
				seen[option.Text] = true
			}
		}
	}
	return s.store.RecordNormalization(ctx, documentID, jobID, attemptID, input)
}

func (s *Service) ReviewSuggestion(ctx context.Context, userID, documentID, suggestionID uuid.UUID, input SuggestionReviewInput) (SuggestionReviewResult, error) {
	switch input.Action {
	case "reject":
		if input.ReplacementText != "" || input.OptionText != "" || input.PersonID != nil {
			return SuggestionReviewResult{}, ErrInvalidSuggestion
		}
	case "accept":
		if input.ReplacementText != "" || len([]rune(input.OptionText)) > 2000 || input.PersonID != nil {
			return SuggestionReviewResult{}, ErrInvalidSuggestion
		}
	case "change":
		if input.OptionText != "" || input.PersonID != nil || strings.TrimSpace(input.ReplacementText) == "" || len([]rune(input.ReplacementText)) > 2000 {
			return SuggestionReviewResult{}, ErrInvalidSuggestion
		}
	case "accept_person", "change_person":
		if input.PersonID == nil || *input.PersonID == uuid.Nil || input.ReplacementText != "" || input.OptionText != "" {
			return SuggestionReviewResult{}, ErrInvalidSuggestion
		}
	default:
		return SuggestionReviewResult{}, ErrInvalidSuggestion
	}
	result, err := s.store.ReviewSuggestion(ctx, userID, documentID, suggestionID, input)
	if err != nil {
		return SuggestionReviewResult{}, err
	}
	result.Action = input.Action
	if result.SegmentationJob != nil {
		if err := s.queue.EnqueueJob(ctx, *result.SegmentationJob); err != nil {
			result.SegmentationDispatchDeferred = true
			logDeferredQueueDispatch(ctx, documentID, *result.SegmentationJob, diagnostics.At(err))
		}
	}
	return result, nil
}

func (s *Service) ProposeSuggestion(ctx context.Context, userID, documentID uuid.UUID, input SuggestionProposalInput) (SuggestionProposalResult, error) {
	if !validSuggestionProposal(input) {
		return SuggestionProposalResult{}, ErrInvalidProposal
	}
	return s.store.ProposeSuggestion(ctx, userID, documentID, input)
}

func (s *Service) UpdateSpanText(ctx context.Context, userID, documentID uuid.UUID, input TextUpdateInput) (TextUpdateResult, error) {
	if !validTextUpdate(input) {
		return TextUpdateResult{}, ErrInvalidProposal
	}
	result, err := s.store.UpdateSpanText(ctx, userID, documentID, input)
	if err != nil {
		return TextUpdateResult{}, err
	}
	if result.SegmentationJob != nil {
		if err := s.queue.EnqueueJob(ctx, *result.SegmentationJob); err != nil {
			result.SegmentationDispatchDeferred = true
			logDeferredQueueDispatch(ctx, documentID, *result.SegmentationJob, diagnostics.At(err))
		}
	}
	return result, nil
}

func (s *Service) CompleteNormalization(ctx context.Context, documentID, jobID, attemptID uuid.UUID) (QueuedJob, error) {
	queued, err := s.store.CompleteNormalization(ctx, documentID, jobID, attemptID)
	if err != nil {
		return QueuedJob{}, err
	}
	if queued.State != "" && queued.State != "queued" {
		return queued, nil
	}
	if err := s.queue.EnqueueJob(ctx, queued); err != nil {
		return queued, fmt.Errorf("%w: queue segmentation: %w", ErrQueueUnavailable, diagnostics.At(err))
	}
	return queued, nil
}

func (s *Service) RecordSegmentation(ctx context.Context, documentID, jobID, attemptID uuid.UUID, input SegmentationInput) error {
	if input.JobID != jobID || input.AttemptID != attemptID || input.TotalSegments < 1 || len(input.Segments) == 0 ||
		input.ConfigurationVersion == "" || input.TargetTokenCount < 1 || input.OverlapTokenCount < 0 || input.OverlapTokenCount >= input.TargetTokenCount {
		return ErrInvalidArtifact
	}
	for _, segment := range input.Segments {
		if segment.Ordinal < 0 || segment.Ordinal >= input.TotalSegments || segment.FirstSpanID == uuid.Nil || segment.LastSpanID == uuid.Nil || segment.Content == "" || segment.EstimatedTokenCount < 1 {
			return ErrInvalidArtifact
		}
	}
	return s.store.RecordSegmentation(ctx, documentID, jobID, attemptID, input)
}

func (s *Service) CompleteSegmentation(ctx context.Context, documentID, jobID, attemptID uuid.UUID) ([]QueuedJob, error) {
	queued, err := s.store.CompleteSegmentation(ctx, documentID, jobID, attemptID)
	if err != nil {
		return nil, err
	}
	for _, followup := range queued {
		if followup.State != "" && followup.State != "queued" {
			continue
		}
		if err := s.queue.EnqueueJob(ctx, followup); err != nil {
			return queued, &QueueDispatchError{JobID: followup.JobID, AttemptID: followup.AttemptID, DocumentID: followup.DocumentID, Err: fmt.Errorf("%w: enqueue %s: %w", ErrQueueUnavailable, followup.JobType, diagnostics.At(err))}
		}
	}
	return queued, nil
}

func (s *Service) UpdateState(ctx context.Context, jobID uuid.UUID, update StateUpdate) error {
	switch update.State {
	case "accepted", "running", "failed", "cancelled":
	default:
		return ErrInvalidState
	}
	if err := s.store.UpdateState(ctx, jobID, update); err != nil {
		return callbackStoreCause(err)
	}
	if update.State != "failed" || update.Retryable == nil || !*update.Retryable {
		return nil
	}
	queued, err := s.store.RetryFailed(ctx, jobID, update.AttemptID)
	if errors.Is(err, ErrRetryExhausted) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := s.queue.EnqueueJob(ctx, queued); err != nil {
		return &QueueDispatchError{DocumentID: queued.DocumentID, JobID: queued.JobID, AttemptID: queued.AttemptID, Err: fmt.Errorf("%w: retry job: %w", ErrQueueUnavailable, diagnostics.At(err))}
	}
	return nil
}

func (s *Service) Heartbeat(ctx context.Context, jobID, attemptID uuid.UUID) error {
	return callbackStoreCause(s.store.Heartbeat(ctx, jobID, attemptID))
}

// Keep expected stale/invalid results as sentinels; capture the first useful
// service call site only when an adapter did not already annotate a failure.
func callbackStoreCause(err error) error {
	if err == nil || errors.Is(err, ErrStaleAttempt) || errors.Is(err, ErrInvalidArtifact) || errors.Is(err, ErrInvalidState) || errors.Is(err, ErrNotFound) {
		return err
	}
	return diagnostics.At(err)
}

func (s *Service) Reconcile(ctx context.Context) error {
	if _, err := s.store.ExpireTimedOut(ctx); err != nil {
		return &ReconciliationDatabaseError{Operation: "expire_timed_out_jobs", Err: diagnostics.At(err)}
	}
	pending, err := s.store.PendingJobs(ctx)
	if err != nil {
		return &ReconciliationDatabaseError{Operation: "load_pending_jobs", Err: diagnostics.At(err)}
	}
	var enqueueErrors []error
	var failedAttempts []DispatchFailure
	for _, job := range pending {
		if err := s.queue.EnqueueJob(ctx, job); err != nil {
			cause := diagnostics.At(err)
			failedAttempts = append(failedAttempts, DispatchFailure{DocumentID: job.DocumentID, JobID: job.JobID, AttemptID: job.AttemptID, Cause: cause})
			enqueueErrors = append(enqueueErrors, cause)
		}
	}
	if len(failedAttempts) > 0 {
		return &QueueDispatchError{DocumentID: failedAttempts[0].DocumentID, JobID: failedAttempts[0].JobID, AttemptID: failedAttempts[0].AttemptID, FailedAttempts: failedAttempts, Err: errors.Join(enqueueErrors...)}
	}
	return nil
}

func (s *Service) RecordArtifacts(ctx context.Context, documentID, jobID, attemptID uuid.UUID, artifacts []ArtifactInput) error {
	jobDocumentID, err := s.store.JobDocument(ctx, jobID, attemptID)
	if err != nil {
		return err
	}
	if jobDocumentID != documentID {
		return ErrStaleAttempt
	}
	if len(artifacts) == 0 {
		return ErrInvalidArtifact
	}

	for _, artifact := range artifacts {
		expectedMIME := map[string]string{
			"thumbnail": "image/webp", "preview": "image/webp", "transcription_source": "image/png", "normalized_pdf": "application/pdf", "extracted_text": "text/plain", "continuous_html": "text/html",
		}[artifact.Kind]
		if expectedMIME == "" || artifact.MIMEType != expectedMIME {
			return ErrInvalidArtifact
		}
		if artifact.PageNumber < 1 || artifact.PageNumber > 100 {
			return ErrInvalidArtifact
		}
		if (artifact.Kind == "normalized_pdf" || artifact.Kind == "extracted_text" || artifact.Kind == "continuous_html") && artifact.PageNumber != 1 {
			return ErrInvalidArtifact
		}
		extension := map[string]string{"thumbnail": "webp", "preview": "webp", "transcription_source": "png", "normalized_pdf": "pdf", "extracted_text": "txt", "continuous_html": "html"}[artifact.Kind]
		expectedKey := fmt.Sprintf("documents/%s/derived/%s/%s-%04d.%s", documentID, attemptID, artifact.Kind, artifact.PageNumber, extension)
		if artifact.ObjectKey != expectedKey {
			return ErrInvalidArtifact
		}
		info, err := s.storage.Inspect(ctx, artifact.ObjectKey, 512)
		if err != nil {
			return fmt.Errorf("inspect %s artifact: %w", artifact.Kind, err)
		}
		if info.Size <= 0 || (info.ContentType != "" && info.ContentType != expectedMIME) {
			return ErrInvalidArtifact
		}
		if artifact.Kind == "extracted_text" && info.Size > 64<<20 {
			return ErrInvalidArtifact
		}
		if artifact.Kind == "continuous_html" && info.Size > 64<<20 {
			return ErrInvalidArtifact
		}
		if artifact.Kind == "normalized_pdf" && (len(info.Prefix) < 4 || string(info.Prefix[:4]) != "%PDF") {
			return ErrInvalidArtifact
		}
		if err := s.store.RecordArtifact(ctx, jobID, attemptID, artifact, info); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) CompleteArtifactJob(ctx context.Context, documentID, jobID, attemptID uuid.UUID) (QueuedJob, error) {
	jobDocumentID, err := s.store.CompletionDocument(ctx, jobID, attemptID)
	if err != nil {
		return QueuedJob{}, err
	}
	if jobDocumentID != documentID {
		return QueuedJob{}, ErrStaleAttempt
	}
	artifacts, err := s.store.RequiredArtifacts(ctx, jobID, attemptID)
	if err != nil {
		return QueuedJob{}, err
	}
	if _, ok := artifacts["thumbnail:1"]; !ok {
		return QueuedJob{}, fmt.Errorf("%w: missing thumbnail", ErrInvalidArtifact)
	}
	if original, ok := artifacts["original:1"]; ok && isTypedDocumentKey(original) && !isContinuousDocumentKey(original) {
		normalized, present := artifacts["normalized_pdf:1"]
		if !present {
			return QueuedJob{}, fmt.Errorf("%w: missing normalized PDF", ErrInvalidArtifact)
		}
		if err := s.checkRequiredArtifact(ctx, normalized, "normalized_pdf"); err != nil {
			return QueuedJob{}, err
		}
	}
	usesExtractedText := artifacts["extracted_text:1"] != ""
	isContinuous := isContinuousDocumentKey(artifacts["original:1"])
	if isContinuous {
		if artifacts["continuous_html:1"] == "" || artifacts["normalized_pdf:1"] != "" {
			return QueuedJob{}, fmt.Errorf("%w: incomplete continuous document", ErrInvalidArtifact)
		}
		if err := s.checkRequiredArtifact(ctx, artifacts["continuous_html:1"], "continuous_html"); err != nil {
			return QueuedJob{}, err
		}
	} else if artifacts["continuous_html:1"] != "" {
		return QueuedJob{}, fmt.Errorf("%w: unexpected continuous HTML", ErrInvalidArtifact)
	}
	if usesExtractedText {
		originalKey := artifacts["original:1"]
		originalIsPDF := strings.EqualFold(path.Ext(originalKey), ".pdf")
		originalIsTyped := isTypedDocumentKey(originalKey)
		_, hasNormalizedPDF := artifacts["normalized_pdf:1"]
		if originalKey == "" || (!originalIsPDF && !originalIsTyped) || hasNormalizedPDF != (originalIsTyped && !isContinuous) {
			return QueuedJob{}, fmt.Errorf("%w: extracted text source is invalid", ErrInvalidArtifact)
		}
		expectedArtifacts := 3
		if hasNormalizedPDF || isContinuous {
			expectedArtifacts++
		}
		if len(artifacts) != expectedArtifacts {
			return QueuedJob{}, fmt.Errorf("%w: invalid extracted text artifact set", ErrInvalidArtifact)
		}
		if err := s.checkRequiredArtifact(ctx, artifacts["extracted_text:1"], "extracted_text"); err != nil {
			return QueuedJob{}, err
		}
	}
	pages := 0
	for pages < 100 {
		n := pages + 1
		p, hasP := artifacts[fmt.Sprintf("preview:%d", n)]
		t, hasT := artifacts[fmt.Sprintf("transcription_source:%d", n)]
		if !hasP && !hasT {
			break
		}
		if !hasP || !hasT {
			return QueuedJob{}, fmt.Errorf("%w: incomplete page %d", ErrInvalidArtifact, n)
		}
		for _, key := range []string{p, t} {
			kind := "preview"
			if key == t {
				kind = "transcription_source"
			}
			if err := s.checkRequiredArtifact(ctx, key, kind); err != nil {
				return QueuedJob{}, err
			}
		}
		pages++
	}
	if pages == 0 && !usesExtractedText {
		return QueuedJob{}, fmt.Errorf("%w: no pages", ErrInvalidArtifact)
	}
	if usesExtractedText && pages != 0 {
		return QueuedJob{}, fmt.Errorf("%w: extracted text cannot include OCR pages", ErrInvalidArtifact)
	}
	for key := range artifacts {
		if strings.HasPrefix(key, "preview:") || strings.HasPrefix(key, "transcription_source:") {
			var n int
			fmt.Sscanf(strings.Split(key, ":")[1], "%d", &n)
			if n > pages {
				return QueuedJob{}, fmt.Errorf("%w: page sequence has gaps", ErrInvalidArtifact)
			}
		}
	}
	if err := s.checkRequiredArtifact(ctx, artifacts["thumbnail:1"], "thumbnail"); err != nil {
		return QueuedJob{}, err
	}
	queued, err := s.store.CompleteArtifactJob(ctx, jobID, attemptID)
	if err != nil {
		return QueuedJob{}, err
	}
	if err := s.queue.EnqueueTranscription(ctx, queued); err != nil {
		return queued, fmt.Errorf("%w: %w", ErrQueueUnavailable, diagnostics.At(err))
	}
	return queued, nil
}

// RequiredArtifactCheckFailure never includes the object key or SDK message in Error.
// Only a positively identified missing object is an invalid worker result.
type RequiredArtifactCheckFailure struct {
	Kind    string // assigned from fixed service call sites, never from worker input
	Missing bool
	Cause   error
}

func (e *RequiredArtifactCheckFailure) Error() string {
	return "required artifact storage check failed"
}
func (e *RequiredArtifactCheckFailure) Unwrap() []error {
	if e.Missing {
		return []error{ErrInvalidArtifact, e.Cause}
	}
	return []error{e.Cause}
}

func (s *Service) checkRequiredArtifact(ctx context.Context, key, kind string) error {
	if err := s.storage.Exists(ctx, key); err != nil {
		cause := diagnostics.At(err) // retain the adapter's earlier origin if available
		details := platformstorage.ObjectFailureDetails(cause)
		// SDKs can synthesize NotFound from an arbitrary 404 HeadObject.
		// Only an explicit NoSuchKey code with no contradictory status proves absence.
		return &RequiredArtifactCheckFailure{Kind: kind, Missing: details.Missing && details.Code == "NoSuchKey", Cause: cause}
	}
	return nil
}

func isTypedDocumentKey(key string) bool {
	extension := strings.ToLower(path.Ext(key))
	switch extension {
	case ".txt", ".md", ".markdown", ".rtf", ".doc", ".docx", ".odt", ".fodt":
		return true
	default:
		return false
	}
}

func isContinuousDocumentKey(key string) bool {
	switch strings.ToLower(path.Ext(key)) {
	case ".txt", ".md", ".markdown", ".rtf":
		return true
	default:
		return false
	}
}
