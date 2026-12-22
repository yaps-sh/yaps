package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestChangelog(t *testing.T) {
	data, err := os.ReadFile("../../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	Changelog(string(data), "https://paste.example.com")(w, httptest.NewRequest(http.MethodGet, "/changelog", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	body := w.Body.String()

	for _, want := range []string{
		`<h2><a href="https://github.com/yaps-sh/yaps/compare/v0.7.1...v0.8.0">0.8.0</a> (2026-12-22)</h2>`,
		"<h3>Features</h3>",
		`<li>redesign the web interface (<a href="https://github.com/yaps-sh/yaps/issues/38">#38</a>)</li>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page is missing %q", want)
		}
	}
	if n := strings.Count(body, "<h1>"); n != 1 {
		t.Errorf("page has %d titles, want 1", n)
	}
	if strings.Contains(body, "/commit/") {
		t.Error("page still links to commits")
	}
}
