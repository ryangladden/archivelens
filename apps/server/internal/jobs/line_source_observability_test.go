package jobs

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type failingLineSourceStorage struct {
	*jobTestStorage
	cause error
}

func (s failingLineSourceStorage) PresignInternalGet(context.Context, string) (string, time.Time, error) {
	return "", time.Time{}, s.cause
}
func TestLineSourceFailureRecordedAfterDurableDraftWithoutLeaking(t *testing.T) {
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		t.Run(level.String(), func(t *testing.T) {
			var output bytes.Buffer
			prior := log.Logger
			log.Logger = zerolog.New(&output).Level(level)
			t.Cleanup(func() { log.Logger = prior })
			cause := errors.New("secret signed-url source key")
			draftID, attemptID := uuid.New(), uuid.New()
			store := &lineRecoveryTestStore{claimed: &LineOCRDraft{LinePreviewResult: LinePreviewResult{ID: draftID, Polygon: skewedLine}, AttemptID: attemptID, ObjectKey: "private-object-key"}}
			worker := &lineRecoveryTestWorker{}
			service := NewLineRecoveryService(store, failingLineSourceStorage{&jobTestStorage{}, cause}, worker, nil)
			processed, err := service.ProcessNextDraft(diagnostics.WithRequestID(context.Background(), "not-a-request-id"))
			if err != nil || !processed || !store.finishRetry || worker.called {
				t.Fatalf("draft outcome changed: processed=%t err=%v", processed, err)
			}
			entry := output.String()
			for _, field := range []string{`"event":"operational_failure"`, `"operation":"prepare_line_source"`, `"retryable":true`, `"draft_id":"` + draftID.String() + `"`, `"attempt_id":"` + attemptID.String() + `"`, `"cause_origin":"apps/server/internal/jobs/line_recovery.go:`} {
				if !strings.Contains(entry, field) {
					t.Fatalf("missing %s: %s", field, entry)
				}
			}
			if strings.Count(entry, `"event":"operational_failure"`) != 1 || strings.Contains(entry, `"request_id"`) || strings.Contains(entry, "secret signed-url") || strings.Contains(entry, "private-object-key") {
				t.Fatalf("unsafe attempt event: %s", entry)
			}
		})
	}
}
