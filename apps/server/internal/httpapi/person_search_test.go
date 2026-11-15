package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
)

func TestPersonSearchRouteDefaultOffAndAuthenticated(t *testing.T) {
	user := uuid.New()
	session := auth.NewService(discoveryAuthStore{user: auth.User{ID: user}}, time.Hour)
	handler := NewDiscoveryHandler(discovery.Service{})
	request := func(router http.Handler, signed bool) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/person-search", strings.NewReader(`{}`))
		if signed {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := request(NewRouter(nil, session, nil, nil, nil, nil, nil, "internal", handler), true); code != http.StatusNotFound {
		t.Fatal("default-off route registered", code)
	}
	handler.EnablePersonSearch(discovery.PostgresPersonFirstPage{})
	router := NewRouter(nil, session, nil, nil, nil, nil, nil, "internal", handler)
	if code := request(router, false); code != http.StatusUnauthorized {
		t.Fatal("unauthenticated route", code)
	}
	if code := request(router, true); code != http.StatusBadRequest {
		t.Fatal("malformed review accepted", code)
	}
	reset := auth.NewService(discoveryAuthStore{user: auth.User{ID: user, PasswordResetRequired: true}}, time.Hour)
	if code := request(NewRouter(nil, reset, nil, nil, nil, nil, nil, "internal", handler), true); code != http.StatusForbidden {
		t.Fatal("password reset access", code)
	}
}
