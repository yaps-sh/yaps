package web

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
)

func get(t *testing.T, client *http.Client, url string, header ...string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, string(body)
}

// Copies kept by browsers and proxies have to be checked before every use, or a
// removed paste stays readable.
func TestPasteOutputIsRevalidated(t *testing.T) {
	srv := newTestServer(t)
	_, paste, _ := postPaste(t, srv.URL, fields{"content": "hello"})

	for _, path := range []string{"/" + paste.ID + "?view=raw", "/" + paste.ID + "/og.png"} {
		res, _ := get(t, http.DefaultClient, srv.URL+path)
		if cc := res.Header.Get("Cache-Control"); res.StatusCode != http.StatusOK || cc != "no-cache" {
			t.Errorf("%s: status %d, Cache-Control %q, want 200 and no-cache", path, res.StatusCode, cc)
		}
		etag := res.Header.Get("ETag")
		if etag == "" {
			t.Errorf("%s: no ETag", path)
		}
		if res, _ := get(t, http.DefaultClient, srv.URL+path, "If-None-Match", etag); res.StatusCode != http.StatusNotModified {
			t.Errorf("%s with its ETag: status %d, want 304", path, res.StatusCode)
		}
	}

	for _, path := range []string{"/missing", "/missing?view=raw", "/missing/og.png"} {
		res, _ := get(t, http.DefaultClient, srv.URL+path)
		if cc := res.Header.Get("Cache-Control"); res.StatusCode != http.StatusNotFound || cc != "no-store" {
			t.Errorf("%s: status %d, Cache-Control %q, want 404 and no-store", path, res.StatusCode, cc)
		}
	}
}

func TestRequestLogHasNoIP(t *testing.T) {
	var out bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(previous)

	srv := newTestServer(t)
	get(t, http.DefaultClient, srv.URL+"/about", "X-Forwarded-For", "192.0.2.7", "Referer", "https://example.com/")
	srv.Close()

	if !strings.Contains(out.String(), "GET /about => HTTP 200") {
		t.Fatalf("the request isn't in the log:\n%s", out.String())
	}
	for _, ip := range []string{"127.0.0.1", "192.0.2.7", "[::1]"} {
		if strings.Contains(out.String(), ip) {
			t.Errorf("the log holds %s:\n%s", ip, out.String())
		}
	}
}
