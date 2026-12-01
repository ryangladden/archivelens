package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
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
	"github.com/ryangladden/archivelens/apps/server/internal/documents"
	platformstorage "github.com/ryangladden/archivelens/apps/server/internal/platform/storage"
)

type uploadFailureStore struct {
	reportStore
	commits int
}

func (s *uploadFailureStore) OriginalArtifacts(context.Context, uuid.UUID) ([]documents.Artifact, error) {
	return []documents.Artifact{{PageNumber: 1, ObjectKey: "secret-object-key", Filename: "secret-file.png", DeclaredMIMEType: "image/png"}}, nil
}
func (s *uploadFailureStore) CompleteUploadAndCreateJob(context.Context, uuid.UUID, []platformstorage.ObjectInfo, []string) (documents.Job, error) {
	s.commits++
	return documents.Job{}, nil
}

func TestAuthorizedUploadStorageFailuresDoNotCommitAndHaveOneSafeOperationalEvent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.DebugLevel} {
		for _, tc := range []struct {
			name, method               string
			head                       int
			status                     int
			code, operation, transport string
			operEvent                  bool
		}{
			{"missing", "upload-complete", 404, 422, "invalid_upload", "", "", false},
			{"ambiguous 403", "upload-complete", 403, 503, "storage_unavailable", "head_object", "unknown", true},
			{"storage 503", "upload-complete", 503, 503, "storage_unavailable", "head_object", "unknown", true},
			{"get failure", "upload-complete", 200, 503, "storage_unavailable", "get_object", "unknown", true},
			{"transport", "upload-complete", 0, 503, "storage_unavailable", "head_object", "network", true},
			{"timeout", "upload-complete", 200, 503, "storage_unavailable", "head_object", "timeout", true},
			{"presign", "upload", 200, 503, "storage_unavailable", "presign_put", "unknown", true},
		} {
			t.Run(level.String()+"/"+tc.name, func(t *testing.T) {
				var logs bytes.Buffer
				prior := log.Logger
				log.Logger = zerolog.New(&logs).Level(level)
				t.Cleanup(func() { log.Logger = prior })
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/xml")
					if tc.name == "get failure" && r.Method == http.MethodGet {
						w.WriteHeader(500)
						return
					}
					w.WriteHeader(tc.head)
					_, _ = w.Write([]byte(`<Error><Code>NotFound</Code><Message>secret-presigned-url secret-file.png</Message></Error>`))
				}))
				defer server.Close()
				endpoint := server.URL
				if tc.head == 0 {
					server.Close()
					endpoint = server.URL
				}
				public := server.URL
				if tc.name == "presign" {
					public = "://bad-endpoint"
				}
				objectStorage := platformstorage.New(endpoint, public, "us-east-1", "bucket", "key", "secret", true, time.Minute)
				docID := uuid.New()
				store := &uploadFailureStore{reportStore: reportStore{doc: documents.Document{ID: docID, UploadState: "pending"}, allowed: true}}
				session := auth.NewService(discoveryAuthStore{user: auth.User{ID: uuid.New(), Role: "user"}}, time.Hour)
				router := NewRouter(nil, session, nil, NewDocumentHandler(documents.NewService(store, objectStorage, nil, 1<<20), nil, nil), nil, nil, &InternalJobHandler{}, "internal-secret", nil)
				req := httptest.NewRequest(http.MethodPost, "/api/v1/documents/"+docID.String()+"/"+tc.method+"?private=query", nil)
				req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
				if tc.name == "timeout" {
					ctx, cancel := context.WithDeadline(req.Context(), time.Now().Add(-time.Second))
					defer cancel()
					req = req.WithContext(ctx)
				}
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				if rec.Code != tc.status {
					t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
				}
				var body errorBody
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Error.Code != tc.code || body.Error.RequestID != rec.Header().Get("X-Request-ID") {
					t.Fatalf("unsafe/mismatched response: %s", rec.Body.String())
				}
				if store.commits != 0 || store.doc.UploadState != "pending" {
					t.Fatal("failed inspection changed upload or created job")
				}
				if strings.Count(logs.String(), `"event":"request_outcome"`) != 1 {
					t.Fatalf("missing correlated outcome: %s", logs.String())
				}
				expected := 0
				if tc.operEvent {
					expected = 1
				}
				if strings.Count(logs.String(), `"event":"operational_failure"`) != expected {
					t.Fatalf("operational event count: %s", logs.String())
				}
				if tc.operEvent {
					if tc.head == 403 && !strings.Contains(logs.String(), `"s3_http_status":403`) || tc.name == "storage 503" && !strings.Contains(logs.String(), `"s3_http_status":503`) || !strings.Contains(logs.String(), `"s3_error_code":`) {
						t.Fatalf("missing bounded S3 metadata: %s", logs.String())
					}
					if !strings.Contains(logs.String(), `"operation":"`+tc.operation+`"`) || !strings.Contains(logs.String(), `"transport_category":"`+tc.transport+`"`) || !strings.Contains(logs.String(), `"cause_origin":"apps/server/internal/platform/storage/s3.go:`) || !strings.Contains(logs.String(), docID.String()) || strings.Count(logs.String(), body.Error.RequestID) != 2 {
						t.Fatalf("missing safe correlation: %s", logs.String())
					}
				}
				for _, secret := range []string{"secret-presigned-url", "secret-object-key", "secret-file.png", "private=query", "test-session", "internal-secret", "bad-endpoint"} {
					if strings.Contains(logs.String(), secret) {
						t.Fatalf("log leaked %q", secret)
					}
				}
			})
		}
	}
}
