// Package policy handles the terms of service and privacy policy.
package policy

import (
	"cmp"
	_ "embed"
	"fmt"
	"os"
	"strings"
	"text/template"
	"time"

	"github.com/dustin/go-humanize/english"
	"github.com/yaps-sh/yaps/internal/config"
)

//go:embed terms.md.tmpl
var termsTemplate string

//go:embed privacy.md.tmpl
var privacyTemplate string

// Policies is what everyone has to accept. Changing Version asks them again.
type Policies struct {
	Version string
	Terms   string
	Privacy string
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

func New(cfg *config.Config, accounts bool) (*Policies, error) {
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
		Contact:         fmt.Sprintf("[contact us](<%s>)", cfg.HTTP.ContactURL),
		Accounts:        accounts,
		HTTPS:           strings.HasPrefix(strings.ToLower(cfg.HTTP.BaseURL), "https://"),
		AnonymousExpiry: duration(time.Duration(cfg.Paste.Defaults.Anonymous.ExpiryLength)),
		AccountExpiry:   duration(time.Duration(cfg.Paste.Defaults.Authenticated.ExpiryLength)),
		// The limiter also keeps the previous window.
		RateLimitMemory: duration(2 * memory),
	}

	f.Operator = cmp.Or(f.Operator, "the operator of this instance")

	p := &Policies{Version: cfg.Policies.EffectiveDate}
	if p.Terms, err = document(cfg.Policies.TermsFile, termsTemplate, f); err != nil {
		return nil, fmt.Errorf("terms of service: %w", err)
	}

	if p.Privacy, err = document(cfg.Policies.PrivacyFile, privacyTemplate, f); err != nil {
		return nil, fmt.Errorf("privacy policy: %w", err)
	}

	return p, nil
}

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
