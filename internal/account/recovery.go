package account

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/yaps-sh/yaps/internal/database/sqlc"
)

// never is a time that doesn't come.
var never = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)

const (
	RecoveryCodeCount = 8

	recoveryCodeLength = 20
	recoveryCodeGroup  = 5
	// 32 characters, so every random byte maps to one without bias. 0, 1, I and O
	// are left out because they look alike.
	recoveryAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
)

// Recover signs someone in with a recovery code, which is used up. Like
// FinishSignin, the account may be waiting for deletion.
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
				ctx, sqlc.UseRecoveryCodeParams{AccountID: a.ID, CodeHash: hash(normalizeCode(code))},
			)
			if err != nil {
				return err
			}
			if n == 0 {
				return ErrRejected
			}
			left, err := q.CountRecoveryCodes(ctx, a.ID)
			if err != nil {
				return err
			}
			until := time.Now().Add(recoveryTime)
			if left == 0 {
				// There is no code left to try again with, so running out of time
				// would lock them out.
				until = never
			}
			session, err = createSession(ctx, q, *a, device, &until)
			return err
		},
	)
	return session, err
}

// NewRecoveryCodes replaces every code the account has.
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
			ctx, sqlc.CreateRecoveryCodeParams{AccountID: accountID, CodeHash: hash(normalizeCode(codes[i]))},
		)
		if err != nil {
			return nil, err
		}
	}
	return codes, nil
}

func newRecoveryCode() string {
	random := make([]byte, recoveryCodeLength)
	if _, err := rand.Read(random); err != nil {
		panic("account: no randomness: " + err.Error())
	}
	var b strings.Builder
	for i, c := range random {
		if i > 0 && i%recoveryCodeGroup == 0 {
			b.WriteByte('-')
		}
		b.WriteByte(recoveryAlphabet[int(c)%len(recoveryAlphabet)])
	}
	return b.String()
}

// normalizeCode accepts a code however it was typed or pasted.
func normalizeCode(code string) string {
	return strings.Map(
		func(r rune) rune {
			if strings.ContainsRune(recoveryAlphabet, r) {
				return r
			}
			return -1
		}, strings.ToUpper(code),
	)
}

func normalizeUsername(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}
