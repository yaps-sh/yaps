package config

import "testing"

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
