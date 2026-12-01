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
	"github.com/ryangladden/archivelens/apps/server/internal/documents"
)

type reportPermissionStore struct {
	reportStore
	accessible bool
	checks     int
}

func (s *reportPermissionStore) Get(_ context.Context, _, id uuid.UUID) (documents.Document, error) {
	if !s.accessible || id != s.doc.ID {
		return documents.Document{}, documents.ErrNotFound
	}
	return s.doc, nil
}
func (s *reportPermissionStore) CanEdit(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	s.checks++
	return s.allowed, nil
}

func TestReportPermissionsAreIndependentOfStateAndTicket(t *testing.T) {
	gin.SetMode(gin.TestMode)
	user := auth.User{ID: uuid.New(), Role: "user"}
	docID := uuid.New()
	store := &reportPermissionStore{reportStore: reportStore{doc: documents.Document{ID: docID}}, accessible: true}
	handler := NewDocumentHandler(documents.NewService(store, nil, nil, 0), nil, nil)
	session := auth.NewService(discoveryAuthStore{user: user}, time.Hour)
	router := NewRouter(nil, session, nil, handler, nil, nil, &InternalJobHandler{}, "private-service-token", nil)
	var logs bytes.Buffer
	prior := log.Logger
	log.Logger = zerolog.New(&logs).Level(zerolog.ErrorLevel)
	t.Cleanup(func() { log.Logger = prior })
	for _, state := range []string{"created", "pending", "uploaded"} {
		store.doc.UploadState = state
		for _, phase := range []string{"put", "confirmation"} {
			ticket := handler.uploadReports.prepare(user.ID, docID, documents.PreparedUpload{Items: []documents.UploadRequest{{PageNumber: 1}}, ExpiresAt: time.Now().Add(time.Minute)})
			forged := uuid.New()
			for _, candidate := range []uuid.UUID{ticket, forged} {
				body := `{"upload_attempt_id":"` + candidate.String() + `","phase":"put","category":"http_rejected","page_number":1,"http_status":403}`
				if phase == "confirmation" {
					body = `{"upload_attempt_id":"` + candidate.String() + `","phase":"confirmation","category":"confirmation_unknown"}`
				}
				request := func() *httptest.ResponseRecorder {
					req := httptest.NewRequest(http.MethodPost, "/api/v1/documents/"+docID.String()+"/upload-failure-report", strings.NewReader(body))
					req.Header.Set("Content-Type", "application/json")
					req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
					result := httptest.NewRecorder()
					router.ServeHTTP(result, req)
					return result
				}
				for _, role := range []struct {
					name                 string
					accessible, editable bool
					want                 int
				}{
					{"reader", true, false, 403}, {"revoked_editor", true, false, 403}, {"non_accessible", false, false, 404},
				} {
					store.accessible, store.allowed = role.accessible, role.editable
					before := store.checks
					response := request()
					if response.Code != role.want || response.Header().Get("X-Request-ID") == "" {
						t.Fatalf("%s %s %s ticket=%s: %d", state, phase, role.name, candidate, response.Code)
					}
					if role.accessible && store.checks != before+1 || !role.accessible && store.checks != before {
						t.Fatalf("permission order: %s", role.name)
					}
					validBody := body
					body = "{malformed private report"
					malformed := request()
					body = validBody
					if malformed.Code != role.want {
						t.Fatalf("malformed report changed %s permission outcome in %s: %d", role.name, state, malformed.Code)
					}
				}
				if strings.Contains(logs.String(), `"event":"client_observed_upload_failure"`) {
					t.Fatal("unauthorized browser observation logged")
				}
				store.accessible, store.allowed = true, true
				response := request()
				want := 204
				if state == "uploaded" && phase == "put" {
					want = 409
				} else if candidate == forged {
					want = 404
				}
				if response.Code != want {
					t.Fatalf("editor %s %s ticket=%s: %d want %d", state, phase, candidate, response.Code, want)
				}
				logs.Reset()
			}
		}
	}
}
