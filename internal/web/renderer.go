package web

import (
	"bytes"
	"log/slog"
	"net/http"
	"time"

	"github.com/a-h/templ"
	"github.com/yaps-sh/yaps/internal/httpheaders"
	"github.com/yaps-sh/yaps/internal/paste"
	"github.com/yaps-sh/yaps/internal/web/templates"
)

func writeTempl(w http.ResponseWriter, r *http.Request, comp templ.Component, label string) {
	writeTemplStatus(w, r, http.StatusOK, comp, label)
}

func writeTemplStatus(w http.ResponseWriter, r *http.Request, status int, comp templ.Component, label string) {
	var buf bytes.Buffer
	if err := comp.Render(r.Context(), &buf); err != nil {
		slog.ErrorContext(r.Context(), "failed to render "+label, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if w.Header().Get("Cache-Control") == "" {
		// The header shows who is signed in, so shared caches must stay out of it.
		w.Header().Set("Cache-Control", "private, no-cache")
	}
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

func renderIndex(w http.ResponseWriter, r *http.Request, baseURL string, maxExpiry time.Duration) {
	writeTempl(w, r, templates.Index(baseURL, maxExpiry), "index")
}

func renderHighlightCSS(w http.ResponseWriter, r *http.Request) {
	css, err := highlightCSSCache()
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to render highlight css", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	serveRevalidated(w, r, "text/css; charset=utf-8", css)
}

// serveRevalidated makes browsers check on every load, which is a cheap 304, so
// an upgraded instance never mixes new pages with old cached files.
func serveRevalidated(w http.ResponseWriter, r *http.Request, contentType, body string) {
	etag := contentETag(body)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", etag)
	if httpheaders.ETagMatches(r.Header.Values("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write([]byte(body))
}

func renderView(
	w http.ResponseWriter, r *http.Request, entry *paste.Entry, ext string, baseURL string, notice templates.ViewNotice,
	owner *templates.Owner,
) {
	highlighted, err := highlight(entry.DetectedLanguage, ext, entry.Content)
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to highlight", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	writeTempl(w, r, templates.View(entry, highlighted, baseURL, notice, owner), "view")
}
