package httpapi

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestStaticWebOnlyServesNavigationsAndExistingAssets(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("app shell"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "_app", "immutable"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "_app", "immutable", "a.js"), []byte("asset"), 0600); err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.NoRoute(staticWebHandler(dir))
	for _, tc := range []struct {
		method, path, accept string
		status               int
		body                 string
	}{
		{"GET", "/discovery", "text/html", 200, "app shell"},
		{"GET", "/documents/123", "text/html", 200, "app shell"},
		{"GET", "/_app/immutable/a.js", "*/*", 200, "asset"},
		{"GET", "/_app/immutable/missing.js", "text/html", 404, ""},
		{"GET", "/api/v1/missing", "text/html", 404, ""},
		{"GET", "/internal/v1/missing", "text/html", 404, ""},
		{"GET", "/health/missing", "text/html", 404, ""},
		{"GET", "/discovery", "application/json", 404, ""},
		{"POST", "/discovery", "text/html", 404, ""},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("Accept", tc.accept)
		resp := httptest.NewRecorder()
		r.ServeHTTP(resp, req)
		if resp.Code != tc.status || tc.body != "" && resp.Body.String() != tc.body {
			t.Errorf("%s %s: status=%d body=%q, want %d %q", tc.method, tc.path, resp.Code, resp.Body.String(), tc.status, tc.body)
		}
	}
}
