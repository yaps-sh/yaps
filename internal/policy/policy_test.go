package policy

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yaps-sh/yaps/internal/config"
	"github.com/yaps-sh/yaps/internal/database"
)

func newConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.Load(filepath.Join(t.TempDir(), "missing.toml"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.HTTP.BaseURL = "https://paste.example.com"
	cfg.HTTP.ContactURL = "https://chat.example.com/invite?a=1&b=(2)"
	cfg.Policies = config.PoliciesConfig{Enabled: true, Version: "2026-01-31"}
	return cfg
}

// The templates have to read well however much the operator filled in.
func TestTemplates(t *testing.T) {
	bare := newConfig(t)
	full := newConfig(t)
	full.Policies = config.PoliciesConfig{
		Enabled: true, Version: "2026-01-31", Operator: "Example Inc.", Email: "legal@example.com",
		PostalAddress: "1 Example Street", Jurisdiction: "Exampleland", ServerLocation: "Germany",
		Providers: "Example Hosting", CopyrightAgent: "Jane Doe", LogRetention: "30 days", BackupRetention: "14 days",
	}
	accountWords := []string{"passkey", "account", "username", "Private"}
	tests := []struct {
		name      string
		cfg       *config.Config
		accounts  bool
		want, not []string
	}{
		{"nothing filled in", bare, false, []string{"the operator of this instance", "](<https://chat.example.com/invite?a=1&b=(2)>)"}, accountWords},
		{"accounts", bare, true, accountWords, []string{"designated agent", "Our servers are in"}},
		{"everything filled in", full, true, []string{
			"Example Inc.", "mailto:legal@example.com", "1 Example Street", "Exampleland", "Germany", "Example Hosting", "Jane Doe", "30 days", "14 days",
		}, []string{"the operator of this instance"}},
	}
	for _, tt := range tests {
		v, err := render(tt.cfg, tt.accounts)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		text := v.Terms + v.Privacy
		for _, s := range tt.want {
			if !strings.Contains(text, s) {
				t.Errorf("%s: %q is missing", tt.name, s)
			}
		}
		for _, s := range append(tt.not, "{{", "<no value>", "\n\n\n\n") {
			if strings.Contains(text, s) {
				t.Errorf("%s: %q shouldn't be there", tt.name, s)
			}
		}
	}
}

func TestOwnFiles(t *testing.T) {
	cfg := newConfig(t)
	cfg.Policies.TermsFile = filepath.Join(t.TempDir(), "terms.md")
	if err := os.WriteFile(cfg.Policies.TermsFile, []byte("Be {{nice}}."), 0o600); err != nil {
		t.Fatal(err)
	}
	v, err := render(cfg, true)
	if err != nil {
		t.Fatal(err)
	}
	if v.Terms != "Be {{nice}}." || !strings.Contains(v.Privacy, "What we store") {
		t.Errorf("terms %q", v.Terms)
	}
	cfg.Policies.TermsFile += ".missing"
	if _, err := render(cfg, true); err == nil {
		t.Error("a missing file should be an error")
	}
}

func TestVersions(t *testing.T) {
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "yaps.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	cfg := newConfig(t)
	start := func(version string) *Service {
		t.Helper()
		cfg.Policies.Version = version
		s, err := New(ctx, db, cfg, true)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}

	if s := start("2999-01-31"); s.InForce().Name != "2999-01-31" || s.Upcoming() != "" {
		t.Error("the first version should apply before its date, with nothing to announce")
	}
	start("2026-01-31")
	s := start("2999-06-30")
	if s.InForce().Name != "2026-01-31" || s.Upcoming() != "2999-06-30" {
		t.Errorf("in force %s, upcoming %q", s.InForce().Name, s.Upcoming())
	}
	if _, err := s.Get(ctx, "2999-06-30"); err != nil {
		t.Errorf("the announced version can't be read: %v", err)
	}
	if _, err := s.Get(ctx, "2999-01-31"); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("a dropped version can be read: %v", err)
	}

	// The date passes while YAPS is running.
	s.now = func() time.Time { return time.Date(2999, 6, 30, 0, 0, 0, 0, time.UTC) }
	if s.InForce().Name != "2999-06-30" || s.Upcoming() != "" {
		t.Errorf("in force %s, upcoming %q", s.InForce().Name, s.Upcoming())
	}
	earlier, err := s.Earlier(ctx, "2999-06-30")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(earlier, []string{"2026-01-31"}) {
		t.Errorf("earlier versions: %v", earlier)
	}
}
