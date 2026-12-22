// Package account holds everything about signing up and signing in: accounts,
// passkeys, recovery codes and sessions.
package account

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/yaps-sh/yaps/internal/database"
	"github.com/yaps-sh/yaps/internal/database/sqlc"
)

const (
	// SessionLifetime is how long someone stays signed in after their last visit.
	SessionLifetime = 30 * 24 * time.Hour
	// DeletionDelay is how long a deleted account can still be restored.
	DeletionDelay = 7 * 24 * time.Hour

	sweepInterval = 15 * time.Minute
)

var (
	// ErrRejected means a passkey, recovery code or session wasn't accepted.
	ErrRejected = errors.New("account: not accepted")
	// ErrLastPasskey means removing a passkey would leave the account without any.
	ErrLastPasskey = errors.New("account: can't remove the last passkey")
)

type Service struct {
	db         *database.Database
	webauthn   *webauthn.WebAuthn
	ceremonies *ceremonies
}

type Account struct {
	ID        string
	Username  string
	CreatedAt time.Time
	// DeletionDueAt is set while the account waits to be deleted.
	DeletionDueAt *time.Time
}

// overdue reports whether the time to restore the account is over. Until the
// next sweep deletes it, it is treated as if it were gone.
func (a *Account) overdue() bool {
	return a.DeletionDueAt != nil && !time.Now().Before(*a.DeletionDueAt)
}

// New needs a baseURL that passkeys work on, see config.PasskeySupport.
func New(db *database.Database, baseURL, siteName string) (*Service, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse base URL: %w", err)
	}
	timeout := webauthn.TimeoutConfig{Enforce: true, Timeout: ceremonyTimeout, TimeoutUVD: ceremonyTimeout}
	wa, err := webauthn.New(
		&webauthn.Config{
			RPID:          u.Hostname(),
			RPDisplayName: siteName,
			RPOrigins:     []string{u.Scheme + "://" + u.Host},
			// The passkey is the only thing protecting an account, so it always has
			// to be unlocked with a PIN, fingerprint or face.
			AuthenticatorSelection: protocol.AuthenticatorSelection{
				ResidentKey:      protocol.ResidentKeyRequirementRequired,
				UserVerification: protocol.VerificationRequired,
			},
			AttestationPreference: protocol.PreferNoAttestation,
			Timeouts:              webauthn.TimeoutsConfig{Login: timeout, Registration: timeout},
		},
	)
	if err != nil {
		return nil, fmt.Errorf("failed to set up passkeys: %w", err)
	}
	return &Service{db: db, webauthn: wa, ceremonies: newCeremonies()}, nil
}

// Exist reports whether the instance has any accounts.
func Exist(ctx context.Context, db *database.Database) (bool, error) {
	n, err := db.ReadQueries.CountAccounts(ctx)
	return n > 0, err
}

// ByUsername returns sql.ErrNoRows for an account that doesn't exist or is
// waiting to be deleted.
func (s *Service) ByUsername(ctx context.Context, username string) (*Account, error) {
	row, err := s.db.ReadQueries.GetAccountByUsername(ctx, normalizeUsername(username))
	if err != nil {
		return nil, err
	}
	a, err := fromRow(row)
	if err != nil {
		return nil, err
	}
	if a.DeletionDueAt != nil {
		return nil, sql.ErrNoRows
	}
	return a, nil
}

// ScheduleDeletion hides the account and everything it owns, and ends all of
// its sessions. Sweep deletes it once the delay is over.
func (s *Service) ScheduleDeletion(ctx context.Context, accountID string) (time.Time, error) {
	due := time.Now().UTC().Add(DeletionDelay).Truncate(time.Second)
	err := s.inTx(
		ctx, func(q *sqlc.Queries) error {
			formatted := formatTime(due)
			err := q.ScheduleAccountDeletion(ctx, sqlc.ScheduleAccountDeletionParams{ID: accountID, DeletionDueAt: &formatted})
			if err != nil {
				return err
			}
			return q.DeleteOtherSessions(ctx, sqlc.DeleteOtherSessionsParams{AccountID: accountID, Keep: 0})
		},
	)
	return due, err
}

// Restore cancels a scheduled deletion, unless its time is up.
func (s *Service) Restore(ctx context.Context, accountID string) error {
	return s.db.WriteQueries.RestoreAccount(ctx, sqlc.RestoreAccountParams{ID: accountID, Now: new(formatTime(time.Now()))})
}

// AcceptTerms records that the account agreed to a version of the terms.
func (s *Service) AcceptTerms(ctx context.Context, accountID, version string) error {
	return s.db.WriteQueries.AcceptTerms(
		ctx, sqlc.AcceptTermsParams{AccountID: accountID, Version: version, AcceptedAt: formatTime(time.Now())},
	)
}

func (s *Service) HasAcceptedTerms(ctx context.Context, accountID, version string) (bool, error) {
	return s.db.ReadQueries.HasAcceptedTerms(ctx, sqlc.HasAcceptedTermsParams{AccountID: accountID, Version: version})
}

// RunSweeper deletes accounts whose time is up and expired sessions, until ctx
// is cancelled. It doesn't need a Service, because what people deleted has to go
// even when nobody can sign in anymore. onDelete runs for every paste deleted
// with its account.
func RunSweeper(ctx context.Context, db *database.Database, onDelete func(pasteID string)) {
	ticker := time.NewTicker(sweepInterval)
	defer ticker.Stop()
	for {
		if err := sweep(ctx, db, time.Now(), onDelete); err != nil {
			slog.WarnContext(ctx, "failed to sweep accounts", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func sweep(ctx context.Context, db *database.Database, now time.Time, onDelete func(pasteID string)) error {
	formatted := formatTime(now)
	var pastes []string
	var accounts int64
	err := inTx(
		ctx, db, func(q *sqlc.Queries) error {
			var err error
			// Deleting the accounts would delete their pastes too, but wouldn't say
			// which ones, and their preview images have to go as well.
			if pastes, err = q.DeletePastesOfDueAccounts(ctx, &formatted); err != nil {
				return err
			}
			if accounts, err = q.DeleteDueAccounts(ctx, &formatted); err != nil {
				return err
			}
			return q.DeleteExpiredSessions(ctx, sessionCutoff(now))
		},
	)
	if err != nil {
		return err
	}
	for _, id := range pastes {
		onDelete(id)
	}
	if accounts > 0 {
		slog.InfoContext(ctx, "deleted accounts", "accounts", accounts, "pastes", len(pastes))
	}
	return nil
}

func (s *Service) inTx(ctx context.Context, fn func(q *sqlc.Queries) error) error {
	return inTx(ctx, s.db, fn)
}

func inTx(ctx context.Context, db *database.Database, fn func(q *sqlc.Queries) error) error {
	tx, err := db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(db.WriteQueries.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit()
}

func fromRow(row sqlc.Account) (*Account, error) {
	created, err := time.Parse(time.RFC3339, row.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("failed to parse created at: %w", err)
	}
	a := &Account{ID: row.ID, Username: row.Username, CreatedAt: created}
	if row.DeletionDueAt != nil {
		due, err := time.Parse(time.RFC3339, *row.DeletionDueAt)
		if err != nil {
			return nil, fmt.Errorf("failed to parse deletion due at: %w", err)
		}
		a.DeletionDueAt = &due
	}
	return a, nil
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// randomToken returns 256 random bits as hex.
func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("account: no randomness: " + err.Error())
	}
	return hex.EncodeToString(b)
}

func hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}
