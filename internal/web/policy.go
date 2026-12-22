package web

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/yaps-sh/yaps/internal/policy"
	"github.com/yaps-sh/yaps/internal/web/templates"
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

	body, err := renderMarkdown(text(version))
	if err != nil {
		h.fail(w, r, "render policy", err)
		return
	}
	writeTempl(w, r, templates.Policy(title, path, body, earlier), "policy")
}

// termsInForce is the version of the terms people have to accept, or empty on
// an instance without any.
func (h *Handler) termsInForce() string {
	if h.policies == nil {
		return ""
	}
	return h.policies.InForce().Name
}

// mustAcceptTerms reports whether an account still has to accept the terms in
// force. When that can't be checked it says yes, so nobody gets around it.
func (h *Handler) mustAcceptTerms(ctx context.Context, accountID string) bool {
	terms := h.termsInForce()
	if terms == "" {
		return false
	}
	accepted, err := h.accounts.HasAcceptedTerms(ctx, accountID, terms)
	if err != nil {
		slog.ErrorContext(ctx, "failed to check accepted terms", "err", err)
	}
	return !accepted
}

func (h *Handler) AcceptTerms(w http.ResponseWriter, r *http.Request) {
	if err := h.accounts.AcceptTerms(r.Context(), viewerID(r), h.termsInForce()); err != nil {
		h.fail(w, r, "accept terms", err)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
