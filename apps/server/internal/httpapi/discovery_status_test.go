package httpapi

import (
	"encoding/json"
	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDiscoveryMetadataIsGatedByPreviewSessionAndPasswordReset(t *testing.T) {
	user := uuid.New()
	session := auth.NewService(discoveryAuthStore{user: auth.User{ID: user}}, time.Hour)
	build := func(s *auth.Service, preview *DiscoveryHandler) http.Handler {
		return NewRouter(nil, s, nil, nil, nil, nil, nil, "internal", preview)
	}
	request := func(router http.Handler, path string, signed bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if signed {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	handler := NewDiscoveryHandler(discovery.Service{Parser: discovery.NewWorkerParser("http://127.0.0.1:1", "unused"), Persons: unavailableDiscoveryPeople{}})
	reset := auth.NewService(discoveryAuthStore{user: auth.User{ID: user, PasswordResetRequired: true}}, time.Hour)
	for _, path := range []string{"/api/v1/discovery/status", "/api/v1/discovery/taxonomies"} {
		if got := request(build(session, nil), path, true); got.Code != http.StatusNotFound {
			t.Fatal("disabled preview exposed metadata")
		}
		if got := request(build(session, handler), path, false); got.Code != http.StatusUnauthorized {
			t.Fatal("unauthenticated metadata accepted")
		}
		if got := request(build(reset, handler), path, true); got.Code != http.StatusForbidden {
			t.Fatal("password reset did not guard metadata")
		}
	}
	got := request(build(session, handler), "/api/v1/discovery/status", true)
	if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"preview_enabled":true`) || !strings.Contains(got.Body.String(), `"search_ready":false`) {
		t.Fatal("status implied Discovery search")
	}
	got = request(build(session, handler), "/api/v1/discovery/taxonomies", true)
	var labels discovery.TaxonomyOptions
	if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &labels) != nil || labels.EmotionVersion != "emotions-v2" || labels.ThemeVersion != "themes-v3" || len(labels.Emotions) == 0 || len(labels.Themes) != 114 {
		t.Fatal("deployed-only taxonomy options unavailable")
	}
}
