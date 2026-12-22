package web

import (
	"strings"

	"github.com/yuin/goldmark/v2/extension"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/renderer/html"
)

// renderMarkdown leaves out any HTML in the text.
func renderMarkdown(text string) (string, error) {
	source := []byte(text)
	doc := parser.New(parser.WithExtensions(extension.NewTableParser())).Parse(source)
	var b strings.Builder
	err := html.New(html.WithExtensions(extension.NewTableHTMLRenderer())).Render(&b, source, doc)
	return b.String(), err
}
