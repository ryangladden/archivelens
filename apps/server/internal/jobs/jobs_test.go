package jobs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
	platformstorage "github.com/ryangladden/archivelens/apps/server/internal/platform/storage"
)

type jobTestStore struct {
	documentID         uuid.UUID
	required           map[string]string
	queued             QueuedJob
	retryCandidates    []QueuedJob
	pending            []QueuedJob
	recorded           bool
	retryErr           error
	restarted          bool
	dispatchSources    []DispatchSource
	reviewInput        SuggestionReviewInput
	reviewResult       SuggestionReviewResult
	reviewErr          error
	reviewCalled       bool
	proposalInput      SuggestionProposalInput
	proposalResult     SuggestionProposalResult
	proposalErr        error
	proposalCalled     bool
	textUpdateInput    TextUpdateInput
	textUpdateResult   TextUpdateResult
	textUpdateErr      error
	textUpdateCalled   bool
	retranscribeCalled bool
	keepRecoveredLines bool
	retranscribeErr    error
	reclassifyErr      error
	embeddingRecorded  bool
}

func (s *jobTestStore) DispatchSources(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, string, string, []DispatchSource, error) {
	if len(s.dispatchSources) > 0 {
		return s.documentID, "artifacts", "queued", s.dispatchSources, nil
	}
	return s.documentID, "artifacts", "queued", []DispatchSource{{ObjectKey: fmt.Sprintf("documents/%s/original/source.jpg", s.documentID), Kind: "original", PageNumber: 1}}, nil
}
func (s *jobTestStore) JobType(context.Context, uuid.UUID, uuid.UUID) (string, error) {
	return "artifacts", nil
}
func (s *jobTestStore) UpdateState(context.Context, uuid.UUID, StateUpdate) error { return nil }
func (s *jobTestStore) Heartbeat(context.Context, uuid.UUID, uuid.UUID) error     { return nil }
func (s *jobTestStore) JobDocument(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, error) {
	return s.documentID, nil
}
func (s *jobTestStore) CompletionDocument(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, error) {
	return s.documentID, nil
}
func (s *jobTestStore) RecordArtifact(context.Context, uuid.UUID, uuid.UUID, ArtifactInput, platformstorage.ObjectInfo) error {
	return nil
}
func (s *jobTestStore) RequiredArtifacts(context.Context, uuid.UUID, uuid.UUID) (map[string]string, error) {
	return s.required, nil
}
func (s *jobTestStore) CompleteArtifactJob(context.Context, uuid.UUID, uuid.UUID) (QueuedJob, error) {
	return s.queued, nil
}
func (s *jobTestStore) RecordTranscription(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, TranscriptionInput) error {
	s.recorded = true
	return nil
}
func (s *jobTestStore) CompleteTranscription(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (QueuedJob, error) {
	return s.queued, nil
}
func (s *jobTestStore) ProcessingInput(context.Context, uuid.UUID, uuid.UUID) (ProcessingInput, error) {
	return ProcessingInput{}, nil
}
func (s *jobTestStore) RecordNormalization(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, NormalizationInput) error {
	return nil
}
func (s *jobTestStore) CompleteNormalization(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (QueuedJob, error) {
	return s.queued, nil
}
func (s *jobTestStore) RecordSegmentation(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, SegmentationInput) error {
	return nil
}
func (s *jobTestStore) CompleteSegmentation(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) ([]QueuedJob, error) {
	return []QueuedJob{
		{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: uuid.New(), JobType: "classification"},
		{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: uuid.New(), JobType: "embedding"},
	}, nil
}
func (s *jobTestStore) EmbeddingInput(context.Context, uuid.UUID, uuid.UUID) (EmbeddingInput, error) {
	return EmbeddingInput{}, nil
}
func (s *jobTestStore) RecordEmbeddings(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, EmbeddingBatch) error {
	s.embeddingRecorded = true
	return nil
}
func (s *jobTestStore) CompleteEmbedding(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error {
	return nil
}
func (s *jobTestStore) ClassificationInput(context.Context, uuid.UUID, uuid.UUID) (ClassificationInput, error) {
	return ClassificationInput{}, nil
}
func (s *jobTestStore) RecordClassification(context.Context, uuid.UUID, ClassificationBatch) error {
	return nil
}
func (s *jobTestStore) CompleteClassification(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error {
	return nil
}
func (s *jobTestStore) DocumentClassifications(context.Context, uuid.UUID, uuid.UUID) (ClassificationView, error) {
	return ClassificationView{Segments: []SegmentTag{}}, nil
}
func (s *jobTestStore) StartReclassification(context.Context, uuid.UUID, uuid.UUID) (QueuedJob, error) {
	if s.reclassifyErr != nil {
		return QueuedJob{}, s.reclassifyErr
	}
	return QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: uuid.New(), JobType: "classification"}, nil
}
func (s *jobTestStore) RetryFailed(context.Context, uuid.UUID, uuid.UUID) (QueuedJob, error) {
	return s.queued, s.retryErr
}
func (s *jobTestStore) RestartFailed(context.Context, uuid.UUID, uuid.UUID) (QueuedJob, error) {
	s.restarted = true
	return s.queued, nil
}
func (s *jobTestStore) ExpireTimedOut(context.Context) ([]QueuedJob, error)   { return nil, nil }
func (s *jobTestStore) PendingJobs(context.Context) ([]QueuedJob, error)      { return s.pending, nil }
func (s *jobTestStore) AdminJobs(context.Context, int) ([]AdminJob, error)    { return nil, nil }
func (s *jobTestStore) JobStatistics(context.Context) ([]JobStatistic, error) { return nil, nil }
func (s *jobTestStore) RetryCandidate(context.Context, uuid.UUID) (uuid.UUID, error) {
	return uuid.New(), nil
}
func (s *jobTestStore) RetryCandidates(context.Context, string) ([]QueuedJob, error) {
	return s.retryCandidates, nil
}
func (s *jobTestStore) StartRetranscription(_ context.Context, _, _ uuid.UUID, keep bool) (QueuedJob, error) {
	s.retranscribeCalled = true
	s.keepRecoveredLines = keep
	return s.queued, s.retranscribeErr
}
func (s *jobTestStore) ReviewSuggestion(_ context.Context, _, _, _ uuid.UUID, input SuggestionReviewInput) (SuggestionReviewResult, error) {
	s.reviewCalled = true
	s.reviewInput = input
	return s.reviewResult, s.reviewErr
}
func (s *jobTestStore) ProposeSuggestion(_ context.Context, _, _ uuid.UUID, input SuggestionProposalInput) (SuggestionProposalResult, error) {
	s.proposalCalled = true
	s.proposalInput = input
	return s.proposalResult, s.proposalErr
}
func (s *jobTestStore) UpdateSpanText(_ context.Context, _, _ uuid.UUID, input TextUpdateInput) (TextUpdateResult, error) {
	s.textUpdateCalled = true
	s.textUpdateInput = input
	return s.textUpdateResult, s.textUpdateErr
}

type jobTestStorage struct{ missing string }

func (s *jobTestStorage) PresignInternalPut(_ context.Context, key, _ string) (string, time.Time, error) {
	return "http://rustfs/put/" + key, time.Now().Add(time.Minute), nil
}
func (s *jobTestStorage) PresignInternalGet(_ context.Context, key string) (string, time.Time, error) {
	return "http://rustfs/get/" + key, time.Now().Add(time.Minute), nil
}
func (s *jobTestStorage) Inspect(context.Context, string, int64) (platformstorage.ObjectInfo, error) {
	return platformstorage.ObjectInfo{Size: 10, ContentType: "image/webp"}, nil
}
func (s *jobTestStorage) Exists(_ context.Context, key string) error {
	if key == s.missing {
		return diagnostics.At(errors.New("private storage detail"))
	}
	return nil
}

func TestSelectedSuggestionOptionRequiresStoredChoice(t *testing.T) {
	options := []byte(`[{"text":"little","source":"both"},{"text":"litter","source":"llm"}]`)
	for _, tc := range []struct {
		raw     []byte
		choice  string
		want    string
		invalid bool
	}{
		{options, "little", "little", false},
		{options, "litter", "litter", false},
		{options, "", "", true},
		{options, "other", "", true},
		{[]byte(`[]`), "", "little", false},
		{[]byte(`[]`), "other", "", true},
	} {
		got, err := selectedSuggestionOption(tc.raw, "little", tc.choice)
		if got != tc.want || (errors.Is(err, ErrInvalidSuggestion) != tc.invalid) {
			t.Fatalf("choice=%q raw=%s: got=%q err=%v", tc.choice, tc.raw, got, err)
		}
	}
}

func TestStartRetranscriptionPassesLinePolicyAndPreservesDurableQueueFailure(t *testing.T) {
	userID, documentID := uuid.New(), uuid.New()
	for _, keep := range []bool{true, false} {
		queued := QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: documentID, JobType: "transcription"}
		store := &jobTestStore{queued: queued}
		queue := &jobTestQueue{}
		service := NewService(store, nil, queue)
		result, err := service.StartRetranscription(context.Background(), userID, documentID, keep)
		if err != nil || result != queued || queue.enqueued != queued || !store.retranscribeCalled || store.keepRecoveredLines != keep {
			t.Fatalf("keep=%v: result=%+v err=%v store=%+v queue=%+v", keep, result, err, store, queue)
		}
		queue.queueErr = errors.New("private queue failure")
		result, err = service.StartRetranscription(context.Background(), userID, documentID, keep)
		var dispatchErr *QueueDispatchError
		if result != queued || !errors.As(err, &dispatchErr) || !errors.Is(err, ErrQueueUnavailable) || dispatchErr.JobID != queued.JobID {
			t.Fatalf("keep=%v: durable failure result=%+v err=%v", keep, result, err)
		}
		store.retranscribeErr = ErrForbidden
		queue.allQueued = nil
		_, err = service.StartRetranscription(context.Background(), userID, documentID, keep)
		if !errors.Is(err, ErrForbidden) || len(queue.allQueued) != 0 {
			t.Fatalf("keep=%v: unauthorized operation enqueued: %v", keep, err)
		}
	}
}

type jobTestQueue struct {
	enqueued  QueuedJob
	allQueued []QueuedJob
	queueErr  error
}

func (q *jobTestQueue) EnqueueTranscription(_ context.Context, job QueuedJob) error {
	q.enqueued = job
	return q.queueErr
}
func (q *jobTestQueue) EnqueueJob(_ context.Context, job QueuedJob) error {
	q.enqueued = job
	q.allQueued = append(q.allQueued, job)
	return q.queueErr
}

func TestArtifactUploadsArePreparedAfterPageCountIsKnown(t *testing.T) {
	documentID := uuid.New()
	service := NewService(&jobTestStore{documentID: documentID}, &jobTestStorage{}, &jobTestQueue{})
	details, err := service.DispatchDetails(context.Background(), uuid.New(), uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	if len(details.Outputs) != 0 {
		t.Fatalf("artifact outputs must be prepared after rendering")
	}
	outputs, err := service.PrepareArtifactOutputs(context.Background(), details.JobID, details.AttemptID, []ArtifactOutputInput{{Kind: "thumbnail", PageNumber: 1}, {Kind: "preview", PageNumber: 1}, {Kind: "transcription_source", PageNumber: 1}})
	if err != nil {
		t.Fatal(err)
	}
	wanted := map[string]string{
		"thumbnail": "image/webp", "preview": "image/webp", "transcription_source": "image/png",
	}
	for _, output := range outputs {
		if output.Headers["Content-Type"] != wanted[output.Kind] {
			t.Fatalf("unexpected output: %#v", output)
		}
		if output.URL[:len("http://rustfs/")] != "http://rustfs/" {
			t.Fatalf("output URL is not internal: %s", output.URL)
		}
		if !strings.Contains(output.ObjectKey, details.AttemptID.String()) {
			t.Fatalf("output is not attempt-scoped: %s", output.ObjectKey)
		}
	}
}

func TestArtifactUploadsRejectIncompletePageSets(t *testing.T) {
	service := NewService(&jobTestStore{documentID: uuid.New()}, &jobTestStorage{}, &jobTestQueue{})
	_, err := service.PrepareArtifactOutputs(context.Background(), uuid.New(), uuid.New(), []ArtifactOutputInput{{Kind: "thumbnail", PageNumber: 1}, {Kind: "preview", PageNumber: 1}, {Kind: "preview", PageNumber: 2}})
	if !errors.Is(err, ErrInvalidArtifact) {
		t.Fatalf("incomplete page set should fail, got %v", err)
	}
}

func TestTypedDocumentArtifactUploadsRequireNormalizedPDF(t *testing.T) {
	documentID := uuid.New()
	store := &jobTestStore{documentID: documentID, dispatchSources: []DispatchSource{{ObjectKey: fmt.Sprintf("documents/%s/original/0001.docx", documentID), Kind: "original", PageNumber: 1}}}
	service := NewService(store, &jobTestStorage{}, &jobTestQueue{})
	base := []ArtifactOutputInput{{Kind: "thumbnail", PageNumber: 1}, {Kind: "preview", PageNumber: 1}, {Kind: "transcription_source", PageNumber: 1}}
	if _, err := service.PrepareArtifactOutputs(context.Background(), uuid.New(), uuid.New(), base); !errors.Is(err, ErrInvalidArtifact) {
		t.Fatalf("typed output without normalized PDF should fail, got %v", err)
	}
	outputs, err := service.PrepareArtifactOutputs(context.Background(), uuid.New(), uuid.New(), append(base, ArtifactOutputInput{Kind: "normalized_pdf", PageNumber: 1}))
	if err != nil {
		t.Fatal(err)
	}
	if outputs[len(outputs)-1].Headers["Content-Type"] != "application/pdf" {
		t.Fatalf("unexpected normalized output: %#v", outputs[len(outputs)-1])
	}
}

func TestContinuousDocumentUploadsRequireHTMLAndExtractedText(t *testing.T) {
	documentID := uuid.New()
	for _, extension := range []string{"txt", "md", "markdown", "rtf"} {
		t.Run(extension, func(t *testing.T) {
			store := &jobTestStore{documentID: documentID, dispatchSources: []DispatchSource{{ObjectKey: fmt.Sprintf("documents/%s/original/0001.%s", documentID, extension), Kind: "original", PageNumber: 1}}}
			service := NewService(store, &jobTestStorage{}, &jobTestQueue{})
			base := []ArtifactOutputInput{{Kind: "thumbnail", PageNumber: 1}, {Kind: "extracted_text", PageNumber: 1}}
			if _, err := service.PrepareArtifactOutputs(context.Background(), uuid.New(), uuid.New(), base); !errors.Is(err, ErrInvalidArtifact) {
				t.Fatalf("missing HTML should fail: %v", err)
			}
			complete := append(base, ArtifactOutputInput{Kind: "continuous_html", PageNumber: 1})
			outputs, err := service.PrepareArtifactOutputs(context.Background(), uuid.New(), uuid.New(), complete)
			if err != nil || len(outputs) != 3 {
				t.Fatalf("valid continuous outputs: %v, %#v", err, outputs)
			}
			if outputs[2].Headers["Content-Type"] != "text/html" {
				t.Fatalf("unexpected HTML upload: %#v", outputs[2])
			}
			invalid := append(complete, ArtifactOutputInput{Kind: "normalized_pdf", PageNumber: 1})
			if _, err := service.PrepareArtifactOutputs(context.Background(), uuid.New(), uuid.New(), invalid); !errors.Is(err, ErrInvalidArtifact) {
				t.Fatalf("PDF mixed with continuous output should fail: %v", err)
			}
		})
	}
}

func TestContinuousArtifactCompletionRejectsMissingHTMLWithoutQueuing(t *testing.T) {
	documentID := uuid.New()
	queued := QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: documentID, JobType: "transcription"}
	store := &jobTestStore{documentID: documentID, queued: queued, required: map[string]string{
		"original:1":  fmt.Sprintf("documents/%s/original/0001.rtf", documentID),
		"thumbnail:1": "thumb", "extracted_text:1": "text", "continuous_html:1": "html",
	}}
	queue := &jobTestQueue{}
	service := NewService(store, &jobTestStorage{}, queue)
	if _, err := service.CompleteArtifactJob(context.Background(), documentID, uuid.New(), uuid.New()); err != nil {
		t.Fatal(err)
	}
	if queue.enqueued != queued {
		t.Fatal("transcription job was not queued")
	}
	delete(store.required, "continuous_html:1")
	queue.enqueued = QueuedJob{}
	if _, err := service.CompleteArtifactJob(context.Background(), documentID, uuid.New(), uuid.New()); !errors.Is(err, ErrInvalidArtifact) {
		t.Fatalf("missing continuous HTML should fail: %v", err)
	}
	if queue.enqueued != (QueuedJob{}) {
		t.Fatal("failed artifact completion queued transcription")
	}
}

func TestRecordTranscriptionRequiresCompleteAttemptMetadata(t *testing.T) {
	store := &jobTestStore{}
	service := NewService(store, &jobTestStorage{}, &jobTestQueue{})
	jobID, attemptID := uuid.New(), uuid.New()
	input := TranscriptionInput{
		JobID: jobID, AttemptID: attemptID, Method: "paddleocr", ProviderType: "local",
		Model: "model", ModelVersion: "1", ConfigurationVersion: "config", TotalSpans: 2,
		Spans: []TranscriptionSpanInput{{Ordinal: 2, SpanType: "visual_line", OriginalTranscription: "text", PageNumber: 1}},
	}
	if err := service.RecordTranscription(context.Background(), uuid.New(), jobID, attemptID, input); !errors.Is(err, ErrInvalidArtifact) {
		t.Fatalf("expected out-of-range ordinal to fail, got %v", err)
	}
	if store.recorded {
		t.Fatal("invalid transcription reached the store")
	}

	input.Spans[0].Ordinal = 1
	if err := service.RecordTranscription(context.Background(), uuid.New(), jobID, attemptID, input); err != nil {
		t.Fatal(err)
	}
	if !store.recorded {
		t.Fatal("valid transcription was not recorded")
	}
}

func TestRecordNormalizationRejectsUnboundedSuggestion(t *testing.T) {
	store := &jobTestStore{}
	service := NewService(store, &jobTestStorage{}, &jobTestQueue{})
	jobID, attemptID := uuid.New(), uuid.New()
	input := NormalizationInput{
		JobID: jobID, AttemptID: attemptID, ProviderType: "ollama", Model: "qwen3:4b",
		ModelVersion: "digest", ConfigurationVersion: "v1", PromptVersion: "v1", TotalSpans: 1,
		Spans: []NormalizedSpanInput{{SpanID: uuid.New(), NormalizedContent: "Text", Suggestions: []SuggestionInput{{Type: "person", SourceOffset: -1, SourceLength: 4, OriginalText: "Text", SuggestedText: "Text", Confidence: .9}}}},
	}
	if err := service.RecordNormalization(context.Background(), uuid.New(), jobID, attemptID, input); !errors.Is(err, ErrInvalidArtifact) {
		t.Fatalf("expected invalid suggestion offset to fail, got %v", err)
	}
}

func TestTypedTextCannotReceiveTranscriptionCorrections(t *testing.T) {
	for _, method := range []string{"tika", "pdfium"} {
		if allowsSuggestionForSource(method, "transcription_correction") {
			t.Fatalf("%s text must not receive transcription corrections", method)
		}
		for _, suggestionType := range []string{"person", "relationship", "location"} {
			if !allowsSuggestionForSource(method, suggestionType) {
				t.Fatalf("%s text should allow %s suggestions", method, suggestionType)
			}
		}
	}
	if !allowsSuggestionForSource("paddleocr", "transcription_correction") {
		t.Fatal("OCR text should still allow transcription corrections")
	}
}

func TestReconcileEnqueuesEveryDurablePendingAttempt(t *testing.T) {
	pending := []QueuedJob{
		{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: uuid.New(), JobType: "artifacts"},
		{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: uuid.New(), JobType: "transcription"},
	}
	queue := &jobTestQueue{}
	service := NewService(&jobTestStore{pending: pending}, &jobTestStorage{}, queue)
	if err := service.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(queue.allQueued) != len(pending) {
		t.Fatalf("enqueued %d jobs, want %d", len(queue.allQueued), len(pending))
	}
}

func TestReconcileQueueFailureIdentifiesAttemptAndContinues(t *testing.T) {
	pending := []QueuedJob{
		{JobID: uuid.New(), AttemptID: uuid.New(), JobType: "artifacts"},
		{JobID: uuid.New(), AttemptID: uuid.New(), JobType: "transcription"},
	}
	queueErr := errors.New("private queue detail")
	queue := &jobTestQueue{queueErr: queueErr}
	service := NewService(&jobTestStore{pending: pending}, &jobTestStorage{}, queue)
	err := service.Reconcile(context.Background())
	var dispatchErr *QueueDispatchError
	if !errors.Is(err, queueErr) || !errors.As(err, &dispatchErr) || dispatchErr.JobID != pending[0].JobID || dispatchErr.AttemptID != pending[0].AttemptID {
		t.Fatalf("reconciliation error lost first failed attempt: %v", err)
	}
	if len(dispatchErr.FailedAttempts) != len(pending) {
		t.Fatalf("reconciliation retained %d failed attempts, want %d", len(dispatchErr.FailedAttempts), len(pending))
	}
	for i, job := range pending {
		if failed := dispatchErr.FailedAttempts[i]; failed.JobID != job.JobID || failed.AttemptID != job.AttemptID || failed.DocumentID != job.DocumentID || !errors.Is(failed.Cause, queueErr) || diagnostics.Location(failed.Cause) == "" {
			t.Fatalf("failed attempt %d = %+v, want job=%s attempt=%s", i, dispatchErr.FailedAttempts[i], job.JobID, job.AttemptID)
		}
	}
	if len(queue.allQueued) != len(pending) {
		t.Fatalf("reconciliation attempted %d jobs, want %d", len(queue.allQueued), len(pending))
	}
}

func TestManualRetryRestartsAnExhaustedJob(t *testing.T) {
	queued := QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: uuid.New(), JobType: "normalization"}
	store := &jobTestStore{queued: queued, retryErr: ErrRetryExhausted}
	queue := &jobTestQueue{}
	service := NewService(store, &jobTestStorage{}, queue)
	if err := service.RetryJob(context.Background(), uuid.New()); err != nil {
		t.Fatal(err)
	}
	if !store.restarted {
		t.Fatal("exhausted job was not restarted")
	}
	if queue.enqueued != queued {
		t.Fatalf("restarted job was not enqueued: %#v", queue.enqueued)
	}
}

func TestManualRetryPreservesQueueErrorCause(t *testing.T) {
	queueErr := errors.New("redis unavailable")
	queued := QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: uuid.New(), JobType: "normalization"}
	service := NewService(&jobTestStore{queued: queued}, &jobTestStorage{}, &jobTestQueue{queueErr: queueErr})

	err := service.RetryJob(context.Background(), queued.JobID)
	if !errors.Is(err, ErrQueueUnavailable) {
		t.Fatalf("retry error = %v, want ErrQueueUnavailable", err)
	}
	if !errors.Is(err, queueErr) {
		t.Fatalf("retry error = %v, want underlying queue error", err)
	}
	var dispatchErr *QueueDispatchError
	if !errors.As(err, &dispatchErr) || dispatchErr.JobID != queued.JobID || dispatchErr.AttemptID != queued.AttemptID {
		t.Fatalf("retry error does not identify queued job and attempt: %v", err)
	}
}

func TestFailedStateKeepsDurableRetryIdentityWhenDispatchFails(t *testing.T) {
	queueErr := errors.New("private queue detail")
	queued := QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: uuid.New(), JobType: "transcription"}
	store := &jobTestStore{queued: queued}
	queue := &jobTestQueue{queueErr: queueErr}
	service := NewService(store, &jobTestStorage{}, queue)
	retryable := true
	err := service.UpdateState(context.Background(), queued.JobID, StateUpdate{AttemptID: uuid.New(), State: "failed", Retryable: &retryable})
	var dispatchErr *QueueDispatchError
	if !errors.Is(err, ErrQueueUnavailable) || !errors.Is(err, queueErr) || !errors.As(err, &dispatchErr) {
		t.Fatalf("failed state did not preserve queue failure: %v", err)
	}
	if dispatchErr.JobID != queued.JobID || dispatchErr.AttemptID != queued.AttemptID || queue.enqueued != queued {
		t.Fatalf("durable retry identity lost: error=%+v enqueued=%+v", dispatchErr, queue.enqueued)
	}
}

func TestBulkRetryQueueErrorIdentifiesFailedAttempt(t *testing.T) {
	queueErr := errors.New("redis unavailable")
	queued := QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: uuid.New(), JobType: "normalization"}
	service := NewService(&jobTestStore{queued: queued, retryCandidates: []QueuedJob{queued}}, &jobTestStorage{}, &jobTestQueue{queueErr: queueErr})

	count, err := service.RetryJobs(context.Background(), "all")
	if count != 1 || !errors.Is(err, ErrQueueUnavailable) || !errors.Is(err, queueErr) {
		t.Fatalf("bulk retry = (%d, %v), want one durable retry and queue error", count, err)
	}
	var dispatchErr *QueueDispatchError
	if !errors.As(err, &dispatchErr) || dispatchErr.JobID != queued.JobID || dispatchErr.AttemptID != queued.AttemptID || dispatchErr.Retried != 1 {
		t.Fatalf("bulk retry error does not identify partial progress and failed job: %+v", dispatchErr)
	}
}

func TestRecordEmbeddingsValidatesVectorsAndMetadata(t *testing.T) {
	store := &jobTestStore{}
	service := NewService(store, nil, nil)
	documentID, jobID, attemptID, runID, segmentID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	valid := EmbeddingBatch{JobID: jobID, AttemptID: attemptID, SegmentationRunID: runID, ProviderType: "ollama", Model: "nomic-embed-text", ModelVersion: "v1", ConfigurationVersion: "segment-embedding-v1", EmbeddingSpaceID: "archive-embed-v1", Dimensions: 2, Metric: "cosine", TotalSegments: 1, Segments: []SegmentEmbedding{{SegmentID: segmentID, ContentSHA256: strings.Repeat("a", 64), Embedding: []float64{0.1, -0.2}}}}
	if err := service.RecordEmbeddings(context.Background(), documentID, jobID, attemptID, valid); err != nil || !store.embeddingRecorded {
		t.Fatalf("valid embeddings rejected: err=%v stored=%v", err, store.embeddingRecorded)
	}
	store.embeddingRecorded = false
	missingSpace := valid
	missingSpace.EmbeddingSpaceID = ""
	invalid := []EmbeddingBatch{
		{JobID: jobID},
		missingSpace,
		{JobID: jobID, AttemptID: attemptID, SegmentationRunID: runID, ProviderType: "ollama", Model: "m", ModelVersion: "v", ConfigurationVersion: "c", Dimensions: 2, TotalSegments: 1, Segments: []SegmentEmbedding{{SegmentID: segmentID, ContentSHA256: strings.Repeat("a", 64), Embedding: []float64{math.NaN(), 0}}}},
		{JobID: jobID, AttemptID: attemptID, SegmentationRunID: runID, ProviderType: "ollama", Model: "m", ModelVersion: "v", ConfigurationVersion: "c", Dimensions: 2, TotalSegments: 1, Segments: []SegmentEmbedding{{SegmentID: segmentID, ContentSHA256: strings.Repeat("A", 64), Embedding: []float64{0, 0}}}},
		{JobID: jobID, AttemptID: attemptID, SegmentationRunID: runID, ProviderType: "ollama", Model: "m", ModelVersion: "v", ConfigurationVersion: "c", Dimensions: 2, Metric: "l2", TotalSegments: 1, Segments: []SegmentEmbedding{{SegmentID: segmentID, ContentSHA256: strings.Repeat("a", 64), Embedding: []float64{0, 0}}}},
		{JobID: jobID, AttemptID: attemptID, SegmentationRunID: runID, ProviderType: "ollama", Model: "m", ModelVersion: "v", ConfigurationVersion: "c", Dimensions: 2, Metric: "cosine", TotalSegments: 1, Segments: []SegmentEmbedding{{SegmentID: segmentID, ContentSHA256: strings.Repeat("a", 64), Embedding: []float64{0, 0}}}},
		{JobID: jobID, AttemptID: attemptID, SegmentationRunID: runID, ProviderType: "ollama", Model: "m", ModelVersion: "v", ConfigurationVersion: "c", Dimensions: 2, Metric: "cosine", TotalSegments: 1, Segments: []SegmentEmbedding{{SegmentID: segmentID, ContentSHA256: strings.Repeat("a", 64), Embedding: []float64{math.MaxFloat64, 0}}}},
	}
	for _, input := range invalid {
		if err := service.RecordEmbeddings(context.Background(), documentID, jobID, attemptID, input); !errors.Is(err, ErrInvalidArtifact) || store.embeddingRecorded {
			t.Errorf("invalid embedding batch reached store: err=%v stored=%v", err, store.embeddingRecorded)
		}
	}
}

func TestReviewSuggestionRejectsInvalidActionsBeforeStore(t *testing.T) {
	inputs := []SuggestionReviewInput{
		{Action: "unknown"},
		{Action: "change", ReplacementText: "  \n"},
		{Action: "change", ReplacementText: strings.Repeat("界", 2001)},
		{Action: "accept", ReplacementText: "unexpected"},
		{Action: "reject", ReplacementText: "unexpected"},
		{Action: "accept_person"},
		{Action: "reject", PersonID: func() *uuid.UUID { id := uuid.New(); return &id }()},
	}
	for _, input := range inputs {
		store := &jobTestStore{}
		service := NewService(store, &jobTestStorage{}, &jobTestQueue{})
		if _, err := service.ReviewSuggestion(context.Background(), uuid.New(), uuid.New(), uuid.New(), input); !errors.Is(err, ErrInvalidSuggestion) {
			t.Errorf("ReviewSuggestion(%#v) error = %v, want ErrInvalidSuggestion", input, err)
		}
		if store.reviewCalled {
			t.Errorf("invalid review %#v reached the store", input)
		}
	}
}

func TestReviewSuggestionForwardsAcceptAndRejectDecisions(t *testing.T) {
	for _, test := range []struct {
		action  string
		state   string
		changed bool
	}{
		{action: "accept", state: "accepted", changed: true},
		{action: "reject", state: "rejected", changed: false},
	} {
		t.Run(test.action, func(t *testing.T) {
			store := &jobTestStore{reviewResult: SuggestionReviewResult{State: test.state, Content: "Dear Ava", ContentChanged: test.changed}}
			service := NewService(store, &jobTestStorage{}, &jobTestQueue{})
			result, err := service.ReviewSuggestion(context.Background(), uuid.New(), uuid.New(), uuid.New(), SuggestionReviewInput{Action: test.action})
			if err != nil {
				t.Fatal(err)
			}
			if !store.reviewCalled || store.reviewInput.Action != test.action || result.Action != test.action || result.State != test.state || result.ContentChanged != test.changed {
				t.Fatalf("unexpected %s review: %#v", test.action, result)
			}
		})
	}
	personID := uuid.New()
	store := &jobTestStore{reviewResult: SuggestionReviewResult{State: "accepted", Content: "Dear Ada"}}
	service := NewService(store, &jobTestStorage{}, &jobTestQueue{})
	result, err := service.ReviewSuggestion(context.Background(), uuid.New(), uuid.New(), uuid.New(), SuggestionReviewInput{Action: "accept_person", PersonID: &personID})
	if err != nil || !store.reviewCalled || store.reviewInput.PersonID == nil || *store.reviewInput.PersonID != personID || result.State != "accepted" {
		t.Fatalf("person suggestion acceptance was not forwarded: result=%#v err=%v input=%#v", result, err, store.reviewInput)
	}
}

func TestReviewSuggestionAppliesCustomDecisionAndDefersUnavailableQueue(t *testing.T) {
	queued := QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: uuid.New(), JobType: "segmentation", State: "queued"}
	store := &jobTestStore{reviewResult: SuggestionReviewResult{
		SuggestionID: uuid.New(), State: "rejected", Content: "Dear Ada", ContentChanged: true, SegmentationJob: &queued,
	}}
	queue := &jobTestQueue{queueErr: errors.New("queue unavailable")}
	service := NewService(store, &jobTestStorage{}, queue)
	result, err := service.ReviewSuggestion(context.Background(), uuid.New(), queued.DocumentID, uuid.New(), SuggestionReviewInput{Action: "change", ReplacementText: "Ada"})
	if err != nil {
		t.Fatal(err)
	}
	if !store.reviewCalled || store.reviewInput.Action != "change" || store.reviewInput.ReplacementText != "Ada" {
		t.Fatalf("custom review was not forwarded: %#v", store.reviewInput)
	}
	if result.Action != "change" || result.State != "rejected" || result.Content != "Dear Ada" || !result.ContentChanged || !result.SegmentationDispatchDeferred {
		t.Fatalf("unexpected custom review result: %#v", result)
	}
	if len(queue.allQueued) != 1 || queue.enqueued != queued {
		t.Fatalf("segmentation dispatch was not attempted: %#v", queue.allQueued)
	}
}

func TestReviewSuggestionPropagatesEditAuthorizationFailure(t *testing.T) {
	store := &jobTestStore{reviewErr: ErrForbidden}
	queue := &jobTestQueue{}
	service := NewService(store, &jobTestStorage{}, queue)
	if _, err := service.ReviewSuggestion(context.Background(), uuid.New(), uuid.New(), uuid.New(), SuggestionReviewInput{Action: "reject"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("read-only review error = %v, want ErrForbidden", err)
	}
	if len(queue.allQueued) != 0 {
		t.Fatal("unauthorized review queued segmentation")
	}
}

func TestSuggestionReviewRequiresDocumentEditPermission(t *testing.T) {
	for permission, want := range map[string]bool{
		"own": true, "edit": true, "read": false, "share": false, "": false,
	} {
		if got := canReviewSuggestion(permission); got != want {
			t.Errorf("canReviewSuggestion(%q) = %v, want %v", permission, got, want)
		}
	}
}

func TestSuggestionProposalAcceptsReadAccessWithoutChangingText(t *testing.T) {
	for permission, want := range map[string]bool{
		"read": true, "edit": true, "share": true, "own": true, "": false, "unknown": false,
	} {
		if got := canProposeSuggestion(permission); got != want {
			t.Errorf("canProposeSuggestion(%q) = %v, want %v", permission, got, want)
		}
	}
	input := SuggestionProposalInput{NormalizationVersionID: uuid.New(), SpanID: uuid.New(), Type: "transcription_correction", ContentOffset: 1, OriginalText: "😀", SuggestedText: "Ada"}
	store := &jobTestStore{proposalResult: SuggestionProposalResult{ID: uuid.New(), State: "proposed"}}
	queue := &jobTestQueue{}
	result, err := NewService(store, &jobTestStorage{}, queue).ProposeSuggestion(context.Background(), uuid.New(), uuid.New(), input)
	if err != nil || !store.proposalCalled || store.proposalInput != input || result.State != "proposed" {
		t.Fatalf("proposal result = (%#v, %v), store = %#v", result, err, store)
	}
	if len(queue.allQueued) != 0 {
		t.Fatal("a proposal queued text processing before review")
	}
}

func TestReclassifyEnforcesStorePermissionAndPreservesDurableQueue(t *testing.T) {
	store := &jobTestStore{reclassifyErr: ErrForbidden}
	queue := &jobTestQueue{}
	service := NewService(store, &jobTestStorage{}, queue)
	if _, err := service.Reclassify(context.Background(), uuid.New(), uuid.New()); !errors.Is(err, ErrForbidden) || len(queue.allQueued) != 0 {
		t.Fatalf("unauthorized reclassification queued: %v", err)
	}
	store.reclassifyErr = nil
	queue.queueErr = errors.New("queue down")
	queued, err := service.Reclassify(context.Background(), uuid.New(), uuid.New())
	if !errors.Is(err, ErrQueueUnavailable) || queued.JobType != "classification" || len(queue.allQueued) != 1 {
		t.Fatalf("durable reclassification = (%+v, %v)", queued, err)
	}
}

func TestCompletedSegmentationQueuesClassificationAndEmbeddingDurably(t *testing.T) {
	store := &jobTestStore{}
	queue := &jobTestQueue{}
	service := NewService(store, &jobTestStorage{}, queue)
	queued, err := service.CompleteSegmentation(context.Background(), uuid.New(), uuid.New(), uuid.New())
	if err != nil || len(queued) != 2 || queued[0].JobType != "classification" || queued[1].JobType != "embedding" || len(queue.allQueued) != 2 {
		t.Fatalf("follow-up jobs = (%+v, %v), queue = %+v", queued, err, queue.allQueued)
	}
	queue.queueErr = errors.New("queue unavailable")
	queued, err = service.CompleteSegmentation(context.Background(), uuid.New(), uuid.New(), uuid.New())
	if !errors.Is(err, ErrQueueUnavailable) || len(queued) != 2 || len(queue.allQueued) != 3 {
		t.Fatalf("durable follow-up dispatch failure = (%+v, %v), queue = %+v", queued, err, queue.allQueued)
	}
}

func TestSuggestionProposalRejectsInvalidInputsBeforePersistence(t *testing.T) {
	valid := SuggestionProposalInput{NormalizationVersionID: uuid.New(), SpanID: uuid.New(), Type: "person", ContentOffset: 0, OriginalText: "Jane", SuggestedText: "Janet"}
	inputs := []SuggestionProposalInput{
		{},
		{NormalizationVersionID: valid.NormalizationVersionID, SpanID: valid.SpanID, Type: "unknown", OriginalText: "Jane", SuggestedText: "Janet"},
		{NormalizationVersionID: valid.NormalizationVersionID, SpanID: valid.SpanID, Type: "person", ContentOffset: -1, OriginalText: "Jane", SuggestedText: "Janet"},
		{NormalizationVersionID: valid.NormalizationVersionID, SpanID: valid.SpanID, Type: "person", OriginalText: "Jane", SuggestedText: "Jane"},
		{NormalizationVersionID: valid.NormalizationVersionID, SpanID: valid.SpanID, Type: "person", OriginalText: "Jane", SuggestedText: "  "},
		{NormalizationVersionID: valid.NormalizationVersionID, SpanID: valid.SpanID, Type: "person", OriginalText: "Jane", SuggestedText: strings.Repeat("界", 2001)},
	}
	for _, input := range inputs {
		store := &jobTestStore{}
		_, err := NewService(store, &jobTestStorage{}, &jobTestQueue{}).ProposeSuggestion(context.Background(), uuid.New(), uuid.New(), input)
		if !errors.Is(err, ErrInvalidProposal) || store.proposalCalled {
			t.Errorf("invalid proposal %#v yielded %v and reached store %v", input, err, store.proposalCalled)
		}
	}
}

func TestInlinePersonTagRequiresExplicitPersonAndExactName(t *testing.T) {
	personID := uuid.New()
	valid := SuggestionProposalInput{NormalizationVersionID: uuid.New(), SpanID: uuid.New(), Type: "person", OriginalText: "Billy", SuggestedText: "Billy", PersonID: &personID}
	store := &jobTestStore{proposalResult: SuggestionProposalResult{ID: uuid.New(), State: "accepted"}}
	service := NewService(store, &jobTestStorage{}, &jobTestQueue{})
	if result, err := service.ProposeSuggestion(context.Background(), uuid.New(), uuid.New(), valid); err != nil || result.State != "accepted" {
		t.Fatalf("inline tag = (%+v, %v)", result, err)
	}
	invalid := []SuggestionProposalInput{
		{NormalizationVersionID: valid.NormalizationVersionID, SpanID: valid.SpanID, Type: "person", OriginalText: "Billy", SuggestedText: "William", PersonID: &personID},
		{NormalizationVersionID: valid.NormalizationVersionID, SpanID: valid.SpanID, Type: "relationship", OriginalText: "Billy", SuggestedText: "Billy", PersonID: &personID},
		{NormalizationVersionID: valid.NormalizationVersionID, SpanID: valid.SpanID, Type: "person", OriginalText: "\nBilly", SuggestedText: "\nBilly", PersonID: &personID},
	}
	for _, input := range invalid {
		if _, err := service.ProposeSuggestion(context.Background(), uuid.New(), uuid.New(), input); !errors.Is(err, ErrInvalidProposal) {
			t.Errorf("invalid tag returned %v", err)
		}
	}
}

func TestSuggestionProposalPropagatesAuthorizationFailure(t *testing.T) {
	input := SuggestionProposalInput{NormalizationVersionID: uuid.New(), SpanID: uuid.New(), Type: "person", OriginalText: "Jane", SuggestedText: "Janet"}
	store := &jobTestStore{proposalErr: ErrForbidden}
	queue := &jobTestQueue{}
	_, err := NewService(store, &jobTestStorage{}, queue).ProposeSuggestion(context.Background(), uuid.New(), uuid.New(), input)
	if !errors.Is(err, ErrForbidden) || len(queue.allQueued) != 0 {
		t.Fatalf("unauthorized proposal = %v; processing jobs = %d", err, len(queue.allQueued))
	}
}

func TestDirectTextUpdateQueuesSegmentationWithoutCreatingSuggestion(t *testing.T) {
	queued := QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: uuid.New(), JobType: "segmentation", State: "queued"}
	input := TextUpdateInput{NormalizationVersionID: uuid.New(), SpanID: uuid.New(), ContentOffset: 5, OriginalText: "J0hn", ReplacementText: "John"}
	store := &jobTestStore{textUpdateResult: TextUpdateResult{Content: "Dear John", ContentChanged: true, SegmentationJob: &queued}}
	queue := &jobTestQueue{}
	result, err := NewService(store, &jobTestStorage{}, queue).UpdateSpanText(context.Background(), uuid.New(), queued.DocumentID, input)
	if err != nil || !store.textUpdateCalled || store.textUpdateInput != input || !result.ContentChanged || result.Content != "Dear John" {
		t.Fatalf("direct text update = (%#v, %v), store = %#v", result, err, store)
	}
	if store.proposalCalled || store.reviewCalled || len(queue.allQueued) != 1 || queue.enqueued != queued {
		t.Fatal("direct update did not preserve the separate suggestion and segmentation workflows")
	}
}

func TestDirectTextUpdateRejectsInvalidAndUnauthorizedChanges(t *testing.T) {
	valid := TextUpdateInput{NormalizationVersionID: uuid.New(), SpanID: uuid.New(), ContentOffset: 0, OriginalText: "Ava", ReplacementText: "Ada"}
	for _, input := range []TextUpdateInput{
		{},
		{NormalizationVersionID: valid.NormalizationVersionID, SpanID: valid.SpanID, ContentOffset: -1, OriginalText: "Ava", ReplacementText: "Ada"},
		{NormalizationVersionID: valid.NormalizationVersionID, SpanID: valid.SpanID, OriginalText: "Ava", ReplacementText: "Ava"},
		{NormalizationVersionID: valid.NormalizationVersionID, SpanID: valid.SpanID, OriginalText: "Ava", ReplacementText: "  "},
		{NormalizationVersionID: valid.NormalizationVersionID, SpanID: valid.SpanID, OriginalText: "Ava", ReplacementText: strings.Repeat("界", 2001)},
	} {
		store := &jobTestStore{}
		queue := &jobTestQueue{}
		_, err := NewService(store, &jobTestStorage{}, queue).UpdateSpanText(context.Background(), uuid.New(), uuid.New(), input)
		if !errors.Is(err, ErrInvalidProposal) || store.textUpdateCalled || len(queue.allQueued) != 0 {
			t.Errorf("invalid text edit %#v reached persistence or queue: %v", input, err)
		}
	}
	store := &jobTestStore{textUpdateErr: ErrForbidden}
	queue := &jobTestQueue{}
	_, err := NewService(store, &jobTestStorage{}, queue).UpdateSpanText(context.Background(), uuid.New(), uuid.New(), valid)
	if !errors.Is(err, ErrForbidden) || len(queue.allQueued) != 0 {
		t.Fatalf("unauthorized text update = %v; processing jobs = %d", err, len(queue.allQueued))
	}
}

func TestDirectTextUpdateDefersUnavailableSegmentationQueue(t *testing.T) {
	queued := QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: uuid.New(), JobType: "segmentation", State: "queued"}
	input := TextUpdateInput{NormalizationVersionID: uuid.New(), SpanID: uuid.New(), OriginalText: "Ava", ReplacementText: "Ada"}
	store := &jobTestStore{textUpdateResult: TextUpdateResult{Content: "Ada", ContentChanged: true, SegmentationJob: &queued}}
	queue := &jobTestQueue{queueErr: errors.New("queue unavailable")}
	result, err := NewService(store, &jobTestStorage{}, queue).UpdateSpanText(context.Background(), uuid.New(), queued.DocumentID, input)
	if err != nil || !result.SegmentationDispatchDeferred || len(queue.allQueued) != 1 {
		t.Fatalf("durable text update failed on queue outage: (%#v, %v)", result, err)
	}
}

func TestSuggestionTextAnchorRejectsStaleAndOutOfRangeSelections(t *testing.T) {
	if !matchesSuggestionContent("A😀 BC", 1, "😀") {
		t.Fatal("valid Unicode selection was rejected")
	}
	for _, test := range []struct {
		offset   int
		original string
	}{{-1, "A"}, {6, "A"}, {1, "B"}, {4, "BC"}} {
		if matchesSuggestionContent("A😀 BC", test.offset, test.original) {
			t.Errorf("stale or invalid selection %#v was accepted", test)
		}
	}
}

func TestSuggestionReplacementUsesUnicodeCodePointOffsets(t *testing.T) {
	updated, original, err := replaceSuggestionContent("A😀 BC", 1, 1, "Ada")
	if err != nil || original != "😀" || updated != "AAda BC" {
		t.Fatalf("replacement = (%q, %q, %v), want (%q, %q, nil)", updated, original, err, "AAda BC", "😀")
	}
	if _, _, err := replaceSuggestionContent("text", 4, 1, "x"); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("out-of-range replacement error = %v, want ErrInvalidState", err)
	}
}

func TestRebaseSuggestionRangeAfterReplacement(t *testing.T) {
	tests := []struct {
		name                                    string
		offset, length, edit, removed, inserted int
		wantOffset, wantLength                  int
	}{
		{name: "before edit", offset: 1, length: 2, edit: 5, removed: 2, inserted: 4, wantOffset: 1, wantLength: 2},
		{name: "after longer replacement", offset: 9, length: 3, edit: 4, removed: 2, inserted: 5, wantOffset: 12, wantLength: 3},
		{name: "overlap tracks replacement", offset: 2, length: 7, edit: 4, removed: 2, inserted: 3, wantOffset: 2, wantLength: 8},
		{name: "same range tracks replacement", offset: 4, length: 2, edit: 4, removed: 2, inserted: 3, wantOffset: 4, wantLength: 3},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			offset, length := rebaseSuggestionRange(test.offset, test.length, test.edit, test.removed, test.inserted)
			if offset != test.wantOffset || length != test.wantLength {
				t.Fatalf("rebased range = (%d, %d), want (%d, %d)", offset, length, test.wantOffset, test.wantLength)
			}
		})
	}
}

func TestCompleteArtifactJobRequiresThreeArtifactsAndQueuesTranscription(t *testing.T) {
	documentID := uuid.New()
	queued := QueuedJob{JobID: uuid.New(), AttemptID: uuid.New(), DocumentID: documentID, JobType: "transcription"}
	store := &jobTestStore{
		documentID: documentID,
		queued:     queued,
		required: map[string]string{
			"thumbnail:1": "thumb", "preview:1": "preview", "transcription_source:1": "source",
		},
	}
	queue := &jobTestQueue{}
	service := NewService(store, &jobTestStorage{}, queue)
	result, err := service.CompleteArtifactJob(context.Background(), documentID, uuid.New(), uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	if result != queued || queue.enqueued != queued {
		t.Fatalf("transcription job was not queued: result=%#v queue=%#v", result, queue.enqueued)
	}

	delete(store.required, "transcription_source:1")
	if _, err := service.CompleteArtifactJob(context.Background(), documentID, uuid.New(), uuid.New()); !errors.Is(err, ErrInvalidArtifact) {
		t.Fatalf("expected missing transcription source to fail, got %v", err)
	}
}

func TestMissingRequiredArtifactLogsLocationWithoutStorageDetail(t *testing.T) {
	var logs bytes.Buffer
	originalLogger := log.Logger
	log.Logger = zerolog.New(&logs)
	t.Cleanup(func() { log.Logger = originalLogger })

	documentID, jobID, attemptID := uuid.New(), uuid.New(), uuid.New()
	requestID := uuid.NewString()
	store := &jobTestStore{documentID: documentID, required: map[string]string{
		"thumbnail:1": "thumb", "preview:1": "preview", "transcription_source:1": "source",
	}}
	service := NewService(store, &jobTestStorage{missing: "thumb"}, &jobTestQueue{})
	if _, err := service.CompleteArtifactJob(diagnostics.WithRequestID(context.Background(), requestID), documentID, jobID, attemptID); !errors.Is(err, ErrInvalidArtifact) {
		t.Fatalf("missing thumbnail error = %v", err)
	}
	for _, wanted := range []string{requestID, jobID.String(), attemptID.String(), "thumbnail", "cause_origin", "jobs_test.go"} {
		if !strings.Contains(logs.String(), wanted) {
			t.Fatalf("missing %q from safe artifact log: %s", wanted, logs.String())
		}
	}
	if strings.Contains(logs.String(), "private storage detail") {
		t.Fatalf("storage detail leaked: %s", logs.String())
	}
}
