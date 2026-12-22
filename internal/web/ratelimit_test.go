package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/yaps-sh/yaps/internal/ratelimit"
)

func TestRateLimit(t *testing.T) {
	const header = "X-Real-IP"
	calls := 0
	h := middleware.ClientIPFromHeader(header)(
		RateLimit(ratelimit.New(1, time.Hour))(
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

func TestFormatWait(t *testing.T) {
	for d, want := range map[time.Duration]string{
		500 * time.Millisecond: "1 second",
		45 * time.Second:       "45 seconds",
		time.Minute:            "60 seconds",
		61 * time.Second:       "2 minutes",
		time.Hour:              "60 minutes",
		25 * time.Hour:         "25 hours",
	} {
		if got := formatWait(d); got != want {
			t.Errorf("formatWait(%v) = %q, want %q", d, got, want)
		}
	}
}
