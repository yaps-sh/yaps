package account

import (
	"crypto/rand"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
)

const (
	challengeTimeout = 5 * time.Minute
	maxChallenges    = 10_000
)

type challengeKind int

const (
	kindSignup challengeKind = iota
	kindSignin
	kindConfirm
	kindAddPasskey
)

// challenge is a passkey prompt the browser hasn't answered yet.
type challenge struct {
	kind challengeKind
	// account is empty when signing in.
	account Account
	data    webauthn.SessionData
	expires time.Time
}

type challengeStore struct {
	mu      sync.Mutex
	pending map[string]challenge
}

func newChallengeStore() *challengeStore {
	return &challengeStore{pending: make(map[string]challenge)}
}

func (c *challengeStore) add(entry challenge) string {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now()
	if len(c.pending) >= maxChallenges {
		for id, e := range c.pending {
			if now.After(e.expires) {
				delete(c.pending, id)
			}
		}

		// Drop a random one instead of refusing, so a flood of requests can't stop
		// everyone else from signing in.
		for id := range c.pending {
			if len(c.pending) < maxChallenges {
				break
			}

			delete(c.pending, id)
		}
	}

	entry.expires = now.Add(challengeTimeout)
	id := rand.Text()
	c.pending[id] = entry
	return id
}

// take also forgets the challenge, so an answer can't be used twice.
func (c *challengeStore) take(id string, kind challengeKind) (challenge, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.pending[id]
	delete(c.pending, id)
	return entry, ok && entry.kind == kind && time.Now().Before(entry.expires)
}
