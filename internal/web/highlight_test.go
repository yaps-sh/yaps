package web

import (
	"strings"
	"testing"
	"time"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
)

func TestResolveLexer(t *testing.T) {
	tests := []struct {
		lang, ext, want string
	}{
		{
			lang: "Go",
			want: "Go",
		},
		{
			lang: "python",
			want: "Python",
		},
		{
			lang: "plaintext",
			ext:  "rs",
			want: "Rust",
		},
		{
			lang: "no such language",
			want: lexers.Fallback.Config().Name,
		},
	}
	for _, tt := range tests {
		got := resolveLexer(tt.lang, tt.ext).Config().Name
		if got != tt.want {
			t.Errorf("resolveLexer(%q, %q) = %q, want %q", tt.lang, tt.ext, got, tt.want)
		}
	}
}

func TestHighlight(t *testing.T) {
	out, err := highlight("Go", "", "package main\n\nfunc main() {}\n")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `class="kn"`) {
		t.Errorf("expected Go keyword markup, got %s", out)
	}
}

func TestHighlightFallsBackToPlainTextOnLexerFailure(t *testing.T) {
	original := chroma.MatchTimeout
	chroma.MatchTimeout = time.Millisecond
	t.Cleanup(func() { chroma.MatchTimeout = original })

	// A catastrophically backtracking rule times out, which chroma reports as
	// a formatting error.
	slow, err := chroma.NewLexer(&chroma.Config{Name: "yaps-test-slow"}, func() chroma.Rules {
		return chroma.Rules{"root": {{
			Pattern: `(a+)+b`,
			Type:    chroma.Text,
		}}}
	})
	if err != nil {
		t.Fatal(err)
	}
	lexers.Register(slow)

	content := strings.Repeat("a", 64)
	if _, err := format(slow, content); err == nil {
		t.Fatal("expected the slow lexer to fail")
	}

	out, err := highlight("yaps-test-slow", "", content)
	if err != nil {
		t.Fatalf("expected highlight to fall back to plain text, got %v", err)
	}
	if !strings.Contains(out, content) {
		t.Errorf("expected plain text output to contain the content, got %s", out)
	}
}
