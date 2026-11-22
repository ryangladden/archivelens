package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDiscoveryQueryV1RouteIsAbsentWithoutExplicitHandler(t *testing.T) {
	router := NewRouter(nil, nil, nil, nil, nil, nil, nil, "internal", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/discovery/query", nil))
	if response.Code != http.StatusNotFound {
		t.Fatal("query-v1 route registered without explicit gate", response.Code)
	}
}
