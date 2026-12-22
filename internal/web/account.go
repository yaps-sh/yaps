package web

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/yaps-sh/yaps/internal/account"
	"github.com/yaps-sh/yaps/internal/config"
	"github.com/yaps-sh/yaps/internal/web/templates"
)

const (
	// Bigger than any answer from a browser, which is a few KB.
	maxFormSize = 64 * 1024

	passkeyRejected = "That passkey wasn't accepted. Try again."
)

// form reads a form post, and answers the request itself when that fails.
func form(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormSize)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return false
	}
	return true
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, what string, err error) {
	slog.ErrorContext(r.Context(), "failed to "+what, "err", err)
	http.Error(w, "internal server error", http.StatusInternalServerError)
}

// page renders a page about one person or one moment, which nothing may keep a
// copy of.
func page(w http.ResponseWriter, r *http.Request, status int, comp templ.Component, label string) {
	w.Header().Set("Cache-Control", "no-store")
	writeTemplStatus(w, r, status, comp, label)
}

// writeRequest answers with what the browser needs to ask for a passkey.
func (h *Handler) writeRequest(w http.ResponseWriter, r *http.Request, req *account.Request, err error) {
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case errors.Is(err, account.ErrBusy):
		writeJSON(w, http.StatusServiceUnavailable, ErrorResponse{Error: "Too many people are signing in right now. Try again in a minute."})
	case err != nil:
		slog.ErrorContext(r.Context(), "failed to start a passkey request", "err", err)
		writeJSON(w, http.StatusInternalServerError, ErrorResponse{Error: "Something went wrong. Try again."})
	default:
		writeJSON(w, http.StatusOK, req)
	}
}

func (h *Handler) signupsOpen() bool {
	return h.cfg.Accounts.Signups == config.SignupsOpen
}

func (h *Handler) SignUpPage(w http.ResponseWriter, r *http.Request) {
	if sessionOf(r) != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	page(w, r, http.StatusOK, templates.SignUp(""), "sign up")
}

func (h *Handler) SignUpOptions(w http.ResponseWriter, r *http.Request) {
	if !h.signupsOpen() {
		writeJSON(w, http.StatusForbidden, ErrorResponse{Error: "Sign-ups are closed."})
		return
	}
	req, err := h.accounts.BeginSignup(r.Context())
	h.writeRequest(w, r, req, err)
}

func (h *Handler) SignUp(w http.ResponseWriter, r *http.Request) {
	if !h.signupsOpen() {
		page(w, r, http.StatusForbidden, templates.SignUp(""), "sign up")
		return
	}
	if !form(w, r) {
		return
	}
	session, codes, err := h.accounts.FinishSignup(
		r.Context(), r.PostForm.Get("ceremony"), []byte(r.PostForm.Get("credential")), r.UserAgent(), h.termsInForce(),
	)
	if errors.Is(err, account.ErrRejected) {
		slog.InfoContext(r.Context(), "sign-up refused", "err", err)
		page(w, r, http.StatusBadRequest, templates.SignUp(passkeyRejected), "sign up")
		return
	}
	if err != nil {
		h.fail(w, r, "create account", err)
		return
	}
	h.setSessionCookie(w, session.Token)
	r = r.WithContext(templates.WithPage(r.Context(), templates.Page{Path: r.URL.Path, Username: session.Account.Username}))
	page(
		w, r, http.StatusOK,
		templates.RecoveryCodes("You're "+session.Account.Username, codes, "/signup/backup"), "recovery codes",
	)
}

// SecondPasskey is the last step of signing up.
func (h *Handler) SecondPasskey(w http.ResponseWriter, r *http.Request) {
	page(w, r, http.StatusOK, templates.AddPasskey(true, ""), "second passkey")
}

func (h *Handler) SignInPage(w http.ResponseWriter, r *http.Request) {
	next := localPath(r.URL.Query().Get("next"), "/")
	if sessionOf(r) != nil {
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	page(w, r, http.StatusOK, templates.SignIn(next, ""), "sign in")
}

func (h *Handler) SignInOptions(w http.ResponseWriter, r *http.Request) {
	req, err := h.accounts.BeginSignin()
	h.writeRequest(w, r, req, err)
}

func (h *Handler) SignIn(w http.ResponseWriter, r *http.Request) {
	if !form(w, r) {
		return
	}
	next := localPath(r.PostForm.Get("next"), "/")
	session, err := h.accounts.FinishSignin(
		r.Context(), r.PostForm.Get("ceremony"), []byte(r.PostForm.Get("credential")), r.UserAgent(),
	)
	if errors.Is(err, account.ErrRejected) {
		slog.InfoContext(r.Context(), "sign-in refused", "err", err)
		page(w, r, http.StatusUnauthorized, templates.SignIn(next, passkeyRejected), "sign in")
		return
	}
	if err != nil {
		h.fail(w, r, "sign in", err)
		return
	}
	h.welcome(w, r, session, next)
}

// welcome starts the session in the browser. Someone whose account waits to be
// deleted is only asked whether to restore it.
func (h *Handler) welcome(w http.ResponseWriter, r *http.Request, session *account.Session, next string) {
	h.endCurrentSession(r)
	h.setSessionCookie(w, session.Token)
	if session.Account.DeletionDueAt != nil {
		next = "/restore"
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (h *Handler) endCurrentSession(r *http.Request) {
	old := anySessionOf(r)
	if old == nil {
		return
	}
	if err := h.accounts.EndSession(r.Context(), old.Account.ID, old.ID); err != nil {
		slog.WarnContext(r.Context(), "failed to end session", "err", err)
	}
}

func (h *Handler) SignOut(w http.ResponseWriter, r *http.Request) {
	pending := anySessionOf(r)
	h.endCurrentSession(r)
	h.setSessionCookie(w, "")
	if pending != nil && pending.Account.DeletionDueAt != nil {
		r = r.WithContext(templates.WithPage(r.Context(), templates.Page{Path: r.URL.Path}))
		page(w, r, http.StatusOK, templates.Deleted(date(*pending.Account.DeletionDueAt)), "deleted")
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (h *Handler) RecoverPage(w http.ResponseWriter, r *http.Request) {
	page(w, r, http.StatusOK, templates.Recover("", ""), "recover")
}

func (h *Handler) Recover(w http.ResponseWriter, r *http.Request) {
	if !form(w, r) {
		return
	}
	username := r.PostForm.Get("username")
	session, err := h.accounts.Recover(r.Context(), username, r.PostForm.Get("code"), r.UserAgent())
	if errors.Is(err, account.ErrRejected) {
		page(
			w, r, http.StatusUnauthorized,
			templates.Recover(username, "That username and code don't match, or the code was already used."), "recover",
		)
		return
	}
	if err != nil {
		h.fail(w, r, "recover account", err)
		return
	}
	h.welcome(w, r, session, "/recover/passkey")
}

func (h *Handler) RecoverPasskeyPage(w http.ResponseWriter, r *http.Request) {
	h.recoverPasskeyPage(w, r, http.StatusOK, "")
}

func (h *Handler) recoverPasskeyPage(w http.ResponseWriter, r *http.Request, status int, message string) {
	left, err := h.accounts.RecoveryCodesLeft(r.Context(), viewerID(r))
	if err != nil {
		h.fail(w, r, "count recovery codes", err)
		return
	}
	page(w, r, status, templates.RecoverPasskey(left, message), "recover passkey")
}

func (h *Handler) RecoverPasskey(w http.ResponseWriter, r *http.Request) {
	if !form(w, r) {
		return
	}
	err := h.addPasskey(r, r.PostForm.Get("remove_old") != "")
	switch {
	case errors.Is(err, account.ErrRejected):
		h.recoverPasskeyPage(w, r, http.StatusBadRequest, passkeyRejected)
	case err != nil:
		h.fail(w, r, "add passkey", err)
	default:
		http.Redirect(w, r, "/", http.StatusSeeOther)
	}
}

func (h *Handler) addPasskey(r *http.Request, removeOthers bool) error {
	return h.accounts.FinishAddPasskey(
		r.Context(), sessionOf(r), r.PostForm.Get("ceremony"), []byte(r.PostForm.Get("credential")), removeOthers,
	)
}

func (h *Handler) ConfirmPage(w http.ResponseWriter, r *http.Request) {
	page(w, r, http.StatusOK, templates.Confirm(localPath(r.URL.Query().Get("next"), "/settings"), ""), "confirm")
}

func (h *Handler) ConfirmOptions(w http.ResponseWriter, r *http.Request) {
	req, err := h.accounts.BeginConfirm(r.Context(), sessionOf(r).Account)
	h.writeRequest(w, r, req, err)
}

func (h *Handler) Confirm(w http.ResponseWriter, r *http.Request) {
	if !form(w, r) {
		return
	}
	next := localPath(r.PostForm.Get("next"), "/settings")
	err := h.accounts.FinishConfirm(
		r.Context(), sessionOf(r), r.PostForm.Get("ceremony"), []byte(r.PostForm.Get("credential")),
	)
	switch {
	case errors.Is(err, account.ErrRejected):
		slog.InfoContext(r.Context(), "confirmation refused", "err", err)
		page(w, r, http.StatusUnauthorized, templates.Confirm(next, passkeyRejected), "confirm")
	case err != nil:
		h.fail(w, r, "confirm passkey", err)
	default:
		http.Redirect(w, r, next, http.StatusSeeOther)
	}
}

func (h *Handler) RestorePage(w http.ResponseWriter, r *http.Request) {
	s := anySessionOf(r)
	if s == nil || s.Account.DeletionDueAt == nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	page(w, r, http.StatusOK, templates.Restore(s.Account.Username, date(*s.Account.DeletionDueAt)), "restore")
}

func (h *Handler) Restore(w http.ResponseWriter, r *http.Request) {
	s := anySessionOf(r)
	if s == nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err := h.accounts.Restore(r.Context(), s.Account.ID); err != nil {
		h.fail(w, r, "restore account", err)
		return
	}
	http.Redirect(w, r, "/pastes", http.StatusSeeOther)
}

func date(t time.Time) string {
	return t.UTC().Format("Jan 2, 2006")
}

// NotFound answers for everything that isn't there. Pages a browser shows get a
// proper page, and everything else gets plain text.
func (h *Handler) NotFound(w http.ResponseWriter, r *http.Request) {
	h.notFound(w, r, false)
}

func (h *Handler) notFound(w http.ResponseWriter, r *http.Request, paste bool) {
	w.Header().Set("Cache-Control", "no-store")
	path := r.URL.Path
	if r.URL.Query().Get("view") == "raw" || strings.HasSuffix(path, "/og.png") || strings.HasPrefix(path, "/api/") ||
		strings.HasPrefix(path, "/static/") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	writeTemplStatus(w, r, http.StatusNotFound, templates.NotFound(paste, url.QueryEscape(path)), "not found")
}
