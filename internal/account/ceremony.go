package account

import (
	"crypto/rand"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
)

const (
	ceremonyTimeout = 5 * time.Minute
	maxCeremonies   = 10_000
)

type ceremonyKind int

const (
	kindSignup ceremonyKind = iota
	kindSignin
	kindConfirm
	kindAddPasskey
)

// ceremony is a passkey prompt the browser hasn't answered yet.
type ceremony struct {
	kind ceremonyKind
	// account is empty when signing in.
	account Account
	data    webauthn.SessionData
	expires time.Time
}

type ceremonies struct {
	mu      sync.Mutex
	pending map[string]ceremony
}

func newCeremonies() *ceremonies {
	return &ceremonies{pending: make(map[string]ceremony)}
}

func (c *ceremonies) add(entry ceremony) string {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now()
	if len(c.pending) >= maxCeremonies {
		for id, e := range c.pending {
			if now.After(e.expires) {
				delete(c.pending, id)
			}
		}

		// Drop a random one instead of refusing, so a flood of requests can't stop
		// everyone else from signing in.
		for id := range c.pending {
			if len(c.pending) < maxCeremonies {
				break
			}

			delete(c.pending, id)
		}
	}

	entry.expires = now.Add(ceremonyTimeout)
	id := rand.Text()
	c.pending[id] = entry
	return id
}

// take also forgets the ceremony, so an answer can't be used twice.
func (c *ceremonies) take(id string, kind ceremonyKind) (ceremony, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.pending[id]
	delete(c.pending, id)
	return entry, ok && entry.kind == kind && time.Now().Before(entry.expires)
}
