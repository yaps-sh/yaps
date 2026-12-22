package paste

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/yaps-sh/yaps/internal/config"
	"github.com/yaps-sh/yaps/internal/database"
	"github.com/yaps-sh/yaps/internal/database/sqlc"
)

func newTestService(t *testing.T) *Paste {
	t.Helper()
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "yaps.db")})
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	return New(db)
}

func createPaste(t *testing.T, svc *Paste, burn bool) *Entry {
	t.Helper()
	e, err := svc.Create(
		context.Background(), CreateParams{
			Content:       "hello world",
			ExpiresIn:     time.Hour,
			IDLength:      10,
			BurnAfterRead: burn,
		},
	)
	if err != nil {
		t.Fatalf("create paste: %v", err)
	}
	return e
}

func TestGetDoesNotWriteForOrdinaryPastes(t *testing.T) {
	svc := newTestService(t)
	e := createPaste(t, svc, false)

	// Hold the single writer connection. If Get needed it, the call would block
	// until the context deadline.
	ctx := context.Background()
	conn, err := svc.db.Writer().Conn(ctx)
	if err != nil {
		t.Fatalf("grab writer: %v", err)
	}
	defer func() { _ = conn.Close() }()

	getCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	got, err := svc.Get(getCtx, e.ID, "")
	if err != nil {
		t.Fatalf("Get while writer is busy: %v", err)
	}
	if got.Content != "hello world" {
		t.Fatalf("unexpected content %q", got.Content)
	}
}

func TestViewsAreBufferedAndFlushed(t *testing.T) {
	svc := newTestService(t)
	e := createPaste(t, svc, false)
	ctx := context.Background()

	var wg sync.WaitGroup
	for range 25 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			svc.RecordView(e.ID)
		}()
	}
	wg.Wait()

	// Pending views are already visible before they are flushed.
	got, err := svc.Get(ctx, e.ID, "")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.ViewCount != 25 {
		t.Fatalf("view count before flush = %d, want 25", got.ViewCount)
	}

	svc.FlushViews(ctx)

	row, err := svc.db.ReadQueries.GetPaste(ctx, getParams(e.ID))
	if err != nil {
		t.Fatalf("read row: %v", err)
	}
	if row.Paste.ViewCount != 25 {
		t.Fatalf("stored view count after flush = %d, want 25", row.Paste.ViewCount)
	}

	got, err = svc.Get(ctx, e.ID, "")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.ViewCount != 25 {
		t.Fatalf("view count after flush = %d, want 25 (no double counting)", got.ViewCount)
	}
}

func TestRunViewFlusherFlushesOnShutdown(t *testing.T) {
	svc := newTestService(t)
	e := createPaste(t, svc, false)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		svc.RunViewFlusher(ctx, time.Hour)
		close(done)
	}()

	svc.RecordView(e.ID)
	svc.RecordView(e.ID)
	cancel()
	<-done

	row, err := svc.db.ReadQueries.GetPaste(context.Background(), getParams(e.ID))
	if err != nil {
		t.Fatalf("read row: %v", err)
	}
	if row.Paste.ViewCount != 2 {
		t.Fatalf("stored view count = %d, want 2", row.Paste.ViewCount)
	}
}

func TestGetNeverBurns(t *testing.T) {
	svc := newTestService(t)
	e := createPaste(t, svc, true)
	ctx := context.Background()

	for i := range 5 {
		if _, err := svc.Get(ctx, e.ID, ""); err != nil {
			t.Fatalf("Get %d: %v", i+1, err)
		}
	}
}

func TestConsumeBurnsExactlyOnce(t *testing.T) {
	svc := newTestService(t)
	e := createPaste(t, svc, true)
	ctx := context.Background()

	got, err := svc.Consume(ctx, e.ID, "")
	if err != nil {
		t.Fatalf("first Consume: %v", err)
	}
	if got.Content != "hello world" {
		t.Fatalf("content = %q", got.Content)
	}

	if _, err := svc.Consume(ctx, e.ID, ""); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("second Consume: err = %v, want sql.ErrNoRows", err)
	}
	if _, err := svc.Get(ctx, e.ID, ""); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("Get after burn: err = %v, want sql.ErrNoRows", err)
	}
}

func TestConcurrentConsumeOnlyOneWins(t *testing.T) {
	svc := newTestService(t)
	e := createPaste(t, svc, true)
	ctx := context.Background()

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		wins int
	)
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := svc.Consume(ctx, e.ID, ""); err == nil {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("%d readers got the burn paste, want exactly 1", wins)
	}
}

func TestConsumeKeepsOrdinaryPastes(t *testing.T) {
	svc := newTestService(t)
	e := createPaste(t, svc, false)
	ctx := context.Background()

	for i := range 3 {
		if _, err := svc.Consume(ctx, e.ID, ""); err != nil {
			t.Fatalf("Consume %d: %v", i+1, err)
		}
	}
}

func TestGenerateID(t *testing.T) {
	seen := make(map[string]bool)
	for range 1000 {
		id, err := generateID(10)
		if err != nil {
			t.Fatalf("generateID: %v", err)
		}
		if len(id) != 10 {
			t.Fatalf("len(%q) = %d, want 10", id, len(id))
		}
		for _, c := range id {
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
				t.Fatalf("id %q has non-base62 char %q", id, c)
			}
		}
		if seen[id] {
			t.Fatalf("duplicate id %q", id)
		}
		seen[id] = true
	}
	if _, err := generateID(0); err == nil {
		t.Fatal("generateID(0) should fail")
	}
}

func getParams(id string) sqlc.GetPasteParams {
	return sqlc.GetPasteParams{
		ID:  id,
		Now: time.Now().UTC().Format(time.RFC3339),
	}
}

func TestViewCountStableWhileFlushing(t *testing.T) {
	svc := newTestService(t)
	e := createPaste(t, svc, false)
	ctx := context.Background()

	for range 25 {
		svc.RecordView(e.ID)
	}

	// Hold the writer so the flush blocks mid-batch.
	conn, err := svc.db.Writer().Conn(ctx)
	if err != nil {
		t.Fatalf("grab writer: %v", err)
	}
	flushed := make(chan struct{})
	go func() {
		svc.FlushViews(ctx)
		close(flushed)
	}()

	// Wait until the batch has been taken out of pending.
	deadline := time.Now().Add(2 * time.Second)
	for {
		svc.views.mu.Lock()
		taken := len(svc.views.pending) == 0
		svc.views.mu.Unlock()
		if taken || time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Millisecond)
	}

	got, err := svc.Get(ctx, e.ID, "")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.ViewCount != 25 {
		t.Fatalf("view count during flush = %d, want 25", got.ViewCount)
	}

	_ = conn.Close()
	<-flushed

	got, err = svc.Get(ctx, e.ID, "")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.ViewCount != 25 {
		t.Fatalf("view count after flush = %d, want 25", got.ViewCount)
	}
}
