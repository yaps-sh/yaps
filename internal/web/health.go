package web

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"time"
)

const (
	healthPath    = "/healthz"
	healthTimeout = 3 * time.Second
)

// Health answers GET /healthz: 200 when check passes, 503 when it doesn't. It
// is a middleware so it can run before the request logger, which would
// otherwise log every probe.
func Health(check func(context.Context) error) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(
			func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != healthPath || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
					next.ServeHTTP(w, r)
					return
				}

				ctx, cancel := context.WithTimeout(r.Context(), healthTimeout)
				defer cancel()

				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				w.Header().Set("Cache-Control", "no-store")
				if err := check(ctx); err != nil {
					slog.ErrorContext(ctx, "health check failed", "err", err)
					w.WriteHeader(http.StatusServiceUnavailable)
					_, _ = w.Write([]byte("unavailable\n"))
					return
				}
				_, _ = w.Write([]byte("ok\n"))
			},
		)
	}
}

// CheckHealth asks the instance listening on listenAddr whether it is healthy.
func CheckHealth(ctx context.Context, listenAddr string) error {
	host, port, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return err
	}
	if ip, err := netip.ParseAddr(host); host == "" || (err == nil && ip.IsUnspecified()) {
		host = "localhost"
	}

	ctx, cancel := context.WithTimeout(ctx, healthTimeout+time.Second)
	defer cancel()
	target := url.URL{
		Scheme: "http",
		Host:   net.JoinHostPort(host, port),
		Path:   healthPath,
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return err
	}

	// Its own transport, so HTTP_PROXY never applies to this local request.
	client := &http.Client{Transport: &http.Transport{}}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("unhealthy: status %d", res.StatusCode)
	}
	return nil
}
