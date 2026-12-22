package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5/middleware"
)

func TestRateLimit(t *testing.T) {
	const header = "X-Real-IP"
	calls := 0
	h := middleware.ClientIPFromHeader(header)(
		RateLimit(1, time.Hour, "slow down")(
			http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }),
		),
	)
	post := func(ip string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/paste", nil)
		if ip != "" {
			r.Header.Set(header, ip)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	if w := post("192.0.2.10"); w.Code != http.StatusOK {
		t.Fatalf("first request: status %d", w.Code)
	}

	w := post("192.0.2.10")
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("second request: status %d, want 429", w.Code)
	}
	var body ErrorResponse
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.RetryAfter != 3600 || w.Header().Get("Retry-After") != "3600" {
		t.Errorf("retry_after = %d, Retry-After = %q, want 3600", body.RetryAfter, w.Header().Get("Retry-After"))
	}
	if body.Error == "" {
		t.Error("the editor shows the error, so it must not be empty")
	}

	if w := post("192.0.2.11"); w.Code != http.StatusOK {
		t.Errorf("another client behind the proxy: status %d", w.Code)
	}
	// Without the header the connecting address is used.
	if w := post(""); w.Code != http.StatusOK {
		t.Errorf("no proxy header: status %d", w.Code)
	}
	if w := post("not an ip"); w.Code != http.StatusTooManyRequests {
		t.Errorf("a bad header should fall back to the connecting address, got status %d", w.Code)
	}
	if calls != 3 {
		t.Errorf("handler ran %d times, want 3", calls)
	}
}

func TestRateLimitGroupsAddresses(t *testing.T) {
	tests := []struct {
		name, first, second string
		shared              bool
	}{
		{"same IPv6 /64", "[2001:db8::1]:1", "[2001:db8::ffff:2]:1", true},
		{"different IPv6 /64", "[2001:db8::1]:1", "[2001:db8:0:1::1]:1", false},
		{"IPv4 mapped to IPv6", "192.0.2.1:1", "[::ffff:192.0.2.1]:1", true},
		{"IPv6 zone", "[fe80::1%eth0]:1", "[fe80::1%eth1]:1", true},
		{"same IPv4, other port", "192.0.2.1:1", "192.0.2.1:2", true},
		{"neighbouring IPv4", "192.0.2.1:1", "192.0.2.2:1", false},
	}
	for _, tt := range tests {
		h := RateLimit(1, time.Hour, "slow down")(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		var w *httptest.ResponseRecorder
		for _, addr := range []string{tt.first, tt.second} {
			r := httptest.NewRequest(http.MethodPost, "/api/v1/paste", nil)
			r.RemoteAddr = addr
			w = httptest.NewRecorder()
			h.ServeHTTP(w, r)
		}
		if limited := w.Code == http.StatusTooManyRequests; limited != tt.shared {
			t.Errorf("%s: shared limit = %v, want %v", tt.name, limited, tt.shared)
		}
	}
}
