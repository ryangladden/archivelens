package httpapi

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
)

// staticWebHandler runs only for unmatched routes. API, internal and health
// misses must never receive the SPA shell (or a success-shaped response).
func staticWebHandler(dir string) gin.HandlerFunc {
	return func(c *gin.Context) {
		requestPath := c.Request.URL.Path
		if (c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead) ||
			requestPath == "/api" || strings.HasPrefix(requestPath, "/api/") ||
			requestPath == "/internal" || strings.HasPrefix(requestPath, "/internal/") ||
			requestPath == "/health" || strings.HasPrefix(requestPath, "/health/") {
			c.Status(http.StatusNotFound)
			return
		}
		clean := path.Clean("/" + requestPath)
		asset := filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(clean, "/")))
		if info, err := os.Stat(asset); err == nil && info.Mode().IsRegular() {
			if strings.HasPrefix(clean, "/_app/immutable/") {
				c.Header("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				c.Header("Cache-Control", "no-cache")
			}
			http.ServeFile(c.Writer, c.Request, asset)
			return
		}
		// Never answer an asset miss with HTML. Navigations (including legacy
		// redirects) use the SPA fallback; SvelteKit handles its route 404s.
		if strings.HasPrefix(clean, "/_app/") || path.Ext(clean) != "" ||
			!strings.Contains(c.GetHeader("Accept"), "text/html") {
			c.Status(http.StatusNotFound)
			return
		}
		c.Header("Cache-Control", "no-store")
		http.ServeFile(c.Writer, c.Request, filepath.Join(dir, "index.html"))
	}
}
