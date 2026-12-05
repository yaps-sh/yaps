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
	"github.com/alecthomas/chroma/v3/styles"
)

var (
	formatter = html.New(html.WithClasses(true), html.WithLineNumbers(true))
	style     = styles.Get("nord")

	highlightCSSCache = sync.OnceValues(func() (string, error) {
		var buf strings.Builder
		if err := formatter.WriteCSS(&buf, style); err != nil {
			return "", err
		}
		return buf.String(), nil
	})
)

func highlightCSSETag(css string) string {
	sum := sha256.Sum256([]byte(css))
	return fmt.Sprintf("\"%x\"", sum)
}

// renamedLexers maps lexer names that older chroma versions stored for pastes
// to the name chroma uses now, so those pastes keep their highlighting.
var renamedLexers = map[string]string{
	// chroma v3.0.0 folded "Go Text Template" into "Go Template".
	"Go Text Template": "Go Template",
}

func resolveLexer(lang, ext string) chroma.Lexer {
	if renamed, ok := renamedLexers[lang]; ok {
		lang = renamed
	}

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

func highlight(lang, ext, content string) (string, error) {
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
	if err := formatter.Format(&buf, style, iterator); err != nil {
		return "", err
	}

	return buf.String(), nil
}
