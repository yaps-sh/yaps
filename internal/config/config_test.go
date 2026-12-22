package config

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func TestSiteName(t *testing.T) {
	tests := []struct {
		baseURL, siteName, want string
	}{
		{"https://yaps.sh", "", "yaps.sh"},
		{"https://paste.example.com/", "", "paste.example.com"},
		{"http://localhost:3000", "", "localhost:3000"},
		{"https://paste.example.com", "  Acme Paste ", "Acme Paste"},
	}
	for _, tt := range tests {
		c := defaults()
		c.HTTP.BaseURL = tt.baseURL
		c.HTTP.SiteName = tt.siteName
		if got := c.SiteName(); got != tt.want {
			t.Errorf("SiteName(base_url=%q, site_name=%q) = %q, want %q", tt.baseURL, tt.siteName, got, tt.want)
		}
	}
}

func TestValidateBaseURL(t *testing.T) {
	for _, bad := range []string{"yaps.sh", "//yaps.sh", "ftp://yaps.sh", "https://", "https://:3000", "localhost:3000"} {
		c := defaults()
		c.HTTP.BaseURL = bad
		if err := c.Validate(); err == nil {
			t.Errorf("base_url %q should be rejected", bad)
		}
	}
	for _, good := range []string{"https://yaps.sh", "http://localhost:3000", "https://paste.example.com/"} {
		c := defaults()
		c.HTTP.BaseURL = good
		if err := c.Validate(); err != nil {
			t.Errorf("base_url %q should be accepted: %v", good, err)
		}
	}
}

func TestValidateListenAddr(t *testing.T) {
	for _, bad := range []string{"", "3000", ":", ":0", ":http", ":70000", "127.0.0.1", "::1:3000"} {
		c := defaults()
		c.HTTP.ListenAddr = bad
		if err := c.Validate(); err == nil {
			t.Errorf("listen_addr %q should be rejected", bad)
		}
	}
	for _, good := range []string{":3000", "127.0.0.1:8080", "[::1]:3000", "localhost:3000"} {
		c := defaults()
		c.HTTP.ListenAddr = good
		if err := c.Validate(); err != nil {
			t.Errorf("listen_addr %q should be accepted: %v", good, err)
		}
	}
}

func TestValidateAccounts(t *testing.T) {
	open := func(baseURL, contact string) error {
		c := defaults()
		c.Accounts.Signups = SignupsOpen
		c.HTTP.BaseURL = baseURL
		c.HTTP.ContactURL = contact
		return c.Validate()
	}
	const contact = "https://discord.gg/example"
	for _, good := range []string{"https://yaps.sh", "http://localhost:3000", "http://yaps.localhost"} {
		if err := open(good, contact); err != nil {
			t.Errorf("open sign-ups on %s should be accepted: %v", good, err)
		}
	}
	for _, bad := range []string{"http://yaps.sh", "http://192.168.1.5:3000", "https://192.168.1.5"} {
		if err := open(bad, contact); err == nil {
			t.Errorf("open sign-ups on %s should be rejected, passkeys don't work there", bad)
		}
	}
	if err := open("https://yaps.sh", ""); err == nil {
		t.Error("open sign-ups without a contact link should be rejected")
	}

	c := defaults()
	c.Accounts.Signups = "invite"
	if err := c.Validate(); err == nil {
		t.Error("an unknown signups value should be rejected")
	}
}

func TestValidateContactURL(t *testing.T) {
	for _, bad := range []string{"discord.gg/example", "javascript:alert(1)", "mailto:", "https://", "you@example.com"} {
		if err := validateContactURL(bad); err == nil {
			t.Errorf("contact_url %q should be rejected", bad)
		}
	}
	for _, good := range []string{"", "https://discord.gg/example", "mailto:you@example.com"} {
		if err := validateContactURL(good); err != nil {
			t.Errorf("contact_url %q should be accepted: %v", good, err)
		}
	}
}

func TestValidatePolicies(t *testing.T) {
	c := defaults()
	c.Policies.Enabled = true
	c.Policies.Email = "legal@example.com"
	for version, ok := range map[string]bool{"2027-01-31": true, "": false, "31 Jan 2027": false, "2027-02-31": false} {
		c.Policies.Version = version
		if err := c.Validate(); (err == nil) != ok {
			t.Errorf("version %q: got error %v, want accepted = %v", version, err, ok)
		}
	}
	c.Policies.Version = "2027-01-31"
	c.Policies.Email = ""
	if err := c.Validate(); err == nil {
		t.Error("policies without any contact should be rejected")
	}
}

const examplePath = "../../config.example.toml"

// The example promises to list the defaults, so it has to change with them.
func TestExampleConfigMatchesDefaults(t *testing.T) {
	got, err := Load(examplePath)
	if err != nil {
		t.Fatal(err)
	}
	if want := defaults(); !reflect.DeepEqual(got, want) {
		t.Errorf("config.example.toml doesn't match the defaults\n got %+v\nwant %+v", got, want)
	}
}

// Every setting has to be in the example, and the commented-out ones have to
// work when someone uncomments them.
func TestExampleConfigIsComplete(t *testing.T) {
	data, err := os.ReadFile(examplePath)
	if err != nil {
		t.Fatal(err)
	}
	data = regexp.MustCompile(`(?m)^#(\w+ = |\[)`).ReplaceAll(data, []byte("$1"))
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("example with every setting uncommented: %v", err)
	}
	if cfg.HTTP.SiteName == "" || cfg.HTTP.ClientIPHeader == nil {
		t.Error("the commented-out settings were not uncommented, so this test checks nothing")
	}

	var raw map[string]any
	if err := toml.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	checkKeys(t, reflect.TypeFor[Config](), raw, "")
}

func checkKeys(t *testing.T, typ reflect.Type, table map[string]any, prefix string) {
	t.Helper()
	for i := range typ.NumField() {
		field := typ.Field(i)
		key := field.Tag.Get("toml")
		value, ok := table[key]
		if !ok {
			t.Errorf("config.example.toml is missing %s%s", prefix, key)
			continue
		}
		if sub, ok := value.(map[string]any); ok {
			checkKeys(t, field.Type, sub, prefix+key+".")
		}
	}
}
