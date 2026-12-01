package httpapi

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
)

type deniedLineSource struct {
	jobs.LineRecoveryStore
	calls int
}

func (s *deniedLineSource) RecoverySource(context.Context, uuid.UUID, uuid.UUID, int) (jobs.LineRecoverySource, error) {
	s.calls++
	return jobs.LineRecoverySource{}, jobs.ErrForbidden
}
func TestLinePreviewDeniedBeforeAnyDraftOrWorkerDispatch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		t.Run(level.String(), func(t *testing.T) {
			var logs bytes.Buffer
			prior := log.Logger
			log.Logger = zerolog.New(&logs).Level(level)
			t.Cleanup(func() { log.Logger = prior })
			store := &deniedLineSource{}
			recovery := jobs.NewLineRecoveryService(store, nil, nil, nil)
			user := auth.User{ID: uuid.New(), Role: "user"}
			router := NewRouter(nil, auth.NewService(discoveryAuthStore{user: user}, time.Hour), nil, NewDocumentHandler(nil, nil, recovery), nil, nil, &InternalJobHandler{}, "private-token", nil)
			documentID := uuid.New()
			path := "/api/v1/documents/" + documentID.String() + "/recovered-lines/preview"
			body := `{"page_number":1,"polygon":[[0.1,0.15],[0.8,0.2],[0.77,0.28],[0.08,0.23]]}`
			for _, tc := range []struct {
				auth   bool
				status int
				calls  int
			}{{false, 401, 0}, {true, 403, 1}} {
				req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				if tc.auth {
					req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
				}
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				if rec.Code != tc.status || store.calls != tc.calls || strings.Count(logs.String(), `"event":"operational_failure"`) != 0 {
					t.Fatalf("unauthorized line request: %d calls %d logs %s", rec.Code, store.calls, logs.String())
				}
			}
		})
	}
}
