package web

import (
	"crypto/sha256"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/formatters/html"
	"github.com/alecthomas/chroma/v3/lexers"
	"github.com/yaps-sh/yaps/internal/codestyle"
)

var (
	formatter = html.New(html.WithClasses(true), html.WithLineNumbers(true))

	highlightCSSCache = sync.OnceValues(func() (string, error) {
		var buf strings.Builder
		if err := formatter.WriteCSS(&buf, codestyle.Light); err != nil {
			return "", err
		}
		buf.WriteString("@media (prefers-color-scheme: dark) {\n")
		if err := formatter.WriteCSS(&buf, codestyle.Dark); err != nil {
			return "", err
		}
		buf.WriteString("}\n")
		return buf.String(), nil
	})
)

func contentETag(content string) string {
	sum := sha256.Sum256([]byte(content))
	return fmt.Sprintf("\"%x\"", sum)
}

func resolveLexer(lang, ext string) chroma.Lexer {

	if ext != "" {
		slog.Debug("resolving lexer for extension", "ext", ext)
		if lexer := lexers.Get(ext); lexer != nil {
			slog.Debug("found lexer for extension", "ext", ext)
			return lexer
		}
	}

	if lexer := lexers.Get(lang); lexer != nil {
		slog.Debug("found lexer for language", "lang", lang)
		return lexer
	}

	slog.Debug("no lexer found for language or extension", "lang", lang, "ext", ext)
	return lexers.Fallback
}

// maxHighlight is where highlighting starts to take seconds of CPU per view.
const maxHighlight = 512_000

func highlight(lang, ext, content string) (string, error) {
	if len(content) > maxHighlight {
		return format(lexers.Fallback, content)
	}

	lexer := resolveLexer(lang, ext)
	out, err := format(lexer, content)
	if err != nil && lexer != lexers.Fallback {
		// Chroma reports a lexer failure, such as a regex match timeout on
		// pathological input, as a formatting error. Show the paste as plain
		// text rather than failing the whole page.
		slog.Warn("highlighting failed, falling back to plain text", "lexer", lexer.Config().Name, "err", err)
		return format(lexers.Fallback, content)
	}
	return out, err
}

func format(lexer chroma.Lexer, content string) (string, error) {
	iterator, err := chroma.Coalesce(lexer).Tokenise(content)
	if err != nil {
		return "", err
	}

	var buf strings.Builder
	if err := formatter.Format(&buf, codestyle.Light, iterator); err != nil {
		return "", err
	}

	return buf.String(), nil
}
