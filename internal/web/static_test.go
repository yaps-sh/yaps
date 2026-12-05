package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yaps-sh/yaps/internal/web/templates"
)

func TestStaticFontsServed(t *testing.T) {
	h := StaticFonts()

	for _, path := range []string{
		"/static/fonts/fonts.css",
		"/static/fonts/inter-latin-wght-normal.woff2",
		"/static/fonts/ibm-plex-mono-latin-400-normal.woff2",
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", path, rec.Code)
		}
		if rec.Body.Len() == 0 {
			t.Errorf("GET %s returned an empty body", path)
		}
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/static/fonts/", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("directory listing = %d, want 404", rec.Code)
	}
}

func TestLayoutHasNoExternalFonts(t *testing.T) {
	var sb strings.Builder
	ctx := templates.WithSite(context.Background(), templates.Site{Name: "paste.example.com"})
	if err := templates.Index("https://paste.example.com", 24*time.Hour).Render(ctx, &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	html := sb.String()
	for _, bad := range []string{"fonts.googleapis.com", "fonts.gstatic.com", "yaps.sh"} {
		if strings.Contains(html, bad) {
			t.Errorf("index page still references %q", bad)
		}
	}
	if !strings.Contains(html, "<title>paste.example.com</title>") {
		t.Error("index title should use the configured site name")
	}
}
