package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDiscoveryQueryV1RouteIsAbsentWithoutExplicitHandler(t *testing.T) {
	router := NewRouter(nil, nil, nil, nil, nil, nil, nil, "internal", nil)
	for _, route := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/discovery/query"},
		{http.MethodGet, "/api/v1/discovery/query/options"},
		{http.MethodPost, "/api/v1/discovery/query/suggestions"},
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(route.method, route.path, nil))
		if response.Code != http.StatusNotFound {
			t.Fatalf("query-v1 route %s %s registered without explicit gate (status=%d)", route.method, route.path, response.Code)
		}
	}
}
