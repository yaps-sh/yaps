package paste

import (
	"slices"
	"strings"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
)

// LookupLanguage finds a language by its name or one of its aliases, ignoring
// case, and returns nil when there is none. Unlike lexers.Get it doesn't match
// file names or extensions.
func LookupLanguage(name string) chroma.Lexer {
	lexer := lexers.Get(name)
	if lexer == nil {
		return nil
	}
	cfg := lexer.Config()
	same := func(s string) bool { return strings.EqualFold(s, name) }
	if !same(cfg.Name) && !slices.ContainsFunc(cfg.Aliases, same) {
		return nil
	}
	return lexer
}
