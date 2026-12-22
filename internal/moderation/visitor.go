package moderation

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"
)

const keySize = 32

// LoadKey reads the key that visitors' IP addresses are hashed with, and makes
// one on the first start. Without the key, a stored hash can't be turned back
// into an address by trying them all.
func LoadKey(path string) ([]byte, error) {
	content, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return createKey(path)
	}

	if err != nil {
		return nil, err
	}

	key, err := hex.DecodeString(string(bytes.TrimSpace(content)))
	if err != nil || len(key) != keySize {
		return nil, fmt.Errorf("%s isn't a valid key. Restore it from a backup, or delete it to make a new one, which ends all bans", path)
	}

	return key, nil
}

func createKey(path string) ([]byte, error) {
	key := make([]byte, keySize)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}

	if _, err := f.WriteString(hex.EncodeToString(key) + "\n"); err != nil {
		_ = f.Close()
		return nil, err
	}

	return key, f.Close()
}

// Visitor returns the code an IP address is stored as. IPv6 addresses share one
// per /64, because a single connection can switch between all of those.
func (s *Service) Visitor(ip netip.Addr) string {
	ip = ip.Unmap().WithZone("")
	if ip.Is6() {
		ip = netip.PrefixFrom(ip, 64).Masked().Addr()
	}

	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(ip.String()))
	return hex.EncodeToString(mac.Sum(nil))
}

// ShortVisitor is enough to tell visitors apart on a page.
func ShortVisitor(visitor string) string {
	return visitor[:min(len(visitor), 6)]
}

func validVisitor(visitor string) bool {
	b, err := hex.DecodeString(visitor)
	return err == nil && len(b) == sha256.Size && visitor == strings.ToLower(visitor)
}
