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

// Session finds out who is making the request, for sessionOf and viewerID.
func (h *Handler) Session(next http.Handler) http.Handler {
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			ctx, page := r.Context(), templates.Page{Path: r.URL.Path}
			if session := h.loadSession(w, r); session != nil {
				ctx = context.WithValue(ctx, sessionKey{}, session)
				if session.Account.DeletionDueAt == nil {
					page.Username = session.Account.Username
					page.ReadOnly = h.mustAcceptTerms(ctx, session.Account.ID)
				}
			}
			next.ServeHTTP(w, r.WithContext(templates.WithPage(ctx, page)))
		},
	)
}

func (h *Handler) loadSession(w http.ResponseWriter, r *http.Request) *account.Session {
	if h.accounts == nil {
		return nil
	}
	cookie, err := r.Cookie(h.cookieName())
	if err != nil {
		return nil
	}
	session, renewed, err := h.accounts.Session(r.Context(), cookie.Value)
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

// cookieName has a prefix over HTTPS that makes browsers refuse the cookie from
// anywhere but this exact host, so a subdomain can't sign someone in.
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
	http.SetCookie(
		w, &http.Cookie{
			Name:     h.cookieName(),
			Value:    token,
			Path:     "/",
			MaxAge:   maxAge,
			HttpOnly: true,
			Secure:   h.secure(),
			SameSite: http.SameSiteLaxMode,
		},
	)
}

// sessionOf returns the session of whoever is signed in, or nil. An account that
// waits to be deleted doesn't count as signed in, it can only be restored.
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

// viewerID is the account ID of whoever is signed in, or empty.
func viewerID(r *http.Request) string {
	if s := sessionOf(r); s != nil {
		return s.Account.ID
	}
	return ""
}

// signedIn only lets people with an account through, and sends the rest to sign
// in. Pages behind it are about one person, so nothing may keep a copy.
func signedIn(next http.Handler) http.Handler {
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			if sessionOf(r) == nil {
				redirectToAsk(w, r, "/login")
				return
			}
			next.ServeHTTP(w, r)
		},
	)
}

// confirmed asks for the passkey again before something that could lock the
// person out, unless they used it a moment ago.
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

// mayAddPasskey is confirmed for adding a passkey.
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

// acceptedTerms keeps an account read-only until the person accepts the terms
// in force. The start page asks for that.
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

// redirectToAsk sends the person to page and back here afterwards.
func redirectToAsk(w http.ResponseWriter, r *http.Request, page string) {
	if strings.HasSuffix(r.URL.Path, "/options") {
		writeJSON(w, http.StatusForbidden, ErrorResponse{Error: "That took too long. Reload the page and try again."})
		return
	}
	target := r.URL.RequestURI()
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		// Can't be repeated from a link.
		target = "/settings"
	}
	http.Redirect(w, r, page+"?next="+url.QueryEscape(target), http.StatusSeeOther)
}

// localPath returns next if it is a path on this site, and fallback otherwise,
// so a link to YAPS can't be used to send someone elsewhere.
func localPath(next, fallback string) string {
	u, err := url.Parse(next)
	if err != nil || u.Scheme != "" || u.Host != "" || !strings.HasPrefix(next, "/") ||
		strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\\\r\n\t") {
		return fallback
	}
	return next
}

// sameSite refuses requests that another site's page makes with a visitor's
// browser. Creating a paste without being signed in stays open to other sites,
// because it uses nothing that belongs to the visitor.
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
