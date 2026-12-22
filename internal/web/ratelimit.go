package web

import (
	"log/slog"
	"math"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/httprate"
)

// RateLimit allows each client maxRequests per window and refuses the rest with
// a 429. Counts are kept in memory, so they reset when the process restarts.
func RateLimit(maxRequests int, window time.Duration) func(http.Handler) http.Handler {
	var warnProxy sync.Once
	key := func(r *http.Request) (string, error) {
		if r.Header.Get("X-Forwarded-For") != "" && !middleware.GetClientIPAddr(r.Context()).IsValid() {
			warnProxy.Do(func() {
				slog.Warn("request came through a proxy without a usable http.client_ip_header, so visitors behind it share one rate limit")
			})
		}
		// Groups IPv6 addresses by /64, so switching addresses doesn't dodge the limit.
		return httprate.CanonicalizeIP(clientIP(r).String()), nil
	}

	return httprate.LimitBy(
		maxRequests, window, key,
		httprate.WithLimitHandler(
			func(w http.ResponseWriter, r *http.Request) {
				slog.DebugContext(r.Context(), "rate limit exceeded", "path", r.URL.Path)
				writeJSON(
					w, http.StatusTooManyRequests, ErrorResponse{
						Error: "too many pastes, try again later",
						// The same upper bound httprate sends as Retry-After.
						RetryAfter: int64(math.Ceil(window.Seconds())),
					},
				)
			},
		),
	)
}

// clientIP is the address from http.client_ip_header when that is configured
// and the proxy sent a valid one, and the connecting address otherwise.
func clientIP(r *http.Request) netip.Addr {
	if ip := middleware.GetClientIPAddr(r.Context()); ip.IsValid() {
		return ip.WithZone("")
	}
	addr, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.IPv6Unspecified()
	}
	return addr.Addr().WithZone("")
}
