package paste

import (
	"strings"
	"testing"
	"time"

	"github.com/alecthomas/chroma/v3/lexers"
)

func TestDetectFromContent(t *testing.T) {
	tests := []struct{ name, want, content string }{
		{"go program", "Go", "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"hi\")\n}\n"},
		{"go function", "Go", "func add(a, b int) int {\n\treturn a + b\n}\n"},
		{"go method", "Go", "func (s *Server) Close() error {\n\treturn s.db.Close()\n}\n"},
		{"windows line endings", "Go", "package main\r\n\r\nfunc main() {}\r\n"},
		{"javascript", "JavaScript", "const x = 1;\nfunction foo() {\n  return x;\n}\n"},
		{"javascript one-liner", "JavaScript", "console.log('hi')"},
		{"react", "JavaScript", "import React from 'react';\n\nexport default function App() {\n  return <div>Hello</div>;\n}\n"},
		{"typescript", "TypeScript", "interface User {\n  name: string;\n  age?: number;\n}\n\nconst u: User = { name: 'a' };\n"},
		{"python", "Python", "def foo():\n    return 1\n\nprint(foo())\n"},
		{"python imports", "Python", "import os\nfrom pathlib import Path\n\nfor p in Path('.').iterdir():\n    print(p)\n"},
		{"sql", "SQL", "SELECT * FROM users WHERE id = 1;"},
		{"lower case sql", "SQL", "select id, name\nfrom users\nwhere id = 1"},
		{"create table", "SQL", "create table users (\n  id integer primary key\n);"},
		{"json object", "JSON", "{\"a\": 1, \"b\": [true, null]}"},
		{"json array", "JSON", "[\n  {\"a\": 1}\n]\n"},
		{"html", "HTML", "<!DOCTYPE html>\n<html><body><script>console.log(1)</script></body></html>"},
		{"html fragment", "HTML", "<div class=\"card\">\n  <p>Hello</p>\n</div>\n"},
		{"css", "CSS", ".card {\n  color: red;\n  margin: 0;\n}\n"},
		{"shebang", "Bash", "#!/usr/bin/env bash\necho hi\n"},
		{"python shebang", "Python", "#!/usr/bin/python3\nx = 1\n"},
		{"shell", "Bash", "if [ -z \"$HOME\" ]; then\n  echo \"no home\"\nfi\n"},
		{"rust", "Rust", "fn main() {\n    let mut x = 5;\n    println!(\"{}\", x);\n}\n"},
		{"java", "Java", "public class Main {\n    public static void main(String[] args) {\n        System.out.println(\"hi\");\n    }\n}\n"},
		{"c#", "C#", "using System;\n\npublic class User\n{\n    public string Name { get; set; }\n}\n"},
		{"c", "C", "#include <stdio.h>\n\nint main(void) {\n    printf(\"hi\\n\");\n    return 0;\n}\n"},
		{"c++", "C++", "#include <iostream>\n\nint main() {\n    std::cout << \"hi\";\n}\n"},
		{"yaml", "YAML", "services:\n  yaps:\n    image: yaps\n    ports:\n      - \"3000:3000\"\n"},
		{"markdown", "markdown", "# Title\n\nSome text with a [link](https://example.com).\n\n- one\n- two\n"},
		{"markdown around code", "markdown", "Run this:\n\n```go\npackage main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println() }\n```\n"},
		{"markdown around php", "markdown", "```php\n<?php\n$x = 1;\n$this->run();\n```\n"},
		{"markdown around a diff", "markdown", "```diff\ndiff --git a/x b/x\n@@ -1,2 +1,2 @@\n-a\n+b\n```\n"},
		{"markdown around html", "markdown", "```html\n<!DOCTYPE html>\n<html><body></body></html>\n```\n"},
		{"diff of markdown", "Diff", "diff --git a/x.md b/x.md\n@@ -1,3 +1,3 @@\n ```go\n-package a\n+package b\n ```\n"},
		{"diff", "Diff", "diff --git a/x.go b/x.go\n@@ -1,2 +1,2 @@\n-package a\n+package b\n"},
		{"dockerfile", "Docker", "FROM alpine:3\nRUN apk add curl\n"},
		{"php", "PHP", "<?php\necho \"hi\";\n"},
		{"ruby", "Ruby", "def hello(name)\n  puts \"hi\"\nend\n"},

		{"empty", plaintext, ""},
		{"one word", plaintext, "hello"},
		{"english", plaintext, "Hello, meet me at 5. Bring the var and func docs, and let me know if that works for you.\n"},
		{"english that looks like sql", plaintext, "Select a seat from the list, then update us.\nDrop table reservations at the desk.\n"},
		{"log", plaintext, "2026-01-01 10:00:00 ERROR foo: connection refused\n2026-01-01 10:00:01 INFO bar: retrying\n"},
		{"email", plaintext, "From: a@example.com\nTo: b@example.com\nSubject: Lunch\n\nAre you free on Friday?\n"},
		{"csv", plaintext, "id,name,email\n1,Ann,ann@example.com\n2,Bob,bob@example.com\n"},
		{"number", plaintext, "42"},
	}
	for _, tt := range tests {
		if got := detectFromContent(tt.content); got != tt.want {
			t.Errorf("%s: detected %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestDetectLanguagePrefersFilename(t *testing.T) {
	name := "notes.txt"
	if got := detectLanguage(&name, "package main\n\nfunc main() {}\n"); got != plaintext {
		t.Errorf("detected %q, want the filename to win", got)
	}
}

// The detected name is stored and later looked up to highlight the paste.
func TestSignaturesUseLexerNames(t *testing.T) {
	names := []string{plaintext, "JSON"}
	for _, sig := range signatures {
		names = append(names, sig.language)
	}
	for _, name := range interpreters {
		names = append(names, name)
	}
	for _, name := range names {
		if lexer := lexers.Get(name); lexer == nil || lexer.Config().Name != name {
			t.Errorf("%q is not the name of a lexer", name)
		}
	}
}

// Repeated characters are what make a backtracking regex slow.
func TestDetectionTimeIsBounded(t *testing.T) {
	const size = 512 * 1024
	for _, s := range []string{"a", "\n", " ", "\"", "{\n", "[", "select "} {
		start := time.Now()
		detectFromContent(strings.Repeat(s, size/len(s)))
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("%q repeated took %v", s, took)
		}
	}
}
