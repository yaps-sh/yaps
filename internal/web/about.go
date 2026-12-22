package web

import (
	_ "embed"
	"net/http"
	"strings"
	"text/template"

	"github.com/yaps-sh/yaps/internal/web/templates"
)

//go:embed about.md.tmpl
var aboutTemplate string

type aboutFields struct {
	Site               string
	Contact            string
	Accounts           bool
	Policies           bool
	Anonymous, Account templates.Limits
	Version            string
	// Commit and Latest are empty when there is nothing to show.
	Commit string
	Latest string
}

// renderAbout fills in the About page. Nothing on it changes while YAPS runs.
func (h *Handler) renderAbout() string {
	f := aboutFields{
		Site:      h.cfg.SiteName(),
		Contact:   h.cfg.HTTP.ContactURL,
		Accounts:  h.accounts != nil,
		Policies:  h.policies != nil,
		Anonymous: h.anonymous.limits(),
		Account:   h.authenticated.limits(),
		Version:   h.buildInfo.Version,
	}
	if c := h.buildInfo.Commit; c != "none" {
		f.Commit = c[:min(len(c), 7)]
	}
	if h.latestVersion != h.buildInfo.Version {
		f.Latest = h.latestVersion
	}

	var b strings.Builder
	if err := template.Must(template.New("about").Parse(aboutTemplate)).Execute(&b, f); err != nil {
		panic("web: failed to fill in the about page: " + err.Error())
	}
	html, err := renderMarkdown(b.String())
	if err != nil {
		panic("web: failed to render the about page: " + err.Error())
	}
	return html
}

func (h *Handler) About(w http.ResponseWriter, r *http.Request) {
	writeTempl(w, r, templates.About(h.about, h.cfg.HTTP.BaseURL), "about")
}
