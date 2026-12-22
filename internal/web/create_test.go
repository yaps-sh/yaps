package web

import (
	"encoding/json"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"
)

func postPaste(t *testing.T, url string, body any) (int, CreatePasteResponse, ErrorResponse) {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.Post(url+"/api/v1/paste", "application/json", strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()

	var ok CreatePasteResponse
	var bad ErrorResponse
	if res.StatusCode == http.StatusCreated {
		err = json.NewDecoder(res.Body).Decode(&ok)
	} else {
		err = json.NewDecoder(res.Body).Decode(&bad)
	}
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, ok, bad
}

type fields map[string]any

func TestCreateSizeLimitCountsContent(t *testing.T) {
	srv := newTestServer(t)
	const limit = 512_000 // the default max_size

	for name, char := range map[string]string{
		"letters": "a", "newlines": "\n", "quotes": `"`, "control characters": "\x01",
	} {
		if code, out, _ := postPaste(t, srv.URL, fields{"content": strings.Repeat(char, limit)}); code != http.StatusCreated {
			t.Errorf("%s at the limit: status %d, want 201", name, code)
		} else if out.SizeBytes != limit {
			t.Errorf("%s: size_bytes = %d, want %d", name, out.SizeBytes, limit)
		}

		code, _, bad := postPaste(t, srv.URL, fields{"content": strings.Repeat(char, limit+1)})
		if code != http.StatusRequestEntityTooLarge || bad.LimitBytes != limit {
			t.Errorf("%s over the limit: status %d, limit_bytes %d, want 413 and %d", name, code, bad.LimitBytes, limit)
		}
	}

	if code, _, _ := postPaste(t, srv.URL, fields{"content": strings.Repeat("a", limit*7)}); code != http.StatusRequestEntityTooLarge {
		t.Errorf("huge request: status %d, want 413", code)
	}
}

func TestCreateExpiresIn(t *testing.T) {
	srv := newTestServer(t)
	const maxExpiry = 720 * time.Hour // the default

	for in, want := range map[int64]time.Duration{
		60:            time.Minute,
		int64(1e9):    maxExpiry,
		math.MaxInt64: maxExpiry,
		9223372036:    maxExpiry,
		9223372037:    maxExpiry, // wraps to a negative Duration
		18446744074:   maxExpiry, // wraps to under a second
	} {
		code, out, _ := postPaste(t, srv.URL, fields{"content": "x", "expires_in": in})
		if code != http.StatusCreated {
			t.Errorf("expires_in %d: status %d", in, code)
			continue
		}
		expires, err := time.Parse(time.RFC3339, out.ExpiresAt)
		if err != nil {
			t.Fatal(err)
		}
		created, err := time.Parse(time.RFC3339, out.CreatedAt)
		if err != nil {
			t.Fatal(err)
		}
		if got := expires.Sub(created); got != want {
			t.Errorf("expires_in %d gave %v, want %v", in, got, want)
		}
	}
}

func TestCreateLanguage(t *testing.T) {
	srv := newTestServer(t)

	for in, want := range map[string]string{
		"Go": "Go", "golang": "Go", "JS": "JavaScript", "plaintext": "plaintext",
	} {
		code, out, bad := postPaste(t, srv.URL, fields{"content": "x", "language": in})
		if code != http.StatusCreated || out.Language != want {
			t.Errorf("language %q: status %d, language %q, error %q, want %q", in, code, out.Language, bad.Error, want)
		}
	}
	for _, in := range []string{"made-up", "main.go", "*", " "} {
		if code, _, bad := postPaste(t, srv.URL, fields{"content": "x", "language": in}); code != http.StatusBadRequest || bad.Error == "" {
			t.Errorf("language %q: status %d, want 400 with a message", in, code)
		}
	}
	if code, out, _ := postPaste(t, srv.URL, fields{"content": "x", "language": ""}); code != http.StatusCreated || !out.LanguageDetected {
		t.Errorf("empty language should be detected: status %d, detected %v", code, out.LanguageDetected)
	}
}

func TestCreateFilename(t *testing.T) {
	srv := newTestServer(t)

	for _, in := range []string{"main.go", "src/main.go", "", "  ", strings.Repeat("é", 255)} {
		if code, _, bad := postPaste(t, srv.URL, fields{"content": "x", "filename": in}); code != http.StatusCreated {
			t.Errorf("filename %q: status %d, error %q", in, code, bad.Error)
		}
	}
	for _, in := range []string{strings.Repeat("a", 256), "a\nb", "a\x00b"} {
		if code, _, bad := postPaste(t, srv.URL, fields{"content": "x", "filename": in}); code != http.StatusBadRequest || bad.Error == "invalid request payload" {
			t.Errorf("filename %q: status %d, error %q, want 400 with a message", in, code, bad.Error)
		}
	}
}
