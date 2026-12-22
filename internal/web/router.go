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
	r.Get("/static/app.css", AppCSS)
	r.Handle("/static/fonts/*", StaticFonts())
	r.Get("/robots.txt", h.RobotsTXT)

	r.Get("/", h.Index)
	r.Get("/about", h.About)
	r.Get("/changelog", Changelog(changelog, h.cfg.HTTP.BaseURL))

	createLimit := func(next http.Handler) http.Handler { return next }
	if limit := h.cfg.HTTP.RateLimits.Create; limit.MaxRequests > 0 {
		createLimit = RateLimit(limit.MaxRequests, time.Duration(limit.Window))
	}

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

	return r
}
