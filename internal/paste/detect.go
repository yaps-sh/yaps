package paste

import (
	"encoding/json"
	"log/slog"
	"regexp"
	"strings"

	"github.com/alecthomas/chroma/v3/lexers"
)

const (
	plaintext = "plaintext"

	// maxDetectBytes is how much of a paste is looked at. The start is enough to
	// tell, and it keeps detection quick for pastes of any size.
	maxDetectBytes = 16 * 1024

	// minScore is how much evidence a language needs. Showing a paste as plain
	// text is better than coloring it as the wrong language.
	minScore = 2

	// certain is for markers that no other language would have.
	certain = 20
)

// Chroma has its own lexers.Analyse, but few of its lexers support it. It took
// English for GDScript3, and some of its patterns take minutes on long runs of
// blank lines. These patterns use Go's regexp, which always runs in linear time.

// pattern is a sign of a language. It counts once however often it matches.
type pattern struct {
	weight int
	re     *regexp.Regexp
}

type signature struct {
	language string // a chroma lexer name
	// extends adds the score of another language that this one is a superset of,
	// once a pattern of its own has matched.
	extends  string
	patterns []pattern
}

func p(weight int, expr string) pattern {
	return pattern{weight, regexp.MustCompile(`(?m)` + expr)}
}

// signatures is in order of preference: the first one wins a tie.
var signatures = []signature{
	{language: "markdown", patterns: []pattern{
		// Outweighs whatever language is inside the code block, even a certain one.
		p(2*certain, "^```[\\w+-]*\\s*$"),
		p(3, `^\s*[-*] \[[ xX]\] `),
		p(3, `^\|(\s*:?-+:?\s*\|)+\s*$`),
		p(2, `\[[^\]\n]+\]\((https?://|\.?/|#)[^)\s]*\)`),
		p(2, `^#{2,6} \S`),
		p(1, `^# \S`),
		p(1, `^\s*[-*] \S`),
		p(1, `\*\*[^*\s][^*\n]*\*\*`),
	}},
	{language: "Diff", patterns: []pattern{
		p(certain, `^diff --git `),
		p(certain, `^@@ -\d+(,\d+)? \+\d+(,\d+)? @@`),
	}},
	{language: "PHP", patterns: []pattern{
		p(certain, `<\?php\b`),
		p(3, `\$this->\w`),
		p(2, `^\s*\$\w+ = .*;\s*$`),
	}},
	{language: "XML", patterns: []pattern{
		p(certain, `\A\s*<\?xml\b`),
	}},
	{language: "HTML", patterns: []pattern{
		p(certain, `\A\s*(?i:<!doctype html|<html\b)`),
		p(2, `<(div|span|p|a|ul|ol|li|table|h[1-6]|script|style|head|body|form|img|button|input|section|nav)(\s[^<>]*)?>`),
		p(2, `</(div|span|p|a|ul|ol|li|table|h[1-6]|script|style|head|body|form|button|section|nav)>`),
	}},
	{language: "Go", patterns: []pattern{
		p(3, `^package \w+\s*$`),
		p(3, `^type \w+(\[.*\])? (struct|interface) ?\{`),
		p(3, `\bif err != nil \{`),
		p(3, `^func \(\w+ \*?\w+(\[.*\])?\) \w+\(`),
		p(2, `^func \w+(\[.*\])?\([^:>\n]*\)[^:>\n]*\{`),
		p(2, `^import (\(|"[\w./-]+")\s*$`),
		p(2, `\bfmt\.[A-Z]\w+\(`),
		p(1, `\w :?= (range|make\(|append\()`),
		p(1, `^\s*\w+(, \w+)* := `),
	}},
	{language: "Rust", patterns: []pattern{
		p(3, `^\s*(pub(\(\w+\))? )?(async |const |unsafe )*fn \w+(<.*>)?\(`),
		p(3, `\blet mut \w`),
		p(3, `\b(println|eprintln|vec|format|panic|assert_eq|assert)!\s*[(\[]`),
		p(3, `^\s*(pub )?use (std|core|crate|super|self|tokio|serde|anyhow)(::|;)`),
		p(2, `^\s*#!?\[(derive|cfg|test|allow|tokio)\b`),
		p(2, `^\s*impl(<.*>)? \w`),
		p(1, `&mut \w|\.unwrap\(\)`),
	}},
	{language: "Python", patterns: []pattern{
		p(3, `^\s*(async )?def \w+\(.*(\)\s*(->.*)?:|,|\()\s*(#.*)?$`),
		p(3, `^\s*class \w+(\(.*\))?:\s*$`),
		p(3, `^\s*from \.*[\w.]+ import [\w(*]`),
		p(3, `\bif __name__ == `),
		p(2, `^import \w+(\.\w+)* as \w+\s*$`),
		p(2, `^\s*(elif .*|except( .*)?|with .* as \w+):\s*$`),
		p(2, `^\s*print\(.*\)\s*$`),
		p(1, `^import \w+(\.\w+)*(, \w+)*\s*$`),
		p(1, `^\s*(if|for|while|else|try)\b.*:\s*$`),
		p(1, `\bself\.\w|\bNone\b|\bTrue\b|\bFalse\b`),
	}},
	{language: "JavaScript", patterns: []pattern{
		p(3, `\bconsole\.(log|error|warn|info|debug)\(`),
		p(3, `^\s*import .* from ['"]`),
		p(3, `^\s*export (default|const|let|async|function|class) `),
		p(3, `\bmodule\.exports\b`),
		p(2, `\bfunction\s*\*?\s*\w*\s*\([\w\s,.={}\[\]]*\)\s*\{`),
		p(2, `^\s*(const|let|var) ([\w$]+|\{[^=\n]*\}|\[[^=\n]*\]) = .*[;{(\[]\s*$`),
		p(2, `\b(document|window|localStorage)\.\w|\bJSON\.(parse|stringify)\(`),
		p(2, `(\)|\b\w+) => [{(\w]`),
		p(1, `^\s*(const|let|var) \{?[\w$, ]+\}? = `),
		p(1, `===|!==`),
		p(1, `\bawait \w|\basync (function|\()`),
	}},
	{language: "TypeScript", extends: "JavaScript", patterns: []pattern{
		p(3, `^\s*(export |import )type `),
		p(3, `\??: (string|number|boolean|void|any|unknown|never)(\[\])*\s*[;,)={|]`),
		p(2, `^\s*(export )?interface \w+(<.*>)?( extends .*)? \{\s*$`),
		p(2, `^\s*(private|public|protected|readonly) (readonly )?\w+\??: \w`),
		p(2, `\bas const\b`),
	}},
	{language: "Java", patterns: []pattern{
		p(3, `\bpublic static void main\(String`),
		p(3, `\bSystem\.(out|err)\.print`),
		p(3, `^import (static )?(java|javax|org|com)\.[\w.]+(\.\*)?;`),
		p(3, `^package [\w.]+;`),
		p(2, `^\s*@(Override|Autowired|Test|Service|Entity)\b`),
		p(2, `^\s*(public|private|protected)( static| final| abstract)* (class|interface|enum|record) \w+`),
		p(2, `^\s*(public|private|protected)( static| final)* [\w<>\[\], ]+ \w+\(.*\)( throws [\w, ]+)?\s*\{`),
	}},
	{language: "C#", patterns: []pattern{
		p(3, `^using (static )?[A-Z][\w.]*;`),
		p(3, `\bConsole\.(Write|Read)`),
		p(3, `\{ get; `),
		p(3, `\bstatic (async )?(void|int|Task) Main\(`),
		p(2, `^namespace [A-Z][\w.]*\s*[;{]?\s*$`),
		p(2, `^\s*(public|private|protected|internal)( static| sealed| abstract| partial)* (class|interface|enum|record|struct) \w+`),
		p(2, `^\s*(public|private|protected|internal)( static| async| override| virtual)* [\w<>\[\]?, ]+ \w+\(.*\)\s*$`),
		p(1, `\bvar \w+ = (new|await) `),
	}},
	{language: "C", patterns: []pattern{
		p(3, `^\s*#\s*include\s*[<"]`),
		p(3, `^\s*typedef (struct|enum|union)\b`),
		p(3, `\bint main\s*\(`),
		p(2, `^\s*#\s*define \w+`),
		p(2, `^(static |const |unsigned |extern |inline )*(int|char|void|float|double|long|size_t|bool|struct \w+)\s+\**\w+\s*\([^;\n]*\)\s*\{?\s*$`),
		p(1, `^\s*#\s*(ifdef|ifndef|endif)\b`),
		p(1, `\b(printf|malloc|free|sizeof|memcpy|strlen)\s*\(`),
		p(1, `^\s*(unsigned )?(int|char|float|double)\s+\*?\w+(\[\w*\])?\s*(=.*)?;`),
	}},
	{language: "C++", extends: "C", patterns: []pattern{
		p(3, `\bstd::\w`),
		p(3, `^\s*#\s*include\s*<(iostream|vector|string|map|memory|algorithm|functional|utility|c\w+)>`),
		p(3, `^\s*using namespace \w+;`),
		p(3, `^\s*template\s*<.*(typename|class)\b`),
		p(2, `\b(cout|cerr)\s*<<|\bcin\s*>>`),
		p(2, `^\s*(public|private|protected):\s*$`),
		p(2, `\bnullptr\b`),
	}},
	{language: "SQL", patterns: []pattern{
		p(3, `^\s*SELECT\s+[^;]+?\s+FROM\s+\S`),
		// In lower case it has to look like a column list, not an English sentence.
		p(3, `(?i)^\s*select\s+(distinct\s+)?(\*|\w+\(|[\w.]+\s*,)[^;]*?\s*\bfrom\s+\S`),
		p(3, `(?i)^\s*insert\s+into\s+\S+\s*(\(|values|select)`),
		p(3, `(?i)^\s*update\s+\S+\s+set\s+\S+\s*=`),
		p(3, `(?i)^\s*delete\s+from\s+\S+(\s+where\b|\s*;)`),
		p(3, `(?i)^\s*(create|alter|drop)\s+(or\s+replace\s+)?(unique\s+)?(table|index|view|trigger|function)\s+(if\s+(not\s+)?exists\s+)?["\w.]+\s*(\(|;|(on|as|add|drop|alter)\b)`),
		p(3, `(?i)^\s*with\s+\w+\s+as\s*\(\s*select\b`),
	}},
	{language: "Docker", patterns: []pattern{
		p(2, `^FROM \S+( AS \S+)?\s*$`),
		p(2, `^(RUN|CMD|COPY|ENTRYPOINT|WORKDIR|EXPOSE|ENV) \S`),
	}},
	{language: "Ruby", patterns: []pattern{
		p(3, `^\s*def (self\.)?\w+[?!]?(\(.*\))?\s*$`),
		p(3, `\bdo \|[\w, ]+\|`),
		p(3, `^\s*attr_(accessor|reader|writer) :`),
		p(2, `^\s*puts ["'\w]`),
		p(2, `^require(_relative)? ['"]`),
		p(1, `^\s*end\s*$`),
	}},
	{language: "Bash", patterns: []pattern{
		p(3, `^\s*(if|while|elif) (! )?\[\[? `),
		p(3, `^\s*export \w+=`),
		p(2, `^\s*(fi|done|esac)\s*$`),
		p(2, `;\s*(then|do)\s*$`),
		p(2, `^\s*(function )?[\w-]+\(\)\s*\{`),
		p(2, `^\s*(sudo \w|apt(-get)? (install|update)|curl (-|http)|git (clone|commit|push|pull|checkout|add) |npm (install|run|ci)\b|docker (run|build|compose|exec|pull) |pip3? install|mkdir -p |chmod [\d+]|kubectl \w|set -\w)`),
		p(1, `\$\([a-z]+ [^)]*\)`),
		p(1, `"\$\w+"|\$\{\w+\}`),
		p(1, `^\s*echo ["'$]`),
	}},
	{language: "CSS", patterns: []pattern{
		p(3, `^\s*[\w.#:*\[&>][^{}\n;()=]*\{\s*[\w-]+\s*:\s*[^;{}\n]+;`),
		p(2, `^\s*(color|margin|padding|display|width|height|position|(font|background|border)(-\w+)*)\s*:\s*[^;{}\n]+;`),
		p(2, `^\s*@(media|font-face|keyframes)\b`),
	}},
	{language: "YAML", patterns: []pattern{
		p(3, `^\s*(- )?[\w./-]+:[ \t]*\n\s+(- )?[\w./-]+:([ \t]|$)`),
		p(3, `^\s*[\w./-]+:[ \t]*\n\s*- [\w./-]+: \S`),
		p(2, `^(apiVersion|kind|services|jobs): ?`),
		p(2, `^[a-z_][\w-]*:[ \t]*\n[ \t]+- \S`),
		p(1, `^---\s*$`),
		p(1, `^[a-z_][\w-]*: \S.*\n[a-z_][\w-]*:`),
		p(1, `^[a-z_][\w-]*: \S.*\n[a-z_][\w-]*: \S.*\n[a-z_][\w-]*:`),
	}},
	{language: "TOML", patterns: []pattern{
		p(1, `^\[\[?[\w.-]+\]\]?\s*(#.*)?$`),
		p(1, `^[\w-]+ = (["'\d\[{]|true|false)`),
	}},
}

var shebang = regexp.MustCompile(`\A#!\s*\S*?/(?:env\s+(?:-S\s+)?)?([a-zA-Z]+)[\d.]*(?:\s|$)`)

// interpreters maps a shebang to a language where the names differ.
var interpreters = map[string]string{
	"sh": "Bash", "bash": "Bash", "zsh": "Bash", "dash": "Bash", "ksh": "Bash",
	"node": "JavaScript", "bun": "TypeScript", "deno": "TypeScript",
	"python": "Python", "pypy": "Python", "ruby": "Ruby", "perl": "Perl", "php": "PHP",
	"lua": "Lua", "fish": "Fish", "awk": "Awk", "pwsh": "PowerShell",
}

func detectLanguage(filename *string, content string) string {
	if filename != nil && *filename != "" {
		if lexer := lexers.Match(*filename); lexer != nil {
			slog.Debug("detected language from filename", "language", lexer.Config().Name)
			return lexer.Config().Name
		}
	}

	language := detectFromContent(content)
	slog.Debug("detected language from content", "language", language)
	return language
}

func detectFromContent(content string) string {
	content = strings.TrimPrefix(content, "\ufeff")
	if isJSON(content) {
		return "JSON"
	}

	if len(content) > maxDetectBytes {
		content = content[:maxDetectBytes]
	}
	content = strings.ReplaceAll(content, "\r\n", "\n")

	if m := shebang.FindStringSubmatch(content); m != nil {
		if language, ok := interpreters[m[1]]; ok {
			return language
		}
	}

	best, bestScore := plaintext, minScore-1
	scores := make(map[string]int, len(signatures))
	for _, sig := range signatures {
		score := 0
		for _, pat := range sig.patterns {
			if pat.re.MatchString(content) {
				score += pat.weight
			}
		}
		if score > 0 {
			score += scores[sig.extends]
		}
		scores[sig.language] = score
		if score > bestScore {
			best, bestScore = sig.language, score
		}
	}
	return best
}

// isJSON reports whether content is a JSON object or array. Other JSON values,
// like a bare number, are more likely to be plain text.
func isJSON(content string) bool {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" || (trimmed[0] != '{' && trimmed[0] != '[') {
		return false
	}
	return json.Valid([]byte(trimmed))
}
