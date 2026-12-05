package templates

import (
	"slices"
	"testing"
)

func TestPrimaryLanguagesAreCanonicalNames(t *testing.T) {
	got := PrimaryLanguages()
	if len(got) != len(primaryLanguageKeys) {
		t.Fatalf("expected %d primary languages, got %d", len(primaryLanguageKeys), len(got))
	}
	names := make([]string, 0, len(got))
	for _, opt := range got {
		names = append(names, opt.Name)
	}
	for _, want := range []string{"Go", "Python", "JavaScript", "C++"} {
		if !slices.Contains(names, want) {
			t.Errorf("expected primary languages to contain %q, got %v", want, names)
		}
	}
}

func TestAllLanguagesExcludesPrimary(t *testing.T) {
	primary := map[string]bool{}
	for _, opt := range PrimaryLanguages() {
		primary[opt.Name] = true
	}
	seen := map[string]bool{}
	for _, opt := range AllLanguages() {
		if primary[opt.Name] {
			t.Errorf("%q appears in both primary and all languages", opt.Name)
		}
		if seen[opt.Name] {
			t.Errorf("%q appears twice in all languages", opt.Name)
		}
		seen[opt.Name] = true
	}
}

func TestLanguageOptionsIncludeAliases(t *testing.T) {
	for _, opt := range PrimaryLanguages() {
		if opt.Name == "JavaScript" {
			if !slices.Contains(opt.Aliases, "js") {
				t.Errorf("expected JavaScript aliases to include js, got %v", opt.Aliases)
			}
			return
		}
	}
	t.Fatal("JavaScript not found in primary languages")
}
