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
	userID        uuid.UUID
	date          time.Time
	year          int
	yearCalls     int
	calls         int
	err           error
	location      string
	locationCalls int
	documentType  string
	typeCalls     int
}

func (s *dateUpdateStore) SetDate(_ context.Context, userID, _ uuid.UUID, date time.Time) error {
	s.calls++
	if s.err != nil {
		return s.err
	}
	s.userID, s.date = userID, date
	return nil
}

func (s *dateUpdateStore) SetYearDate(_ context.Context, userID, _ uuid.UUID, year int) error {
	s.yearCalls++
	if s.err != nil {
		return s.err
	}
	s.userID, s.year = userID, year
	return nil
}

func (s *dateUpdateStore) SetType(_ context.Context, userID, _ uuid.UUID, documentType string) error {
	s.typeCalls++
	if s.err != nil {
		return s.err
	}
	s.userID, s.documentType = userID, documentType
	return nil
}

func (s *dateUpdateStore) SetLocation(_ context.Context, userID, _ uuid.UUID, location string) error {
	s.locationCalls++
	if s.err != nil {
		return s.err
	}
	s.userID, s.location = userID, location
	return nil
}

func TestSetDocumentDateChecksEditScopeAndUpdatesDate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	owner, documentID := uuid.New(), uuid.New()
	store := &dateUpdateStore{}
	router := gin.New()
	router.Use(RequestID(), func(c *gin.Context) { c.Set(userKey, auth.User{ID: owner}); c.Next() })
	router.PATCH("/documents/:document_id", NewDocumentHandler(documents.NewService(store, nil, nil, 0), nil, nil).UpdateMetadata)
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

func TestSetDocumentYearRequiresExplicitPrecisionAndEditPermission(t *testing.T) {
	gin.SetMode(gin.TestMode)
	owner, documentID := uuid.New(), uuid.New()
	store := &dateUpdateStore{}
	router := gin.New()
	router.Use(RequestID(), func(c *gin.Context) { c.Set(userKey, auth.User{ID: owner}); c.Next() })
	router.PATCH("/documents/:document_id", NewDocumentHandler(documents.NewService(store, nil, nil, 0), nil, nil).UpdateMetadata)
	request := func() *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		incoming := httptest.NewRequest(http.MethodPatch, "/documents/"+documentID.String(), strings.NewReader(`{"date":"1942","date_precision":"year"}`))
		incoming.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(recorder, incoming)
		return recorder
	}
	if got := request(); got.Code != http.StatusNoContent || store.year != 1942 || store.yearCalls != 1 || store.userID != owner {
		t.Fatalf("explicit year failed: %d %+v", got.Code, store)
	}
	store.err = documents.ErrNotFound
	if got := request(); got.Code != http.StatusNotFound || store.yearCalls != 2 || store.year != 1942 {
		t.Fatalf("revoked year update: %d %+v", got.Code, store)
	}
}

func TestSetDocumentDateRejectsInvalidBodiesBeforeMutation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequestID())
	router.PATCH("/documents/:document_id", (&DocumentHandler{}).UpdateMetadata)
	for _, body := range []string{
		`{}`,
		`{"date":"2026-02-30"}`,
		`{"date":"2026-1-2"}`,
		`{"date":"2026"}`,
		`{"date":"0000","date_precision":"year"}`,
		`{"date":"2026-02-03","date_precision":"year"}`,
		`{"date":"2026","date_precision":"day"}`,
		`{"date":"2026","date_precision":null}`,
		`{"date_precision":"year"}`,
		`{"date":"2026","date_precision":"century"}`,
		`{"date":"2026-01-02","title":"unexpected"}`,
		`{"date":"2026-01-02"}{"date":"2027-01-02"}`,
		`{"location":""}`,
		`{"location":"   "}`,
		`{"date":"2026-01-02","location":"Denver"}`,
		`{"date":null,"location":"Denver"}`,
		`{"location":"Denver","title":"unexpected"}`,
		`{"location":null}`,
		`{"location":42}`,
		`{"location":"` + strings.Repeat("a", 256) + `"}`,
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

func TestSetDocumentTypeValidatesAndChecksEditScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	owner, documentID := uuid.New(), uuid.New()
	store := &dateUpdateStore{}
	router := gin.New()
	router.Use(RequestID(), func(c *gin.Context) { c.Set(userKey, auth.User{ID: owner}); c.Next() })
	router.PATCH("/documents/:document_id", NewDocumentHandler(documents.NewService(store, nil, nil, 0), nil, nil).UpdateMetadata)
	request := func(body string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		incoming := httptest.NewRequest(http.MethodPatch, "/documents/"+documentID.String(), strings.NewReader(body))
		incoming.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(recorder, incoming)
		return recorder
	}
	if got := request(`{"document_type":"journal"}`); got.Code != http.StatusNoContent || store.userID != owner || store.documentType != "journal" {
		t.Fatalf("type update response=%d type=%q", got.Code, store.documentType)
	}
	if got := request(`{"document_type":"letter"}`); got.Code != http.StatusNoContent || store.documentType != "letter" {
		t.Fatalf("second type response=%d type=%q", got.Code, store.documentType)
	}
	if got := request(`{"document_type":"unknown"}`); got.Code != http.StatusUnprocessableEntity || store.typeCalls != 2 {
		t.Fatalf("invalid type response=%d calls=%d body=%s", got.Code, store.typeCalls, got.Body.String())
	}
}

func TestSetDocumentLocationChecksEditScopeAndNormalizesLocation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	owner, documentID := uuid.New(), uuid.New()
	store := &dateUpdateStore{}
	router := gin.New()
	router.Use(RequestID(), func(c *gin.Context) { c.Set(userKey, auth.User{ID: owner}); c.Next() })
	router.PATCH("/documents/:document_id", NewDocumentHandler(documents.NewService(store, nil, nil, 0), nil, nil).UpdateMetadata)
	request := func() *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		incoming := httptest.NewRequest(http.MethodPatch, "/documents/"+documentID.String(), strings.NewReader(`{"location":" Denver "}`))
		incoming.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(recorder, incoming)
		return recorder
	}
	if got := request(); got.Code != http.StatusNoContent || store.userID != owner || store.location != "Denver" {
		t.Fatalf("authorized location update: response=%d user=%s location=%q", got.Code, store.userID, store.location)
	}
	store.err = documents.ErrNotFound
	if got := request(); got.Code != http.StatusNotFound || !strings.Contains(got.Body.String(), "not_found") || store.locationCalls != 2 || store.location != "Denver" {
		t.Fatalf("unauthorized location update: response=%d body=%s calls=%d location=%q", got.Code, got.Body.String(), store.locationCalls, store.location)
	}
}
