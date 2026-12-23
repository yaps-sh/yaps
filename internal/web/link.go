package web

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/yaps-sh/yaps/internal/account"
	"github.com/yaps-sh/yaps/internal/config"
	"github.com/yaps-sh/yaps/internal/web/templates"
)

const blockedMessage = "An admin blocked this account from signing in."

func (h *Handler) LinkPage(w http.ResponseWriter, r *http.Request) {
	h.linkPage(w, r, http.StatusOK, "")
}

func (h *Handler) linkPage(w http.ResponseWriter, r *http.Request, status int, message string) {
	link := h.link(w, r)
	if link == nil {
		return
	}

	username := ""
	if link.AccountID != "" {
		a, err := h.accountSvc.Get(r.Context(), link.AccountID)
		if err != nil {
			h.fail(w, r, "load account", err)
			return
		}

		username = a.Username
	}

	writeTemplStatus(w, r, status, templates.Link(link, chi.URLParam(r, "token"), username, message), "link")
}

// link answers the request itself when it returns nil.
func (h *Handler) link(w http.ResponseWriter, r *http.Request) *account.Link {
	link, err := h.loadLink(r)
	if errors.Is(err, account.ErrRejected) {
		writeTemplStatus(
			w, r, http.StatusNotFound,
			templates.Message("This link doesn't work anymore", "It was used already, or it's too old. Ask for a new one."), "old link",
		)

		return nil
	}

	if err != nil {
		h.fail(w, r, "load link", err)
		return nil
	}

	return link
}

// loadLink rejects invites while sign-ups are off.
func (h *Handler) loadLink(r *http.Request) (*account.Link, error) {
	link, err := h.accountSvc.Link(r.Context(), chi.URLParam(r, "token"))
	if err == nil && link.Kind == account.LinkInvite && h.cfg.Accounts.Signups == config.SignupsOff {
		return nil, account.ErrRejected
	}

	return link, err
}

func (h *Handler) LinkOptions(w http.ResponseWriter, r *http.Request) {
	link, err := h.loadLink(r)
	if errors.Is(err, account.ErrRejected) || (err == nil && link.Kind == account.LinkRecovery) {
		writeJSON(w, http.StatusForbidden, ErrorResponse{Error: "This link doesn't work anymore."})
		return
	}

	if err != nil {
		h.writeRequest(w, r, nil, err)
		return
	}

	req, err := h.accountSvc.BeginSignup(r.Context())
	h.writeRequest(w, r, req, err)
}

func (h *Handler) UseLink(w http.ResponseWriter, r *http.Request) {
	link := h.link(w, r)
	if link == nil {
		return
	}

	switch {
	case link.Kind == account.LinkRecovery:
		h.useRecoveryLink(w, r)
	case sessionOf(r) == nil:
		h.finishSignup(w, r, chi.URLParam(r, "token"), func(status int, message string) {
			h.linkPage(w, r, status, message)
		})
	case link.Kind == account.LinkAdmin:
		h.useAdminLink(w, r)
	default:
		h.linkPage(w, r, http.StatusBadRequest, "")
	}
}

func (h *Handler) useRecoveryLink(w http.ResponseWriter, r *http.Request) {
	session, err := h.accountSvc.AcceptRecoveryLink(r.Context(), chi.URLParam(r, "token"), r.UserAgent())
	switch {
	case errors.Is(err, account.ErrBlocked):
		h.linkPage(w, r, http.StatusForbidden, blockedMessage)
	case errors.Is(err, account.ErrRejected):
		h.linkPage(w, r, http.StatusNotFound, "")
	case err != nil:
		h.fail(w, r, "use recovery link", err)
	default:
		h.welcome(w, r, session, "/settings/passkeys/new")
	}
}

func (h *Handler) useAdminLink(w http.ResponseWriter, r *http.Request) {
	err := h.accountSvc.AcceptAdminLink(r.Context(), chi.URLParam(r, "token"), sessionOf(r).Account)
	switch {
	case errors.Is(err, account.ErrRejected):
		h.linkPage(w, r, http.StatusNotFound, "")
	case err != nil:
		h.fail(w, r, "use admin link", err)
	default:
		slog.InfoContext(r.Context(), "admin link used", "account", sessionOf(r).Account.Username)
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
	}
}
