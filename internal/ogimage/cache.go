package ogimage

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/yaps-sh/yaps/internal/httpheaders"
	"github.com/yaps-sh/yaps/internal/paste"
	"golang.org/x/sync/singleflight"
)

var errTombstoned = errors.New("ogimage: paste tombstoned")

type entryState struct {
	mu   sync.Mutex
	tomb bool
	refs int
}

type Cache struct {
	dir      string
	siteName string
	sf       singleflight.Group
	smu      sync.Mutex
	ids      map[string]*entryState
}

// designVersion is part of every cached file name. Bump it whenever Generate's
// output changes, so images rendered by an older design are regenerated
// instead of being served until their paste expires.
const designVersion = "v3"

func NewCache(dir, siteName string) (*Cache, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("ogimage: create cache dir: %w", err)
	}
	removeStale(dir)
	return &Cache{dir: dir, siteName: siteName, ids: make(map[string]*entryState)}, nil
}

// removeStale deletes cached images from older designs.
func removeStale(dir string) {
	files, err := filepath.Glob(filepath.Join(dir, "*.png"))
	if err != nil {
		return
	}
	removed := 0
	for _, f := range files {
		if strings.HasSuffix(f, "."+designVersion+".png") {
			continue
		}
		if err := os.Remove(f); err == nil {
			removed++
		}
	}
	if removed > 0 {
		slog.Info("ogimage: removed images from an older design", "count", removed)
	}
}

// name is unique to what the image shows. A paste's filename and language can
// change, and an image of the old ones must never be served again.
func name(entry *paste.Entry) string {
	h := sha256.New()
	if entry.Filename != nil {
		h.Write([]byte(*entry.Filename))
	}
	h.Write([]byte{0})
	h.Write([]byte(entry.DetectedLanguage))
	return entry.ID + "." + hex.EncodeToString(h.Sum(nil)[:4])
}

func (c *Cache) path(name string) string {
	return filepath.Join(c.dir, name+"."+designVersion+".png")
}

func (c *Cache) acquire(id string) *entryState {
	c.smu.Lock()
	defer c.smu.Unlock()
	s, ok := c.ids[id]
	if !ok {
		s = &entryState{}
		c.ids[id] = s
	}
	s.refs++
	return s
}

func (c *Cache) release(s *entryState, id string) {
	c.smu.Lock()
	defer c.smu.Unlock()
	s.refs--
	if s.refs == 0 {
		delete(c.ids, id)
	}
}

// Delete removes every image of a paste.
func (c *Cache) Delete(id string) error {
	s := c.acquire(id)
	s.mu.Lock()
	s.tomb = true
	files, err := filepath.Glob(filepath.Join(c.dir, id+".*"))
	for _, f := range files {
		if rerr := os.Remove(f); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
			err = rerr
		}
	}
	s.mu.Unlock()
	c.release(s, id)
	if err != nil {
		return fmt.Errorf("ogimage: delete cache %q: %w", id, err)
	}
	return nil
}

func (c *Cache) Get(entry *paste.Entry) ([]byte, error) {
	key := name(entry)
	p := c.path(key)
	if b, err := os.ReadFile(p); err == nil {
		slog.Debug("ogimage: cache hit", "id", entry.ID)
		return b, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("ogimage: read cache: %w", err)
	}

	v, err, _ := c.sf.Do(
		key, func() (any, error) {
			if b, err := os.ReadFile(p); err == nil {
				slog.Debug("ogimage: cache hit (post-flight)", "id", entry.ID)
				return b, nil
			}
			slog.Debug("ogimage: generating", "id", entry.ID)
			s := c.acquire(entry.ID)
			released := false
			release := func() {
				if !released {
					c.release(s, entry.ID)
					released = true
				}
			}
			defer release()

			b, err := Generate(entry, c.siteName)
			if err != nil {
				return nil, err
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.tomb {
				slog.Debug("ogimage: paste tombstoned mid-flight, skipping cache write", "id", entry.ID)
				return nil, errTombstoned
			}
			if werr := writeAtomic(p, b); werr != nil {
				slog.Warn("ogimage: cache write failed", "id", entry.ID, "err", werr)
			}
			return b, nil
		},
	)
	if err != nil {
		return nil, err
	}
	return v.([]byte), nil
}

func writeAtomic(p string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(p), ".og-*.png.tmp")
	if err != nil {
		return fmt.Errorf("tempfile: %w", err)
	}
	tmpName := tmp.Name()
	if _, werr := tmp.Write(b); werr != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("write: %w", werr)
	}
	if cerr := tmp.Close(); cerr != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close: %w", cerr)
	}
	if rerr := os.Rename(tmpName, p); rerr != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("rename: %w", rerr)
	}
	return nil
}

func (c *Cache) Serve(w http.ResponseWriter, r *http.Request, entry *paste.Entry) {
	// Link previews are public, so they never show these.
	if entry.BurnAfterRead || entry.Visibility == paste.Private {
		w.Header().Set("Cache-Control", "no-store")
		http.NotFound(w, r)
		return
	}
	b, err := c.Get(entry)
	if err != nil {
		if errors.Is(err, errTombstoned) {
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
			return
		}
		slog.ErrorContext(r.Context(), "ogimage: generate failed", "id", entry.ID, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	etag := etagFor(b)
	w.Header().Set("Content-Type", "image/png")
	// Stored copies have to be checked before use, so a deleted or edited paste
	// doesn't keep its old image.
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", etag)
	if httpheaders.ETagMatches(r.Header.Values("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write(b)
}

func etagFor(b []byte) string {
	sum := sha256.Sum256(b)
	return fmt.Sprintf("\"%x\"", hex.EncodeToString(sum[:8]))
}
