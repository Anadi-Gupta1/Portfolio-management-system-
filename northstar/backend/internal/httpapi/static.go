package httpapi

import (
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
)

// Static serves the built SPA on the same origin as the API and stream.
func Static(router *gin.Engine, dir, supabase string) error {
	if dir == "" {
		return nil
	}
	index := filepath.Join(dir, "index.html")
	if _, err := os.Stat(index); err != nil {
		return err
	}
	connect := "'self'"
	if u, err := url.Parse(supabase); err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http") {
		connect += " " + u.Scheme + "://" + u.Host
	}
	csp := "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; " +
		"connect-src " + connect + "; img-src 'self' data:; object-src 'none'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'"
	router.NoRoute(func(c *gin.Context) {
		if (c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead) || strings.HasPrefix(c.Request.URL.Path, "/api/") {
			fail(c, 404, "NOT_FOUND", "Route not found.")
			return
		}
		c.Header("Content-Security-Policy", csp)
		c.Header("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		clean := path.Clean("/" + c.Request.URL.Path)
		if strings.HasPrefix(clean, "/assets/") {
			c.Header("Cache-Control", "public, max-age=31536000, immutable")
			c.File(filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(clean, "/"))))
			return
		}
		c.File(index)
	})
	return nil
}
