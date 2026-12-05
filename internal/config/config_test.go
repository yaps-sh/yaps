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

func TestValidateRejectsRelativeBaseURL(t *testing.T) {
	c := defaults()
	c.HTTP.BaseURL = "yaps.sh"
	if err := c.Validate(); err == nil {
		t.Fatal("expected an error for a base_url without a scheme")
	}
}
