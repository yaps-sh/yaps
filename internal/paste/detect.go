package paste

import (
	"encoding/json"
	"strings"

	"github.com/alecthomas/chroma/v3/lexers"
)

const plaintext = "plaintext"

// detectLanguage goes by the filename, and recognizes JSON because it can be
// checked for certain. It doesn't guess from other content: showing a paste as
// plain text is better than coloring it as the wrong language.
func detectLanguage(filename *string, content string) string {
	if filename != nil && *filename != "" {
		if lexer := lexers.Match(*filename); lexer != nil {
			return lexer.Config().Name
		}
	}
	if isJSON(content) {
		return "JSON"
	}
	return plaintext
}

// isJSON reports whether content is a JSON object or array. Other JSON values,
// like a bare number, are more likely to be plain text.
func isJSON(content string) bool {
	content = strings.TrimSpace(content)
	if content == "" || (content[0] != '{' && content[0] != '[') {
		return false
	}
	return json.Valid([]byte(content))
}
