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
	onDelete := func(id string) { deleted = append(deleted, id) }

	due, err := s.ScheduleDeletion(t.Context(), a.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = s.Session(t.Context(), session.Token)
	wantRejected(t, "session of a deleted account", err)
	if _, err := s.ByUsername(t.Context(), a.Username); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("profile of a deleted account: %v", err)
	}

	if err := sweep(t.Context(), s.db, due.Add(-time.Minute), onDelete); err != nil {
		t.Fatal(err)
	}
	again, err := signIn(t, s, device)
	if err != nil || again.Account.DeletionDueAt == nil {
		t.Fatalf("signing in before the time is up: %+v, %v", again, err)
	}
	if err := s.Restore(t.Context(), a.ID); err != nil {
		t.Fatal(err)
	}
	if err := sweep(t.Context(), s.db, due.Add(time.Minute), onDelete); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ByUsername(t.Context(), a.Username); err != nil {
		t.Errorf("restored account: %v", err)
	}

	due, _ = s.ScheduleDeletion(t.Context(), a.ID)
	if err := sweep(t.Context(), s.db, due, onDelete); err != nil {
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
