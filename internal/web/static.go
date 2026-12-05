package web

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"

	"github.com/yaps-sh/yaps/internal/web/templates"
)

// Fonts are served from the binary instead of Google Fonts, so visitors' IPs
// never leave the instance and YAPS works with no outbound access.
//
//go:embed static/fonts/*.woff2 static/fonts/fonts.css static/fonts/LICENSE-*.txt
var staticFS embed.FS

// StaticFonts serves the embedded font files under /static/fonts/.
func StaticFonts() http.Handler {
	sub, err := fs.Sub(staticFS, "static/fonts")
	if err != nil {
		panic("web: embedded fonts missing: " + err.Error())
	}
	files := http.StripPrefix("/static/fonts/", http.FileServerFS(sub))

	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			// Directory listings aren't useful here.
			if strings.HasSuffix(r.URL.Path, "/") {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Cache-Control", "public, max-age=604800")
			files.ServeHTTP(w, r)
		},
	)
}

// SiteContext makes the instance's branding available to every template.
func (h *Handler) SiteContext(next http.Handler) http.Handler {
	site := templates.Site{Name: h.cfg.SiteName()}
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(templates.WithSite(r.Context(), site)))
		},
	)
}
