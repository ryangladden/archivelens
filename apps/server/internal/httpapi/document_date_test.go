package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/documents"
)

type dateUpdateStore struct {
	documents.Store
	userID uuid.UUID
	date   time.Time
	calls  int
	err    error
}

func (s *dateUpdateStore) SetDate(_ context.Context, userID, _ uuid.UUID, date time.Time) error {
	s.calls++
	if s.err != nil {
		return s.err
	}
	s.userID, s.date = userID, date
	return nil
}

func TestSetDocumentDateChecksEditScopeAndUpdatesDate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	owner, documentID := uuid.New(), uuid.New()
	store := &dateUpdateStore{}
	router := gin.New()
	router.Use(RequestID(), func(c *gin.Context) { c.Set(userKey, auth.User{ID: owner}); c.Next() })
	router.PATCH("/documents/:document_id", NewDocumentHandler(documents.NewService(store, nil, nil, 0), nil, nil).SetDate)
	request := func() *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		incoming := httptest.NewRequest(http.MethodPatch, "/documents/"+documentID.String(), strings.NewReader(`{"date":"1942-03-17"}`))
		incoming.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(recorder, incoming)
		return recorder
	}
	if got := request(); got.Code != http.StatusNoContent || store.userID != owner || store.date.Format("2006-01-02") != "1942-03-17" {
		t.Fatalf("authorized date update: response=%d user=%s date=%s", got.Code, store.userID, store.date)
	}
	store.err = documents.ErrNotFound
	if got := request(); got.Code != http.StatusNotFound || !strings.Contains(got.Body.String(), "not_found") || store.calls != 2 {
		t.Fatalf("unauthorized date update: response=%d body=%s calls=%d", got.Code, got.Body.String(), store.calls)
	}
	if store.date.Format("2006-01-02") != "1942-03-17" {
		t.Fatal("unauthorized update changed stored date")
	}
}

func TestSetDocumentDateRejectsInvalidBodiesBeforeMutation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequestID())
	router.PATCH("/documents/:document_id", (&DocumentHandler{}).SetDate)
	for _, body := range []string{
		`{}`,
		`{"date":"2026-02-30"}`,
		`{"date":"2026-1-2"}`,
		`{"date":"2026-01-02","title":"unexpected"}`,
		`{"date":"2026-01-02"}{"date":"2027-01-02"}`,
	} {
		t.Run(body, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPatch, "/documents/"+uuid.NewString(), strings.NewReader(body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "validation_failed") {
				t.Fatalf("invalid date body returned %d: %s", response.Code, response.Body.String())
			}
		})
	}
}
