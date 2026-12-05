package templates

import (
	"strings"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
)

// LanguageOption is a selectable language in the paste language picker. Name is
// the chroma lexer name, which is what gets sent to the API and stored, and
// Aliases are extra search terms (e.g. "js", "py", "golang").
type LanguageOption struct {
	Name    string   `json:"name"`
	Aliases []string `json:"aliases,omitempty"`
}

// primaryLanguageKeys are looked up via lexers.Get, so they may be names or
// aliases. They are resolved to canonical lexer names so the common list and
// the full list never show the same language twice.
var primaryLanguageKeys = []string{
	"go", "python3", "javascript", "typescript", "json", "html", "css",
	"bash", "sql", "rust", "java", "c", "c++", "yaml", "markdown",
}

func languageOption(lexer chroma.Lexer) LanguageOption {
	cfg := lexer.Config()
	opt := LanguageOption{Name: cfg.Name}
	for _, alias := range cfg.Aliases {
		if !strings.EqualFold(alias, cfg.Name) {
			opt.Aliases = append(opt.Aliases, alias)
		}
	}
	return opt
}

// PrimaryLanguages returns the short list of commonly used languages shown at
// the top of the picker.
func PrimaryLanguages() []LanguageOption {
	seen := make(map[string]bool, len(primaryLanguageKeys))
	var out []LanguageOption
	for _, key := range primaryLanguageKeys {
		lexer := lexers.Get(key)
		if lexer == nil {
			continue
		}
		name := lexer.Config().Name
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, languageOption(lexer))
	}
	return out
}

// AllLanguages returns every other supported language, sorted
// case-insensitively, excluding those already in PrimaryLanguages.
func AllLanguages() []LanguageOption {
	primary := make(map[string]bool, len(primaryLanguageKeys))
	for _, opt := range PrimaryLanguages() {
		primary[opt.Name] = true
	}

	// lexers.All returns a copy already sorted case-insensitively by name.
	var rest []LanguageOption
	for _, lexer := range lexers.All() {
		if !primary[lexer.Config().Name] {
			rest = append(rest, languageOption(lexer))
		}
	}
	return rest
}
