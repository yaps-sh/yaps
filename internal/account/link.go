package account

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"time"

	"github.com/yaps-sh/yaps/internal/database/sqlc"
)

const (
	LinkAdmin    = "admin"
	LinkInvite   = "invite"
	LinkRecovery = "recovery"

	inviteLifetime = 7 * 24 * time.Hour
	linkLifetime   = time.Hour
	linkHistory    = 30 * 24 * time.Hour
)

// Link works once. Only its hash is stored, so nobody can read it back.
type Link struct {
	ID        int64
	Kind      string
	AccountID string
	CreatedBy string
	CreatedAt time.Time
	ExpiresAt time.Time
	UsedBy    string
}

func (l *Link) Expired() bool {
	return !time.Now().Before(l.ExpiresAt)
}

// Link returns ErrRejected when the link was used or has expired.
func (s *Service) Link(ctx context.Context, token string) (*Link, error) {
	row, err := s.db.ReadQueries.GetLink(ctx, sqlc.GetLinkParams{
		TokenHash: hash(token),
		Now:       formatTime(time.Now()),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRejected
	}

	if err != nil {
		return nil, err
	}

	return linkFromRow(row)
}

// NewAdminLink replaces the links from earlier starts. It returns an empty
// token when there is an admin already, unless force is set.
func (s *Service) NewAdminLink(ctx context.Context, force bool) (string, error) {
	var token string
	err := s.inTx(
		ctx, func(q *sqlc.Queries) error {
			if err := q.DeleteAdminLinks(ctx); err != nil {
				return err
			}

			admins, err := q.CountActiveAdmins(ctx)
			if err != nil || (admins > 0 && !force) {
				return err
			}

			token, err = createLink(ctx, q, LinkAdmin, "", "", linkLifetime)
			return err
		},
	)

	return token, err
}

// AcceptAdminLink makes an account that exists already an admin.
func (s *Service) AcceptAdminLink(ctx context.Context, token string, a Account) error {
	return s.inTx(
		ctx, func(q *sqlc.Queries) error {
			link, err := useLink(ctx, q, token, a.Username)
			if err != nil {
				return err
			}

			if link.Kind != LinkAdmin {
				return ErrRejected
			}

			return becomeAdmin(ctx, q, a)
		},
	)
}

// AcceptRecoveryLink signs in, so the person can add a new passkey.
func (s *Service) AcceptRecoveryLink(ctx context.Context, token, device string) (*Session, error) {
	var session *Session
	err := s.inTx(
		ctx, func(q *sqlc.Queries) error {
			link, err := useLink(ctx, q, token, "-")
			if err != nil {
				return err
			}

			if link.Kind != LinkRecovery || link.AccountID == nil {
				return ErrRejected
			}

			row, err := q.GetAccount(ctx, *link.AccountID)
			if err != nil {
				return err
			}

			a, err := fromRow(row)
			if err != nil {
				return err
			}

			if a.overdue() {
				return ErrRejected
			}

			if a.blocked() {
				return ErrBlocked
			}

			if err := addLog(ctx, q, "", "Recovery link used", a.Username, ""); err != nil {
				return err
			}

			session, err = createSession(ctx, q, *a, device, true)
			return err
		},
	)

	return session, err
}

func (s *Service) Invites(ctx context.Context) ([]Link, error) {
	rows, err := s.db.ReadQueries.ListInvites(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]Link, 0, len(rows))
	for _, row := range rows {
		link, err := linkFromRow(row)
		if err != nil {
			return nil, err
		}

		out = append(out, *link)
	}

	return out, nil
}

func (s *Service) NewInvite(ctx context.Context, actor string) (string, error) {
	var token string
	err := s.inTx(
		ctx, func(q *sqlc.Queries) error {
			var err error
			if token, err = createLink(ctx, q, LinkInvite, "", actor, inviteLifetime); err != nil {
				return err
			}

			return addLog(ctx, q, actor, "Created an invite", "", "")
		},
	)

	return token, err
}

func (s *Service) RevokeInvite(ctx context.Context, actor string, id int64) error {
	return s.inTx(
		ctx, func(q *sqlc.Queries) error {
			n, err := q.DeleteInvite(ctx, id)
			if err != nil || n == 0 {
				return err
			}

			return addLog(ctx, q, actor, "Revoked an invite", "", "")
		},
	)
}

func useSignupLink(ctx context.Context, q *sqlc.Queries, token string, a Account) error {
	link, err := useLink(ctx, q, token, a.Username)
	if err != nil {
		return err
	}

	switch link.Kind {
	case LinkAdmin:
		return becomeAdmin(ctx, q, a)
	case LinkInvite:
		return nil
	default:
		return ErrRejected
	}
}

func becomeAdmin(ctx context.Context, q *sqlc.Queries, a Account) error {
	err := q.SetAdmin(ctx, sqlc.SetAdminParams{
		ID:      a.ID,
		IsAdmin: 1,
	})
	if err != nil {
		return err
	}

	return addLog(ctx, q, "", "Admin link used", a.Username, "")
}

func createLink(ctx context.Context, q *sqlc.Queries, kind, accountID, actor string, lifetime time.Duration) (string, error) {
	token := rand.Text()
	now := time.Now()
	params := sqlc.CreateLinkParams{
		TokenHash: hash(token),
		Kind:      kind,
		CreatedBy: actor,
		Now:       formatTime(now),
		ExpiresAt: formatTime(now.Add(lifetime)),
	}

	if accountID != "" {
		params.AccountID = &accountID
	}

	return token, q.CreateLink(ctx, params)
}

func useLink(ctx context.Context, q *sqlc.Queries, token, usedBy string) (sqlc.Link, error) {
	link, err := q.UseLink(ctx, sqlc.UseLinkParams{
		TokenHash: hash(token),
		UsedBy:    &usedBy,
		Now:       formatTime(time.Now()),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return link, ErrRejected
	}

	return link, err
}

func linkFromRow(row sqlc.Link) (*Link, error) {
	link := &Link{
		ID:        row.ID,
		Kind:      row.Kind,
		CreatedBy: row.CreatedBy,
	}

	if row.AccountID != nil {
		link.AccountID = *row.AccountID
	}

	if row.UsedBy != nil {
		link.UsedBy = *row.UsedBy
	}

	var err error
	if link.CreatedAt, err = time.Parse(time.RFC3339, row.CreatedAt); err != nil {
		return nil, err
	}

	link.ExpiresAt, err = time.Parse(time.RFC3339, row.ExpiresAt)
	return link, err
}

func addLog(ctx context.Context, q *sqlc.Queries, actor, action, subject, detail string) error {
	return q.AddLogEntry(ctx, sqlc.AddLogEntryParams{
		Now:     formatTime(time.Now()),
		Actor:   actor,
		Action:  action,
		Subject: subject,
		Detail:  detail,
	})
}
