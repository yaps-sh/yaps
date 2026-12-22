package web

import (
	"context"
	"encoding/json"
	"html"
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
	"github.com/yaps-sh/yaps/internal/ogimage"
	"github.com/yaps-sh/yaps/internal/paste"
	"github.com/yaps-sh/yaps/internal/policy"
)

// instance is a YAPS with accounts, on accounttest.BaseURL.
type instance struct {
	cfg     *config.Config
	db      *database.Database
	handler http.Handler
}

func newInstance(t *testing.T, change func(*config.Config)) *instance {
	t.Helper()
	dir := t.TempDir()
	cfg, err := config.Load(filepath.Join(dir, "missing.toml"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.HTTP.BaseURL = accounttest.BaseURL
	cfg.HTTP.ContactURL = "mailto:hi@example.com"
	cfg.Accounts.Signups = config.SignupsOpen
	if change != nil {
		change(cfg)
	}
	db, err := database.New(t.Context(), config.DatabaseConfig{Path: filepath.Join(dir, "yaps.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(context.Background()) })
	in := &instance{cfg: cfg, db: db}
	in.restart(t)
	return in
}

// restart starts YAPS again on the same database, with the config as it is now.
func (in *instance) restart(t *testing.T) {
	t.Helper()
	og, err := ogimage.NewCache(t.TempDir(), in.cfg.SiteName())
	if err != nil {
		t.Fatal(err)
	}
	accounts, err := account.New(in.db, in.cfg.HTTP.BaseURL, in.cfg.SiteName())
	if err != nil {
		t.Fatal(err)
	}
	var policies *policy.Service
	if in.cfg.Policies.Enabled {
		if policies, err = policy.New(t.Context(), in.db, in.cfg, true); err != nil {
			t.Fatal(err)
		}
	}
	in.handler = NewHandler(paste.New(in.db), accounts, policies, in.cfg, build.Current(), "", og).Router("", in.db.Ping)
}

// browser is one person's browser, with their cookies and passkey.
type browser struct {
	t        *testing.T
	in       *instance
	device   *accounttest.Device
	cookies  map[string]string
	username string
}

func (in *instance) browser(t *testing.T) *browser {
	return &browser{t: t, in: in, device: accounttest.NewDevice(), cookies: map[string]string{}}
}

func (b *browser) do(r *http.Request) *httptest.ResponseRecorder {
	b.t.Helper()
	for name, value := range b.cookies {
		r.AddCookie(&http.Cookie{Name: name, Value: value})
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

// passkey asks for options, answers them, and submits the form like passkey.js.
func (b *browser) passkey(answer func(*testing.T, any) []byte, options, action string, form url.Values) *httptest.ResponseRecorder {
	b.t.Helper()
	w := b.post(options, nil)
	wantStatus(b.t, options, w, http.StatusOK)
	var req struct {
		Ceremony string          `json:"ceremony"`
		Options  json.RawMessage `json:"options"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &req); err != nil {
		b.t.Fatal(err)
	}
	if form == nil {
		form = url.Values{}
	}
	form.Set("ceremony", req.Ceremony)
	form.Set("credential", string(answer(b.t, req.Options)))
	return b.post(action, form)
}

// signUp creates an account and returns its recovery codes.
func (b *browser) signUp() []string {
	b.t.Helper()
	w := b.passkey(b.device.Create, "/signup/options", "/signup", nil)
	wantStatus(b.t, "sign up", w, http.StatusOK)
	name := regexp.MustCompile(`<h1>You(?:'|&#39;)re ([a-z-]+)</h1>`).FindStringSubmatch(w.Body.String())
	if name == nil {
		b.t.Fatalf("no username on the page:\n%s", w.Body)
	}
	b.username = name[1]
	var codes []string
	for _, m := range regexp.MustCompile(`<li>([0-9A-Z-]{23})</li>`).FindAllStringSubmatch(w.Body.String(), -1) {
		codes = append(codes, m[1])
	}
	return codes
}

func (b *browser) signIn(next string) *httptest.ResponseRecorder {
	b.t.Helper()
	return b.passkey(b.device.Use, "/login/options", "/login", url.Values{"next": {next}})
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

func contains(w *httptest.ResponseRecorder, text string) bool {
	return strings.Contains(html.UnescapeString(w.Body.String()), text)
}

func TestSignUpAndIn(t *testing.T) {
	in := newInstance(t, nil)
	b := in.browser(t)
	if codes := b.signUp(); len(codes) != account.RecoveryCodeCount {
		t.Errorf("got %d recovery codes, want %d", len(codes), account.RecoveryCodeCount)
	}
	if !contains(b.get("/"), b.username) {
		t.Error("the header should show who is signed in")
	}
	wantRedirect(t, "sign out", b.post("/logout", nil), "/")
	if len(b.cookies) != 0 {
		t.Errorf("cookies left after signing out: %v", b.cookies)
	}
	wantRedirect(t, "settings while signed out", b.get("/settings"), "/login?next=%2Fsettings")
	wantRedirect(t, "sign in", b.signIn("/settings"), "/settings")
	wantStatus(t, "settings", b.get("/settings"), http.StatusOK)

	for _, next := range []string{"https://example.com/", "//example.com", `/\example.com`, "javascript:alert(1)", ""} {
		wantRedirect(t, "sign in with next="+next, b.signIn(next), "/")
	}

	stranger := in.browser(t)
	stranger.signUp()
	stranger.device = accounttest.NewDevice()
	if w := in.browser(t).passkey(stranger.device.Use, "/login/options", "/login", nil); w.Code != http.StatusUnauthorized {
		t.Errorf("a passkey nobody registered: status %d, want 401", w.Code)
	}
}

func TestSessionCookie(t *testing.T) {
	b := newInstance(t, nil).browser(t)
	w := b.passkey(b.device.Create, "/signup/options", "/signup", nil)
	var cookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "__Host-yaps_session" {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatal("no session cookie")
	}
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" || cookie.Domain != "" {
		t.Errorf("unsafe session cookie: %s", cookie)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("recovery codes may be cached: %q", cc)
	}
}

func TestOtherSitesCantAct(t *testing.T) {
	b := newInstance(t, nil).browser(t)
	b.signUp()
	for _, path := range []string{"/settings/sessions/end-others", "/logout", "/api/v1/paste"} {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"content":"x"}`))
		r.Header.Set("Sec-Fetch-Site", "cross-site")
		r.Header.Set("Origin", "https://example.com")
		wantStatus(t, path, b.do(r), http.StatusForbidden)
	}
}

func TestSignupsOff(t *testing.T) {
	in := newInstance(t, nil)
	member := in.browser(t)
	member.signUp()
	in.cfg.Accounts.Signups = config.SignupsOff
	in.restart(t)

	b := in.browser(t)
	if !contains(b.get("/signup"), "Sign-ups are closed") {
		t.Error("the page should say that sign-ups are closed")
	}
	wantStatus(t, "options", b.post("/signup/options", nil), http.StatusForbidden)
	wantStatus(t, "sign up", b.post("/signup", nil), http.StatusForbidden)
	wantStatus(t, "settings of a member", member.get("/settings"), http.StatusOK)
	wantRedirect(t, "sign in of a member", member.signIn("/"), "/")
}

func TestWithoutAccounts(t *testing.T) {
	srv := newTestServer(t)
	for _, path := range []string{"/login", "/signup", "/settings", "/pastes", "/u/crimson-falcon", "/terms", "/privacy"} {
		if res, _ := get(t, http.DefaultClient, srv.URL+path); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", path, res.StatusCode)
		}
	}
	if _, body := get(t, http.DefaultClient, srv.URL); strings.Contains(body, "/login") {
		t.Error("the header offers to sign in")
	}
}

func TestSigninLimit(t *testing.T) {
	in := newInstance(t, func(cfg *config.Config) { cfg.HTTP.RateLimits.Signin.MaxRequests = 3 })
	b := in.browser(t)
	form := url.Values{"username": {"crimson-falcon"}, "code": {"AAAAA-AAAAA-AAAAA-AAAAA"}}
	wantStatus(t, "options", b.post("/login/options", nil), http.StatusOK)
	wantStatus(t, "code", b.post("/recover", form), http.StatusUnauthorized)
	wantStatus(t, "code", b.post("/recover", form), http.StatusUnauthorized)
	wantStatus(t, "code over the limit", b.post("/recover", form), http.StatusTooManyRequests)
	wantStatus(t, "options over the limit", b.post("/login/options", nil), http.StatusTooManyRequests)
}

func TestRecover(t *testing.T) {
	in := newInstance(t, nil)
	lost := in.browser(t)
	codes := lost.signUp()

	b := in.browser(t)
	form := url.Values{"username": {lost.username}, "code": {strings.ToLower(codes[0])}}
	wantRedirect(t, "recover", b.post("/recover", form), "/recover/passkey")
	if !contains(b.get("/recover/passkey"), "7 recovery codes") {
		t.Error("the page should say how many codes are left")
	}
	w := b.passkey(b.device.Create, "/settings/passkeys/options", "/recover/passkey", url.Values{"remove_old": {"1"}})
	wantRedirect(t, "new passkey", w, "/")

	wantRedirect(t, "the old session", lost.get("/settings"), "/login?next=%2Fsettings")
	wantStatus(t, "the old passkey", lost.signIn("/"), http.StatusUnauthorized)
	wantRedirect(t, "the new passkey", b.signIn("/"), "/")
	wantStatus(t, "a used code", in.browser(t).post("/recover", form), http.StatusUnauthorized)
}

func TestSensitiveChangesAskForThePasskey(t *testing.T) {
	in := newInstance(t, nil)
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
	wantStatus(t, "settings", b.get("/settings"), http.StatusOK)

	w := b.passkey(b.device.Use, "/confirm/options", "/confirm", url.Values{"next": {"/settings/delete"}})
	wantRedirect(t, "confirm", w, "/settings/delete")
	wantStatus(t, "delete page", b.get("/settings/delete"), http.StatusOK)
}

func TestDeleteAndRestoreAccount(t *testing.T) {
	in := newInstance(t, nil)
	b := in.browser(t)
	b.signUp()
	_, entry := b.create(fields{"content": "hello", "visibility": "public"})
	visitor := in.browser(t)
	wantStatus(t, "profile", visitor.get("/u/"+b.username), http.StatusOK)

	wantStatus(t, "wrong name", b.post("/settings/delete", url.Values{"username": {"nope"}}), http.StatusBadRequest)
	wantStatus(t, "delete", b.post("/settings/delete", url.Values{"username": {b.username}}), http.StatusOK)
	wantStatus(t, "paste", visitor.get("/"+entry.ID), http.StatusNotFound)
	wantStatus(t, "raw", visitor.get("/"+entry.ID+"?view=raw"), http.StatusNotFound)
	wantStatus(t, "profile", visitor.get("/u/"+b.username), http.StatusNotFound)

	wantRedirect(t, "sign in", b.signIn("/pastes"), "/restore")
	wantRedirect(t, "pastes before restoring", b.get("/pastes"), "/login?next=%2Fpastes")
	wantRedirect(t, "restore", b.post("/restore", nil), "/pastes")
	wantStatus(t, "paste", visitor.get("/"+entry.ID), http.StatusOK)
	wantStatus(t, "pastes", b.get("/pastes"), http.StatusOK)
}

func TestPasskeySettings(t *testing.T) {
	b := newInstance(t, nil).browser(t)
	b.signUp()
	first := b.device
	remove := regexp.MustCompile(`/settings/passkeys/[^/"]+/remove`)
	if remove.MatchString(b.get("/settings").Body.String()) {
		t.Error("the only passkey can be removed")
	}
	b.device = accounttest.NewDevice()
	w := b.passkey(b.device.Create, "/settings/passkeys/options", "/settings/passkeys", nil)
	wantRedirect(t, "add", w, "/settings")

	links := remove.FindAllString(b.get("/settings").Body.String(), -1)
	if len(links) != 2 {
		t.Fatalf("%d passkeys can be removed, want 2", len(links))
	}
	wantStatus(t, "remove page", b.get(links[0]), http.StatusOK)
	wantRedirect(t, "remove", b.post(links[0], nil), "/settings")
	wantStatus(t, "remove the last one", b.post(links[1], nil), http.StatusConflict)

	works := 0
	for _, d := range []*accounttest.Device{first, b.device} {
		b.device = d
		if b.signIn("/").Code == http.StatusSeeOther {
			works++
		}
	}
	if works != 1 {
		t.Errorf("%d passkeys still work, want 1", works)
	}
}

func TestAcceptChangedTerms(t *testing.T) {
	in := newInstance(t, func(cfg *config.Config) {
		cfg.Policies.Enabled = true
		cfg.Policies.Version = "2026-01-31"
	})
	b := in.browser(t)
	b.signUp()
	if w, _ := b.create(fields{"content": "x"}); w.Code != http.StatusCreated {
		t.Fatalf("signing up should accept the terms, got %d", w.Code)
	}

	in.cfg.Policies.Version = "2999-01-31"
	in.restart(t)
	if !contains(b.get("/"), "Our terms change on Jan 31, 2999") {
		t.Error("the site should announce the new terms")
	}
	if w, _ := b.create(fields{"content": "x"}); w.Code != http.StatusCreated {
		t.Errorf("terms that don't apply yet: status %d", w.Code)
	}

	in.cfg.Policies.Version = "2026-06-30"
	in.restart(t)
	_, entry := in.browser(t).create(fields{"content": "x"})
	if entry.ID == "" {
		t.Error("someone without an account can't post")
	}
	w, _ := b.create(fields{"content": "x"})
	wantStatus(t, "post", w, http.StatusForbidden)
	if !contains(b.get("/"), "Our terms have changed") {
		t.Error("the start page should ask to accept the terms")
	}
	wantStatus(t, "pastes", b.get("/pastes"), http.StatusOK)
	wantStatus(t, "old terms", b.get("/terms/2026-01-31"), http.StatusOK)
	wantStatus(t, "unknown terms", b.get("/terms/2025-01-31"), http.StatusNotFound)
	wantRedirect(t, "accept", b.post("/terms/accept", nil), "/")
	w, _ = b.create(fields{"content": "x"})
	wantStatus(t, "post", w, http.StatusCreated)
}
