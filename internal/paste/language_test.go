package paste

import (
	"testing"

	"github.com/alecthomas/chroma/v3/lexers"
)

// The editor sends lexer names, so each one has to be found again.
func TestLookupLanguageFindsEveryName(t *testing.T) {
	for _, lexer := range lexers.All() {
		name := lexer.Config().Name
		if got := LookupLanguage(name); got == nil || got.Config().Name != name {
			t.Errorf("LookupLanguage(%q) = %v", name, got)
		}
	}
}
