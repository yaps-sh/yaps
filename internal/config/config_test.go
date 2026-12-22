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
