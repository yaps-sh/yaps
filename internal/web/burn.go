package web

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"time"
)

const (
	ownerCookiePrefix = "yaps_owner_"
	// The owner cookie only needs to outlive the redirect after creating a paste
	// and a few reloads, so cap it well below the paste's own lifetime.
	maxOwnerCookieAge = 24 * time.Hour
)

// ownerSigner issues and checks the cookie that lets whoever created a
// burn-after-read paste look at it without burning it.
//
// The key is random per process, so these cookies stop working after a
// restart; the creator then sees the same confirmation page as everyone else.
// That's an acceptable trade for not having to store a secret.
type ownerSigner struct {
	key []byte
}

func newOwnerSigner() *ownerSigner {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		panic("web: failed to generate owner cookie key: " + err.Error())
	}
	return &ownerSigner{key: key}
}

func (s *ownerSigner) sign(id string) string {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(id))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *ownerSigner) isOwner(r *http.Request, id string) bool {
	c, err := r.Cookie(ownerCookiePrefix + id)
	if err != nil {
		return false
	}
	return hmac.Equal([]byte(c.Value), []byte(s.sign(id)))
}
