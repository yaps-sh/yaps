package web

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/yaps-sh/yaps/internal/account"
	"github.com/yaps-sh/yaps/internal/config"
	"github.com/yaps-sh/yaps/internal/web/templates"
)

const (
	maxFormSize = 64 * 1024

	passkeyRejected = "That passkey wasn't accepted. Try again."
)

func parseForm(next http.Handler) http.Handler {
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				if err := r.ParseForm(); err != nil {
					http.Error(w, "invalid form", http.StatusBadRequest)
					return
				}
			}

			next.ServeHTTP(w, r)
		},
	)
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, what string, err error) {
	slog.ErrorContext(r.Context(), "failed to "+what, "err", err)
	http.Error(w, "internal server error", http.StatusInternalServerError)
}

func (h *Handler) writeRequest(w http.ResponseWriter, r *http.Request, req *account.Request, err error) {
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to start a passkey request", "err", err)
		writeJSON(w, http.StatusInternalServerError, ErrorResponse{Error: "Something went wrong. Try again."})
		return
	}

	writeJSON(w, http.StatusOK, req)
}

func (h *Handler) signupsOpen() bool {
	return h.cfg.Accounts.Signups == config.SignupsOpen
}

func (h *Handler) SignUpPage(w http.ResponseWriter, r *http.Request) {
	if sessionOf(r) != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	writeTemplStatus(w, r, http.StatusOK, templates.SignUp(""), "sign up")
}

func (h *Handler) SignUpOptions(w http.ResponseWriter, r *http.Request) {
	if !h.signupsOpen() {
		writeJSON(w, http.StatusForbidden, ErrorResponse{Error: "Sign-ups are closed."})
		return
	}

	req, err := h.accountSvc.BeginSignup(r.Context())
	h.writeRequest(w, r, req, err)
}

func (h *Handler) SignUp(w http.ResponseWriter, r *http.Request) {
	if !h.signupsOpen() {
		writeTemplStatus(w, r, http.StatusForbidden, templates.SignUp(""), "sign up")
		return
	}

	h.finishSignup(w, r, "", func(status int, message string) {
		writeTemplStatus(w, r, status, templates.SignUp(message), "sign up")
	})
}

// finishSignup takes the token of an invite or admin link, or an empty one.
func (h *Handler) finishSignup(w http.ResponseWriter, r *http.Request, link string, retry func(status int, message string)) {
	session, codes, err := h.accountSvc.FinishSignup(
		r.Context(), r.PostForm.Get("challenge"), []byte(r.PostForm.Get("credential")), r.UserAgent(), h.termsVersion(), link,
	)
	if errors.Is(err, account.ErrRejected) {
		slog.InfoContext(r.Context(), "sign-up refused", "err", err)
		retry(http.StatusBadRequest, passkeyRejected)
		return
	}

	if err != nil {
		h.fail(w, r, "create account", err)
		return
	}

	h.setSessionCookie(w, session.Token)
	r = r.WithContext(templates.WithPage(r.Context(), templates.Page{
		Path:     r.URL.Path,
		Username: session.Account.Username,
	}))

	writeTemplStatus(
		w, r, http.StatusOK,
		templates.RecoveryCodes("You're "+session.Account.Username, codes, "/settings/passkeys/new"), "recovery codes",
	)
}

func (h *Handler) SignInPage(w http.ResponseWriter, r *http.Request) {
	next := localPath(r.URL.Query().Get("next"), "/")
	if sessionOf(r) != nil {
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}

	writeTemplStatus(w, r, http.StatusOK, templates.SignIn(next, ""), "sign in")
}

func (h *Handler) SignInOptions(w http.ResponseWriter, r *http.Request) {
	req, err := h.accountSvc.BeginSignin()
	h.writeRequest(w, r, req, err)
}

func (h *Handler) SignIn(w http.ResponseWriter, r *http.Request) {
	next := localPath(r.PostForm.Get("next"), "/")
	session, err := h.accountSvc.FinishSignin(
		r.Context(), r.PostForm.Get("challenge"), []byte(r.PostForm.Get("credential")), r.UserAgent(),
	)
	if errors.Is(err, account.ErrRejected) {
		slog.InfoContext(r.Context(), "sign-in refused", "err", err)
		writeTemplStatus(w, r, http.StatusUnauthorized, templates.SignIn(next, passkeyRejected), "sign in")
		return
	}

	if errors.Is(err, account.ErrBlocked) {
		writeTemplStatus(w, r, http.StatusForbidden, templates.SignIn(next, blockedMessage), "sign in")
		return
	}

	if err != nil {
		h.fail(w, r, "sign in", err)
		return
	}

	h.welcome(w, r, session, next)
}

// welcome sends someone whose account waits to be deleted to restore it.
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

	if err := h.accountSvc.EndSession(r.Context(), old.Account.ID, old.ID); err != nil {
		slog.WarnContext(r.Context(), "failed to end session", "err", err)
	}
}

func (h *Handler) SignOut(w http.ResponseWriter, r *http.Request) {
	h.endCurrentSession(r)
	h.setSessionCookie(w, "")
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (h *Handler) RecoverPage(w http.ResponseWriter, r *http.Request) {
	writeTemplStatus(w, r, http.StatusOK, templates.Recover("", ""), "recover")
}

func (h *Handler) Recover(w http.ResponseWriter, r *http.Request) {
	username := r.PostForm.Get("username")
	session, err := h.accountSvc.Recover(r.Context(), username, r.PostForm.Get("code"), r.UserAgent())
	if errors.Is(err, account.ErrRejected) {
		writeTemplStatus(
			w, r, http.StatusUnauthorized,
			templates.Recover(username, "That username and code don't match, or the code was already used."), "recover",
		)

		return
	}

	if errors.Is(err, account.ErrBlocked) {
		writeTemplStatus(w, r, http.StatusForbidden, templates.Recover(username, blockedMessage), "recover")
		return
	}

	if err != nil {
		h.fail(w, r, "recover account", err)
		return
	}

	h.welcome(w, r, session, "/settings/passkeys/new")
}

func (h *Handler) ConfirmPage(w http.ResponseWriter, r *http.Request) {
	writeTemplStatus(w, r, http.StatusOK, templates.Confirm(localPath(r.URL.Query().Get("next"), "/settings"), ""), "confirm")
}

func (h *Handler) ConfirmOptions(w http.ResponseWriter, r *http.Request) {
	req, err := h.accountSvc.BeginConfirm(r.Context(), sessionOf(r).Account)
	h.writeRequest(w, r, req, err)
}

func (h *Handler) Confirm(w http.ResponseWriter, r *http.Request) {
	next := localPath(r.PostForm.Get("next"), "/settings")
	err := h.accountSvc.FinishConfirm(
		r.Context(), sessionOf(r), r.PostForm.Get("challenge"), []byte(r.PostForm.Get("credential")),
	)

	switch {
	case errors.Is(err, account.ErrRejected):
		slog.InfoContext(r.Context(), "confirmation refused", "err", err)
		writeTemplStatus(w, r, http.StatusUnauthorized, templates.Confirm(next, passkeyRejected), "confirm")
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

	writeTemplStatus(w, r, http.StatusOK, templates.Restore(s.Account.Username, *s.Account.DeletionDueAt), "restore")
}

func (h *Handler) Restore(w http.ResponseWriter, r *http.Request) {
	s := anySessionOf(r)
	if s == nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	if err := h.accountSvc.Restore(r.Context(), s.Account.ID); err != nil {
		h.fail(w, r, "restore account", err)
		return
	}

	http.Redirect(w, r, "/pastes", http.StatusSeeOther)
}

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

	pasteURL := ""
	if paste {
		pasteURL = h.cfg.HTTP.BaseURL + "/" + chi.URLParam(r, "id")
	}

	writeTemplStatus(w, r, http.StatusNotFound, templates.NotFound(pasteURL, url.QueryEscape(path)), "not found")
}
