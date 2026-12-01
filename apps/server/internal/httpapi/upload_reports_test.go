package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
)

type reportStore struct {
	documents.Store
	doc     documents.Document
	allowed bool
	getErr  error
}

func (s *reportStore) Get(_ context.Context, _, id uuid.UUID) (documents.Document, error) {
	if s.getErr != nil {
		return documents.Document{}, s.getErr
	}
	if id != s.doc.ID {
		return documents.Document{}, documents.ErrNotFound
	}
	return s.doc, nil
}
func (s *reportStore) CanEdit(_ context.Context, _, _ uuid.UUID) (bool, error) { return s.allowed, nil }
func (s *reportStore) PrepareOriginalArtifacts(_ context.Context, id uuid.UUID) ([]documents.Artifact, error) {
	return []documents.Artifact{{DocumentID: id, PageNumber: 1, ObjectKey: "secret-object-key", DeclaredMIMEType: "image/png", Filename: "secret-filename.png"}}, nil
}

type reportStorage struct{ documents.Storage }

func (reportStorage) PresignPut(context.Context, string, string) (string, time.Time, error) {
	return "https://storage.invalid/secret-signed-url", time.Now().Add(time.Minute), nil
}

func TestNewRouterUploadObservationIsAuthorizedBoundedAndCorrelated(t *testing.T) {
	gin.SetMode(gin.TestMode)
	user, docID := auth.User{ID: uuid.New(), Role: "user"}, uuid.New()
	store := &reportStore{doc: documents.Document{ID: docID, UploadState: "pending"}, allowed: true}
	h := NewDocumentHandler(documents.NewService(store, reportStorage{}, nil, 0), nil, nil)
	session := auth.NewService(discoveryAuthStore{user: user}, time.Hour)
	var logs bytes.Buffer
	previous := log.Logger
	log.Logger = zerolog.New(&logs).Level(zerolog.ErrorLevel)
	t.Cleanup(func() { log.Logger = previous })
	router := NewRouter(nil, session, nil, h, nil, nil, &InternalJobHandler{}, "service-secret", nil)
	send := func(path, body string, cookie bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Cookie", "private-cookie=secret; archive_lens_session="+func() string {
			if cookie {
				return "test-session"
			}
			return "invalid"
		}())
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	base := "/api/v1/documents/" + docID.String()
	prepare := send(base+"/upload", "", true)
	if prepare.Code != 200 {
		t.Fatalf("prepare: %d %s", prepare.Code, prepare.Body.String())
	}
	var result struct {
		UploadAttemptID string                    `json:"upload_attempt_id"`
		Items           []documents.UploadRequest `json:"items"`
	}
	if err := json.Unmarshal(prepare.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	id, err := uuid.Parse(result.UploadAttemptID)
	if err != nil || id == uuid.Nil || len(result.Items) != 1 {
		t.Fatalf("invalid preparation: %s", prepare.Body.String())
	}
	report := func(payload string, cookie bool) *httptest.ResponseRecorder {
		return send(base+"/upload-failure-report", payload, cookie)
	}
	valid := `{"upload_attempt_id":"` + id.String() + `","phase":"preflight_or_network","category":"fetch_rejected","page_number":1}`
	for _, tc := range []struct {
		body   string
		cookie bool
		want   int
	}{
		{valid, false, 401},
		{`{"upload_attempt_id":"` + id.String() + `","phase":"put","category":"http_rejected","page_number":1,"http_status":403,"url":"secret-signed-url"}`, true, 400},
		{strings.Repeat("x", 1024), true, 400},
		{valid, true, 204},
		{valid, true, 409},
	} {
		response := report(tc.body, tc.cookie)
		if response.Code != tc.want {
			t.Fatalf("report status=%d want=%d body=%s", response.Code, tc.want, response.Body.String())
		}
		if response.Header().Get("X-Request-ID") == "" {
			t.Fatal("missing report request ID")
		}
	}
	if strings.Count(logs.String(), `"event":"client_observed_upload_failure"`) != 1 || !strings.Contains(logs.String(), `"source":"browser"`) || !strings.Contains(logs.String(), docID.String()) || !strings.Contains(logs.String(), id.String()) {
		t.Fatalf("missing bounded observation: %s", logs.String())
	}
	if strings.Count(logs.String(), `"event":"request_outcome"`) != 4 {
		t.Fatalf("error outcomes and accepted report mismatch: %s", logs.String())
	}
	for _, secret := range []string{"secret-signed-url", "secret-object-key", "secret-filename.png", "private-cookie", "test-session", "service-secret"} {
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("log leaked %q", secret)
		}
	}
	// An explicit storage HTTP response is distinct from a rejected fetch.
	httpID := h.uploadReports.prepare(user.ID, docID, documents.PreparedUpload{Items: []documents.UploadRequest{{PageNumber: 1}}, ExpiresAt: time.Now().Add(time.Minute)})
	httpObserved := report(`{"upload_attempt_id":"`+httpID.String()+`","phase":"put","category":"http_rejected","page_number":1,"http_status":403}`, true)
	if httpObserved.Code != 204 || !strings.Contains(logs.String(), `"http_status":403`) {
		t.Fatalf("missing observed HTTP status: %d %s", httpObserved.Code, logs.String())
	}
	// Confirmation may have committed after the browser lost its response.
	store.doc.UploadState = "uploaded"
	confirmationID := h.uploadReports.prepare(user.ID, docID, documents.PreparedUpload{ExpiresAt: time.Now().Add(time.Minute)})
	uncertain := report(`{"upload_attempt_id":"`+confirmationID.String()+`","phase":"confirmation","category":"confirmation_unknown"}`, true)
	if uncertain.Code != 204 || !strings.Contains(logs.String(), `"category":"confirmation_unknown"`) {
		t.Fatalf("confirmation observation: %d %s", uncertain.Code, logs.String())
	}
	store.doc.UploadState = "pending"
	store.allowed = false
	fresh := h.uploadReports.prepare(user.ID, docID, documents.PreparedUpload{Items: []documents.UploadRequest{{PageNumber: 1}}, ExpiresAt: time.Now().Add(time.Minute)})
	denied := report(strings.Replace(valid, id.String(), fresh.String(), 1), true)
	if denied.Code != 403 {
		t.Fatalf("read-only report status=%d", denied.Code)
	}
	store.getErr = errors.New("secret database detail")
	failure := report(strings.Replace(valid, id.String(), fresh.String(), 1), true)
	if failure.Code != 500 || strings.Contains(logs.String(), "secret database detail") {
		t.Fatalf("dependency failure: %d", failure.Code)
	}
}
