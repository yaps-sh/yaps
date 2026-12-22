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
	// confirmedFor is how long sensitive changes work after using a passkey.
	confirmedFor = 10 * time.Minute
	// recoveryTime is how long a recovery code lets someone add a new passkey.
	recoveryTime = time.Hour
	// touchAfter keeps a visit from writing to the database on every request.
	touchAfter = time.Hour
)

type Session struct {
	ID int64
	// Token identifies the session in the browser's cookie. Only its hash is
	// stored, so it is empty except on a session that was just created.
	Token       string
	Account     Account
	Device      string
	LastUsedAt  time.Time
	ConfirmedAt time.Time
	// recoveringUntil is set on a session that started with a recovery code,
	// until it adds a passkey.
	recoveringUntil time.Time
}

// Confirmed reports whether the person proved who they are recently enough to
// make sensitive changes.
func (s *Session) Confirmed() bool {
	return time.Since(s.ConfirmedAt) < confirmedFor
}

// MayAddPasskey is like Confirmed, but gives someone who used a recovery code
// more time. They can't confirm with a passkey, because they lost it.
func (s *Session) MayAddPasskey() bool {
	return s.Confirmed() || time.Now().Before(s.recoveringUntil)
}

// Session returns the session a cookie belongs to, or ErrRejected. renewed is
// true when its lifetime just started over, so the cookie's should as well.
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

// Sessions lists where the account is signed in, most recent first.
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

// createSession signs someone in. recovering is how long they can add a passkey
// without using one, after a recovery code.
func createSession(ctx context.Context, q *sqlc.Queries, a Account, userAgent string, recovering time.Duration) (*Session, error) {
	token := randomToken()
	now := time.Now()
	var recoveringUntil *string
	if recovering > 0 {
		recoveringUntil = new(formatTime(now.Add(recovering)))
	}
	row, err := q.CreateSession(
		ctx, sqlc.CreateSessionParams{
			TokenHash: hash(token),
			AccountID: a.ID,
			Device:    deviceName(userAgent),
			Now:       formatTime(now),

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

// deviceName turns a User-Agent header into something like "Firefox on Linux".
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
