package account

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/mileusna/useragent"
	"github.com/yaps-sh/yaps/internal/database/sqlc"
)

const (
	confirmedFor = 10 * time.Minute
	recoveryTime = time.Hour
	// touchAfter avoids a database write on every request.
	touchAfter = time.Hour
)

type Session struct {
	ID int64
	// Token is only set on a new session. The database holds its hash.
	Token       string
	Account     Account
	Device      string
	LastUsedAt  time.Time
	ConfirmedAt time.Time
	// recoveringUntil is set after using a recovery code, until a passkey is added.
	recoveringUntil time.Time
}

func (s *Session) Confirmed() bool {
	return time.Since(s.ConfirmedAt) < confirmedFor
}

// MayAddPasskey also allows someone who used a recovery code, because they
// can't confirm with the passkey they lost.
func (s *Session) MayAddPasskey() bool {
	return s.Confirmed() || time.Now().Before(s.recoveringUntil)
}

// Session reports renewed when the cookie needs a new expiry too.
func (s *Service) Session(ctx context.Context, token string) (session *Session, renewed bool, err error) {
	now := time.Now()
	row, err := s.db.ReadQueries.GetSession(
		ctx, sqlc.GetSessionParams{TokenHash: hash(token), Cutoff: sessionCutoff(now)},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, ErrRejected
	}
	if err != nil {
		return nil, false, err
	}
	a, err := fromRow(row.Account)
	if err != nil {
		return nil, false, err
	}
	if a.overdue() {
		return nil, false, ErrRejected
	}
	if session, err = sessionFromRow(row.Session, *a); err != nil {
		return nil, false, err
	}
	if now.Sub(session.LastUsedAt) >= touchAfter {
		if err := s.db.WriteQueries.TouchSession(ctx, sqlc.TouchSessionParams{ID: session.ID, Now: formatTime(now)}); err != nil {
			return nil, false, err
		}
		session.LastUsedAt = now
		renewed = true
	}
	return session, renewed, nil
}

func (s *Service) Sessions(ctx context.Context, a Account) ([]Session, error) {
	rows, err := s.db.ReadQueries.ListSessions(
		ctx, sqlc.ListSessionsParams{AccountID: a.ID, Cutoff: sessionCutoff(time.Now())},
	)
	if err != nil {
		return nil, err
	}
	out := make([]Session, 0, len(rows))
	for _, row := range rows {
		session, err := sessionFromRow(row, a)
		if err != nil {
			return nil, err
		}
		out = append(out, *session)
	}
	return out, nil
}

func (s *Service) EndSession(ctx context.Context, accountID string, id int64) error {
	return s.db.WriteQueries.DeleteSession(ctx, sqlc.DeleteSessionParams{ID: id, AccountID: accountID})
}

func (s *Service) EndOtherSessions(ctx context.Context, session *Session) error {
	return s.db.WriteQueries.DeleteOtherSessions(
		ctx, sqlc.DeleteOtherSessionsParams{AccountID: session.Account.ID, Keep: session.ID},
	)
}

func createSession(ctx context.Context, q *sqlc.Queries, a Account, userAgent string, recoverUntil *time.Time) (*Session, error) {
	token := randomToken()
	var recoveringUntil *string
	if recoverUntil != nil {
		recoveringUntil = new(formatTime(*recoverUntil))
	}
	row, err := q.CreateSession(
		ctx, sqlc.CreateSessionParams{
			TokenHash: hash(token),
			AccountID: a.ID,
			Device:    deviceName(userAgent),
			Now:       formatTime(time.Now()),

			RecoveringUntil: recoveringUntil,
		},
	)
	if err != nil {
		return nil, err
	}
	session, err := sessionFromRow(row, a)
	if err != nil {
		return nil, err
	}
	session.Token = token
	return session, nil
}

func sessionFromRow(row sqlc.Session, a Account) (*Session, error) {
	used, err := time.Parse(time.RFC3339, row.LastUsedAt)
	if err != nil {
		return nil, err
	}
	confirmed, err := time.Parse(time.RFC3339, row.ConfirmedAt)
	if err != nil {
		return nil, err
	}
	s := &Session{ID: row.ID, Account: a, Device: row.Device, LastUsedAt: used, ConfirmedAt: confirmed}
	if row.RecoveringUntil != nil {
		if s.recoveringUntil, err = time.Parse(time.RFC3339, *row.RecoveringUntil); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func sessionCutoff(now time.Time) string {
	return formatTime(now.Add(-SessionLifetime))
}

// deviceName returns something like "Firefox on Linux".
func deviceName(userAgent string) string {
	ua := useragent.Parse(userAgent)
	name, os := truncate(ua.Name), truncate(ua.OS)
	switch {
	case name != "" && os != "":
		return name + " on " + os
	case name != "" || os != "":
		return name + os
	default:
		return "Unknown device"
	}
}

func truncate(s string) string {
	if r := []rune(s); len(r) > 40 {
		return string(r[:40])
	}
	return s
}
