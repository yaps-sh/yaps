// Package accounttest fakes a browser with a passkey.
package accounttest

import (
	"encoding/json"
	"testing"

	"github.com/descope/virtualwebauthn"
)

const BaseURL = "https://paste.example.com"

type Device struct {
	Origin     string
	NoPIN      bool
	rp         virtualwebauthn.RelyingParty
	credential virtualwebauthn.Credential
	userHandle []byte
}

func NewDevice() *Device {
	return &Device{
		Origin: BaseURL,
		rp: virtualwebauthn.RelyingParty{
			ID:   "paste.example.com",
			Name: "paste.example.com",
		},
		credential: virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2),
	}
}

func (d *Device) Create(t *testing.T, options any) []byte {
	t.Helper()
	parsed, err := virtualwebauthn.ParseAttestationOptions(toJSON(t, options))
	if err != nil {
		t.Fatal(err)
	}

	d.userHandle = []byte(parsed.UserID)
	d.rp.Origin = d.Origin
	return []byte(virtualwebauthn.CreateAttestationResponse(d.rp, d.authenticator(), d.credential, *parsed))
}

func (d *Device) Use(t *testing.T, options any) []byte {
	t.Helper()
	parsed, err := virtualwebauthn.ParseAssertionOptions(toJSON(t, options))
	if err != nil {
		t.Fatal(err)
	}

	d.rp.Origin = d.Origin
	d.credential.Counter++
	return []byte(virtualwebauthn.CreateAssertionResponse(d.rp, d.authenticator(), d.credential, *parsed))
}

func (d *Device) authenticator() virtualwebauthn.Authenticator {
	return virtualwebauthn.NewAuthenticatorWithOptions(
		virtualwebauthn.AuthenticatorOptions{
			UserHandle:      d.userHandle,
			UserNotVerified: d.NoPIN,
		},
	)
}

func toJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}

	return string(b)
}
