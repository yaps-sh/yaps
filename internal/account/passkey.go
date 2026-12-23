package account

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
	"github.com/sumup/aaguids-go"
	"github.com/yaps-sh/yaps/internal/database/sqlc"
)

type Request struct {
	Challenge string `json:"challenge"`
	Options   any    `json:"options"`
}

type Passkey struct {
	ID         string
	Name       string
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

// user implements webauthn.User.
type user struct {
	Account
	credentials []webauthn.Credential
}

func (u *user) WebAuthnID() []byte {
	return []byte(u.ID)
}

func (u *user) WebAuthnName() string {
	return u.Username
}

func (u *user) WebAuthnDisplayName() string {
	return u.Username
}

func (u *user) WebAuthnCredentials() []webauthn.Credential {
	return u.credentials
}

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

// BeginSignup stores nothing until FinishSignup.
func (s *Service) BeginSignup(ctx context.Context) (*Request, error) {
	name, err := s.freeName(ctx)
	if err != nil {
		return nil, err
	}

	a := Account{
		ID:       rand.Text(),
		Username: name,
	}

	return s.beginRegistration(kindSignup, &user{Account: a})
}

func (s *Service) freeName(ctx context.Context) (string, error) {
	for attempt := range 20 {
		name := randomName()
		if attempt >= 5 {
			// Short names are running out.
			name = randomLongName()
		}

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

// FinishSignup returns the recovery codes, which can't be read again later. The
// link token is empty for an open sign-up.
func (s *Service) FinishSignup(
	ctx context.Context, challengeID string, answer []byte, device, termsVersion, linkToken string,
) (*Session, []string, error) {
	c, ok := s.challenges.take(challengeID, kindSignup)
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
			err := q.CreateAccount(ctx, sqlc.CreateAccountParams{
				ID:        c.account.ID,
				Username:  c.account.Username,
				CreatedAt: now,
			})
			if err != nil {
				return err
			}

			if err := storePasskey(ctx, q, c.account.ID, credential, device); err != nil {
				return err
			}

			if codes, err = replaceRecoveryCodes(ctx, q, c.account.ID); err != nil {
				return err
			}

			if termsVersion != "" {
				err := q.AcceptTerms(ctx, sqlc.AcceptTermsParams{
					ID:      c.account.ID,
					Version: &termsVersion,
					Now:     &now,
				})
				if err != nil {
					return err
				}
			}

			if linkToken != "" {
				if err := useSignupLink(ctx, q, linkToken, c.account); err != nil {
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

	s.inUse.Store(true)

	return session, codes, nil
}

func (s *Service) BeginSignin() (*Request, error) {
	options, data, err := s.webauthn.BeginDiscoverableLogin()
	if err != nil {
		return nil, err
	}

	return s.request(challenge{
		kind: kindSignin,
		data: *data,
	}, options.Response), nil
}

// FinishSignin also works for an account waiting to be deleted, so check
// DeletionDueAt.
func (s *Service) FinishSignin(ctx context.Context, challengeID string, answer []byte, device string) (*Session, error) {
	c, ok := s.challenges.take(challengeID, kindSignin)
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

	if found.blocked() {
		return nil, ErrBlocked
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

func (s *Service) BeginConfirm(ctx context.Context, a Account) (*Request, error) {
	u, err := s.loadUser(ctx, a.ID)
	if err != nil {
		return nil, err
	}

	options, data, err := s.webauthn.BeginLogin(u)
	if err != nil {
		return nil, err
	}

	return s.request(challenge{
		kind:    kindConfirm,
		account: a,
		data:    *data,
	}, options.Response), nil
}

func (s *Service) FinishConfirm(ctx context.Context, session *Session, challengeID string, answer []byte) error {
	c, ok := s.challenges.take(challengeID, kindConfirm)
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

			return q.ConfirmSession(ctx, sqlc.ConfirmSessionParams{
				ID:  session.ID,
				Now: formatTime(time.Now()),
			})
		},
	)
}

func (s *Service) BeginAddPasskey(ctx context.Context, a Account) (*Request, error) {
	u, err := s.loadUser(ctx, a.ID)
	if err != nil {
		return nil, err
	}

	return s.beginRegistration(kindAddPasskey, u)
}

func (s *Service) FinishAddPasskey(ctx context.Context, session *Session, challengeID string, answer []byte, device string) error {
	c, ok := s.challenges.take(challengeID, kindAddPasskey)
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
			if err := storePasskey(ctx, q, u.ID, credential, device); err != nil {
				return err
			}

			return q.FinishRecovery(ctx, session.ID)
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
		p := Passkey{
			ID:   r.ID,
			Name: r.Name,
		}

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

// RemovePasskey also signs out everywhere else, because the passkey may be on a
// device that was lost or stolen.
func (s *Service) RemovePasskey(ctx context.Context, session *Session, id string) error {
	return s.inTx(
		ctx, func(q *sqlc.Queries) error {
			err := q.DeletePasskey(ctx, sqlc.DeletePasskeyParams{
				ID:        id,
				AccountID: session.Account.ID,
			})
			if err != nil {
				return err
			}

			return q.DeleteOtherSessions(ctx, sqlc.DeleteOtherSessionsParams{
				AccountID: session.Account.ID,
				Keep:      session.ID,
			})
		},
	)
}

func (s *Service) beginRegistration(kind challengeKind, u *user) (*Request, error) {
	exclude := make([]protocol.CredentialDescriptor, 0, len(u.credentials))
	for _, c := range u.credentials {
		exclude = append(exclude, c.Descriptor())
	}

	options, data, err := s.webauthn.BeginRegistration(u, webauthn.WithExclusions(exclude))
	if err != nil {
		return nil, err
	}

	return s.request(challenge{
		kind:    kind,
		account: u.Account,
		data:    *data,
	}, options.Response), nil
}

func (s *Service) finishRegistration(u *user, c challenge, answer []byte) (*webauthn.Credential, error) {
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

func (s *Service) request(c challenge, options any) *Request {
	return &Request{
		Challenge: s.challenges.add(c),
		Options:   options,
	}
}

func passkeyID(c *webauthn.Credential) string {
	return base64.RawURLEncoding.EncodeToString(c.ID)
}

func storePasskey(ctx context.Context, q *sqlc.Queries, accountID string, c *webauthn.Credential, userAgent string) error {
	record, err := json.Marshal(c)
	if err != nil {
		return err
	}

	return q.CreatePasskey(
		ctx, sqlc.CreatePasskeyParams{
			ID:         passkeyID(c),
			AccountID:  accountID,
			Name:       passkeyName(c, userAgent),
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
	return q.UsePasskey(ctx, sqlc.UsePasskeyParams{
		ID:         passkeyID(c),
		Credential: string(record),
		Now:        &now,
	})
}

func rejected(err error) error {
	var detail *protocol.Error
	if errors.As(err, &detail) && detail.DevInfo != "" {
		return fmt.Errorf("%w: %s: %s", ErrRejected, detail.Details, detail.DevInfo)
	}

	return fmt.Errorf("%w: %v", ErrRejected, err)
}

// passkeyName returns where the passkey is kept, like "1Password", or the
// browser that made it if that isn't known.
func passkeyName(c *webauthn.Credential, userAgent string) string {
	id, err := uuid.FromBytes(c.Authenticator.AAGUID)
	if err != nil {
		return deviceName(userAgent)
	}

	provider, err := aaguids.GetMetadata(id.String())
	if err != nil {
		return deviceName(userAgent)
	}

	return provider.Name
}
