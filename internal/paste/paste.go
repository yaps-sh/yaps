package paste

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/yaps-sh/yaps/internal/database"
	"github.com/yaps-sh/yaps/internal/database/sqlc"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const (
	// idAlphabet is lowercase letters and digits without the look-alikes
	// 0/o and 1/l/i, so IDs are easy to read aloud and retype.
	idAlphabet            = "23456789abcdefghjkmnpqrstuvwxyz"
	maxIDAttempts         = 5
	defaultReaperInterval = 15 * time.Minute
)

const (
	Private  = "private"
	Unlisted = "unlisted"
	Public   = "public"
)

type Paste struct {
	db       *database.Database
	onDelete func(id string)
	views    *viewCounter
}

type Entry struct {
	ID               string
	Filename         *string
	DetectedLanguage string
	Content          string
	SizeBytes        int64
	ViewCount        int64
	ExpiresAt        time.Time
	CreatedAt        time.Time
	BurnAfterRead    bool
	Visibility       string
	// Empty for a paste made without an account.
	AccountID string
	Author    string
}

// OwnedBy is always false for a paste made without an account.
func (e *Entry) OwnedBy(accountID string) bool {
	return accountID != "" && e.AccountID == accountID
}

func (e *Entry) Name() string {
	if e.Filename != nil && *e.Filename != "" {
		return *e.Filename
	}

	return "Untitled"
}

type CreateParams struct {
	Content       string
	Filename      *string
	Language      *string
	ExpiresIn     time.Duration
	IDLength      int
	BurnAfterRead bool
	AccountID     string
	// Defaults to Unlisted.
	Visibility string
	// Visitor is the hashed IP address of someone without an account.
	Visitor string
}

func New(db *database.Database) *Paste {
	return &Paste{
		db:    db,
		views: newViewCounter(),
	}
}

func (p *Paste) SetDeleteHook(fn func(id string)) {
	p.onDelete = fn
}

func (p *Paste) Create(ctx context.Context, params CreateParams) (*Entry, error) {
	language := params.Language
	var resolvedLanguage string
	if language != nil && *language != "" {
		resolvedLanguage = *language
	} else {
		resolvedLanguage = detectLanguage(params.Filename, params.Content)
	}

	now := time.Now().UTC()
	expiresAt := now.Add(params.ExpiresIn)
	sizeBytes := int64(len(params.Content))

	filename := params.Filename
	visibility := cmp.Or(params.Visibility, Unlisted)

	var id string
	for attempt := 1; ; attempt++ {
		var err error
		id, err = newID(params.IDLength)
		if err != nil {
			return nil, fmt.Errorf("failed to generate ID: %w", err)
		}

		err = p.db.WriteQueries.CreatePaste(
			ctx, sqlc.CreatePasteParams{
				ID:               id,
				Filename:         filename,
				DetectedLanguage: resolvedLanguage,
				Content:          params.Content,
				SizeBytes:        sizeBytes,
				ExpiresAt:        expiresAt.Format(time.RFC3339),
				CreatedAt:        now.Format(time.RFC3339),
				BurnAfterRead:    boolToInt(params.BurnAfterRead),
				AccountID:        nullable(params.AccountID),
				Visibility:       visibility,
				Visitor:          nullable(params.Visitor),
			},
		)
		if err == nil {
			break
		}
		if !isIDCollision(err) {
			return nil, fmt.Errorf("failed to create paste: %w", err)
		}
		if attempt >= maxIDAttempts {
			return nil, fmt.Errorf("failed to create paste: no free ID after %d attempts", attempt)
		}
		slog.WarnContext(ctx, "paste ID collision, retrying", "attempt", attempt)
	}

	return &Entry{
		ID:               id,
		Filename:         filename,
		DetectedLanguage: resolvedLanguage,
		Content:          params.Content,
		SizeBytes:        sizeBytes,
		ExpiresAt:        expiresAt,
		ViewCount:        0,
		CreatedAt:        now,
		BurnAfterRead:    params.BurnAfterRead,
		Visibility:       visibility,
		AccountID:        params.AccountID,
	}, nil
}

// Get returns sql.ErrNoRows if viewer, an account ID or empty, can't open the
// paste. It reads from the read pool and never touches the writer.
// Burn-after-read pastes are returned as-is: callers decide whether to show
// them, and use Consume to actually read one.
func (p *Paste) Get(ctx context.Context, id, viewer string) (*Entry, error) {
	// Read the buffered count before the stored one. If a flush commits in
	// between, the displayed count can briefly include a batch twice, but it
	// can never drop below the true count (which reading in the other order
	// allowed: old stored value, batch already cleared from the buffer).
	buffered := p.views.get(id)

	row, err := p.db.ReadQueries.GetPaste(
		ctx, sqlc.GetPasteParams{
			ID:     id,
			Now:    time.Now().UTC().Format(time.RFC3339),
			Viewer: nullable(viewer),
		},
	)
	if err != nil {
		return nil, err
	}

	e, err := FromRow(row.Paste, row.Username)
	if err != nil {
		return nil, fmt.Errorf("failed to convert row to entry: %w", err)
	}
	if !e.BurnAfterRead {
		e.ViewCount += buffered
	}

	return e, nil
}

// Consume reads a paste for a reader who has confirmed they want to see it. A
// burn-after-read paste is deleted in the same transaction, so exactly one
// Consume call can ever return its content. Ordinary pastes are returned
// unchanged.
func (p *Paste) Consume(ctx context.Context, id, viewer string) (*Entry, error) {
	tx, err := p.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to begin tx: %w", err)
	}

	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	q := p.db.WriteQueries.WithTx(tx)

	row, err := q.GetPaste(
		ctx, sqlc.GetPasteParams{
			ID:     id,
			Now:    time.Now().UTC().Format(time.RFC3339),
			Viewer: nullable(viewer),
		},
	)
	if err != nil {
		return nil, err
	}

	if row.Paste.BurnAfterRead != 0 {
		if err := remove(ctx, q, row.Paste.ID); err != nil {
			return nil, fmt.Errorf("failed to delete burn paste: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("failed to commit tx: %w", err)
	}
	committed = true

	e, err := FromRow(row.Paste, row.Username)
	if err != nil {
		return nil, fmt.Errorf("failed to convert row to entry: %w", err)
	}
	if e.BurnAfterRead {
		e.ViewCount = 1
	}

	return e, nil
}

func (p *Paste) IDs(ctx context.Context) ([]string, error) {
	return p.db.ReadQueries.ListPasteIDs(ctx)
}

func (p *Paste) StartReaper(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = defaultReaperInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	slog.InfoContext(ctx, "expired paste reaper started", "interval", interval)
	p.sweepExpired(ctx)

	for {
		select {
		case <-ctx.Done():
			slog.InfoContext(ctx, "expired paste reaper stopped")
			return
		case <-ticker.C:
			p.sweepExpired(ctx)
		}
	}
}

func (p *Paste) sweepExpired(ctx context.Context) {
	sweepCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	now := time.Now().UTC().Format(time.RFC3339)
	ids, err := p.db.WriteQueries.DeleteExpiredPastesReturningIDs(sweepCtx, now)
	if err != nil {
		slog.WarnContext(sweepCtx, "failed to delete expired pastes", "err", err)
		return
	}
	if p.onDelete != nil {
		for _, id := range ids {
			p.onDelete(id)
		}
	}
	slog.DebugContext(sweepCtx, "expired paste sweep completed", "count", len(ids))
}

// remove deletes a paste, or only takes it away from everyone but admins while a
// report about it is open.
func remove(ctx context.Context, q *sqlc.Queries, id string) error {
	kept, err := q.RemoveReportedPaste(ctx, sqlc.RemoveReportedPasteParams{
		ID:  id,
		Now: new(now()),
	})
	if err != nil || kept > 0 {
		return err
	}

	return q.DeletePasteByID(ctx, id)
}

// FromRow takes the author's username, which is nil without an account.
func FromRow(row sqlc.Paste, author *string) (*Entry, error) {
	expiresAt, err := time.Parse(time.RFC3339, row.ExpiresAt)
	if err != nil {
		return nil, fmt.Errorf("failed to parse expires at: %w", err)
	}

	createdAt, err := time.Parse(time.RFC3339, row.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("failed to parse created at: %w", err)
	}

	filename := row.Filename

	return &Entry{
		ID:               row.ID,
		Filename:         filename,
		DetectedLanguage: row.DetectedLanguage,
		Content:          row.Content,
		SizeBytes:        row.SizeBytes,
		ViewCount:        row.ViewCount,
		ExpiresAt:        expiresAt,
		CreatedAt:        createdAt,
		BurnAfterRead:    row.BurnAfterRead != 0,
		Visibility:       row.Visibility,
		AccountID:        deref(row.AccountID),
		Author:           deref(author),
	}, nil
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

func boolToInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// newID is generateID, swappable in tests to force collisions.
var newID = generateID

// generateID returns a random ID of the given length drawn from idAlphabet.
// Bytes from crypto/rand at or above the largest multiple of the alphabet
// size are rejected, so every character is equally likely.
func generateID(length int) (string, error) {
	if length <= 0 {
		return "", fmt.Errorf("id length must be greater than zero, got %d", length)
	}

	const alphabetLength = len(idAlphabet)
	const maxValid = 256 - (256 % alphabetLength)

	b := make([]byte, 0, length)
	buf := make([]byte, length*2)

	for len(b) < length {
		if _, err := rand.Read(buf); err != nil {
			return "", fmt.Errorf("failed to read random bytes: %w", err)
		}
		for _, c := range buf {
			if int(c) >= maxValid {
				continue
			}
			b = append(b, idAlphabet[int(c)%alphabetLength])
			if len(b) == length {
				break
			}
		}
	}

	return string(b), nil
}

// isIDCollision reports whether err is SQLite rejecting a duplicate paste ID.
func isIDCollision(err error) bool {
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) {
		return false
	}
	code := sqliteErr.Code()
	return code == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY || code == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}
