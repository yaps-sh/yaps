package ogimage

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRemoveOrphans(t *testing.T) {
	c, err := NewCache(t.TempDir(), "yaps.sh")
	if err != nil {
		t.Fatal(err)
	}

	live := c.path("live.0000")
	for _, f := range []string{live, c.path("gone.0000"), filepath.Join(c.dir, ".og-1.png.tmp")} {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := c.RemoveOrphans([]string{"live"}); err != nil {
		t.Fatal(err)
	}

	files, err := os.ReadDir(c.dir)
	if err != nil {
		t.Fatal(err)
	}

	if len(files) != 1 || files[0].Name() != filepath.Base(live) {
		t.Errorf("files left: %v, want only the live paste's image", files)
	}

	if err := c.RemoveOrphans(nil); err != nil {
		t.Fatal(err)
	}

	if files, _ := os.ReadDir(c.dir); len(files) != 0 {
		t.Errorf("files left without any pastes: %v", files)
	}
}
