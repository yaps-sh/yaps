package web

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/yaps-sh/yaps/internal/web/templates"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/renderer/html"
)

// commitLink matches the commit hash release-please puts after every entry. The
// pull request next to it says more, so the page leaves the hash out.
var commitLink = regexp.MustCompile(` \(\[[0-9a-f]{7,40}\]\([^)\s]*\)\)`)

// Changelog serves the project's CHANGELOG.md as a page.
func Changelog(markdown, baseURL string) http.HandlerFunc {
	// The page has its own title.
	markdown = strings.TrimPrefix(markdown, "# Changelog\n")
	markdown = commitLink.ReplaceAllString(markdown, "")

	source := []byte(markdown)
	var body strings.Builder
	if err := html.New().Render(&body, source, parser.New().Parse(source)); err != nil {
		panic("web: failed to render the changelog: " + err.Error())
	}

	return func(w http.ResponseWriter, r *http.Request) {
		writeTempl(w, r, templates.Changelog(body.String(), baseURL), "changelog")
	}
}
