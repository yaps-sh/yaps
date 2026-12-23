package web

import (
	"bytes"
	"context"
	"encoding/json"
	"html"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/yaps-sh/yaps/internal/account"
	"github.com/yaps-sh/yaps/internal/account/accounttest"
	"github.com/yaps-sh/yaps/internal/build"
	"github.com/yaps-sh/yaps/internal/config"
	"github.com/yaps-sh/yaps/internal/database"
	"github.com/yaps-sh/yaps/internal/moderation"
	"github.com/yaps-sh/yaps/internal/ogimage"
	"github.com/yaps-sh/yaps/internal/paste"
)

type instance struct {
	db         *database.Database
	handler    http.Handler
	accountSvc *account.Service
	cfg        *config.Config
}

func newInstance(t *testing.T) *instance {
	t.Helper()
	dir := t.TempDir()
	cfg, err := config.Load(filepath.Join(dir, "missing.toml"))
	if err != nil {
		t.Fatal(err)
	}

	cfg.HTTP.BaseURL = accounttest.BaseURL
	cfg.HTTP.ContactURL = "mailto:hi@example.com"
	cfg.Accounts.Signups = config.SignupsOpen
	db, err := database.New(t.Context(), config.DatabaseConfig{Path: filepath.Join(dir, "yaps.db")})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = db.Close(context.Background()) })
	og, err := ogimage.NewCache(t.TempDir(), cfg.SiteName())
	if err != nil {
		t.Fatal(err)
	}

	accountSvc, err := account.New(t.Context(), db, cfg.HTTP.BaseURL, cfg.SiteName())
	if err != nil {
		t.Fatal(err)
	}

	moderationSvc := moderation.New(db, []byte("key"), nil, func(string) {})
	handler := NewHandler(paste.New(db), accountSvc, moderationSvc, nil, cfg, build.Current(), "", false, og).Router("", db.Ping)
	return &instance{
		db:         db,
		handler:    handler,
		accountSvc: accountSvc,
		cfg:        cfg,
	}
}

type browser struct {
	t        *testing.T
	in       *instance
	device   *accounttest.Device
	cookies  map[string]string
	username string
}

func (in *instance) browser(t *testing.T) *browser {
	return &browser{
		t:       t,
		in:      in,
		device:  accounttest.NewDevice(),
		cookies: map[string]string{},
	}
}

func (b *browser) do(r *http.Request) *httptest.ResponseRecorder {
	b.t.Helper()
	for name, value := range b.cookies {
		r.AddCookie(&http.Cookie{
			Name:  name,
			Value: value,
		})
	}

	w := httptest.NewRecorder()
	b.in.handler.ServeHTTP(w, r)
	for _, c := range w.Result().Cookies() {
		if c.MaxAge < 0 {
			delete(b.cookies, c.Name)
		} else {
			b.cookies[c.Name] = c.Value
		}
	}

	return w
}

func (b *browser) get(path string) *httptest.ResponseRecorder {
	b.t.Helper()
	return b.do(httptest.NewRequest(http.MethodGet, path, nil))
}

func (b *browser) post(path string, form url.Values) *httptest.ResponseRecorder {
	b.t.Helper()
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	return b.do(r)
}

func (b *browser) create(body fields) (*httptest.ResponseRecorder, CreatePasteResponse) {
	b.t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		b.t.Fatal(err)
	}

	w := b.do(httptest.NewRequest(http.MethodPost, "/api/v1/paste", strings.NewReader(string(encoded))))
	var out CreatePasteResponse
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w, out
}

func (b *browser) passkey(answer func(*testing.T, any) []byte, options, action string, form url.Values) *httptest.ResponseRecorder {
	b.t.Helper()
	w := b.post(options, nil)
	wantStatus(b.t, options, w, http.StatusOK)
	var req struct {
		Challenge string          `json:"challenge"`
		Options   json.RawMessage `json:"options"`
	}

	if err := json.Unmarshal(w.Body.Bytes(), &req); err != nil {
		b.t.Fatal(err)
	}

	if form == nil {
		form = url.Values{}
	}

	form.Set("challenge", req.Challenge)
	form.Set("credential", string(answer(b.t, req.Options)))
	return b.post(action, form)
}

func (b *browser) signUp() {
	b.t.Helper()
	w := b.passkey(b.device.Create, "/signup/options", "/signup", nil)
	wantStatus(b.t, "sign up", w, http.StatusOK)
	name := regexp.MustCompile(`<h1>You(?:'|&#39;)re ([a-z-]+)</h1>`).FindStringSubmatch(w.Body.String())
	if name == nil {
		b.t.Fatalf("no username on the page:\n%s", w.Body)
	}

	b.username = name[1]
}

func wantStatus(t *testing.T, what string, w *httptest.ResponseRecorder, status int) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("%s: status %d, want %d\n%s", what, w.Code, status, w.Body)
	}
}

func wantRedirect(t *testing.T, what string, w *httptest.ResponseRecorder, to string) {
	t.Helper()
	wantStatus(t, what, w, http.StatusSeeOther)
	if got := w.Header().Get("Location"); got != to {
		t.Fatalf("%s: sent to %s, want %s", what, got, to)
	}
}

// wantMissingImage checks that a paste's image is the one for a paste that never existed.
func wantMissingImage(t *testing.T, b *browser, id string) {
	t.Helper()
	missing := b.get("/neverexisted/og.png")
	wantStatus(t, "image of a missing paste", missing, http.StatusOK)
	if missing.Header().Get("Content-Type") != "image/png" || missing.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("headers of a missing paste's image: %v", missing.Header())
	}

	if _, err := png.Decode(bytes.NewReader(missing.Body.Bytes())); err != nil {
		t.Errorf("the image of a missing paste is broken: %v", err)
	}

	if w := b.get("/" + id + "/og.png"); w.Code != missing.Code || !bytes.Equal(w.Body.Bytes(), missing.Body.Bytes()) {
		t.Errorf("the image of %s doesn't look like a missing paste's: status %d", id, w.Code)
	}
}

func contains(w *httptest.ResponseRecorder, text string) bool {
	return strings.Contains(html.UnescapeString(w.Body.String()), text)
}

func TestOtherSitesCantAct(t *testing.T) {
	b := newInstance(t).browser(t)
	b.signUp()
	for _, path := range []string{"/settings/sessions/end-others", "/logout", "/api/v1/paste"} {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"content":"x"}`))
		r.Header.Set("Sec-Fetch-Site", "cross-site")
		r.Header.Set("Origin", "https://example.com")
		wantStatus(t, path, b.do(r), http.StatusForbidden)
	}
}

func TestSensitiveChangesAskForThePasskey(t *testing.T) {
	in := newInstance(t)
	b := in.browser(t)
	b.signUp()
	if _, err := in.db.Writer().Exec("UPDATE session SET confirmed_at = '2026-01-01T00:00:00Z'"); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{"/settings/delete", "/settings/recovery-codes", "/settings/passkeys/new"} {
		wantRedirect(t, path, b.get(path), "/confirm?next="+url.QueryEscape(path))
	}

	wantRedirect(t, "delete", b.post("/settings/delete", url.Values{"username": {b.username}}), "/confirm?next=%2Fsettings")
	wantStatus(t, "passkey options", b.post("/settings/passkeys/options", nil), http.StatusForbidden)

	w := b.passkey(b.device.Use, "/confirm/options", "/confirm", url.Values{"next": {"/settings/delete"}})
	wantRedirect(t, "confirm", w, "/settings/delete")
	wantStatus(t, "delete page", b.get("/settings/delete"), http.StatusOK)
}

func TestWhoCanOpenAPaste(t *testing.T) {
	in := newInstance(t)
	author, friend, stranger, visitor := in.browser(t), in.browser(t), in.browser(t), in.browser(t)
	author.signUp()
	friend.signUp()
	stranger.signUp()

	_, private := author.create(fields{"content": secret, "visibility": "private"})
	_, burn := author.create(fields{
		"content":         secret,
		"visibility":      "private",
		"burn_after_read": true,
	})

	for _, id := range []string{private.ID, burn.ID} {
		wantRedirect(t, "share", author.post("/"+id+"/people", url.Values{"username": {" " + friend.username + " "}}), "/"+id+"#sharing")
	}

	for _, id := range []string{private.ID, burn.ID} {
		for _, path := range []string{"/" + id, "/" + id + ".go", "/" + id + "?view=raw"} {
			for name, b := range map[string]*browser{"stranger": stranger, "visitor": visitor} {
				w := b.get(path)
				if w.Code != http.StatusNotFound || contains(w, secret) || w.Header().Get("Cache-Control") != "no-store" {
					t.Errorf("%s got %s: status %d, %q", name, path, w.Code, w.Header().Get("Cache-Control"))
				}
			}
		}

		wantMissingImage(t, stranger, id)
		wantMissingImage(t, visitor, id)
		wantStatus(t, "burn as a stranger", stranger.post("/"+id, nil), http.StatusNotFound)
	}

	for name, b := range map[string]*browser{"author": author, "friend": friend} {
		if !contains(b.get("/"+private.ID), secret) {
			t.Errorf("the %s can't open the paste", name)
		}

		raw := b.get("/" + private.ID + "?view=raw")
		if raw.Body.String() != secret || raw.Header().Get("Cache-Control") != "private, no-store" || raw.Header().Get("ETag") != "" {
			t.Errorf("raw for the %s: %q %v", name, raw.Body, raw.Header())
		}

		wantStatus(t, "preview image", b.get("/"+private.ID+"/og.png"), http.StatusNotFound)
	}

	if !contains(author.get("/"+burn.ID), secret) {
		t.Error("the author should see their burn paste without burning it")
	}

	if contains(friend.get("/"+burn.ID), secret) {
		t.Error("a GET gave away a burn paste")
	}

	if !contains(friend.post("/"+burn.ID, nil), secret) {
		t.Error("the friend can't read the burn paste")
	}

	wantStatus(t, "burned", author.get("/"+burn.ID), http.StatusNotFound)

	wantRedirect(t, "unshare", author.post("/"+private.ID+"/people/remove", url.Values{"username": {friend.username}}), "/"+private.ID+"#sharing")
	wantStatus(t, "friend after unsharing", friend.get("/"+private.ID), http.StatusNotFound)
}

func TestOnlyTheAuthorCanChangeAPaste(t *testing.T) {
	in := newInstance(t)
	author, friend := in.browser(t), in.browser(t)
	author.signUp()
	friend.signUp()
	_, entry := author.create(fields{"content": "package main", "visibility": "private"})
	author.post("/"+entry.ID+"/people", url.Values{"username": {friend.username}})
	_, anonymous := in.browser(t).create(fields{"content": "anonymous"})

	changes := map[string]url.Values{
		"details":    {"filename": {"main.go"}, "language": {"golang"}},
		"visibility": {"visibility": {"public"}},
		"delete":     nil,
	}

	for action, form := range changes {
		wantStatus(t, action+" as a friend", friend.post("/"+entry.ID+"/"+action, form), http.StatusNotFound)
		wantStatus(t, action+" on an anonymous paste", friend.post("/"+anonymous.ID+"/"+action, form), http.StatusNotFound)
		wantStatus(t, action+" while signed out", in.browser(t).post("/"+entry.ID+"/"+action, form), http.StatusSeeOther)
	}

	wantRedirect(t, "share as a friend", friend.post("/"+entry.ID+"/people", url.Values{"username": {friend.username}}), "/"+entry.ID+"?notshared#sharing")

	wantRedirect(t, "details", author.post("/"+entry.ID+"/details", changes["details"]), "/"+entry.ID)
	if !contains(author.get("/"+entry.ID), "<h1>main.go</h1>") {
		t.Error("the new filename isn't on the page")
	}

	wantRedirect(t, "delete", author.post("/"+entry.ID+"/delete", nil), "/pastes")
	wantStatus(t, "deleted", author.get("/"+entry.ID), http.StatusNotFound)
}

func TestDuplicate(t *testing.T) {
	in := newInstance(t)
	author, visitor := in.browser(t), in.browser(t)
	author.signUp()

	const text = "\r\n<b>one</b>\r\n\ttwo\n"
	_, private := author.create(fields{"content": text, "visibility": "private"})
	_, burn := author.create(fields{"content": secret, "burn_after_read": true})

	w := author.get("/?from=" + private.ID)
	wantStatus(t, "duplicate", w, http.StatusOK)
	data := regexp.MustCompile(`<script id="duplicate-data"[^>]*>(.*?)</script>`).FindStringSubmatch(strings.ReplaceAll(w.Body.String(), "\n", ""))
	if data == nil {
		t.Fatal("the editor has no text to duplicate")
	}

	var got string
	if err := json.Unmarshal([]byte(data[1]), &got); err != nil || got != text {
		t.Errorf("duplicated %q, want %q (%v)", got, text, err)
	}

	wantStatus(t, "duplicate someone's private paste", visitor.get("/?from="+private.ID), http.StatusNotFound)
	wantRedirect(t, "duplicate a burn paste", visitor.get("/?from="+burn.ID), "/"+burn.ID)
}
