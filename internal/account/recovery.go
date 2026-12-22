package account

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"strings"

	"github.com/yaps-sh/yaps/internal/database/sqlc"
)

const RecoveryCodeCount = 8

// Recover also works for an account waiting to be deleted, so check
// DeletionDueAt.
func (s *Service) Recover(ctx context.Context, username, code, device string) (*Session, error) {
	row, err := s.db.ReadQueries.GetAccountByUsername(ctx, normalizeUsername(username))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRejected
	}

	if err != nil {
		return nil, err
	}

	a, err := fromRow(row)
	if err != nil {
		return nil, err
	}

	if a.overdue() {
		return nil, ErrRejected
	}

	var session *Session
	err = s.inTx(
		ctx, func(q *sqlc.Queries) error {
			n, err := q.UseRecoveryCode(
				ctx, sqlc.UseRecoveryCodeParams{
					AccountID: a.ID,
					CodeHash:  hash(normalizeCode(code)),
				},
			)
			if err != nil {
				return err
			}

			if n == 0 {
				return ErrRejected
			}

			if a.blocked() {
				return ErrBlocked
			}

			session, err = createSession(ctx, q, *a, device, true)
			return err
		},
	)

	return session, err
}

func (s *Service) NewRecoveryCodes(ctx context.Context, accountID string) ([]string, error) {
	var codes []string
	err := s.inTx(
		ctx, func(q *sqlc.Queries) error {
			var err error
			codes, err = replaceRecoveryCodes(ctx, q, accountID)
			return err
		},
	)

	return codes, err
}

func (s *Service) RecoveryCodesLeft(ctx context.Context, accountID string) (int64, error) {
	return s.db.ReadQueries.CountRecoveryCodes(ctx, accountID)
}

func replaceRecoveryCodes(ctx context.Context, q *sqlc.Queries, accountID string) ([]string, error) {
	if err := q.DeleteRecoveryCodes(ctx, accountID); err != nil {
		return nil, err
	}

	codes := make([]string, RecoveryCodeCount)
	for i := range codes {
		codes[i] = newRecoveryCode()
		err := q.CreateRecoveryCode(
			ctx, sqlc.CreateRecoveryCodeParams{
				AccountID: accountID,
				CodeHash:  hash(normalizeCode(codes[i])),
			},
		)
		if err != nil {
			return nil, err
		}
	}

	return codes, nil
}

func newRecoveryCode() string {
	t := rand.Text()
	return t[:5] + "-" + t[5:10] + "-" + t[10:15] + "-" + t[15:20]
}

func normalizeCode(code string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(code)))
}

func normalizeUsername(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}
