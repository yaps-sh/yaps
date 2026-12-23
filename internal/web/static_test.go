package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yaps-sh/yaps/internal/web/templates"
)

func TestStaticFontsServed(t *testing.T) {
	h := StaticFonts()

	for _, path := range []string{
		"/static/fonts/geist-latin-wght-normal.woff2",
		"/static/fonts/geist-mono-latin-wght-normal.woff2",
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

func TestAppCSS(t *testing.T) {
	rec := httptest.NewRecorder()
	appCSS := StaticFile("app.css", "text/css; charset=utf-8")
	appCSS(rec, httptest.NewRequest(http.MethodGet, "/static/app.css", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET app.css = %d, want 200", rec.Code)
	}

	// Every font the stylesheet names must be embedded.
	fonts := regexp.MustCompile(`url\((/static/fonts/[^)]+)\)`).FindAllStringSubmatch(rec.Body.String(), -1)
	if len(fonts) == 0 {
		t.Fatal("no fonts found in app.css")
	}
	for _, m := range fonts {
		font := httptest.NewRecorder()
		StaticFonts().ServeHTTP(font, httptest.NewRequest(http.MethodGet, m[1], nil))
		if font.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", m[1], font.Code)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/static/app.css", nil)
	req.Header.Set("If-None-Match", rec.Header().Get("ETag"))
	again := httptest.NewRecorder()
	appCSS(again, req)
	if again.Code != http.StatusNotModified {
		t.Errorf("revalidation = %d, want 304", again.Code)
	}
}

func TestLayoutHasNoExternalFonts(t *testing.T) {
	var sb strings.Builder
	ctx := templates.WithSite(context.Background(), templates.Site{Name: "paste.example.com"})
	if err := templates.Index("https://paste.example.com", 24*time.Hour, nil).Render(ctx, &sb); err != nil {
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
