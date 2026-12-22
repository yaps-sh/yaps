package ogimage

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/yaps-sh/yaps/internal/paste"
)

func TestCacheFollowsEdits(t *testing.T) {
	dir := t.TempDir()
	c, err := NewCache(dir, "paste.example.com")
	if err != nil {
		t.Fatal(err)
	}
	before, after := "before.go", "after.py"
	entry := paste.Entry{ID: "abc", Content: "x", DetectedLanguage: "Go", Filename: &before, ExpiresAt: time.Now().Add(time.Hour)}
	old, err := c.Get(&entry)
	if err != nil {
		t.Fatal(err)
	}
	entry.Filename, entry.DetectedLanguage = &after, "Python"
	if edited, err := c.Get(&entry); err != nil || bytes.Equal(old, edited) {
		t.Errorf("an edited paste keeps its old image, %v", err)
	}

	other := entry
	other.ID = "abcd"
	if _, err := c.Get(&other); err != nil {
		t.Fatal(err)
	}
	if err := c.Delete("abc"); err != nil {
		t.Fatal(err)
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Errorf("%d images left, want only the other paste's", len(files))
	}
}

func TestServeKeepsPrivatePastesOut(t *testing.T) {
	c, err := NewCache(t.TempDir(), "paste.example.com")
	if err != nil {
		t.Fatal(err)
	}
	for name, entry := range map[string]paste.Entry{
		"private": {ID: "a", Content: "x", Visibility: paste.Private},
		"burn":    {ID: "b", Content: "x", Visibility: paste.Unlisted, BurnAfterRead: true},
	} {
		w := httptest.NewRecorder()
		c.Serve(w, httptest.NewRequest(http.MethodGet, "/", nil), &entry)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", name, w.Code)
		}
	}
}
