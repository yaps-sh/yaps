package web

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/yaps-sh/yaps/internal/build"
	"github.com/yaps-sh/yaps/internal/config"
	"github.com/yaps-sh/yaps/internal/database"
	"github.com/yaps-sh/yaps/internal/ogimage"
	"github.com/yaps-sh/yaps/internal/paste"
)

const secret = "the launch codes are 0000"

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()

	cfg, err := config.Load(filepath.Join(dir, "missing.toml"))
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	cfg.Database.Path = filepath.Join(dir, "yaps.db")

	db, err := database.New(ctx, cfg.Database)
	if err != nil {
		t.Fatalf("database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })

	og, err := ogimage.NewCache(filepath.Join(dir, "og"), cfg.SiteName())
	if err != nil {
		t.Fatalf("og cache: %v", err)
	}

	h := NewHandler(paste.New(db), cfg, build.Current(), "", og)
	r := chi.NewRouter()
	r.Post("/api/v1/paste", h.CreatePaste)
	r.Get("/{id:[a-zA-Z0-9]+}", h.GetPaste)
	r.Get("/{id:[a-zA-Z0-9]+}.{ext}", h.GetPaste)
	r.Post("/{id:[a-zA-Z0-9]+}", h.ConsumePaste)
	r.Post("/{id:[a-zA-Z0-9]+}.{ext}", h.ConsumePaste)

	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

// createBurn creates a burn-after-read paste and returns its ID and the owner
// cookie the server set.
func createBurn(t *testing.T, srv *httptest.Server) (string, *http.Cookie) {
	t.Helper()
	body := `{"content":"` + secret + `","burn_after_read":true}`
	res, err := http.Post(srv.URL+"/api/v1/paste", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create status = %d", res.StatusCode)
	}
	var out CreatePasteResponse
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !out.BurnAfterRead {
		t.Fatal("response should report burn_after_read")
	}
	for _, c := range res.Cookies() {
		if c.Name == ownerCookiePrefix+out.ID {
			if !c.HttpOnly {
				t.Error("owner cookie should be HttpOnly")
			}
			return out.ID, c
		}
	}
	t.Fatal("no owner cookie set")
	return "", nil
}

func do(t *testing.T, method, url string, cookie *http.Cookie) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, nil)
	if cookie != nil {
		req.AddCookie(&http.Cookie{Name: cookie.Name, Value: cookie.Value})
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return res.StatusCode, string(b)
}

func TestBurnGetShowsConfirmationOnly(t *testing.T) {
	srv := newTestServer(t)
	id, _ := createBurn(t, srv)

	// Any number of GETs (unfurlers, prefetchers, reloads) neither leak nor burn it.
	for range 3 {
		status, body := do(t, http.MethodGet, srv.URL+"/"+id, nil)
		if status != http.StatusOK {
			t.Fatalf("GET status = %d", status)
		}
		if strings.Contains(body, secret) {
			t.Fatal("confirmation page leaked the content")
		}
		if !strings.Contains(body, `method="post"`) {
			t.Fatal("confirmation page has no confirm form")
		}
		if strings.Contains(body, "og.png") {
			t.Fatal("confirmation page should not link an OG image")
		}
	}

	status, body := do(t, http.MethodGet, srv.URL+"/"+id+"?view=raw", nil)
	if status != http.StatusUnauthorized || strings.Contains(body, secret) {
		t.Fatalf("raw GET: status %d, leaked=%v", status, strings.Contains(body, secret))
	}

	// The first confirmation gets the content; the next one gets nothing.
	status, body = do(t, http.MethodPost, srv.URL+"/"+id, nil)
	if status != http.StatusOK || !strings.Contains(body, secret) {
		t.Fatalf("confirm POST: status %d, has content=%v", status, strings.Contains(body, secret))
	}
	if status, _ = do(t, http.MethodPost, srv.URL+"/"+id, nil); status != http.StatusNotFound {
		t.Fatalf("second POST status = %d, want 404", status)
	}
	if status, _ = do(t, http.MethodGet, srv.URL+"/"+id, nil); status != http.StatusNotFound {
		t.Fatalf("GET after burn status = %d, want 404", status)
	}
}

func TestBurnRawIsRejected(t *testing.T) {
	srv := newTestServer(t)
	id, _ := createBurn(t, srv)

	for _, method := range []string{http.MethodGet, http.MethodPost} {
		status, body := do(t, method, srv.URL+"/"+id+"?view=raw", nil)
		if status != http.StatusUnauthorized || strings.Contains(body, secret) {
			t.Fatalf("raw %s: status %d, leaked=%v; want 401 without content", method, status, strings.Contains(body, secret))
		}
	}

	// Raw requests must not burn it: the reader can still open it.
	status, body := do(t, http.MethodPost, srv.URL+"/"+id, nil)
	if status != http.StatusOK || !strings.Contains(body, secret) {
		t.Fatalf("confirm after raw attempts: status %d", status)
	}

	// The creator's raw view is unaffected (checked on a fresh paste).
	id2, owner2 := createBurn(t, srv)
	if status, body := do(t, http.MethodGet, srv.URL+"/"+id2+"?view=raw", owner2); status != http.StatusOK || body != secret {
		t.Fatalf("owner raw: status %d body %q", status, body)
	}
}

func TestBurnOwnerCanViewWithoutBurning(t *testing.T) {
	srv := newTestServer(t)
	id, owner := createBurn(t, srv)

	for range 3 {
		status, body := do(t, http.MethodGet, srv.URL+"/"+id, owner)
		if status != http.StatusOK || !strings.Contains(body, secret) {
			t.Fatalf("owner GET: status %d, has content=%v", status, strings.Contains(body, secret))
		}
	}

	// It is still there for the real reader.
	status, body := do(t, http.MethodPost, srv.URL+"/"+id, nil)
	if status != http.StatusOK || !strings.Contains(body, secret) {
		t.Fatalf("reader POST after owner views: status %d", status)
	}
}

func TestBurnForgedOwnerCookieIsRejected(t *testing.T) {
	srv := newTestServer(t)
	id, _ := createBurn(t, srv)

	forged := &http.Cookie{Name: ownerCookiePrefix + id, Value: "AAAA"}
	_, body := do(t, http.MethodGet, srv.URL+"/"+id, forged)
	if strings.Contains(body, secret) {
		t.Fatal("forged owner cookie revealed the content")
	}
}

func TestOrdinaryPasteUnaffected(t *testing.T) {
	srv := newTestServer(t)
	res, err := http.Post(srv.URL+"/api/v1/paste", "application/json", strings.NewReader(`{"content":"plain"}`))
	if err != nil {
		t.Fatal(err)
	}
	var out CreatePasteResponse
	_ = json.NewDecoder(res.Body).Decode(&out)
	_ = res.Body.Close()
	if len(res.Cookies()) != 0 {
		t.Fatal("ordinary pastes should not set cookies")
	}

	for range 2 {
		if status, body := do(t, http.MethodGet, srv.URL+"/"+out.ID, nil); status != http.StatusOK || !strings.Contains(body, "plain") {
			t.Fatalf("GET: status %d", status)
		}
	}
	if status, _ := do(t, http.MethodPost, srv.URL+"/"+out.ID, nil); status != http.StatusSeeOther {
		t.Fatalf("POST on ordinary paste: status %d, want 303", status)
	}
}
