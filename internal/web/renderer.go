package web

import (
	"bytes"
	"log/slog"
	"net/http"
	"time"

	"github.com/a-h/templ"
	"github.com/yaps-sh/yaps/internal/build"
	"github.com/yaps-sh/yaps/internal/httpheaders"
	"github.com/yaps-sh/yaps/internal/paste"
	"github.com/yaps-sh/yaps/internal/web/templates"
)

func writeTempl(w http.ResponseWriter, r *http.Request, comp templ.Component, label string) {
	var buf bytes.Buffer
	if err := comp.Render(r.Context(), &buf); err != nil {
		slog.ErrorContext(r.Context(), "failed to render "+label, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(buf.Bytes())
}

func renderIndex(w http.ResponseWriter, r *http.Request, baseURL string, maxExpiry time.Duration) {
	writeTempl(w, r, templates.Index(baseURL, maxExpiry), "index")
}

func renderAbout(w http.ResponseWriter, r *http.Request, bld build.Info, latest string, baseURL string) {
	writeTempl(w, r, templates.About(bld, latest, baseURL), "about")
}

func renderHighlightCSS(w http.ResponseWriter, r *http.Request) {
	css, err := highlightCSSCache()
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to render highlight css", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	serveCSS(w, r, css)
}

// serveCSS makes browsers revalidate on every load, which is a cheap 304, so
// an upgraded instance never mixes new pages with an old cached stylesheet.
func serveCSS(w http.ResponseWriter, r *http.Request, css string) {
	etag := cssETag(css)
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", etag)
	if httpheaders.ETagMatches(r.Header.Values("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write([]byte(css))
}

func renderView(
	w http.ResponseWriter, r *http.Request, entry *paste.Entry, ext string, baseURL string, notice templates.ViewNotice,
) {
	highlighted, err := highlight(entry.DetectedLanguage, ext, entry.Content)
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to highlight", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	writeTempl(w, r, templates.View(entry, highlighted, baseURL, notice), "view")
}
