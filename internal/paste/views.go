package paste

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/yaps-sh/yaps/internal/database/sqlc"
)

const defaultViewFlushInterval = 5 * time.Second

// viewCounter buffers page views in memory and writes them to the database in
// batches, so a page view never has to wait on (or queue behind) SQLite's single
// writer.
type viewCounter struct {
	mu      sync.Mutex
	pending map[string]int64
}

func newViewCounter() *viewCounter {
	return &viewCounter{pending: make(map[string]int64)}
}

func (v *viewCounter) add(id string) {
	v.mu.Lock()
	v.pending[id]++
	v.mu.Unlock()
}

func (v *viewCounter) get(id string) int64 {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.pending[id]
}

func (v *viewCounter) take() map[string]int64 {
	v.mu.Lock()
	defer v.mu.Unlock()
	if len(v.pending) == 0 {
		return nil
	}
	out := v.pending
	v.pending = make(map[string]int64)
	return out
}

// restore puts counts back after a failed flush so they are retried next time.
func (v *viewCounter) restore(counts map[string]int64) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for id, n := range counts {
		v.pending[id] += n
	}
}

// RecordView counts a page view. The count is buffered in memory and written by
// RunViewFlusher.
func (p *Paste) RecordView(id string) {
	p.views.add(id)
}

// RunViewFlusher writes buffered view counts every interval until ctx is
// cancelled, then flushes one last time and returns. Callers should wait for it
// to return before closing the database.
func (p *Paste) RunViewFlusher(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = defaultViewFlushInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			finalCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			p.FlushViews(finalCtx)
			cancel()
			return
		case <-ticker.C:
			p.FlushViews(ctx)
		}
	}
}

// FlushViews writes all buffered view counts in a single transaction.
func (p *Paste) FlushViews(ctx context.Context) {
	counts := p.views.take()
	if len(counts) == 0 {
		return
	}

	if err := p.writeViewCounts(ctx, counts); err != nil {
		slog.WarnContext(ctx, "failed to flush view counts", "pastes", len(counts), "err", err)
		p.views.restore(counts)
	}
}

func (p *Paste) writeViewCounts(ctx context.Context, counts map[string]int64) error {
	tx, err := p.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	q := p.db.WriteQueries.WithTx(tx)
	for id, n := range counts {
		if err := q.AddViewCount(ctx, sqlc.AddViewCountParams{ID: id, Count: n}); err != nil {
			return err
		}
	}
	return tx.Commit()
}
