package moderation

import (
	"context"
	"time"

	"github.com/yaps-sh/yaps/internal/database/sqlc"
)

type LogEntry struct {
	CreatedAt time.Time
	// Actor is empty for YAPS itself.
	Actor   string
	Action  string
	Subject string
	Detail  string
}

// Counts are what waits for an admin.
type Counts struct {
	Reported int64
	Requests int64
}

type Overview = sqlc.OverviewRow

func (s *Service) Counts(ctx context.Context) (Counts, error) {
	row, err := s.db.ReadQueries.AdminCounts(ctx)
	return Counts(row), err
}

// Overview counts what is new in the last 24 hours.
func (s *Service) Overview(ctx context.Context) (Overview, error) {
	return s.db.ReadQueries.Overview(ctx, formatTime(time.Now().Add(-day)))
}

func (s *Service) Log(ctx context.Context, page int) ([]LogEntry, bool, error) {
	rows, err := s.db.ReadQueries.ListLog(ctx, sqlc.ListLogParams{
		PageSize: PageSize + 1,
		Skip:     skip(page),
	})
	if err != nil {
		return nil, false, err
	}

	out := make([]LogEntry, 0, len(rows))
	for _, row := range rows[:min(len(rows), PageSize)] {
		e := LogEntry{
			Actor:   row.Actor,
			Action:  row.Action,
			Subject: row.Subject,
			Detail:  row.Detail,
		}

		if err := (times{{&row.CreatedAt, &e.CreatedAt}}).parse(); err != nil {
			return nil, false, err
		}

		out = append(out, e)
	}

	return out, len(rows) > PageSize, nil
}
