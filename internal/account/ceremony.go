package account

import (
	"errors"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
)

const (
	ceremonyTimeout = 5 * time.Minute
	maxCeremonies   = 10_000
)

// ErrBusy means too many people are using a passkey at the same moment.
var ErrBusy = errors.New("account: too many passkey requests in progress")

type ceremonyKind int

const (
	kindSignup ceremonyKind = iota
	kindSignin
	kindConfirm
	kindAddPasskey
)

// ceremony is one use of a passkey, between YAPS asking the browser for it and
// the browser answering.
type ceremony struct {
	kind ceremonyKind
	// account is who it is for. Nobody knows yet when signing in.
	account Account
	data    webauthn.SessionData
	expires time.Time
}

// ceremonies keeps them in memory: they last minutes, and after a restart the
// person just clicks the button again.
type ceremonies struct {
	mu      sync.Mutex
	pending map[string]ceremony
}

func newCeremonies() *ceremonies {
	return &ceremonies{pending: make(map[string]ceremony)}
}

func (c *ceremonies) add(entry ceremony) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now()
	if len(c.pending) >= maxCeremonies {
		for id, e := range c.pending {
			if now.After(e.expires) {
				delete(c.pending, id)
			}
		}
		if len(c.pending) >= maxCeremonies {
			return "", ErrBusy
		}
	}

	entry.expires = now.Add(ceremonyTimeout)
	id := randomToken()
	c.pending[id] = entry
	return id, nil
}

// take returns a ceremony and forgets it, so an answer can't be used twice.
func (c *ceremonies) take(id string, kind ceremonyKind) (ceremony, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.pending[id]
	delete(c.pending, id)
	return entry, ok && entry.kind == kind && time.Now().Before(entry.expires)
}
