package paste

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/yaps-sh/yaps/internal/database/sqlc"
)

const (
	// PageSize is how many pastes a list shows at once.
	PageSize = 50
	// MaxPeople is how many people one paste can be shared with.
	MaxPeople = 50
)

// ErrNotShared means a paste couldn't be shared: there is no such person, they
// are the author, or the paste is already shared with MaxPeople.
var ErrNotShared = errors.New("paste: not shared")

// Summary is a paste in a list, without its content.
type Summary struct {
	ID               string
	Filename         string
	DetectedLanguage string
	ViewCount        int64
	ExpiresAt        time.Time
	CreatedAt        time.Time
	BurnAfterRead    bool
	Visibility       string
	// People is how many people it is shared with.
	People int64
	// Author and SharedAt are only set on pastes shared by someone else.
	Author   string
	SharedAt time.Time
}

// Page is one page of a list, counted from 1.
type Page struct {
	Pastes []Summary
	Number int
	More   bool
}

// Filter narrows a list down. Empty fields match everything.
type Filter struct {
	Search     string
	Visibility string
}

// ListOwn lists what an account made, newest first.
func (p *Paste) ListOwn(ctx context.Context, accountID string, filter Filter, page int) (*Page, error) {
	rows, err := p.db.ReadQueries.ListOwnPastes(
		ctx, sqlc.ListOwnPastesParams{
			AccountID:  &accountID,
			Now:        now(),
			Visibility: filter.Visibility,
			Search:     filter.Search,
			PageSize:   PageSize + 1,
			Skip:       skip(page),
		},
	)
	return p.page(
		len(rows), page, err, func(i int) (Summary, error) {
			r := rows[i]
			s := Summary{
				ID: r.ID, Filename: deref(r.Filename), DetectedLanguage: r.DetectedLanguage, ViewCount: r.ViewCount,
				BurnAfterRead: r.BurnAfterRead != 0, Visibility: r.Visibility, People: r.Shares,
			}
			return s, parseTimes(r.ExpiresAt, &s.ExpiresAt, r.CreatedAt, &s.CreatedAt)
		},
	)
}

// ListPublic lists what an account shows on its profile, newest first.
func (p *Paste) ListPublic(ctx context.Context, accountID string, page int) (*Page, error) {
	rows, err := p.db.ReadQueries.ListPublicPastes(
		ctx, sqlc.ListPublicPastesParams{AccountID: &accountID, Now: now(), PageSize: PageSize + 1, Skip: skip(page)},
	)
	return p.page(
		len(rows), page, err, func(i int) (Summary, error) {
			r := rows[i]
			s := Summary{
				ID: r.ID, Filename: deref(r.Filename), DetectedLanguage: r.DetectedLanguage, ViewCount: r.ViewCount,
				Visibility: Public,
			}
			return s, parseTimes(r.ExpiresAt, &s.ExpiresAt, r.CreatedAt, &s.CreatedAt)
		},
	)
}

// ListShared lists what other people shared with an account, newest first.
func (p *Paste) ListShared(ctx context.Context, accountID string, page int) (*Page, error) {
	rows, err := p.db.ReadQueries.ListSharedPastes(
		ctx, sqlc.ListSharedPastesParams{AccountID: accountID, Now: now(), PageSize: PageSize + 1, Skip: skip(page)},
	)
	return p.page(
		len(rows), page, err, func(i int) (Summary, error) {
			r := rows[i]
			s := Summary{
				ID: r.ID, Filename: deref(r.Filename), DetectedLanguage: r.DetectedLanguage,
				BurnAfterRead: r.BurnAfterRead != 0, Author: r.Author,
			}
			if s.BurnAfterRead {
				// Like the page that asks before burning, this gives nothing away.
				s.Filename, s.DetectedLanguage = "", ""
			}
			return s, parseTimes(r.ExpiresAt, &s.ExpiresAt, r.SharedAt, &s.SharedAt)
		},
	)
}

func (p *Paste) page(rows, number int, err error, row func(int) (Summary, error)) (*Page, error) {
	if err != nil {
		return nil, fmt.Errorf("failed to list pastes: %w", err)
	}
	out := &Page{Number: max(number, 1), More: rows > PageSize}
	for i := range min(rows, PageSize) {
		s, err := row(i)
		if err != nil {
			return nil, err
		}
		s.ViewCount += p.views.get(s.ID)
		out.Pastes = append(out.Pastes, s)
	}
	return out, nil
}

// CountOwn is how many pastes an account has right now.
func (p *Paste) CountOwn(ctx context.Context, accountID string) (int64, error) {
	return p.db.ReadQueries.CountLivePastes(ctx, sqlc.CountLivePastesParams{AccountID: &accountID, Now: now()})
}

// Edit changes the filename and language of the author's own paste. The content
// can't be changed. Like everything below, it returns sql.ErrNoRows when the
// account didn't make the paste.
func (p *Paste) Edit(ctx context.Context, id, author string, filename *string, language string) error {
	return one(
		p.db.WriteQueries.EditPaste(
			ctx, sqlc.EditPasteParams{
				ID: id, AccountID: &author, Filename: filename, DetectedLanguage: cmp.Or(language, plaintext),
			},
		),
	)
}

func (p *Paste) SetVisibility(ctx context.Context, id, author, visibility string) error {
	return one(
		p.db.WriteQueries.SetPasteVisibility(
			ctx, sqlc.SetPasteVisibilityParams{ID: id, AccountID: &author, Visibility: visibility},
		),
	)
}

func (p *Paste) Delete(ctx context.Context, id, author string) error {
	err := one(p.db.WriteQueries.DeleteOwnPaste(ctx, sqlc.DeleteOwnPasteParams{ID: id, AccountID: &author}))
	if err == nil && p.onDelete != nil {
		p.onDelete(id)
	}
	return err
}

// Share lets a person open a private paste. It returns ErrNotShared when that
// didn't change anything.
func (p *Paste) Share(ctx context.Context, id, author, username string) error {
	err := one(
		p.db.WriteQueries.SharePaste(
			ctx, sqlc.SharePasteParams{PasteID: id, Author: &author, Username: username, Now: now(), MaxPeople: MaxPeople},
		),
	)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotShared
	}
	return err
}

func (p *Paste) Unshare(ctx context.Context, id, author, username string) error {
	return p.db.WriteQueries.UnsharePaste(
		ctx, sqlc.UnsharePasteParams{PasteID: id, Author: &author, Username: username},
	)
}

// People lists who a paste is shared with. Only show it to the author.
func (p *Paste) People(ctx context.Context, id string) ([]string, error) {
	return p.db.ReadQueries.ListShares(ctx, id)
}

func one(changed int64, err error) error {
	if err == nil && changed == 0 {
		return sql.ErrNoRows
	}
	return err
}

func now() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func skip(page int) int64 {
	return int64(max(page, 1)-1) * PageSize
}

func parseTimes(a string, at *time.Time, b string, bt *time.Time) (err error) {
	if *at, err = time.Parse(time.RFC3339, a); err != nil {
		return err
	}
	*bt, err = time.Parse(time.RFC3339, b)
	return err
}
