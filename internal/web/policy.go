package web

import (
	"net/http"

	"github.com/yaps-sh/yaps/internal/web/templates"
)

func (h *Handler) Terms(w http.ResponseWriter, r *http.Request) {
	h.policyPage(w, r, "Terms of service", h.policies.Terms)
}

func (h *Handler) Privacy(w http.ResponseWriter, r *http.Request) {
	h.policyPage(w, r, "Privacy policy", h.policies.Privacy)
}

func (h *Handler) policyPage(w http.ResponseWriter, r *http.Request, title, text string) {
	body, err := renderMarkdown(text)
	if err != nil {
		h.fail(w, r, "render policy", err)
		return
	}

	writeTempl(w, r, templates.Policy(title, body), "policy")
}

func (h *Handler) termsVersion() string {
	if h.policies == nil {
		return ""
	}

	return h.policies.Version
}

func (h *Handler) AcceptTerms(w http.ResponseWriter, r *http.Request) {
	if err := h.accountSvc.AcceptTerms(r.Context(), viewerID(r), h.termsVersion()); err != nil {
		h.fail(w, r, "accept terms", err)
		return
	}

	http.Redirect(w, r, "/", http.StatusSeeOther)
}
