package account

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yaps-sh/yaps/internal/account/accounttest"
	"github.com/yaps-sh/yaps/internal/config"
	"github.com/yaps-sh/yaps/internal/database"
	"github.com/yaps-sh/yaps/internal/database/sqlc"
)

const chrome = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36"

func newService(t *testing.T) *Service {
	t.Helper()
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "yaps.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	s, err := New(db, accounttest.BaseURL, "paste.example.com")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func signUp(t *testing.T, s *Service, d *accounttest.Device) (*Session, []string) {
	t.Helper()
	req, err := s.BeginSignup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	session, codes, err := s.FinishSignup(t.Context(), req.Ceremony, d.Create(t, req.Options), chrome, "2027-01-31")
	if err != nil {
		t.Fatal(err)
	}
	return session, codes
}

func signIn(t *testing.T, s *Service, d *accounttest.Device) (*Session, error) {
	t.Helper()
	req, err := s.BeginSignin()
	if err != nil {
		t.Fatal(err)
	}
	return s.FinishSignin(t.Context(), req.Ceremony, d.Use(t, req.Options), chrome)
}

func wantRejected(t *testing.T, what string, err error) {
	t.Helper()
	if !errors.Is(err, ErrRejected) {
		t.Errorf("%s: got %v, want ErrRejected", what, err)
	}
}

func TestSignUpAndIn(t *testing.T) {
	s, device := newService(t), accounttest.NewDevice()
	first, codes := signUp(t, s, device)

	if !strings.Contains(first.Account.Username, "-") || len(codes) != RecoveryCodeCount {
		t.Errorf("username %q, %d codes", first.Account.Username, len(codes))
	}
	if first.Device != "Chrome on macOS" {
		t.Errorf("device = %q", first.Device)
	}
	if ok, err := s.HasAcceptedTerms(t.Context(), first.Account.ID, "2027-01-31"); err != nil || !ok {
		t.Errorf("signing up didn't record the terms: %v", err)
	}

	second, err := signIn(t, s, device)
	if err != nil {
		t.Fatal(err)
	}
	if second.Account.ID != first.Account.ID {
		t.Error("signed in to another account")
	}
	got, _, err := s.Session(t.Context(), second.Token)
	if err != nil || got.Account.Username != first.Account.Username || !got.Confirmed() {
		t.Errorf("session = %+v, %v", got, err)
	}
	_, _, err = s.Session(t.Context(), "guess")
	wantRejected(t, "made-up token", err)

	// The database must not hold anything that signs someone in.
	rows, err := s.db.ReadQueries.ListSessions(t.Context(), sqlc.ListSessionsParams{AccountID: first.Account.ID})
	if err != nil || len(rows) != 2 {
		t.Fatalf("%d sessions, %v", len(rows), err)
	}
	if rows[0].TokenHash == second.Token || rows[1].TokenHash == second.Token {
		t.Error("the session token is stored as it is")
	}
}

func TestSignInRejects(t *testing.T) {
	s, device := newService(t), accounttest.NewDevice()
	signUp(t, s, device)

	_, err := signIn(t, s, accounttest.NewDevice())
	wantRejected(t, "passkey of nobody", err)

	req, _ := s.BeginSignin()
	answer := device.Use(t, req.Options)
	if _, err := s.FinishSignin(t.Context(), req.Ceremony, answer, chrome); err != nil {
		t.Fatal(err)
	}
	_, err = s.FinishSignin(t.Context(), req.Ceremony, answer, chrome)
	wantRejected(t, "same answer twice", err)

	other, _ := s.BeginSignin()
	_, err = s.FinishSignin(t.Context(), other.Ceremony, answer, chrome)
	wantRejected(t, "answer to another request", err)

	signup, _ := s.BeginSignup(t.Context())
	_, err = s.FinishSignin(t.Context(), signup.Ceremony, answer, chrome)
	wantRejected(t, "request of another kind", err)

	device.Origin = "https://paste.example.com.evil.test"
	_, err = signIn(t, s, device)
	wantRejected(t, "phishing site", err)
	device.Origin = accounttest.BaseURL

	device.NoPIN = true
	_, err = signIn(t, s, device)
	wantRejected(t, "passkey that wasn't unlocked", err)
	device.NoPIN = false

	for _, junk := range []string{"", "{}", "null", `{"id":"x"}`} {
		req, _ := s.BeginSignin()
		_, err = s.FinishSignin(t.Context(), req.Ceremony, []byte(junk), chrome)
		wantRejected(t, "answer "+junk, err)
	}
}

func TestRecoveryCodes(t *testing.T) {
	s := newService(t)
	session, codes := signUp(t, s, accounttest.NewDevice())
	other, _ := signUp(t, s, accounttest.NewDevice())
	name := session.Account.Username

	_, err := s.Recover(t.Context(), other.Account.Username, codes[0], chrome)
	wantRejected(t, "someone else's code", err)
	_, err = s.Recover(t.Context(), "nobody-here", codes[0], chrome)
	wantRejected(t, "unknown username", err)
	_, err = s.Recover(t.Context(), name, "", chrome)
	wantRejected(t, "empty code", err)

	typed := " " + strings.ToLower(strings.ReplaceAll(codes[0], "-", " "))
	if _, err := s.Recover(t.Context(), strings.ToUpper(name), typed, chrome); err != nil {
		t.Fatalf("a code typed by hand: %v", err)
	}
	_, err = s.Recover(t.Context(), name, codes[0], chrome)
	wantRejected(t, "used code", err)
	if n, _ := s.RecoveryCodesLeft(t.Context(), session.Account.ID); n != RecoveryCodeCount-1 {
		t.Errorf("%d codes left", n)
	}

	fresh, err := s.NewRecoveryCodes(t.Context(), session.Account.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Recover(t.Context(), name, codes[1], chrome)
	wantRejected(t, "replaced code", err)
	if _, err := s.Recover(t.Context(), name, fresh[7], chrome); err != nil {
		t.Error(err)
	}
}

func TestConfirm(t *testing.T) {
	s, device, stranger := newService(t), accounttest.NewDevice(), accounttest.NewDevice()
	session, _ := signUp(t, s, device)
	signUp(t, s, stranger)

	req, err := s.BeginConfirm(t.Context(), session.Account)
	if err != nil {
		t.Fatal(err)
	}
	wantRejected(t, "another person's passkey", s.FinishConfirm(t.Context(), session, req.Ceremony, stranger.Use(t, req.Options)))

	long := sqlc.ConfirmSessionParams{ID: session.ID, Now: formatTime(time.Now().Add(-time.Hour))}
	if err := s.db.WriteQueries.ConfirmSession(t.Context(), long); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := s.Session(t.Context(), session.Token); got.Confirmed() {
		t.Error("still confirmed after an hour")
	}
	req, _ = s.BeginConfirm(t.Context(), session.Account)
	if err := s.FinishConfirm(t.Context(), session, req.Ceremony, device.Use(t, req.Options)); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := s.Session(t.Context(), session.Token); !got.Confirmed() {
		t.Error("not confirmed after using the passkey")
	}
}

func TestPasskeys(t *testing.T) {
	s, old, next := newService(t), accounttest.NewDevice(), accounttest.NewDevice()
	session, _ := signUp(t, s, old)
	id := session.Account.ID
	keys, _ := s.Passkeys(t.Context(), id)

	if err := s.RemovePasskey(t.Context(), id, keys[0].ID); !errors.Is(err, ErrLastPasskey) {
		t.Errorf("removing the only passkey: %v", err)
	}

	elsewhere, err := signIn(t, s, old)
	if err != nil {
		t.Fatal(err)
	}
	add := func(d *accounttest.Device, removeOthers bool) {
		t.Helper()
		req, err := s.BeginAddPasskey(t.Context(), session.Account)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.FinishAddPasskey(t.Context(), session, req.Ceremony, d.Create(t, req.Options), removeOthers); err != nil {
			t.Fatal(err)
		}
	}

	add(next, false)
	for _, d := range []*accounttest.Device{old, next} {
		if _, err := signIn(t, s, d); err != nil {
			t.Error(err)
		}
	}
	stranger, _ := signUp(t, s, accounttest.NewDevice())
	if err := s.RemovePasskey(t.Context(), stranger.Account.ID, keys[0].ID); err != nil {
		t.Error(err)
	}
	if left, _ := s.Passkeys(t.Context(), id); len(left) != 2 {
		t.Error("someone else could remove a passkey")
	}

	last := accounttest.NewDevice()
	add(last, true)
	if left, _ := s.Passkeys(t.Context(), id); len(left) != 1 {
		t.Errorf("%d passkeys left, want only the new one", len(left))
	}
	_, err = signIn(t, s, old)
	wantRejected(t, "removed passkey", err)
	_, _, err = s.Session(t.Context(), elsewhere.Token)
	wantRejected(t, "other device after recovering", err)
	if _, _, err := s.Session(t.Context(), session.Token); err != nil {
		t.Errorf("this device was signed out: %v", err)
	}
}

func TestSessionsEnd(t *testing.T) {
	s, device := newService(t), accounttest.NewDevice()
	session, _ := signUp(t, s, device)
	idle := func(d time.Duration) {
		t.Helper()
		err := s.db.WriteQueries.TouchSession(
			t.Context(), sqlc.TouchSessionParams{ID: session.ID, Now: formatTime(time.Now().Add(-d))},
		)
		if err != nil {
			t.Fatal(err)
		}
	}

	idle(29 * 24 * time.Hour)
	if _, renewed, err := s.Session(t.Context(), session.Token); err != nil || !renewed {
		t.Errorf("after 29 days: renewed = %v, %v", renewed, err)
	}
	if _, renewed, err := s.Session(t.Context(), session.Token); err != nil || renewed {
		t.Errorf("right after: renewed = %v, %v", renewed, err)
	}
	idle(31 * 24 * time.Hour)
	_, _, err := s.Session(t.Context(), session.Token)
	wantRejected(t, "after 31 days", err)

	stranger, _ := signUp(t, s, accounttest.NewDevice())
	other, _ := signIn(t, s, device)
	_ = s.EndSession(t.Context(), stranger.Account.ID, other.ID)
	if _, _, err := s.Session(t.Context(), other.Token); err != nil {
		t.Error("someone else could end a session")
	}
	_ = s.EndSession(t.Context(), session.Account.ID, other.ID)
	_, _, err = s.Session(t.Context(), other.Token)
	wantRejected(t, "ended session", err)
}

func TestDeletion(t *testing.T) {
	s, device := newService(t), accounttest.NewDevice()
	session, _ := signUp(t, s, device)
	keeper, _ := signUp(t, s, accounttest.NewDevice())
	a := session.Account
	for id, owner := range map[string]string{"mine": a.ID, "theirs": keeper.Account.ID} {
		_, err := s.db.Writer().Exec(
			`INSERT INTO paste (id, detected_language, content, size_bytes, expires_at, created_at, account_id)
			 VALUES (?, 'x', 'x', 1, '2099-01-01T00:00:00Z', '2026-01-01T00:00:00Z', ?)`, id, owner,
		)
		if err != nil {
			t.Fatal(err)
		}
	}
	var deleted []string
	s.SetPasteDeleteHook(func(id string) { deleted = append(deleted, id) })

	due, err := s.ScheduleDeletion(t.Context(), a.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = s.Session(t.Context(), session.Token)
	wantRejected(t, "session of a deleted account", err)
	if _, err := s.ByUsername(t.Context(), a.Username); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("profile of a deleted account: %v", err)
	}

	if err := s.Sweep(t.Context(), due.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	again, err := signIn(t, s, device)
	if err != nil || again.Account.DeletionDueAt == nil {
		t.Fatalf("signing in before the time is up: %+v, %v", again, err)
	}
	if err := s.Restore(t.Context(), a.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Sweep(t.Context(), due.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ByUsername(t.Context(), a.Username); err != nil {
		t.Errorf("restored account: %v", err)
	}

	due, _ = s.ScheduleDeletion(t.Context(), a.ID)
	if err := s.Sweep(t.Context(), due); err != nil {
		t.Fatal(err)
	}
	_, err = signIn(t, s, device)
	wantRejected(t, "after the time is up", err)
	if !slices.Equal(deleted, []string{"mine"}) {
		t.Errorf("deleted pastes = %v", deleted)
	}
	for _, table := range []string{"passkey", "recovery_code", "session", "terms_acceptance", "paste"} {
		var n int
		err := s.db.Writer().QueryRow("SELECT count(*) FROM "+table+" WHERE account_id = ?", a.ID).Scan(&n)
		if err != nil || n != 0 {
			t.Errorf("%s still has %d rows, %v", table, n, err)
		}
	}
}

func TestNames(t *testing.T) {
	for _, list := range [][]string{adjectives, nouns} {
		sorted := slices.Clone(list)
		slices.Sort(sorted)
		if len(slices.Compact(sorted)) != len(list) {
			t.Error("a word is listed twice")
		}
	}
	if n := len(adjectives) * len(nouns); n < 15_000 {
		t.Errorf("only %d names", n)
	}
	if parts := strings.Split(randomName(3), "-"); len(parts) != 3 {
		t.Errorf("got %v", parts)
	}
}

func TestDeviceName(t *testing.T) {
	for ua, want := range map[string]string{
		"":     "Unknown device",
		chrome: "Chrome on macOS",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Mobile/15E148 Safari/604.1": "Safari on iOS",
	} {
		if got := deviceName(ua); got != want {
			t.Errorf("deviceName(%q) = %q, want %q", ua, got, want)
		}
	}
}
