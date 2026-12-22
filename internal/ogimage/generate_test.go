package ogimage

import (
	"strings"
	"testing"

	"github.com/yaps-sh/yaps/internal/paste"
)

func TestTruncateToWidth(t *testing.T) {
	face, err := newFace(monoRegular, 22)
	if err != nil {
		t.Fatal(err)
	}

	if got := truncateToWidth(face, "yaps.sh", 500); got != "yaps.sh" {
		t.Errorf("short name was changed to %q", got)
	}

	long := strings.Repeat("very-long-subdomain.", 10) + "example.com"
	got := truncateToWidth(face, long, 400)
	if !strings.HasSuffix(got, "…") {
		t.Errorf("long name not ellipsized: %q", got)
	}
	if w := measureString(face, got); w > 400 {
		t.Errorf("truncated name is %dpx wide, want <= 400", w)
	}
}

func TestWrapRows(t *testing.T) {
	seg := func(s string) segment { return segment{text: s} }
	lines := [][]segment{
		{seg("abcdefghij")}, // wraps into 4 rows of up to 3
		{seg("xy")},
	}

	rows, more := wrapRows(lines, 3, 10)
	if more {
		t.Error("nothing should be left out")
	}
	var nums []int
	var texts []string
	for _, r := range rows {
		nums = append(nums, r.num)
		var sb strings.Builder
		for _, s := range r.segs {
			sb.WriteString(s.text)
		}
		texts = append(texts, sb.String())
	}
	if got, want := strings.Join(texts, "|"), "abc|def|ghi|j|xy"; got != want {
		t.Errorf("rows = %q, want %q", got, want)
	}
	if nums[0] != 1 || nums[1] != 0 || nums[4] != 2 {
		t.Errorf("line numbers = %v, want 1 on the first row, 0 on continuations, 2 on the second line", nums)
	}

	rows, more = wrapRows(lines, 3, 2)
	if len(rows) != 2 || !more {
		t.Errorf("capped: got %d rows, more=%v; want 2 rows, more=true", len(rows), more)
	}
}

func TestGenerateSmoke(t *testing.T) {
	name := "main.go"
	for _, e := range []*paste.Entry{
		{
			ID:               "a",
			Content:          "package main\n\nfunc main() {}\n",
			DetectedLanguage: "Go",
			Filename:         &name,
		},
		{
			ID:               "b",
			Content:          strings.Repeat("lorem ipsum ", 200),
			DetectedLanguage: "plaintext",
		},
		{
			ID:               "c",
			Content:          "",
			DetectedLanguage: "",
		},
		{
			ID:               "d",
			Content:          "x",
			DetectedLanguage: "no-such-language",
		},
		{
			ID:               "e",
			Content:          strings.Repeat("x", 512*1024),
			DetectedLanguage: strings.Repeat("VeryLongLanguageName", 10),
		},
	} {
		b, err := Generate(e, strings.Repeat("very-long-site-name.", 5)+"example.com")
		if err != nil {
			t.Fatalf("Generate(%s): %v", e.ID, err)
		}
		if len(b) < 8 || string(b[1:4]) != "PNG" {
			t.Fatalf("Generate(%s) did not return a PNG", e.ID)
		}
	}
}

func TestWrapRowsBreaksAtSpaces(t *testing.T) {
	rows, _ := wrapRows([][]segment{{{text: "lorem ipsum dolor"}}}, 10, 10)
	var texts []string
	for _, r := range rows {
		var sb strings.Builder
		for _, s := range r.segs {
			sb.WriteString(s.text)
		}
		texts = append(texts, sb.String())
	}
	if got, want := strings.Join(texts, "|"), "lorem |ipsum |dolor"; got != want {
		t.Errorf("rows = %q, want %q", got, want)
	}
}

func TestClipPreview(t *testing.T) {
	if got, clipped := clipPreview("short", 10); got != "short" || clipped {
		t.Errorf("clipPreview(short) = %q, %v", got, clipped)
	}
	got, clipped := clipPreview("aé", 2) // é is 2 bytes; cutting at 2 would split it
	if got != "a" || !clipped {
		t.Errorf("clipPreview split a rune: %q, %v", got, clipped)
	}
}
