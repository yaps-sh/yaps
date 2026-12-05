package paste

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/alecthomas/chroma/v3/lexers"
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
}

type CreateParams struct {
	Content       string
	Filename      *string
	Language      *string
	ExpiresIn     time.Duration
	IDLength      int
	BurnAfterRead bool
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

func (p *Paste) GetForPreview(ctx context.Context, id string) (*Entry, error) {
	row, err := p.db.ReadQueries.GetPaste(
		ctx, sqlc.GetPasteParams{
			ID:  id,
			Now: time.Now().UTC().Format(time.RFC3339),
		},
	)
	if err != nil {
		return nil, err
	}
	return fromRow(row)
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
	}, nil
}

// Get returns a paste for display. Ordinary pastes are read from the read pool
// and never touch the writer; only burn-after-read pastes need a write
// transaction, because reading them changes their state.
func (p *Paste) Get(ctx context.Context, id string) (*Entry, error) {
	// Read the buffered count before the stored one. If a flush commits in
	// between, the displayed count can briefly include a batch twice, but it
	// can never drop below the true count (which reading in the other order
	// allowed: old stored value, batch already cleared from the buffer).
	buffered := p.views.get(id)

	row, err := p.db.ReadQueries.GetPaste(
		ctx, sqlc.GetPasteParams{
			ID:  id,
			Now: time.Now().UTC().Format(time.RFC3339),
		},
	)
	if err != nil {
		return nil, err
	}

	if row.BurnAfterRead != 0 {
		return p.getBurn(ctx, id)
	}

	e, err := fromRow(row)
	if err != nil {
		return nil, fmt.Errorf("failed to convert row to entry: %w", err)
	}
	e.ViewCount += buffered

	return e, nil
}

func (p *Paste) getBurn(ctx context.Context, id string) (*Entry, error) {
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

	// Re-read inside the transaction so two concurrent readers can't both see
	// the pre-burn state.
	row, err := q.GetPaste(
		ctx, sqlc.GetPasteParams{
			ID:  id,
			Now: time.Now().UTC().Format(time.RFC3339),
		},
	)
	if err != nil {
		return nil, err
	}

	if row.ViewCount >= 1 {
		if err := q.DeletePasteByID(ctx, row.ID); err != nil {
			return nil, fmt.Errorf("failed to delete burn paste: %w", err)
		}
	} else {
		if err := q.IncrementViewCount(ctx, row.ID); err != nil {
			return nil, fmt.Errorf("failed to increment view count: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("failed to commit tx: %w", err)
	}
	committed = true

	e, err := fromRow(row)
	if err != nil {
		return nil, fmt.Errorf("failed to convert row to entry: %w", err)
	}

	return e, nil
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

func fromRow(row sqlc.Paste) (*Entry, error) {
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
	}, nil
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

func detectLanguage(filename *string, content string) string {
	if filename != nil && *filename != "" {
		if lexer := lexers.Match(*filename); lexer != nil {
			slog.Debug("detected language from filename", "language", lexer.Config().Name)
			return lexer.Config().Name
		}
	}

	if lexer := lexers.Analyse(content); lexer != nil {
		slog.Debug("detected language", "language", lexer.Config().Name)
		return lexer.Config().Name
	}

	slog.Debug("falling back to plaintext")

	return "plaintext"
}
