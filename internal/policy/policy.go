// Package policy holds an instance's terms of service and privacy policy: the
// templates they come from, the versions they went through, and which version is
// in force.
package policy

import (
	"cmp"
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"text/template"
	"time"

	"github.com/dustin/go-humanize/english"
	"github.com/yaps-sh/yaps/internal/config"
	"github.com/yaps-sh/yaps/internal/database"
	"github.com/yaps-sh/yaps/internal/database/sqlc"
)

//go:embed terms.md.tmpl
var termsTemplate string

//go:embed privacy.md.tmpl
var privacyTemplate string

// Version is the terms and privacy policy as Markdown. Its name is the date it
// takes effect, like 2027-01-31.
type Version struct {
	Name    string
	Terms   string
	Privacy string
}

type Service struct {
	db *database.Database
	// latest is the version in the config. It may take effect in the future, and
	// then previous is in force until it does.
	latest   Version
	previous *Version
	now      func() time.Time
}

// New reads the policies from the config and stores them, so this version stays
// readable after the next one replaces it.
func New(ctx context.Context, db *database.Database, cfg *config.Config, accounts bool) (*Service, error) {
	latest, err := render(cfg, accounts)
	if err != nil {
		return nil, err
	}
	s := &Service{db: db, latest: *latest, now: time.Now}

	stored, err := db.ReadQueries.GetPolicyVersion(ctx, latest.Name)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("failed to read policy: %w", err)
	}
	if err == nil && latest.Name <= s.today() && (stored.Terms != latest.Terms || stored.Privacy != latest.Privacy) {
		slog.WarnContext(
			ctx, "the terms or privacy policy changed but policies.effective_date didn't, so nobody is asked to accept them again",
			"policies.effective_date", latest.Name,
		)
	}
	if err := db.WriteQueries.SavePolicyVersion(
		ctx, sqlc.SavePolicyVersionParams{Version: latest.Name, Terms: latest.Terms, Privacy: latest.Privacy},
	); err != nil {
		return nil, fmt.Errorf("failed to store policy: %w", err)
	}
	if err := db.WriteQueries.DropPlannedPolicyVersions(
		ctx, sqlc.DropPlannedPolicyVersionsParams{Today: s.today(), Latest: latest.Name},
	); err != nil {
		return nil, fmt.Errorf("failed to drop planned policies: %w", err)
	}

	if latest.Name > s.today() {
		row, err := db.ReadQueries.GetPolicyInForce(ctx, s.today())
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("failed to read policy: %w", err)
		}
		if err == nil {
			s.previous = &Version{Name: row.Version, Terms: row.Terms, Privacy: row.Privacy}
		}
	}
	return s, nil
}

func (s *Service) today() string {
	return s.now().UTC().Format(time.DateOnly)
}

// InForce is the version that applies today. The first one ever applies before
// its date too, because there is nothing else to show.
func (s *Service) InForce() Version {
	if s.previous != nil && s.latest.Name > s.today() {
		return *s.previous
	}
	return s.latest
}

// Upcoming is the date the terms change, or empty when no change is coming.
func (s *Service) Upcoming() string {
	if s.previous != nil && s.latest.Name > s.today() {
		return s.latest.Name
	}
	return ""
}

// Get returns a version by name, or sql.ErrNoRows. Versions that never became
// public can't be read.
func (s *Service) Get(ctx context.Context, name string) (*Version, error) {
	if name == s.latest.Name {
		v := s.latest
		return &v, nil
	}
	if name > s.today() {
		return nil, sql.ErrNoRows
	}
	row, err := s.db.ReadQueries.GetPolicyVersion(ctx, name)
	if err != nil {
		return nil, err
	}
	return &Version{Name: row.Version, Terms: row.Terms, Privacy: row.Privacy}, nil
}

// Earlier lists the versions before the given one, newest first.
func (s *Service) Earlier(ctx context.Context, name string) ([]string, error) {
	names, err := s.db.ReadQueries.ListPolicyVersions(ctx, s.today())
	if err != nil {
		return nil, err
	}
	var out []string
	for _, n := range names {
		if n < name {
			out = append(out, n)
		}
	}
	return out, nil
}

type fields struct {
	config.PoliciesConfig
	Site            string
	Date            string
	Contact         string
	Accounts        bool
	HTTPS           bool
	AnonymousExpiry string
	AccountExpiry   string
	RateLimitMemory string
}

func render(cfg *config.Config, accounts bool) (*Version, error) {
	effective, err := time.Parse(time.DateOnly, cfg.Policies.EffectiveDate)
	if err != nil {
		return nil, fmt.Errorf("policies.effective_date: %w", err)
	}
	limits := cfg.HTTP.RateLimits
	memory := time.Duration(max(limits.Create.Window, limits.Signup.Window, limits.Signin.Window))
	f := fields{
		PoliciesConfig:  cfg.Policies,
		Site:            cfg.SiteName(),
		Date:            effective.Format("January 2, 2006"),
		Contact:         contact(cfg),
		Accounts:        accounts,
		HTTPS:           strings.HasPrefix(strings.ToLower(cfg.HTTP.BaseURL), "https://"),
		AnonymousExpiry: duration(time.Duration(cfg.Paste.Defaults.Anonymous.ExpiryLength)),
		AccountExpiry:   duration(time.Duration(cfg.Paste.Defaults.Authenticated.ExpiryLength)),
		// The limiter counts in windows and needs the previous one as well.
		RateLimitMemory: duration(2 * memory),
	}
	f.Operator = cmp.Or(f.Operator, "the operator of this instance")

	v := &Version{Name: cfg.Policies.EffectiveDate}
	if v.Terms, err = document(cfg.Policies.TermsFile, termsTemplate, f); err != nil {
		return nil, fmt.Errorf("terms of service: %w", err)
	}
	if v.Privacy, err = document(cfg.Policies.PrivacyFile, privacyTemplate, f); err != nil {
		return nil, fmt.Errorf("privacy policy: %w", err)
	}
	return v, nil
}

// document fills in the operator's own file, or the built-in template without one.
func document(file, builtIn string, f fields) (string, error) {
	name, text := "built-in", builtIn
	if file != "" {
		content, err := os.ReadFile(file)
		if err != nil {
			return "", err
		}
		name, text = file, string(content)
	}
	tmpl, err := template.New(name).Parse(text)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	err = tmpl.Execute(&b, f)
	return b.String(), err
}

func contact(cfg *config.Config) string {
	var ways []string
	if cfg.HTTP.ContactURL != "" {
		ways = append(ways, fmt.Sprintf("[contact us](<%s>)", cfg.HTTP.ContactURL))
	}
	if cfg.Policies.Email != "" {
		link := url.URL{Scheme: "mailto", Opaque: cfg.Policies.Email}
		ways = append(ways, fmt.Sprintf("[%s](<%s>)", cfg.Policies.Email, link.String()))
	}
	return strings.Join(ways, " or ")
}

func duration(d time.Duration) string {
	const day = 24 * time.Hour
	switch {
	case d >= 365*day:
		return english.Plural(int(d/(365*day)), "year", "")
	case d >= 2*day:
		return english.Plural(int(d/day), "day", "")
	case d >= time.Hour:
		return english.Plural(int(d/time.Hour), "hour", "")
	default:
		return english.Plural(max(int(d/time.Minute), 1), "minute", "")
	}
}
