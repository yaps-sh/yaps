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
)

// The code colors match the light and dark themes in static/app.css. Both
// styles go through codeStyle so they define the same tokens, otherwise a color
// set only in the light one would leak into dark mode.
var (
	formatter  = html.New(html.WithClasses(true), html.WithLineNumbers(true))
	lightStyle = codeStyle("yaps-light", palette{
		bg: "#ffffff", text: "#17181a", muted: "#6b6e73", lineNo: "#85888d",
		keyword: "#a1254b", fn: "#1f4fa8", str: "#2f6b3c", value: "#7a4b00",
	})
	darkStyle = codeStyle("yaps-dark", palette{
		bg: "#121314", text: "#e6e6e6", muted: "#8c8f95", lineNo: "#6c6f74",
		keyword: "#f09ab4", fn: "#9dbcf5", str: "#9ccb9f", value: "#e3bd7d",
	})

	highlightCSSCache = sync.OnceValues(func() (string, error) {
		var buf strings.Builder
		if err := formatter.WriteCSS(&buf, lightStyle); err != nil {
			return "", err
		}
		buf.WriteString("@media (prefers-color-scheme: dark) {\n")
		if err := formatter.WriteCSS(&buf, darkStyle); err != nil {
			return "", err
		}
		buf.WriteString("}\n")
		return buf.String(), nil
	})
)

type palette struct {
	bg, text, muted, lineNo, keyword, fn, str, value string
}

func codeStyle(name string, p palette) *chroma.Style {
	return chroma.MustNewStyle(name, chroma.StyleEntries{
		chroma.Background:        p.text + " bg:" + p.bg,
		chroma.LineNumbers:       p.lineNo,
		chroma.Comment:           p.muted,
		chroma.CommentPreproc:    p.keyword,
		chroma.Keyword:           p.keyword,
		chroma.KeywordType:       p.value,
		chroma.KeywordConstant:   p.value,
		chroma.OperatorWord:      p.keyword,
		chroma.NameFunction:      p.fn,
		chroma.NameClass:         p.fn,
		chroma.NameBuiltin:       p.fn,
		chroma.NameDecorator:     p.fn,
		chroma.NameTag:           p.keyword,
		chroma.NameAttribute:     p.fn,
		chroma.NameConstant:      p.value,
		chroma.LiteralString:     p.str,
		chroma.LiteralNumber:     p.value,
		chroma.GenericHeading:    "bold",
		chroma.GenericSubheading: p.fn,
		chroma.GenericStrong:     "bold",
		chroma.GenericEmph:       "italic",
		chroma.GenericInserted:   p.str,
		chroma.GenericDeleted:    p.keyword,
	})
}

func cssETag(css string) string {
	sum := sha256.Sum256([]byte(css))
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
	if err := formatter.Format(&buf, lightStyle, iterator); err != nil {
		return "", err
	}

	return buf.String(), nil
}
