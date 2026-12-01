package jobs

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func TestLineDraftWorkerFailuresHaveOneSafeAttemptEventAtEveryLevel(t *testing.T) {
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		for _, tc := range []struct {
			status   int
			cause    error
			category string
			retry    bool
		}{
			{422, nil, "rejected", false}, {401, nil, "unauthorized", true}, {503, nil, "unavailable", true}, {0, context.DeadlineExceeded, "timeout", true}, {0, errors.New("secret connection"), "transport", true},
		} {
			t.Run(level.String()+"/"+tc.category, func(t *testing.T) {
				var output bytes.Buffer
				prior := log.Logger
				log.Logger = zerolog.New(&output).Level(level)
				t.Cleanup(func() { log.Logger = prior })
				draftID, attemptID, requestID := uuid.New(), uuid.New(), uuid.New()
				store := &lineRecoveryTestStore{claimed: &LineOCRDraft{LinePreviewResult: LinePreviewResult{ID: draftID, Polygon: skewedLine}, AttemptID: attemptID, ObjectKey: "secret-object-key"}}
				worker := NewWorkerLineOCR("http://private-worker", "private-worker-token")
				worker.client.Transport = lineOCRRoundTrip(func(*http.Request) (*http.Response, error) {
					if tc.cause != nil {
						return nil, tc.cause
					}
					return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader("private source content"))}, nil
				})
				service := NewLineRecoveryService(store, &jobTestStorage{}, worker, nil)
				processed, err := service.ProcessNextDraft(diagnostics.WithRequestID(context.Background(), requestID.String()))
				if err != nil || !processed || store.finishedText != "" || store.finishRetry != tc.retry {
					t.Fatalf("durable draft classification changed: %v %+v", err, store)
				}
				entry := output.String()
				for _, part := range []string{`"event":"operational_failure"`, `"operation":"transcribe_line"`, `"worker_category":"` + tc.category + `"`, `"draft_id":"` + draftID.String() + `"`, `"attempt_id":"` + attemptID.String() + `"`, `"request_id":"` + requestID.String() + `"`, `"cause_origin":"apps/server/internal/jobs/line_ocr_worker.go:`} {
					if !strings.Contains(entry, part) {
						t.Fatalf("missing %s: %s", part, entry)
					}
				}
				if tc.status != 0 && !strings.Contains(entry, `"worker_http_status":`) {
					t.Fatalf("lost response status: %s", entry)
				}
				if strings.Count(entry, `"event":"operational_failure"`) != 1 || strings.Contains(entry, "secret-object-key") || strings.Contains(entry, "private-worker") || strings.Contains(entry, "private source content") || strings.Contains(entry, "secret connection") {
					t.Fatalf("duplicate or unsafe attempt event: %s", entry)
				}
			})
		}
	}
}
