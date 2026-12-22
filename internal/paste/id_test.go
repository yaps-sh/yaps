package paste

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yaps-sh/yaps/internal/config"
	"github.com/yaps-sh/yaps/internal/database"
)

func TestGenerateIDUsesAlphabet(t *testing.T) {
	for range 1000 {
		id, err := generateID(10)
		if err != nil {
			t.Fatal(err)
		}
		if len(id) != 10 {
			t.Fatalf("len(%q) = %d, want 10", id, len(id))
		}
		for _, c := range id {
			if !strings.ContainsRune(idAlphabet, c) {
				t.Fatalf("id %q has %q, which is not in the alphabet", id, c)
			}
		}
	}
}

func TestIDAlphabetHasNoLookAlikes(t *testing.T) {
	if strings.ContainsAny(idAlphabet, "01ilo") {
		t.Fatalf("alphabet %q contains a look-alike character", idAlphabet)
	}
	if strings.ToLower(idAlphabet) != idAlphabet {
		t.Fatalf("alphabet %q has uppercase characters", idAlphabet)
	}
}

func TestGenerateIDIsRoughlyUniform(t *testing.T) {
	counts := make(map[rune]int)
	const n = 31000
	for range n / 10 {
		id, err := generateID(10)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range id {
			counts[c]++
		}
	}
	want := n / len(idAlphabet)
	for _, c := range idAlphabet {
		if got := counts[c]; got < want*7/10 || got > want*13/10 {
			t.Errorf("%q appeared %d times, want about %d", c, got, want)
		}
	}
}

func TestGenerateIDRejectsBadLength(t *testing.T) {
	if _, err := generateID(0); err == nil {
		t.Fatal("expected an error for length 0")
	}
}

func newTestPaste(t *testing.T) *Paste {
	t.Helper()
	db, err := database.New(context.Background(), config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "test.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(context.Background()) })
	return New(db)
}

func createParams() CreateParams {
	return CreateParams{
		Content:   "hello",
		ExpiresIn: time.Hour,
		IDLength:  10,
	}
}

func TestCreateRetriesOnCollision(t *testing.T) {
	p := newTestPaste(t)
	ctx := context.Background()

	ids := []string{"aaaaaaaaaa", "aaaaaaaaaa", "aaaaaaaaaa", "bbbbbbbbbb"}
	calls := 0
	newID = func(int) (string, error) {
		id := ids[calls]
		calls++
		return id, nil
	}
	t.Cleanup(func() { newID = generateID })

	first, err := p.Create(ctx, createParams())
	if err != nil {
		t.Fatal(err)
	}
	second, err := p.Create(ctx, createParams())
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != "aaaaaaaaaa" || second.ID != "bbbbbbbbbb" {
		t.Fatalf("got IDs %q and %q", first.ID, second.ID)
	}
	if calls != 4 {
		t.Fatalf("generator called %d times, want 4", calls)
	}
}

func TestCreateGivesUpAfterMaxAttempts(t *testing.T) {
	p := newTestPaste(t)
	ctx := context.Background()

	newID = func(int) (string, error) { return "aaaaaaaaaa", nil }
	t.Cleanup(func() { newID = generateID })

	if _, err := p.Create(ctx, createParams()); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Create(ctx, createParams()); err == nil {
		t.Fatal("expected an error when every ID collides")
	}
}

func TestOldMixedCaseIDsStillResolve(t *testing.T) {
	p := newTestPaste(t)
	ctx := context.Background()

	newID = func(int) (string, error) { return "AbC123xYz0", nil }
	t.Cleanup(func() { newID = generateID })

	if _, err := p.Create(ctx, createParams()); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Get(ctx, "AbC123xYz0", ""); err != nil {
		t.Fatalf("old-format ID did not resolve: %v", err)
	}
}
