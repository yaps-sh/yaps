package account

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/yaps-sh/yaps/internal/database/sqlc"
)

// Request is what the browser needs to ask someone for their passkey.
type Request struct {
	// Ceremony comes back with the browser's answer.
	Ceremony string `json:"ceremony"`
	Options  any    `json:"options"`
}

type Passkey struct {
	ID         string
	Name       string
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

// user makes an account and its passkeys usable by the webauthn library.
type user struct {
	Account
	credentials []webauthn.Credential
}

func (u *user) WebAuthnID() []byte                         { return []byte(u.ID) }
func (u *user) WebAuthnName() string                       { return u.Username }
func (u *user) WebAuthnDisplayName() string                { return u.Username }
func (u *user) WebAuthnCredentials() []webauthn.Credential { return u.credentials }

func (s *Service) loadUser(ctx context.Context, accountID string) (*user, error) {
	row, err := s.db.ReadQueries.GetAccount(ctx, accountID)
	if err != nil {
		return nil, err
	}
	a, err := fromRow(row)
	if err != nil {
		return nil, err
	}
	if a.overdue() {
		return nil, sql.ErrNoRows
	}
	rows, err := s.db.ReadQueries.ListPasskeys(ctx, accountID)
	if err != nil {
		return nil, err
	}
	u := &user{Account: *a}
	for _, r := range rows {
		var c webauthn.Credential
		if err := json.Unmarshal([]byte(r.Credential), &c); err != nil {
			return nil, fmt.Errorf("failed to read passkey: %w", err)
		}
		u.credentials = append(u.credentials, c)
	}
	return u, nil
}

// BeginSignup picks a username and asks the browser to create a passkey for it.
// Nothing is stored until FinishSignup.
func (s *Service) BeginSignup(ctx context.Context) (*Request, error) {
	name, err := s.freeName(ctx)
	if err != nil {
		return nil, err
	}
	a := Account{ID: randomToken()[:32], Username: name}
	return s.beginRegistration(kindSignup, &user{Account: a})
}

func (s *Service) freeName(ctx context.Context) (string, error) {
	for attempt := range 20 {
		words := 2
		if attempt >= 5 {
			words = 3
		}
		name := randomName(words)
		_, err := s.db.ReadQueries.GetAccountByUsername(ctx, name)
		if errors.Is(err, sql.ErrNoRows) {
			return name, nil
		}
		if err != nil {
			return "", err
		}
	}
	return "", errors.New("account: no free username found")
}

// FinishSignup creates the account and signs it in. The recovery codes are only
// ever available here, because just their hashes are stored.
func (s *Service) FinishSignup(
	ctx context.Context, ceremonyID string, answer []byte, device, termsVersion string,
) (*Session, []string, error) {
	c, ok := s.ceremonies.take(ceremonyID, kindSignup)
	if !ok {
		return nil, nil, ErrRejected
	}
	credential, err := s.finishRegistration(&user{Account: c.account}, c, answer)
	if err != nil {
		return nil, nil, err
	}

	var session *Session
	var codes []string
	err = s.inTx(
		ctx, func(q *sqlc.Queries) error {
			now := formatTime(time.Now())
			err := q.CreateAccount(ctx, sqlc.CreateAccountParams{ID: c.account.ID, Username: c.account.Username, CreatedAt: now})
			if err != nil {
				return err
			}
			if err := storePasskey(ctx, q, c.account.ID, credential); err != nil {
				return err
			}
			if codes, err = replaceRecoveryCodes(ctx, q, c.account.ID); err != nil {
				return err
			}
			if termsVersion != "" {
				err := q.AcceptTerms(ctx, sqlc.AcceptTermsParams{AccountID: c.account.ID, Version: termsVersion, AcceptedAt: now})
				if err != nil {
					return err
				}
			}
			session, err = createSession(ctx, q, c.account, device, false)
			return err
		},
	)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create account: %w", err)
	}
	return session, codes, nil
}

// BeginSignin asks for any passkey of this site. The browser lets the person
// pick, so there is no username to type.
func (s *Service) BeginSignin() (*Request, error) {
	options, data, err := s.webauthn.BeginDiscoverableLogin()
	if err != nil {
		return nil, err
	}
	return s.request(ceremony{kind: kindSignin, data: *data}, options.Response)
}

// FinishSignin starts a session for whoever the passkey belongs to. The account
// may be waiting for deletion, so check DeletionDueAt.
func (s *Service) FinishSignin(ctx context.Context, ceremonyID string, answer []byte, device string) (*Session, error) {
	c, ok := s.ceremonies.take(ceremonyID, kindSignin)
	if !ok {
		return nil, ErrRejected
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(answer)
	if err != nil {
		return nil, rejected(err)
	}

	var found *user
	var lookupErr error
	credential, err := s.webauthn.ValidateDiscoverableLogin(
		func(_, handle []byte) (webauthn.User, error) {
			found, lookupErr = s.loadUser(ctx, string(handle))
			if lookupErr != nil {
				return nil, lookupErr
			}
			return found, nil
		}, c.data, parsed,
	)
	if lookupErr != nil && !errors.Is(lookupErr, sql.ErrNoRows) {
		return nil, lookupErr
	}
	if err != nil {
		return nil, rejected(err)
	}

	var session *Session
	err = s.inTx(
		ctx, func(q *sqlc.Queries) error {
			if err := usePasskey(ctx, q, credential); err != nil {
				return err
			}
			var err error
			session, err = createSession(ctx, q, found.Account, device, false)
			return err
		},
	)
	return session, err
}

// BeginConfirm asks someone who is signed in for one of their own passkeys.
func (s *Service) BeginConfirm(ctx context.Context, a Account) (*Request, error) {
	u, err := s.loadUser(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	options, data, err := s.webauthn.BeginLogin(u)
	if err != nil {
		return nil, err
	}
	return s.request(ceremony{kind: kindConfirm, account: a, data: *data}, options.Response)
}

// FinishConfirm marks the session as recently confirmed.
func (s *Service) FinishConfirm(ctx context.Context, session *Session, ceremonyID string, answer []byte) error {
	c, ok := s.ceremonies.take(ceremonyID, kindConfirm)
	if !ok || c.account.ID != session.Account.ID {
		return ErrRejected
	}
	u, err := s.loadUser(ctx, session.Account.ID)
	if err != nil {
		return err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(answer)
	if err != nil {
		return rejected(err)
	}
	credential, err := s.webauthn.ValidateLogin(u, c.data, parsed)
	if err != nil {
		return rejected(err)
	}
	return s.inTx(
		ctx, func(q *sqlc.Queries) error {
			if err := usePasskey(ctx, q, credential); err != nil {
				return err
			}
			return q.ConfirmSession(ctx, sqlc.ConfirmSessionParams{ID: session.ID, Now: formatTime(time.Now())})
		},
	)
}

// BeginAddPasskey asks the browser to create another passkey for the account.
func (s *Service) BeginAddPasskey(ctx context.Context, a Account) (*Request, error) {
	u, err := s.loadUser(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	return s.beginRegistration(kindAddPasskey, u)
}

// FinishAddPasskey stores the new passkey. With removeOthers, it becomes the
// only one and every other device is signed out, for someone who lost theirs.
func (s *Service) FinishAddPasskey(
	ctx context.Context, session *Session, ceremonyID string, answer []byte, removeOthers bool,
) error {
	c, ok := s.ceremonies.take(ceremonyID, kindAddPasskey)
	if !ok || c.account.ID != session.Account.ID {
		return ErrRejected
	}
	u, err := s.loadUser(ctx, session.Account.ID)
	if err != nil {
		return err
	}
	credential, err := s.finishRegistration(u, c, answer)
	if err != nil {
		return err
	}
	return s.inTx(
		ctx, func(q *sqlc.Queries) error {
			if err := storePasskey(ctx, q, u.ID, credential); err != nil {
				return err
			}
			if err := q.FinishRecovery(ctx, session.ID); err != nil {
				return err
			}
			if !removeOthers {
				return nil
			}
			err := q.DeleteOtherPasskeys(ctx, sqlc.DeleteOtherPasskeysParams{AccountID: u.ID, Keep: passkeyID(credential)})
			if err != nil {
				return err
			}
			return q.DeleteOtherSessions(ctx, sqlc.DeleteOtherSessionsParams{AccountID: u.ID, Keep: session.ID})
		},
	)
}

func (s *Service) Passkeys(ctx context.Context, accountID string) ([]Passkey, error) {
	rows, err := s.db.ReadQueries.ListPasskeys(ctx, accountID)
	if err != nil {
		return nil, err
	}
	out := make([]Passkey, 0, len(rows))
	for _, r := range rows {
		p := Passkey{ID: r.ID, Name: r.Name}
		if p.CreatedAt, err = time.Parse(time.RFC3339, r.CreatedAt); err != nil {
			return nil, err
		}
		if r.LastUsedAt != nil {
			used, err := time.Parse(time.RFC3339, *r.LastUsedAt)
			if err != nil {
				return nil, err
			}
			p.LastUsedAt = &used
		}
		out = append(out, p)
	}
	return out, nil
}

// RemovePasskey returns ErrLastPasskey instead of removing the only one.
func (s *Service) RemovePasskey(ctx context.Context, accountID, id string) error {
	n, err := s.db.WriteQueries.DeletePasskey(ctx, sqlc.DeletePasskeyParams{ID: id, AccountID: accountID})
	if err != nil || n > 0 {
		return err
	}
	keys, err := s.Passkeys(ctx, accountID)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(keys, func(p Passkey) bool { return p.ID == id }) {
		return ErrLastPasskey
	}
	return nil // Already gone.
}

func (s *Service) beginRegistration(kind ceremonyKind, u *user) (*Request, error) {
	exclude := make([]protocol.CredentialDescriptor, 0, len(u.credentials))
	for _, c := range u.credentials {
		exclude = append(exclude, c.Descriptor())
	}
	options, data, err := s.webauthn.BeginRegistration(u, webauthn.WithExclusions(exclude))
	if err != nil {
		return nil, err
	}
	return s.request(ceremony{kind: kind, account: u.Account, data: *data}, options.Response)
}

func (s *Service) finishRegistration(u *user, c ceremony, answer []byte) (*webauthn.Credential, error) {
	parsed, err := protocol.ParseCredentialCreationResponseBytes(answer)
	if err != nil {
		return nil, rejected(err)
	}
	credential, err := s.webauthn.CreateCredential(u, c.data, parsed)
	if err != nil {
		return nil, rejected(err)
	}
	return credential, nil
}

func (s *Service) request(c ceremony, options any) (*Request, error) {
	id, err := s.ceremonies.add(c)
	if err != nil {
		return nil, err
	}
	return &Request{Ceremony: id, Options: options}, nil
}

func passkeyID(c *webauthn.Credential) string {
	return base64.RawURLEncoding.EncodeToString(c.ID)
}

func storePasskey(ctx context.Context, q *sqlc.Queries, accountID string, c *webauthn.Credential) error {
	record, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return q.CreatePasskey(
		ctx, sqlc.CreatePasskeyParams{
			ID:         passkeyID(c),
			AccountID:  accountID,
			Name:       passkeyName(c),
			Credential: string(record),
			CreatedAt:  formatTime(time.Now()),
		},
	)
}

func usePasskey(ctx context.Context, q *sqlc.Queries, c *webauthn.Credential) error {
	record, err := json.Marshal(c)
	if err != nil {
		return err
	}
	now := formatTime(time.Now())
	return q.UsePasskey(ctx, sqlc.UsePasskeyParams{ID: passkeyID(c), Credential: string(record), Now: &now})
}

// rejected keeps the library's explanation for the log.
func rejected(err error) error {
	var detail *protocol.Error
	if errors.As(err, &detail) && detail.DevInfo != "" {
		return fmt.Errorf("%w: %s: %s", ErrRejected, detail.Details, detail.DevInfo)
	}
	return fmt.Errorf("%w: %v", ErrRejected, err)
}

// passkeyProviders names the common places passkeys are kept, from
// https://github.com/passkeydeveloper/passkey-authenticator-aaguids.
var passkeyProviders = map[string]string{
	"fbfc3007154e4ecc8c0b6e020557d7bd": "Apple Passwords",
	"dd4ec289e01d41c9bb8970fa845d4bf2": "iCloud Keychain",
	"ea9b8d664d011d213ce4b6b48cb575d4": "Google Password Manager",
	"adce000235bcc60a648b0b25f1f05503": "Chrome on Mac",
	"771b48fdd3d44f749232fc157ab0507a": "Edge on Mac",
	"08987058cadc4b81b6e130de50dcbe96": "Windows Hello",
	"9ddd1817af5a4672a2b93e3dd95000a9": "Windows Hello",
	"6028b017b1d44c02b4b3afcdafc96bb2": "Windows Hello",
	"d345266801fd4c12926c83a4204853aa": "Microsoft Password Manager",
	"53414d53554e47000000000000000000": "Samsung Pass",
	"bada5566a7aa401fbd9645619a55120d": "1Password",
	"d548826e79b4db40a3d811116f7e8349": "Bitwarden",
	"531126d6e717415c93203d9aa6981239": "Dashlane",
	"b84e404815dc4dd08640f4f60813c8af": "NordPass",
	"0ea242b443c44a1b8b17dd6d0b6baec6": "Keeper",
	"f38095407f1449c1a8b38f813b225541": "Enpass",
	"b78a0a556ef8d246a042ba0f6d55050c": "LastPass",
	"50726f746f6e5061737350726f746f6e": "Proton Pass",
	"fdb141b25d84443e8a354698c205a502": "KeePassXC",
	"eaecdef21c3156348639f1cbd9c00a08": "KeePassDX",
}

func passkeyName(c *webauthn.Credential) string {
	if name, ok := passkeyProviders[hex.EncodeToString(c.Authenticator.AAGUID)]; ok {
		return name
	}
	if slices.Contains(c.Transport, protocol.USB) || slices.Contains(c.Transport, protocol.NFC) {
		return "Security key"
	}
	return "Passkey"
}
