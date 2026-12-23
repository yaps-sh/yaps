package web

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/yaps-sh/yaps/internal/account"
	"github.com/yaps-sh/yaps/internal/web/templates"
)

const sessionCookie = "yaps_session"

type sessionKey struct{}

func (h *Handler) Session(next http.Handler) http.Handler {
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			ctx, page := r.Context(), templates.Page{Path: r.URL.Path}
			if session := h.loadSession(w, r); session != nil {
				ctx = context.WithValue(ctx, sessionKey{}, session)
				if session.Account.DeletionDueAt == nil {
					page.Username = session.Account.Username
					page.Admin = session.Account.Admin
					page.ReadOnly = h.policies != nil && session.Account.TermsVersion != h.policies.Version
				}
			}

			next.ServeHTTP(w, r.WithContext(templates.WithPage(ctx, page)))
		},
	)
}

func (h *Handler) loadSession(w http.ResponseWriter, r *http.Request) *account.Session {
	if h.accountSvc == nil {
		return nil
	}

	cookie, err := r.Cookie(h.cookieName())
	if err != nil {
		return nil
	}

	session, renewed, err := h.accountSvc.Session(r.Context(), cookie.Value)
	switch {
	case errors.Is(err, account.ErrRejected):
		h.setSessionCookie(w, "")
		return nil
	case err != nil:
		slog.ErrorContext(r.Context(), "failed to load session", "err", err)
		return nil
	}

	if renewed {
		h.setSessionCookie(w, cookie.Value)
	}

	return session
}

func (h *Handler) secure() bool {
	return strings.HasPrefix(strings.ToLower(h.cfg.HTTP.BaseURL), "https://")
}

// cookieName uses __Host- over HTTPS, so a subdomain can't set the cookie.
func (h *Handler) cookieName() string {
	if h.secure() {
		return "__Host-" + sessionCookie
	}

	return sessionCookie
}

// setSessionCookie removes the cookie when token is empty.
func (h *Handler) setSessionCookie(w http.ResponseWriter, token string) {
	maxAge := int(account.SessionLifetime.Seconds())
	if token == "" {
		maxAge = -1
	}

	h.setCookie(w, h.cookieName(), token, maxAge)
}

// setCookie is the only place that sets cookies, so they all get the same
// protection.
func (h *Handler) setCookie(w http.ResponseWriter, name, value string, maxAge int) {
	http.SetCookie(
		w, &http.Cookie{
			Name:     name,
			Value:    value,
			Path:     "/",
			MaxAge:   maxAge,
			HttpOnly: true,
			Secure:   h.secure(),
			SameSite: http.SameSiteLaxMode,
		},
	)
}

// sessionOf returns nil for an account waiting to be deleted, because it can
// only be restored.
func sessionOf(r *http.Request) *account.Session {
	if s := anySessionOf(r); s != nil && s.Account.DeletionDueAt == nil {
		return s
	}

	return nil
}

func anySessionOf(r *http.Request) *account.Session {
	s, _ := r.Context().Value(sessionKey{}).(*account.Session)
	return s
}

func viewerID(r *http.Request) string {
	if s := sessionOf(r); s != nil {
		return s.Account.ID
	}

	return ""
}

func signedIn(next http.Handler) http.Handler {
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if sessionOf(r) == nil {
				redirectToAsk(w, r, "/login")
				return
			}

			next.ServeHTTP(w, r)
		},
	)
}

// confirmed asks for the passkey again before sensitive changes.
func confirmed(next http.Handler) http.Handler {
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if !sessionOf(r).Confirmed() {
				redirectToAsk(w, r, "/confirm")
				return
			}

			next.ServeHTTP(w, r)
		},
	)
}

func mayAddPasskey(next http.Handler) http.Handler {
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if !sessionOf(r).MayAddPasskey() {
				redirectToAsk(w, r, "/confirm")
				return
			}

			next.ServeHTTP(w, r)
		},
	)
}

// acceptedTerms keeps an account read-only until its owner accepts the terms.
func acceptedTerms(next http.Handler) http.Handler {
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if templates.ReadOnly(r.Context()) {
				http.Redirect(w, r, "/", http.StatusSeeOther)
				return
			}

			next.ServeHTTP(w, r)
		},
	)
}

func redirectToAsk(w http.ResponseWriter, r *http.Request, page string) {
	if strings.HasSuffix(r.URL.Path, "/options") {
		writeJSON(w, http.StatusForbidden, ErrorResponse{Error: "That took too long. Reload the page and try again."})
		return
	}

	target := r.URL.RequestURI()
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		target = "/settings"
		if strings.HasPrefix(r.URL.Path, "/admin") {
			target = "/admin"
		}
	}

	http.Redirect(w, r, page+"?next="+url.QueryEscape(target), http.StatusSeeOther)
}

// localPath prevents open redirects.
func localPath(next, fallback string) string {
	u, err := url.Parse(next)
	if err != nil || u.Scheme != "" || u.Host != "" || !strings.HasPrefix(next, "/") ||
		strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\\\r\n\t") {
		return fallback
	}

	return next
}

// sameSite blocks cross-site requests. Pasting without an account stays open to
// other sites.
func (h *Handler) sameSite(next http.Handler) http.Handler {
	protection := http.NewCrossOriginProtection()
	if u, err := url.Parse(h.cfg.HTTP.BaseURL); err == nil {
		if err := protection.AddTrustedOrigin(u.Scheme + "://" + u.Host); err != nil {
			slog.Warn("can't trust http.base_url for requests from this site", "err", err)
		}
	}

	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if err := protection.Check(r); err != nil {
				_, cookieErr := r.Cookie(h.cookieName())
				if r.URL.Path != "/api/v1/paste" || cookieErr == nil {
					http.Error(w, "This request came from another site, so it was refused.", http.StatusForbidden)
					return
				}
			}

			next.ServeHTTP(w, r)
		},
	)
}
