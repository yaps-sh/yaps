package web

import (
	"log/slog"
	"math"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/httprate"
	"github.com/yaps-sh/yaps/internal/web/templates"
)

// RateLimit allows each client maxRequests per window and refuses the rest with
// a 429. Counts are kept in memory, so they reset when the process restarts.
func RateLimit(maxRequests int, window time.Duration, message string) func(http.Handler) http.Handler {
	if maxRequests <= 0 {
		return func(next http.Handler) http.Handler {
			return next
		}
	}

	return limitBy(maxRequests, window, message, addressKey())
}

// reporterLimit counts per account for people who are signed in, so changing
// networks doesn't help.
func reporterLimit(maxRequests int, window time.Duration, message string) func(http.Handler) http.Handler {
	if maxRequests <= 0 {
		return func(next http.Handler) http.Handler {
			return next
		}
	}

	address := addressKey()
	return limitBy(
		maxRequests, window, message, func(r *http.Request) (string, error) {
			if id := viewerID(r); id != "" {
				return "account:" + id, nil
			}

			return address(r)
		},
	)
}

func addressKey() httprate.KeyFunc {
	var warnProxy sync.Once
	return func(r *http.Request) (string, error) {
		if r.Header.Get("X-Forwarded-For") != "" && !middleware.GetClientIPAddr(r.Context()).IsValid() {
			warnProxy.Do(func() {
				slog.Warn("request came through a proxy without a usable http.client_ip_header, so visitors behind it share one rate limit")
			})
		}
		// Groups IPv6 addresses by /64, so switching addresses doesn't dodge the limit.
		return httprate.CanonicalizeIP(clientIP(r).String()), nil
	}
}

func limitBy(maxRequests int, window time.Duration, message string, key httprate.KeyFunc) func(http.Handler) http.Handler {
	return httprate.LimitBy(
		maxRequests, window, key,
		httprate.WithLimitHandler(
			func(w http.ResponseWriter, r *http.Request) {
				slog.DebugContext(r.Context(), "rate limit exceeded", "path", r.URL.Path)
				if !strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasSuffix(r.URL.Path, "/options") {
					writeTemplStatus(w, r, http.StatusTooManyRequests, templates.Message("Too many attempts", message), "rate limit")
					return
				}

				writeJSON(
					w, http.StatusTooManyRequests, ErrorResponse{
						Error: message,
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
