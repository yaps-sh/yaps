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
	if data.Passkeys, err = h.accountSvc.Passkeys(r.Context(), session.Account.ID); err != nil {
		h.fail(w, r, "list passkeys", err)
		return
	}

	if data.CodesLeft, err = h.accountSvc.RecoveryCodesLeft(r.Context(), session.Account.ID); err != nil {
		h.fail(w, r, "count recovery codes", err)
		return
	}

	if data.Sessions, err = h.accountSvc.Sessions(r.Context(), session.Account); err != nil {
		h.fail(w, r, "list sessions", err)
		return
	}

	writeTemplStatus(w, r, http.StatusOK, templates.Settings(data), "settings")
}

func (h *Handler) NewPasskeyPage(w http.ResponseWriter, r *http.Request) {
	writeTemplStatus(w, r, http.StatusOK, templates.AddPasskey(""), "add passkey")
}

func (h *Handler) NewPasskeyOptions(w http.ResponseWriter, r *http.Request) {
	req, err := h.accountSvc.BeginAddPasskey(r.Context(), sessionOf(r).Account)
	h.writeRequest(w, r, req, err)
}

func (h *Handler) NewPasskey(w http.ResponseWriter, r *http.Request) {
	err := h.accountSvc.FinishAddPasskey(
		r.Context(), sessionOf(r), r.PostForm.Get("challenge"), []byte(r.PostForm.Get("credential")), r.UserAgent(),
	)

	switch {
	case errors.Is(err, account.ErrRejected):
		writeTemplStatus(w, r, http.StatusBadRequest, templates.AddPasskey(passkeyRejected), "add passkey")
	case err != nil:
		h.fail(w, r, "add passkey", err)
	default:
		http.Redirect(w, r, "/settings", http.StatusSeeOther)
	}
}

func (h *Handler) RemovePasskeyPage(w http.ResponseWriter, r *http.Request) {
	passkeys, err := h.accountSvc.Passkeys(r.Context(), viewerID(r))
	if err != nil {
		h.fail(w, r, "list passkeys", err)
		return
	}

	for _, p := range passkeys {
		if p.ID == chi.URLParam(r, "passkey") {
			writeTemplStatus(w, r, http.StatusOK, templates.RemovePasskey(p), "remove passkey")
			return
		}
	}

	h.NotFound(w, r)
}

func (h *Handler) RemovePasskey(w http.ResponseWriter, r *http.Request) {
	if err := h.accountSvc.RemovePasskey(r.Context(), sessionOf(r), chi.URLParam(r, "passkey")); err != nil {
		h.fail(w, r, "remove passkey", err)
		return
	}

	http.Redirect(w, r, "/settings", http.StatusSeeOther)
}

func (h *Handler) RecoveryCodesPage(w http.ResponseWriter, r *http.Request) {
	writeTemplStatus(w, r, http.StatusOK, templates.NewRecoveryCodes(), "new recovery codes")
}

func (h *Handler) NewRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	codes, err := h.accountSvc.NewRecoveryCodes(r.Context(), viewerID(r))
	if err != nil {
		h.fail(w, r, "make recovery codes", err)
		return
	}

	writeTemplStatus(w, r, http.StatusOK, templates.RecoveryCodes("Your new recovery codes", codes, "/settings"), "recovery codes")
}

func (h *Handler) EndSession(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "session"), 10, 64)
	if err != nil {
		h.NotFound(w, r)
		return
	}

	if err := h.accountSvc.EndSession(r.Context(), viewerID(r), id); err != nil {
		h.fail(w, r, "end session", err)
		return
	}

	http.Redirect(w, r, "/settings", http.StatusSeeOther)
}

func (h *Handler) EndOtherSessions(w http.ResponseWriter, r *http.Request) {
	if err := h.accountSvc.EndOtherSessions(r.Context(), sessionOf(r)); err != nil {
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

	writeTemplStatus(w, r, status, templates.DeleteAccount(sessionOf(r).Account.Username, count, message), "delete account")
}

func (h *Handler) DeleteAccount(w http.ResponseWriter, r *http.Request) {
	if !strings.EqualFold(strings.TrimSpace(r.PostForm.Get("username")), sessionOf(r).Account.Username) {
		h.deleteAccountPage(w, r, http.StatusBadRequest, "That isn't your username.")
		return
	}

	due, err := h.accountSvc.ScheduleDeletion(r.Context(), viewerID(r))
	if errors.Is(err, account.ErrLastAdmin) {
		h.deleteAccountPage(w, r, http.StatusBadRequest, "You're the last admin. Make someone else an admin first.")
		return
	}

	if err != nil {
		h.fail(w, r, "delete account", err)
		return
	}

	h.setSessionCookie(w, "")
	r = r.WithContext(templates.WithPage(r.Context(), templates.Page{Path: r.URL.Path}))
	writeTemplStatus(w, r, http.StatusOK, templates.Deleted(date(due)), "deleted")
}
