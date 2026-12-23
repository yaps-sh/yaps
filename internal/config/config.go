package config

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/dustin/go-humanize"
	"github.com/pelletier/go-toml/v2"
)

type Config struct {
	Database DatabaseConfig `toml:"database"`
	HTTP     HTTPConfig     `toml:"http"`
	Accounts AccountsConfig `toml:"accounts"`
	Alerts   AlertsConfig   `toml:"alerts"`
	Policies PoliciesConfig `toml:"policies"`
	Log      LogConfig      `toml:"log"`
	Paste    PasteConfig    `toml:"paste"`
}

const (
	SignupsOff    = "off"
	SignupsInvite = "invite"
	SignupsOpen   = "open"

	AlertsDiscord = "discord"
	AlertsJSON    = "json"
)

type AccountsConfig struct {
	Signups string `toml:"signups"`
	// NewAdminLink writes an admin link to the log even if there is an admin.
	NewAdminLink bool `toml:"new_admin_link"`
}

type AlertsConfig struct {
	WebhookURL string `toml:"webhook_url"`
	Format     string `toml:"format"`
}

type PoliciesConfig struct {
	Enabled       bool   `toml:"enabled"`
	EffectiveDate string `toml:"effective_date"`
	Operator      string `toml:"operator"`
	Providers     string `toml:"providers"`
	TermsFile     string `toml:"terms_file"`
	PrivacyFile   string `toml:"privacy_file"`
}

type LogConfig struct {
	Level string `toml:"level"`
}

type DatabaseConfig struct {
	Path string `toml:"path"`
}

type HTTPConfig struct {
	ListenAddr     string           `toml:"listen_addr"`
	BaseURL        string           `toml:"base_url"`
	SiteName       string           `toml:"site_name"`
	ContactURL     string           `toml:"contact_url"`
	ClientIPHeader *string          `toml:"client_ip_header"`
	RateLimits     RateLimitsConfig `toml:"ratelimits"`
}

type RateLimitsConfig struct {
	Create RateLimitConfig `toml:"create"`
	Signup RateLimitConfig `toml:"signup"`
	Signin RateLimitConfig `toml:"signin"`
	Report RateLimitConfig `toml:"report"`
}

// RateLimitConfig allows each client MaxRequests per Window. A MaxRequests of 0
// turns the limit off.
type RateLimitConfig struct {
	MaxRequests int      `toml:"max_requests"`
	Window      Duration `toml:"window"`
}

type PasteConfig struct {
	IDLength int                 `toml:"id_length"`
	Defaults PasteDefaultsConfig `toml:"defaults"`
}

type PasteDefaultsConfig struct {
	Anonymous     PasteTierConfig `toml:"anonymous"`
	Authenticated PasteTierConfig `toml:"authenticated"`
}

type PasteTierConfig struct {
	ExpiryLength Duration `toml:"expiry_length"`
	MaxSize      ByteSize `toml:"max_size"`
}

func defaults() *Config {
	return &Config{
		Database: DatabaseConfig{
			Path: "data/yaps.db",
		},
		HTTP: HTTPConfig{
			ListenAddr:     ":3000",
			BaseURL:        "http://localhost:3000",
			ClientIPHeader: nil,
			RateLimits: RateLimitsConfig{
				Create: RateLimitConfig{
					MaxRequests: 60,
					Window:      mustParseDuration("1h"),
				},
				Signup: RateLimitConfig{
					MaxRequests: 10,
					Window:      mustParseDuration("1h"),
				},
				Signin: RateLimitConfig{
					MaxRequests: 60,
					Window:      mustParseDuration("15m"),
				},
				Report: RateLimitConfig{
					MaxRequests: 10,
					Window:      mustParseDuration("1h"),
				},
			},
		},
		Accounts: AccountsConfig{
			Signups: SignupsOff,
		},
		Alerts: AlertsConfig{
			Format: AlertsDiscord,
		},
		Log: LogConfig{
			Level: "info",
		},
		Paste: PasteConfig{
			IDLength: 10,
			Defaults: PasteDefaultsConfig{
				Anonymous: PasteTierConfig{
					ExpiryLength: mustParseDuration("720h"),
					MaxSize:      mustParseByteSize("512KB"),
				},
				Authenticated: PasteTierConfig{
					ExpiryLength: mustParseDuration("8765h"),
					MaxSize:      mustParseByteSize("2MB"),
				},
			},
		},
	}
}

func (c *Config) Validate() error {
	if c.Database.Path == "" {
		return fmt.Errorf("database.path must not be empty")
	}
	if err := validateListenAddr(c.HTTP.ListenAddr); err != nil {
		return fmt.Errorf("http.listen_addr: %w", err)
	}
	if c.HTTP.BaseURL == "" {
		return fmt.Errorf("http.base_url must not be empty")
	}
	if u, err := url.Parse(c.HTTP.BaseURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return fmt.Errorf("http.base_url must be an absolute URL like https://paste.example.com, got %q", c.HTTP.BaseURL)
	}
	for name, limit := range map[string]RateLimitConfig{
		"create": c.HTTP.RateLimits.Create,
		"signup": c.HTTP.RateLimits.Signup,
		"signin": c.HTTP.RateLimits.Signin,
		"report": c.HTTP.RateLimits.Report,
	} {
		if limit.MaxRequests < 0 {
			return fmt.Errorf("http.ratelimits.%s.max_requests must be 0 (off) or more, got %d", name, limit.MaxRequests)
		}

		if limit.Window <= 0 {
			return fmt.Errorf("http.ratelimits.%s.window must be greater than zero", name)
		}
	}

	if err := validateContactURL(c.HTTP.ContactURL); err != nil {
		return fmt.Errorf("http.contact_url: %w", err)
	}
	if err := c.validateAccounts(); err != nil {
		return err
	}

	if err := c.Alerts.validate(); err != nil {
		return err
	}

	if err := c.validatePolicies(); err != nil {
		return err
	}
	if c.Paste.IDLength <= 0 {
		return fmt.Errorf("paste.id_length must be greater than zero, got %d", c.Paste.IDLength)
	}
	for name, tier := range map[string]PasteTierConfig{
		"anonymous":     c.Paste.Defaults.Anonymous,
		"authenticated": c.Paste.Defaults.Authenticated,
	} {
		if tier.MaxSize <= 0 {
			return fmt.Errorf("paste.defaults.%s.max_size must be greater than zero", name)
		}
		if tier.ExpiryLength <= 0 {
			return fmt.Errorf("paste.defaults.%s.expiry_length must be greater than zero", name)
		}
	}

	if _, err := parseLogLevel(c.Log.Level); err != nil {
		return fmt.Errorf("log.level: %w", err)
	}

	return nil
}

func validateContactURL(contact string) error {
	if contact == "" {
		return nil
	}

	u, err := url.Parse(contact)
	switch {
	case err != nil:
	case (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "":
		return nil
	case u.Scheme == "mailto" && u.Opaque != "":
		return nil
	}

	return fmt.Errorf("must be a link like https://example.com/contact or mailto:you@example.com, got %q", contact)
}

func (a AlertsConfig) validate() error {
	if a.Format != AlertsDiscord && a.Format != AlertsJSON {
		return fmt.Errorf("alerts.format must be %q or %q, got %q", AlertsDiscord, AlertsJSON, a.Format)
	}

	if a.WebhookURL == "" {
		return nil
	}

	u, err := url.Parse(a.WebhookURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		// The URL is a secret, so it isn't in the message.
		return errors.New("alerts.webhook_url must be a link that starts with https://")
	}

	return nil
}

func (c *Config) validateAccounts() error {
	switch c.Accounts.Signups {
	case SignupsOff:
		return nil
	case SignupsOpen, SignupsInvite:
	default:
		return fmt.Errorf(
			"accounts.signups must be %q, %q or %q, got %q", SignupsOpen, SignupsInvite, SignupsOff, c.Accounts.Signups,
		)
	}

	if err := c.PasskeySupport(); err != nil {
		return fmt.Errorf("accounts.signups is %q, but %w", c.Accounts.Signups, err)
	}

	if c.HTTP.ContactURL == "" {
		return fmt.Errorf("accounts.signups is %q, so http.contact_url must be set for people to reach you", c.Accounts.Signups)
	}

	return nil
}

// PasskeySupport returns why passkeys can't work on http.base_url, or nil.
// Browsers need HTTPS on a domain, or localhost.
func (c *Config) PasskeySupport() error {
	u, err := url.Parse(c.HTTP.BaseURL)
	if err != nil {
		return err
	}

	host := u.Hostname()
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return nil
	}

	if net.ParseIP(host) != nil {
		return fmt.Errorf("passkeys need a domain name, and http.base_url (%s) is an IP address", c.HTTP.BaseURL)
	}

	if u.Scheme != "https" {
		return fmt.Errorf("passkeys need HTTPS, and http.base_url (%s) doesn't use it", c.HTTP.BaseURL)
	}

	return nil
}

func (c *Config) validatePolicies() error {
	if !c.Policies.Enabled {
		return nil
	}

	if _, err := time.Parse(time.DateOnly, c.Policies.EffectiveDate); err != nil {
		return fmt.Errorf("policies.effective_date must be the date the terms take effect, like \"2027-01-31\", got %q", c.Policies.EffectiveDate)
	}

	if c.HTTP.ContactURL == "" {
		return errors.New("policies are enabled, so http.contact_url must be set for people to reach you")
	}

	return nil
}

func validateListenAddr(addr string) error {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("must look like :3000 or 127.0.0.1:3000, got %q", addr)
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
		return fmt.Errorf("port must be between 1 and 65535, got %q", port)
	}
	return nil
}

// SiteName is the name the instance shows in page titles, link previews, the
// top bar and OG images. It defaults to the host of http.base_url, so
// https://yaps.sh shows "yaps.sh" and https://paste.example.com shows
// "paste.example.com".
func (c *Config) SiteName() string {
	if name := strings.TrimSpace(c.HTTP.SiteName); name != "" {
		return name
	}
	if u, err := url.Parse(c.HTTP.BaseURL); err == nil && u.Host != "" {
		return u.Host
	}
	return "yaps"
}

func (c *Config) LogLevel() slog.Level {
	lvl, err := parseLogLevel(c.Log.Level)
	if err != nil {
		return slog.LevelInfo
	}
	return lvl
}

func parseLogLevel(s string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info", "":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("invalid log level %q (want debug|info|warn|error)", s)
	}
}

func Load(path string) (*Config, error) {
	cfg := defaults()

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if err = cfg.Validate(); err != nil {
				return nil, fmt.Errorf("failed to validate config: %w", err)
			}
			return cfg, nil
		}
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	dec := toml.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	if err = dec.Decode(cfg); err != nil {
		return nil, fmt.Errorf("failed to decode config file: %w", err)
	}

	if err = cfg.Validate(); err != nil {
		return nil, fmt.Errorf("failed to validate config: %w", err)
	}

	return cfg, nil
}

type Duration time.Duration

func (d *Duration) UnmarshalText(b []byte) error {
	x, err := time.ParseDuration(string(b))
	if err != nil {
		return err
	}
	*d = Duration(x)
	return nil
}

func (d Duration) String() string {
	return time.Duration(d).String()
}

func mustParseDuration(s string) Duration {
	d, err := time.ParseDuration(s)
	if err != nil {
		panic(fmt.Sprintf("invalid hardcoded duration default %q: %v", s, err))
	}
	return Duration(d)
}

type ByteSize int64

func (b *ByteSize) UnmarshalText(text []byte) error {
	n, err := humanize.ParseBytes(string(text))
	if err != nil {
		return err
	}
	*b = ByteSize(n)
	return nil
}

func (b ByteSize) String() string {
	return humanize.Bytes(uint64(b))
}

func mustParseByteSize(s string) ByteSize {
	n, err := humanize.ParseBytes(s)
	if err != nil {
		panic(fmt.Sprintf("invalid hardcoded byte size default %q: %v", s, err))
	}
	return ByteSize(n)
}
