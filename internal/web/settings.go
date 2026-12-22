package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/yaps-sh/yaps/internal/account"
	"github.com/yaps-sh/yaps/internal/web/templates"
)

func (h *Handler) Settings(w http.ResponseWriter, r *http.Request) {
	session := sessionOf(r)
	data := templates.SettingsData{Session: session}
	var err error
	if data.Passkeys, err = h.accounts.Passkeys(r.Context(), session.Account.ID); err != nil {
		h.fail(w, r, "list passkeys", err)
		return
	}
	if data.CodesLeft, err = h.accounts.RecoveryCodesLeft(r.Context(), session.Account.ID); err != nil {
		h.fail(w, r, "count recovery codes", err)
		return
	}
	if data.Sessions, err = h.accounts.Sessions(r.Context(), session.Account); err != nil {
		h.fail(w, r, "list sessions", err)
		return
	}
	page(w, r, http.StatusOK, templates.Settings(data), "settings")
}

func (h *Handler) NewPasskeyPage(w http.ResponseWriter, r *http.Request) {
	page(w, r, http.StatusOK, templates.AddPasskey(false, ""), "add passkey")
}

func (h *Handler) NewPasskeyOptions(w http.ResponseWriter, r *http.Request) {
	req, err := h.accounts.BeginAddPasskey(r.Context(), sessionOf(r).Account)
	h.writeRequest(w, r, req, err)
}

func (h *Handler) NewPasskey(w http.ResponseWriter, r *http.Request) {
	if !form(w, r) {
		return
	}
	err := h.addPasskey(r, false)
	switch {
	case errors.Is(err, account.ErrRejected):
		page(w, r, http.StatusBadRequest, templates.AddPasskey(false, passkeyRejected), "add passkey")
	case err != nil:
		h.fail(w, r, "add passkey", err)
	default:
		http.Redirect(w, r, "/settings", http.StatusSeeOther)
	}
}

func (h *Handler) RemovePasskeyPage(w http.ResponseWriter, r *http.Request) {
	h.removePasskeyPage(w, r, http.StatusOK, "")
}

func (h *Handler) removePasskeyPage(w http.ResponseWriter, r *http.Request, status int, message string) {
	passkeys, err := h.accounts.Passkeys(r.Context(), viewerID(r))
	if err != nil {
		h.fail(w, r, "list passkeys", err)
		return
	}
	for _, p := range passkeys {
		if p.ID == chi.URLParam(r, "passkey") {
			page(w, r, status, templates.RemovePasskey(p, message), "remove passkey")
			return
		}
	}
	h.NotFound(w, r)
}

func (h *Handler) RemovePasskey(w http.ResponseWriter, r *http.Request) {
	err := h.accounts.RemovePasskey(r.Context(), viewerID(r), chi.URLParam(r, "passkey"))
	switch {
	case errors.Is(err, account.ErrLastPasskey):
		h.removePasskeyPage(w, r, http.StatusConflict, "This is your only passkey. Add another one first.")
	case err != nil:
		h.fail(w, r, "remove passkey", err)
	default:
		http.Redirect(w, r, "/settings", http.StatusSeeOther)
	}
}

func (h *Handler) RecoveryCodesPage(w http.ResponseWriter, r *http.Request) {
	page(w, r, http.StatusOK, templates.NewRecoveryCodes(), "new recovery codes")
}

func (h *Handler) NewRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	codes, err := h.accounts.NewRecoveryCodes(r.Context(), viewerID(r))
	if err != nil {
		h.fail(w, r, "make recovery codes", err)
		return
	}
	page(w, r, http.StatusOK, templates.RecoveryCodes("Your new recovery codes", codes, "/settings"), "recovery codes")
}

func (h *Handler) EndSession(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "session"), 10, 64)
	if err != nil {
		h.NotFound(w, r)
		return
	}
	if err := h.accounts.EndSession(r.Context(), viewerID(r), id); err != nil {
		h.fail(w, r, "end session", err)
		return
	}
	http.Redirect(w, r, "/settings", http.StatusSeeOther)
}

func (h *Handler) EndOtherSessions(w http.ResponseWriter, r *http.Request) {
	if err := h.accounts.EndOtherSessions(r.Context(), sessionOf(r)); err != nil {
		h.fail(w, r, "end other sessions", err)
		return
	}
	http.Redirect(w, r, "/settings", http.StatusSeeOther)
}

func (h *Handler) DeleteAccountPage(w http.ResponseWriter, r *http.Request) {
	h.deleteAccountPage(w, r, http.StatusOK, "")
}

func (h *Handler) deleteAccountPage(w http.ResponseWriter, r *http.Request, status int, message string) {
	count, err := h.pasteSvc.CountOwn(r.Context(), viewerID(r))
	if err != nil {
		h.fail(w, r, "count pastes", err)
		return
	}
	page(w, r, status, templates.DeleteAccount(sessionOf(r).Account.Username, count, message), "delete account")
}

func (h *Handler) DeleteAccount(w http.ResponseWriter, r *http.Request) {
	if !form(w, r) {
		return
	}
	if !strings.EqualFold(strings.TrimSpace(r.PostForm.Get("username")), sessionOf(r).Account.Username) {
		h.deleteAccountPage(w, r, http.StatusBadRequest, "That isn't your username.")
		return
	}
	due, err := h.accounts.ScheduleDeletion(r.Context(), viewerID(r))
	if err != nil {
		h.fail(w, r, "delete account", err)
		return
	}
	h.setSessionCookie(w, "")
	r = r.WithContext(templates.WithPage(r.Context(), templates.Page{Path: r.URL.Path}))
	page(w, r, http.StatusOK, templates.Deleted(date(due)), "deleted")
}
