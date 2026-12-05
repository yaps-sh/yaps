package ogimage

import (
	"strings"
	"testing"
)

func TestTruncateToWidth(t *testing.T) {
	face, err := newFace()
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
