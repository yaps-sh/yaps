// Package moderation handles reports, hidden pastes, blocks, bans and the admin
// log.
package moderation

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"log/slog"
	"time"

	"github.com/yaps-sh/yaps/internal/alert"
	"github.com/yaps-sh/yaps/internal/database"
	"github.com/yaps-sh/yaps/internal/database/sqlc"
)

const (
	PageSize = 50

	// VisitorMemory is how long the hashed IP address of a visitor is kept.
	VisitorMemory = 60 * day
	recordMemory  = 365 * day
	fileMemory    = 30 * day

	day           = 24 * time.Hour
	sweepInterval = 15 * time.Minute
)

var (
	ErrBanned          = errors.New("moderation: visitor is banned")
	ErrBlockedContent  = errors.New("moderation: content is blocked")
	ErrInvalidReason   = errors.New("moderation: unknown reason")
	ErrInvalidVisitor  = errors.New("moderation: unknown visitor")
	ErrTooManyRequests = errors.New("moderation: requested recently")
	// ErrPastesChanged means a paste was hidden or deleted while a file with it was
	// being made.
	ErrPastesChanged = errors.New("moderation: pastes changed")
)

type Service struct {
	db *database.Database
	// key hashes IP addresses.
	key []byte
	// Nil when alerts are off.
	alerts   *alert.Notifier
	onDelete func(pasteID string)
}

func New(db *database.Database, key []byte, alerts *alert.Notifier, onDelete func(pasteID string)) *Service {
	return &Service{
		db:       db,
		key:      key,
		alerts:   alerts,
		onDelete: onDelete,
	}
}

// CheckPost returns ErrBanned or ErrBlockedContent. The visitor is empty for
// someone who is signed in.
func (s *Service) CheckPost(ctx context.Context, visitor, content string) error {
	if err := s.checkVisitor(ctx, visitor); err != nil {
		return err
	}

	hash := contentHash(content)
	n, err := s.db.ReadQueries.IsContentBlocked(ctx, hash)
	if err != nil || n == 0 {
		return err
	}

	if err := s.db.WriteQueries.CountBlockedTry(ctx, hash); err != nil {
		return err
	}

	return ErrBlockedContent
}

func (s *Service) checkVisitor(ctx context.Context, visitor string) error {
	if visitor == "" {
		return nil
	}

	n, err := s.db.ReadQueries.IsVisitorBanned(ctx, sqlc.IsVisitorBannedParams{
		Visitor: visitor,
		Now:     new(formatTime(time.Now())),
	})
	if err == nil && n > 0 {
		return ErrBanned
	}

	return err
}

func (s *Service) RunSweeper(ctx context.Context) {
	ticker := time.NewTicker(sweepInterval)
	defer ticker.Stop()
	for {
		if err := s.sweep(ctx, time.Now()); err != nil {
			slog.WarnContext(ctx, "failed to sweep moderation records", "err", err)
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) sweep(ctx context.Context, now time.Time) error {
	visitors := formatTime(now.Add(-VisitorMemory))
	records := formatTime(now.Add(-recordMemory))
	files := formatTime(now.Add(-fileMemory))
	return s.inTx(
		ctx, func(q *sqlc.Queries) ([]string, error) {
			err := errors.Join(
				q.ForgetPasteVisitors(ctx, visitors),
				q.ForgetReportVisitors(ctx, visitors),
				q.DeleteOldReports(ctx, &records),
				q.DeleteOldLog(ctx, records),
				q.DeleteOldDataFiles(ctx, &files),
			)
			if err != nil {
				return nil, err
			}

			return q.DeleteFinishedPastes(ctx, new(formatTime(now)))
		},
	)
}

// inTx deletes the preview images of the pastes fn returns, once their deletion
// is final.
func (s *Service) inTx(ctx context.Context, fn func(q *sqlc.Queries) ([]string, error)) error {
	tx, err := s.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return err
	}

	defer func() { _ = tx.Rollback() }()
	gone, err := fn(s.db.WriteQueries.WithTx(tx))
	if err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	for _, id := range gone {
		s.onDelete(id)
	}

	return nil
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

func contentHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func found(changed int64, err error) error {
	if err == nil && changed == 0 {
		return sql.ErrNoRows
	}

	return err
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}

	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}

	return *s
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func skip(page int) int64 {
	return int64(max(page, 1)-1) * PageSize
}

// times parses pairs of a stored time and where it goes. A nil one is skipped.
type times []struct {
	from *string
	to   *time.Time
}

func (ts times) parse() error {
	for _, t := range ts {
		if t.from == nil {
			continue
		}

		var err error
		if *t.to, err = time.Parse(time.RFC3339, *t.from); err != nil {
			return err
		}
	}

	return nil
}
