package web

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealth(t *testing.T) {
	var dbErr error
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	srv := httptest.NewServer(Health(func(context.Context) error { return dbErr })(next))
	defer srv.Close()

	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	for _, addr := range []string{":" + port, "0.0.0.0:" + port, "127.0.0.1:" + port} {
		if err := CheckHealth(context.Background(), addr); err != nil {
			t.Errorf("CheckHealth(%q) = %v, want healthy", addr, err)
		}
	}

	dbErr = errors.New("database is gone")
	if err := CheckHealth(context.Background(), ":"+port); err == nil {
		t.Error("a failing database should be unhealthy")
	}

	res, err := http.Get(srv.URL + "/about")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusTeapot {
		t.Errorf("other paths should reach the app, got status %d", res.StatusCode)
	}

	srv.Close()
	if err := CheckHealth(context.Background(), ":"+port); err == nil {
		t.Error("a stopped server should be unhealthy")
	}
}

// A zone's "%" has to be escaped in the URL. Nothing listens there, so reaching
// the dial is enough.
func TestCheckHealthAcceptsIPv6Zone(t *testing.T) {
	err := CheckHealth(context.Background(), "[fe80::1%eth0]:1")
	var opErr *net.OpError
	if !errors.As(err, &opErr) || opErr.Op != "dial" {
		t.Errorf("CheckHealth = %v, want a dial error", err)
	}
}
