package paste

import (
	"strings"
	"testing"
	"time"
)

func TestDetectLanguage(t *testing.T) {
	tests := []struct{ name, filename, content, want string }{
		{"go file", "main.go", "x", "Go"},
		{"name without an extension", "Dockerfile", "FROM alpine", "Docker"},
		{"text file with json in it", "notes.txt", `{"a": 1}`, plaintext},
		{"unknown extension", "data.unknown", `{"a": 1}`, "JSON"},
		{"json object", "", "{\"a\": 1, \"b\": [true, null]}\n", "JSON"},
		{"json array", "", "[1, 2]", "JSON"},
		{"broken json", "", `{"a": 1`, plaintext},
		{"number", "", "42", plaintext},
		{"code", "", "package main\n\nfunc main() {}\n", plaintext},
		{"empty", "", "", plaintext},
	}
	for _, tt := range tests {
		if got := detectLanguage(&tt.filename, tt.content); got != tt.want {
			t.Errorf("%s: detected %q, want %q", tt.name, got, tt.want)
		}
	}
	if got := detectLanguage(nil, "hello"); got != plaintext {
		t.Errorf("no filename: detected %q", got)
	}
}

func TestDetectionTimeIsBounded(t *testing.T) {
	const size = 512 * 1024
	for _, s := range []string{"\n", "[", "{\n", "\""} {
		start := time.Now()
		detectLanguage(nil, strings.Repeat(s, size/len(s)))
		if took := time.Since(start); took > time.Second {
			t.Errorf("%q repeated took %v", s, took)
		}
	}
}
