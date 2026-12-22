package web

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/httplog/v3"
	"github.com/yaps-sh/yaps/internal/config"
)

// logSchema decides what the request log holds next to the method, path, status
// and duration in its message. Fields that aren't listed are left out, and the
// visitor's IP address is one of them on purpose.
var logSchema = &httplog.Schema{
	ErrorMessage:    "error",
	ErrorStackTrace: "stack",
}

// Router returns every route of the site.
func (h *Handler) Router(changelog string, ping func(context.Context) error) http.Handler {
	r := chi.NewRouter()
	r.Use(SecurityHeaders)
	r.Use(middleware.Recoverer)
	r.Use(Health(ping))

	if header := h.cfg.HTTP.ClientIPHeader; header != nil && *header != "" {
		r.Use(middleware.ClientIPFromHeader(*header))
	}

	r.Use(httplog.RequestLogger(slog.Default(), &httplog.Options{Schema: logSchema, RecoverPanics: true}))
	r.Use(middleware.CleanPath)
	r.Use(middleware.StripSlashes)

	compressor := middleware.NewCompressor(
		5, "text/html", "text/plain", "text/css", "text/javascript", "application/json",
	)
	compressor.SetEncoder(
		"br", func(w io.Writer, level int) io.Writer {
			return brotli.NewWriterLevel(w, level)
		},
	)
	r.Use(compressor.Handler)
	r.Use(h.SiteContext)

	r.Get("/static/code.css", h.HighlightCSS)
	r.Get("/static/app.css", StaticFile("app.css", "text/css; charset=utf-8"))
	r.Get("/static/simplewebauthn.min.js", StaticFile("simplewebauthn.min.js", "text/javascript; charset=utf-8"))
	r.Get("/static/passkey.js", StaticFile("passkey.js", "text/javascript; charset=utf-8"))
	r.Handle("/static/fonts/*", StaticFonts())
	r.Get("/robots.txt", h.RobotsTXT)

	r.Group(
		func(r chi.Router) {
			r.Use(h.sameSite, h.Session)
			r.NotFound(h.NotFound)
			h.pageRoutes(r, changelog)
			if h.accounts != nil {
				h.accountRoutes(r)
			}
			if h.policies != nil {
				h.policyRoutes(r)
			}
		},
	)

	return r
}

func (h *Handler) pageRoutes(r chi.Router, changelog string) {
	r.Get("/", h.Index)
	r.Get("/about", h.About)
	r.Get("/changelog", Changelog(changelog, h.cfg.HTTP.BaseURL))

	createLimit := rateLimit(h.cfg.HTTP.RateLimits.Create, "too many pastes, try again later")
	r.Route(
		"/api/v1", func(r chi.Router) {
			r.With(createLimit).Post("/paste", h.CreatePaste)
			r.Get("/version", h.Version)
		},
	)

	r.Get("/{id:[a-zA-Z0-9]+}/og.png", h.OGImage)
	r.Get("/{id:[a-zA-Z0-9]+}", h.GetPaste)
	r.Get("/{id:[a-zA-Z0-9]+}.{ext}", h.GetPaste)
	r.Post("/{id:[a-zA-Z0-9]+}", h.ConsumePaste)
	r.Post("/{id:[a-zA-Z0-9]+}.{ext}", h.ConsumePaste)
}

func (h *Handler) accountRoutes(r chi.Router) {
	limits := h.cfg.HTTP.RateLimits
	signupLimit := rateLimit(limits.Signup, "Too many accounts were created from your network. Try again later.")
	// One limit for everything that checks who someone is, so trying recovery
	// codes and passkeys counts together.
	signinLimit := rateLimit(limits.Signin, "Too many attempts. Try again in a few minutes.")

	r.Get("/signup", h.SignUpPage)
	r.With(signinLimit).Post("/signup/options", h.SignUpOptions)
	r.With(signupLimit).Post("/signup", h.SignUp)
	r.Get("/login", h.SignInPage)
	r.With(signinLimit).Post("/login/options", h.SignInOptions)
	r.With(signinLimit).Post("/login", h.SignIn)
	r.Post("/logout", h.SignOut)
	r.Get("/recover", h.RecoverPage)
	r.With(signinLimit).Post("/recover", h.Recover)
	r.Get("/restore", h.RestorePage)
	r.Post("/restore", h.Restore)
	r.Get("/u/{name}", h.Profile)

	r.Group(
		func(r chi.Router) {
			r.Use(signedIn)

			r.Get("/pastes", h.OwnPastes)
			r.Get("/pastes/shared", h.SharedPastes)
			r.Post("/{id:[a-zA-Z0-9]+}/delete", h.DeletePaste)

			r.Get("/confirm", h.ConfirmPage)
			r.With(signinLimit).Post("/confirm/options", h.ConfirmOptions)
			r.With(signinLimit).Post("/confirm", h.Confirm)

			r.Get("/settings", h.Settings)
			r.Post("/settings/sessions/{session:[0-9]+}/end", h.EndSession)
			r.Post("/settings/sessions/end-others", h.EndOtherSessions)
			r.Get("/signup/backup", h.SecondPasskey)
		},
	)

	r.Group(
		func(r chi.Router) {
			r.Use(signedIn, acceptedTerms)

			r.Post("/{id:[a-zA-Z0-9]+}/details", h.EditPaste)
			r.Post("/{id:[a-zA-Z0-9]+}/visibility", h.SetVisibility)
			r.Post("/{id:[a-zA-Z0-9]+}/people", h.SharePaste)
			r.Post("/{id:[a-zA-Z0-9]+}/people/remove", h.UnsharePaste)
		},
	)

	r.Group(
		func(r chi.Router) {
			r.Use(signedIn, mayAddPasskey)

			r.Get("/recover/passkey", h.RecoverPasskeyPage)
			r.Post("/recover/passkey", h.RecoverPasskey)
			r.Get("/settings/passkeys/new", h.NewPasskeyPage)
			r.Post("/settings/passkeys/options", h.NewPasskeyOptions)
			r.Post("/settings/passkeys", h.NewPasskey)
		},
	)

	r.Group(
		func(r chi.Router) {
			r.Use(signedIn, confirmed)

			r.Get("/settings/passkeys/{passkey}/remove", h.RemovePasskeyPage)
			r.Post("/settings/passkeys/{passkey}/remove", h.RemovePasskey)
			r.Get("/settings/recovery-codes", h.RecoveryCodesPage)
			r.Post("/settings/recovery-codes", h.NewRecoveryCodes)
			r.Get("/settings/delete", h.DeleteAccountPage)
			r.Post("/settings/delete", h.DeleteAccount)
		},
	)
}

func (h *Handler) policyRoutes(r chi.Router) {
	r.Get("/terms", h.Terms)
	r.Get("/terms/{version}", h.Terms)
	r.Get("/privacy", h.Privacy)
	r.Get("/privacy/{version}", h.Privacy)
	if h.accounts != nil {
		r.With(signedIn).Post("/terms/accept", h.AcceptTerms)
	}
}

func rateLimit(limit config.RateLimitConfig, message string) func(http.Handler) http.Handler {
	return RateLimit(limit.MaxRequests, time.Duration(limit.Window), message)
}
