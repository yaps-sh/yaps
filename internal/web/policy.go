package web

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/yaps-sh/yaps/internal/policy"
	"github.com/yaps-sh/yaps/internal/web/templates"
	"github.com/yuin/goldmark/v2/extension"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/renderer/html"
)

func (h *Handler) Terms(w http.ResponseWriter, r *http.Request) {
	h.policyPage(w, r, "Terms of service", "/terms", func(v policy.Version) string { return v.Terms })
}

func (h *Handler) Privacy(w http.ResponseWriter, r *http.Request) {
	h.policyPage(w, r, "Privacy policy", "/privacy", func(v policy.Version) string { return v.Privacy })
}

func (h *Handler) policyPage(
	w http.ResponseWriter, r *http.Request, title, path string, text func(policy.Version) string,
) {
	version := h.policies.InForce()
	if name := chi.URLParam(r, "version"); name != "" {
		found, err := h.policies.Get(r.Context(), name)
		if errors.Is(err, sql.ErrNoRows) {
			h.NotFound(w, r)
			return
		}
		if err != nil {
			h.fail(w, r, "load policy", err)
			return
		}
		version = *found
	}
	earlier, err := h.policies.Earlier(r.Context(), version.Name)
	if err != nil {
		h.fail(w, r, "list policies", err)
		return
	}

	source := []byte(text(version))
	doc := parser.New(parser.WithExtensions(extension.NewTableParser())).Parse(source)
	var body strings.Builder
	if err := html.New(html.WithExtensions(extension.NewTableHTMLRenderer())).Render(&body, source, doc); err != nil {
		h.fail(w, r, "render policy", err)
		return
	}
	writeTempl(w, r, templates.Policy(title, path, body.String(), earlier), "policy")
}

// termsInForce is the version of the terms people have to accept, or empty on
// an instance without any.
func (h *Handler) termsInForce() string {
	if h.policies == nil {
		return ""
	}
	return h.policies.InForce().Name
}

// acceptedTerms reports whether the visitor may post. Without an account there
// is nobody to ask, so they always may.
func (h *Handler) acceptedTerms(r *http.Request) (bool, error) {
	id, terms := viewerID(r), h.termsInForce()
	if id == "" || terms == "" {
		return true, nil
	}
	return h.accounts.HasAcceptedTerms(r.Context(), id, terms)
}

func (h *Handler) AcceptTerms(w http.ResponseWriter, r *http.Request) {
	if err := h.accounts.AcceptTerms(r.Context(), viewerID(r), h.termsInForce()); err != nil {
		h.fail(w, r, "accept terms", err)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
