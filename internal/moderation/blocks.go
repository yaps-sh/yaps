package moderation

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/yaps-sh/yaps/internal/database/sqlc"
)

const maxBlocks = 500

type BlockedContent struct {
	Hash      string
	PasteID   string
	PasteName string
	Reason    string
	By        string
	CreatedAt time.Time
	Tries     int64
}

type Ban struct {
	Visitor   string
	Reason    string
	By        string
	CreatedAt time.Time
	// EndsAt is zero for a ban that never ends.
	EndsAt time.Time
	Times  int64
}

func (s *Service) BlockedContent(ctx context.Context) ([]BlockedContent, error) {
	rows, err := s.db.ReadQueries.ListBlockedContent(ctx, maxBlocks)
	if err != nil {
		return nil, err
	}

	out := make([]BlockedContent, 0, len(rows))
	for _, row := range rows {
		b := BlockedContent{
			Hash:      row.Hash,
			PasteID:   row.PasteID,
			PasteName: row.PasteName,
			Reason:    row.Reason,
			By:        row.CreatedBy,
			Tries:     row.Tries,
		}

		if err := (times{{&row.CreatedAt, &b.CreatedAt}}).parse(); err != nil {
			return nil, err
		}

		out = append(out, b)
	}

	return out, nil
}

func (s *Service) Unblock(ctx context.Context, actor, hash string) error {
	return s.inTx(
		ctx, func(q *sqlc.Queries) ([]string, error) {
			row, err := q.UnblockContent(ctx, hash)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, nil
			}

			if err != nil {
				return nil, err
			}

			return nil, addLog(ctx, q, actor, "Unblocked a text", row.PasteName, row.PasteID)
		},
	)
}

func (s *Service) Bans(ctx context.Context) ([]Ban, error) {
	rows, err := s.db.ReadQueries.ListBans(ctx, maxBlocks)
	if err != nil {
		return nil, err
	}

	out := make([]Ban, 0, len(rows))
	for _, row := range rows {
		b := Ban{
			Visitor: row.Visitor,
			Reason:  row.Reason,
			By:      row.CreatedBy,
			Times:   row.Times,
		}

		err := times{
			{&row.CreatedAt, &b.CreatedAt},
			{row.EndsAt, &b.EndsAt},
		}.parse()
		if err != nil {
			return nil, err
		}

		out = append(out, b)
	}

	return out, nil
}

// Ban never ends when days is 0.
func (s *Service) Ban(ctx context.Context, actor, visitor, reason string, days int) error {
	if !ValidReason(reason) {
		return ErrInvalidReason
	}

	if !validVisitor(visitor) || days < 0 {
		return ErrInvalidVisitor
	}

	now := time.Now()
	var ends *string
	if days > 0 {
		ends = new(formatTime(now.AddDate(0, 0, days)))
	}

	return s.inTx(
		ctx, func(q *sqlc.Queries) ([]string, error) {
			err := q.BanVisitor(ctx, sqlc.BanVisitorParams{
				Visitor: visitor,
				Reason:  reason,
				Actor:   actor,
				Now:     formatTime(now),
				EndsAt:  ends,
			})
			if err != nil {
				return nil, err
			}

			return nil, addLog(ctx, q, actor, "Banned a visitor", ShortVisitor(visitor), ReasonLabel(reason))
		},
	)
}

func (s *Service) Unban(ctx context.Context, actor, visitor string) error {
	return s.inTx(
		ctx, func(q *sqlc.Queries) ([]string, error) {
			n, err := q.UnbanVisitor(ctx, visitor)
			if err != nil || n == 0 {
				return nil, err
			}

			return nil, addLog(ctx, q, actor, "Removed a ban", ShortVisitor(visitor), "")
		},
	)
}
