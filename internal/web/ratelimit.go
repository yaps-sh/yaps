package web

import (
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/yaps-sh/yaps/internal/ratelimit"
)

// RateLimit refuses requests from clients that are over the limit with a 429.
func RateLimit(l *ratelimit.Limiter) func(http.Handler) http.Handler {
	var warnProxy sync.Once
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(
			func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Forwarded-For") != "" && !middleware.GetClientIPAddr(r.Context()).IsValid() {
					warnProxy.Do(func() {
						slog.Warn("request came through a proxy without a usable http.client_ip_header, so visitors behind it share one rate limit")
					})
				}

				ip := clientIP(r)
				ok, retry := l.Allow(ip)
				if ok {
					next.ServeHTTP(w, r)
					return
				}

				slog.DebugContext(r.Context(), "rate limit exceeded", "ip", ip)
				seconds := int64(math.Ceil(retry.Seconds()))
				w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
				writeJSON(
					w, http.StatusTooManyRequests, ErrorResponse{
						Error:      "too many pastes, try again in " + formatWait(retry),
						RetryAfter: seconds,
					},
				)
			},
		)
	}
}

// clientIP is the address from http.client_ip_header when that is configured
// and the proxy sent a valid one, and the connecting address otherwise.
func clientIP(r *http.Request) netip.Addr {
	if ip := middleware.GetClientIPAddr(r.Context()); ip.IsValid() {
		return ip
	}
	addr, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.IPv6Unspecified()
	}
	return addr.Addr()
}

func formatWait(d time.Duration) string {
	n, unit := int64(math.Ceil(d.Seconds())), "second"
	switch {
	case d > time.Hour:
		n, unit = int64(math.Ceil(d.Hours())), "hour"
	case d > time.Minute:
		n, unit = int64(math.Ceil(d.Minutes())), "minute"
	}
	if n == 1 {
		return fmt.Sprintf("1 %s", unit)
	}
	return fmt.Sprintf("%d %ss", n, unit)
}
