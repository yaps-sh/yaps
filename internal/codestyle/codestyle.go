// Package codestyle holds the syntax colors, shared by the paste page and the
// preview images.
package codestyle

import "github.com/alecthomas/chroma/v3"

// The colors match the light and dark themes in web/static/app.css. Both styles
// go through newStyle so they define the same tokens, otherwise a color set only
// in the light one would leak into dark mode.
var (
	Light = newStyle("yaps-light", palette{
		bg:      "#ffffff",
		text:    "#17181a",
		muted:   "#6b6e73",
		lineNo:  "#85888d",
		keyword: "#a1254b",
		fn:      "#1f4fa8",
		str:     "#2f6b3c",
		value:   "#7a4b00",
	})
	Dark = newStyle("yaps-dark", palette{
		bg:      "#121314",
		text:    "#e6e6e6",
		muted:   "#8c8f95",
		lineNo:  "#6c6f74",
		keyword: "#f09ab4",
		fn:      "#9dbcf5",
		str:     "#9ccb9f",
		value:   "#e3bd7d",
	})
)

type palette struct {
	bg, text, muted, lineNo, keyword, fn, str, value string
}

func newStyle(name string, p palette) *chroma.Style {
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
