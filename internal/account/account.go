// Package account handles accounts, passkeys, recovery codes and sessions.
package account

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/yaps-sh/yaps/internal/database"
	"github.com/yaps-sh/yaps/internal/database/sqlc"
)

const (
	SessionLifetime = 30 * 24 * time.Hour
	DeletionDelay   = 7 * 24 * time.Hour

	sweepInterval = 15 * time.Minute
)

var (
	ErrRejected = errors.New("account: not accepted")
	// ErrBlocked means an admin stopped the account from signing in.
	ErrBlocked   = errors.New("account: blocked")
	ErrLastAdmin = errors.New("account: last admin")
)

type Service struct {
	db         *database.Database
	webauthn   *webauthn.WebAuthn
	challenges *challengeStore
	inUse      atomic.Bool
}

type Account struct {
	ID            string
	Username      string
	CreatedAt     time.Time
	DeletionDueAt *time.Time
	TermsVersion  string
	Admin         bool
	// Restriction is empty, SigninBlocked or Suspended.
	Restriction    string
	DeletedByAdmin bool
}

func (a *Account) blocked() bool {
	return a.Restriction != "" || a.DeletedByAdmin
}

// overdue accounts count as gone, even before the next sweep deletes them.
func (a *Account) overdue() bool {
	return a.DeletionDueAt != nil && !time.Now().Before(*a.DeletionDueAt)
}

func New(ctx context.Context, db *database.Database, baseURL, siteName string) (*Service, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse base URL: %w", err)
	}

	timeout := webauthn.TimeoutConfig{
		Enforce:    true,
		Timeout:    challengeTimeout,
		TimeoutUVD: challengeTimeout,
	}

	wa, err := webauthn.New(
		&webauthn.Config{
			RPID:          u.Hostname(),
			RPDisplayName: siteName,
			RPOrigins:     []string{u.Scheme + "://" + u.Host},
			// Always ask for a PIN, fingerprint or face: there is no password behind it.
			AuthenticatorSelection: protocol.AuthenticatorSelection{
				ResidentKey:      protocol.ResidentKeyRequirementRequired,
				UserVerification: protocol.VerificationRequired,
			},
			AttestationPreference: protocol.PreferNoAttestation,
			Timeouts: webauthn.TimeoutsConfig{
				Login:        timeout,
				Registration: timeout,
			},
		},
	)
	if err != nil {
		return nil, fmt.Errorf("failed to set up passkeys: %w", err)
	}

	s := &Service{
		db:         db,
		webauthn:   wa,
		challenges: newChallengeStore(),
	}

	exist, err := Exist(ctx, db)
	if err != nil {
		return nil, err
	}

	s.inUse.Store(exist)
	return s, nil
}

// InUse reports whether anyone has an account.
func (s *Service) InUse() bool {
	return s.inUse.Load()
}

func Exist(ctx context.Context, db *database.Database) (bool, error) {
	n, err := db.ReadQueries.CountAccounts(ctx)
	return n > 0, err
}

func (s *Service) ByUsername(ctx context.Context, username string) (*Account, error) {
	row, err := s.db.ReadQueries.GetAccountByUsername(ctx, normalizeUsername(username))
	if err != nil {
		return nil, err
	}

	a, err := fromRow(row)
	if err != nil {
		return nil, err
	}

	if a.DeletionDueAt != nil || a.Restriction == Suspended {
		return nil, sql.ErrNoRows
	}

	return a, nil
}

func (s *Service) ScheduleDeletion(ctx context.Context, accountID string) (time.Time, error) {
	var due time.Time
	err := s.inTx(
		ctx, func(q *sqlc.Queries) error {
			var err error
			due, err = scheduleDeletion(ctx, q, accountID, false)
			return err
		},
	)

	return due, err
}

func scheduleDeletion(ctx context.Context, q *sqlc.Queries, accountID string, byAdmin bool) (time.Time, error) {
	due := time.Now().UTC().Add(DeletionDelay).Truncate(time.Second)
	err := q.ScheduleAccountDeletion(ctx, sqlc.ScheduleAccountDeletionParams{
		ID:            accountID,
		DeletionDueAt: new(formatTime(due)),
		ByAdmin:       flag(byAdmin),
	})
	if err != nil {
		return due, err
	}

	if err := keepOneAdmin(ctx, q, accountID); err != nil {
		return due, err
	}

	if err := q.DeleteLinksBy(ctx, accountID); err != nil {
		return due, err
	}

	return due, signOutEverywhere(ctx, q, accountID)
}

func signOutEverywhere(ctx context.Context, q *sqlc.Queries, accountID string) error {
	return q.DeleteOtherSessions(ctx, sqlc.DeleteOtherSessionsParams{
		AccountID: accountID,
		Keep:      0,
	})
}

func (s *Service) Restore(ctx context.Context, accountID string) error {
	return s.db.WriteQueries.RestoreAccount(ctx, sqlc.RestoreAccountParams{
		ID:  accountID,
		Now: new(formatTime(time.Now())),
	})
}

func (s *Service) AcceptTerms(ctx context.Context, accountID, version string) error {
	return s.db.WriteQueries.AcceptTerms(
		ctx, sqlc.AcceptTermsParams{
			ID:      accountID,
			Version: &version,
			Now:     new(formatTime(time.Now())),
		},
	)
}

// RunSweeper doesn't need a Service, so deletions still happen when sign-in is off.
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
			if err := q.KeepPastesOfDueAccounts(ctx, &formatted); err != nil {
				return err
			}

			// Pastes go first because onDelete needs their IDs.
			if pastes, err = q.DeletePastesOfDueAccounts(ctx, &formatted); err != nil {
				return err
			}

			if accounts, err = q.DeleteDueAccounts(ctx, &formatted); err != nil {
				return err
			}

			// Used invites stay on the list for a while.
			if err := q.DeleteOldLinks(ctx, formatTime(now.Add(-linkHistory))); err != nil {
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

	a := &Account{
		ID:             row.ID,
		Username:       row.Username,
		CreatedAt:      created,
		Admin:          row.IsAdmin != 0,
		Restriction:    row.Restriction,
		DeletedByAdmin: row.DeletedByAdmin != 0,
	}

	if row.DeletionDueAt != nil {
		due, err := time.Parse(time.RFC3339, *row.DeletionDueAt)
		if err != nil {
			return nil, fmt.Errorf("failed to parse deletion due at: %w", err)
		}

		a.DeletionDueAt = &due
	}

	if row.TermsVersion != nil {
		a.TermsVersion = *row.TermsVersion
	}

	return a, nil
}

func flag(b bool) int64 {
	if b {
		return 1
	}

	return 0
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}
