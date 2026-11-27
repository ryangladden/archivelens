package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/discoveryquery"
)

type assistedParserFunc func(context.Context, string, string) (discoveryquery.AssistedWorkerResult, error)

func (f assistedParserFunc) Propose(ctx context.Context, query, referenceDate string) (discoveryquery.AssistedWorkerResult, error) {
	return f(ctx, query, referenceDate)
}

func TestDiscoveryAssistedSuggestionsGateAuthenticationAndReset(t *testing.T) {
	policy := loadQueryTestPolicy(t)
	handler, err := NewDiscoveryQueryV1Handler(nil, policy)
	if err != nil {
		t.Fatal(err)
	}
	if handler.AssistedEntryEnabled() {
		t.Fatal("assistant unexpectedly enabled by default")
	}
	offRouter := NewRouter(nil, nil, nil, nil, nil, nil, nil, "internal", nil, WithDiscoveryQueryV1(handler))
	for _, route := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/discovery/query/suggestions"},
	} {
		response := httptest.NewRecorder()
		offRouter.ServeHTTP(response, httptest.NewRequest(route.method, route.path, strings.NewReader(`{"query":"letters"}`)))
		if response.Code != http.StatusNotFound {
			t.Fatalf("alpha-off route status=%d", response.Code)
		}
	}

	var calls int
	handler.EnableAssistedEntry(assistedParserFunc(func(context.Context, string, string) (discoveryquery.AssistedWorkerResult, error) {
		calls++
		return discoveryquery.AssistedWorkerResult{}, discoveryquery.ErrAssistedWorkerUnavailable
	}))
	userID := uuid.New()
	session := auth.NewService(discoveryAuthStore{user: auth.User{ID: userID}}, time.Hour)
	resetSession := auth.NewService(discoveryAuthStore{user: auth.User{ID: userID, PasswordResetRequired: true}}, time.Hour)
	build := func(service *auth.Service) http.Handler {
		return NewRouter(nil, service, nil, nil, nil, nil, nil, "internal", nil, WithDiscoveryQueryV1(handler))
	}
	request := func(router http.Handler, cookie bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/query/suggestions", strings.NewReader(`{"query":"letters by Ada"}`))
		req.Header.Set("Content-Type", "application/json")
		if cookie {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	if response := request(build(session), false); response.Code != http.StatusUnauthorized || !strings.Contains(response.Body.String(), "request_id") {
		t.Fatalf("unauthenticated status=%d body=%s", response.Code, response.Body.String())
	}
	if response := request(build(resetSession), true); response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), "password_reset_required") {
		t.Fatalf("password reset status=%d body=%s", response.Code, response.Body.String())
	}
	if calls != 0 {
		t.Fatalf("blocked request called provider parser %d times", calls)
	}
	response := request(build(session), true)
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "discovery_suggestions_unavailable") || !strings.Contains(response.Body.String(), "request_id") {
		t.Fatalf("safe provider failure status=%d body=%s", response.Code, response.Body.String())
	}
	if calls != 1 {
		t.Fatalf("signed-in request called parser %d times", calls)
	}
}

func TestAssistedSuggestionRequestRejectsUnknownDuplicateAndControlInput(t *testing.T) {
	for _, body := range []string{
		`{"query":"letters","extra":true}`,
		`{"query":"letters","query":"journals"}`,
		`{"query":"\nletters"}`,
		`{"query":""}`,
	} {
		if _, err := discoveryquery.ParseAssistedSuggestionRequest([]byte(body)); err == nil {
			t.Errorf("accepted invalid request %q", body)
		}
	}
}
