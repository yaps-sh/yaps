package moderation

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/yaps-sh/yaps/internal/database/sqlc"
	"github.com/yaps-sh/yaps/internal/paste"
)

const (
	outcomeDismissed = "dismissed"
	outcomeHidden    = "hidden"
	outcomeRemoved   = "removed"
	outcomeEvidence  = "evidence"
	outcomeResolved  = "resolved"

	evidenceMemory = 365 * day
	accountPastes  = 5
)

// Item is a paste on an admin's list.
type Item struct {
	ID            string
	Name          string
	Language      string
	Visibility    string
	SizeBytes     int64
	ViewCount     int64
	CreatedAt     time.Time
	ExpiresAt     time.Time
	BurnAfterRead bool
	// Hidden is the reason, or empty.
	Hidden  string
	Removed bool
	// Evidence is when the paste stops being kept as evidence.
	Evidence time.Time
	// Author is empty without an account. Former is the name of a deleted one.
	Author      string
	Former      string
	OpenReports int64
}

// Paste is everything an admin sees about one paste.
type Paste struct {
	Entry *paste.Entry
	// Hidden is the reason, or empty.
	Hidden string
	// Note is what the admin wrote for the author, when no reason fits.
	Note    string
	Removed bool
	// Evidence is when the paste stops being kept as evidence.
	Evidence time.Time
	// Former is the name of an author whose account is gone.
	Former  string
	Visitor string
	Reports []Report
}

// Locked pastes are kept as evidence, so admins can't change them.
func (p *Paste) Locked() bool {
	return !p.Evidence.IsZero()
}

type Filter struct {
	Search     string
	Visibility string
	Author     string
	Status     string
	Sort       string
}

func (s *Service) Pastes(ctx context.Context, f Filter, page int) ([]Item, bool, error) {
	rows, err := s.db.ReadQueries.AdminListPastes(ctx, sqlc.AdminListPastesParams{
		Search:     f.Search,
		Visibility: f.Visibility,
		Author:     f.Author,
		Status:     f.Status,
		Sort:       f.Sort,
		PageSize:   PageSize + 1,
		Skip:       skip(page),
	})
	if err != nil {
		return nil, false, err
	}

	out := make([]Item, 0, len(rows))
	for _, row := range rows[:min(len(rows), PageSize)] {
		item := Item{
			ID:            row.ID,
			Name:          deref(row.Filename),
			Language:      row.DetectedLanguage,
			Visibility:    row.Visibility,
			SizeBytes:     row.SizeBytes,
			ViewCount:     row.ViewCount,
			BurnAfterRead: row.BurnAfterRead != 0,
			Hidden:        deref(row.HiddenReason),
			Removed:       row.RemovedAt != nil,
			Author:        deref(row.Username),
			Former:        deref(row.FormerAuthor),
			OpenReports:   row.OpenReports,
		}

		err := times{
			{&row.CreatedAt, &item.CreatedAt},
			{&row.ExpiresAt, &item.ExpiresAt},
			{row.EvidenceUntil, &item.Evidence},
		}.parse()
		if err != nil {
			return nil, false, err
		}

		out = append(out, item)
	}

	return out, len(rows) > PageSize, nil
}

// PastesOf lists an account's newest pastes.
func (s *Service) PastesOf(ctx context.Context, accountID string) ([]Item, error) {
	rows, err := s.db.ReadQueries.ListPastesOfAccount(ctx, sqlc.ListPastesOfAccountParams{
		AccountID: &accountID,
		PageSize:  accountPastes,
	})
	if err != nil {
		return nil, err
	}

	out := make([]Item, 0, len(rows))
	for _, row := range rows {
		item := Item{
			ID:            row.ID,
			Name:          deref(row.Filename),
			Language:      row.DetectedLanguage,
			Visibility:    row.Visibility,
			SizeBytes:     row.SizeBytes,
			ViewCount:     row.ViewCount,
			BurnAfterRead: row.BurnAfterRead != 0,
			Hidden:        deref(row.HiddenReason),
			Removed:       row.RemovedAt != nil,
			OpenReports:   row.OpenReports,
		}

		err := times{
			{&row.CreatedAt, &item.CreatedAt},
			{&row.ExpiresAt, &item.ExpiresAt},
			{row.EvidenceUntil, &item.Evidence},
		}.parse()
		if err != nil {
			return nil, err
		}

		out = append(out, item)
	}

	return out, nil
}

// Paste returns any stored paste. It doesn't count as a view or burn anything.
func (s *Service) Paste(ctx context.Context, id string) (*Paste, error) {
	row, err := s.db.ReadQueries.AdminGetPaste(ctx, id)
	if err != nil {
		return nil, err
	}

	entry, err := paste.FromRow(row.Paste, row.Username)
	if err != nil {
		return nil, err
	}

	p := &Paste{
		Entry:   entry,
		Hidden:  deref(row.Paste.HiddenReason),
		Note:    row.Paste.HiddenNote,
		Removed: row.Paste.RemovedAt != nil,
		Former:  deref(row.Paste.FormerAuthor),
		Visitor: deref(row.Paste.Visitor),
	}

	if err := (times{{row.Paste.EvidenceUntil, &p.Evidence}}).parse(); err != nil {
		return nil, err
	}

	p.Reports, err = s.ReportsOf(ctx, id)
	return p, err
}

// LogOpened runs before an admin sees a paste its author didn't make public.
func (s *Service) LogOpened(ctx context.Context, actor string, p *Paste) error {
	action := ""
	switch {
	case p.Locked():
		action = "Opened a paste kept as evidence"
	case p.Entry.BurnAfterRead:
		action = "Opened a burn-after-read paste"
	case p.Entry.Visibility == paste.Private:
		action = "Opened a private paste"
	default:
		return nil
	}

	return addLog(ctx, s.db.WriteQueries, actor, action, p.Entry.Name(), p.Entry.ID)
}

// Hide completes the reports. The author sees the note, which is required for
// Other and ignored for every other reason.
func (s *Service) Hide(ctx context.Context, actor string, ids []string, reason, note string) error {
	if !ValidReason(reason) || (reason == Other && note == "") {
		return ErrInvalidReason
	}

	if reason != Other {
		note = ""
	}

	return s.each(ctx, ids, func(q *sqlc.Queries, p sqlc.Paste) ([]string, error) {
		_, err := q.HidePaste(ctx, sqlc.HidePasteParams{
			ID:     p.ID,
			Reason: &reason,
			Note:   note,
		})
		if err != nil {
			return nil, err
		}

		if reason == ChildSafety {
			if err := q.RedoDataFiles(ctx, p.ID); err != nil {
				return nil, err
			}
		}

		if _, err := closeReports(ctx, q, p.ID, outcomeHidden); err != nil {
			return nil, err
		}

		return nil, addLog(ctx, q, actor, "Hid a paste", name(p), p.ID)
	})
}

// Show dismisses the reports and shows the paste again. If its author deleted
// it in the meantime, it is deleted now.
func (s *Service) Show(ctx context.Context, actor string, ids []string) error {
	return s.each(ctx, ids, func(q *sqlc.Queries, p sqlc.Paste) ([]string, error) {
		if _, err := q.ShowPaste(ctx, p.ID); err != nil {
			return nil, err
		}

		closed, err := closeReports(ctx, q, p.ID, outcomeDismissed)
		if err != nil {
			return nil, err
		}

		action := "Showed a paste again"
		if closed > 0 && p.HiddenReason == nil {
			action = "Dismissed the reports about a paste"
		}

		if err := addLog(ctx, q, actor, action, name(p), p.ID); err != nil {
			return nil, err
		}

		if p.RemovedAt == nil {
			return nil, nil
		}

		return []string{p.ID}, q.DeletePasteByID(ctx, p.ID)
	})
}

func (s *Service) Delete(ctx context.Context, actor string, ids []string, reason string, block bool) error {
	if block && !ValidReason(reason) {
		return ErrInvalidReason
	}

	return s.each(ctx, ids, func(q *sqlc.Queries, p sqlc.Paste) ([]string, error) {
		action := "Deleted a paste"
		if block {
			action = "Deleted a paste and blocked its text"
			if err := blockContent(ctx, q, actor, p, reason); err != nil {
				return nil, err
			}
		}

		if _, err := closeReports(ctx, q, p.ID, outcomeRemoved); err != nil {
			return nil, err
		}

		if err := addLog(ctx, q, actor, action, name(p), p.ID); err != nil {
			return nil, err
		}

		return []string{p.ID}, q.DeletePasteByID(ctx, p.ID)
	})
}

// Rename changes the filename, which is nil for an untitled paste.
func (s *Service) Rename(ctx context.Context, actor, id string, filename *string) error {
	return s.each(ctx, []string{id}, func(q *sqlc.Queries, p sqlc.Paste) ([]string, error) {
		_, err := q.RenamePaste(ctx, sqlc.RenamePasteParams{
			ID:       p.ID,
			Filename: filename,
		})
		if err != nil {
			return nil, err
		}

		return nil, addLog(ctx, q, actor, "Renamed a paste", name(p), p.ID)
	})
}

// CloseReports resolves or dismisses some of a paste's reports, and leaves the
// paste as it is. It returns true when the paste needs nothing more. If its
// author deleted it in the meantime, it is deleted with the last report.
func (s *Service) CloseReports(ctx context.Context, actor, id string, reports []int64, resolved bool) (bool, error) {
	outcome, action := outcomeDismissed, "Dismissed reports about a paste"
	if resolved {
		outcome, action = outcomeResolved, "Resolved reports about a paste"
	}

	done := false
	err := s.each(ctx, []string{id}, func(q *sqlc.Queries, p sqlc.Paste) ([]string, error) {
		now := formatTime(time.Now())
		var closed int64
		for _, report := range reports {
			n, err := q.CloseReport(ctx, sqlc.CloseReportParams{
				ID:      report,
				PasteID: p.ID,
				Outcome: &outcome,
				Now:     &now,
			})
			if err != nil {
				return nil, err
			}

			closed += n
		}

		if closed == 0 {
			return nil, nil
		}

		if err := addLog(ctx, q, actor, action, name(p), p.ID); err != nil {
			return nil, err
		}

		open, err := q.CountOpenReports(ctx, p.ID)
		if err != nil || open > 0 {
			return nil, err
		}

		if p.RemovedAt != nil {
			done = true
			return []string{p.ID}, q.DeletePasteByID(ctx, p.ID)
		}

		done = p.HiddenReason == nil
		return nil, nil
	})

	return done, err
}

// KeepEvidence takes a paste away from everyone but admins, and keeps it for as
// long as the authorities may ask for it.
func (s *Service) KeepEvidence(ctx context.Context, actor, id string) error {
	return s.each(ctx, []string{id}, func(q *sqlc.Queries, p sqlc.Paste) ([]string, error) {
		now := time.Now()
		_, err := q.LockEvidence(ctx, sqlc.LockEvidenceParams{
			ID:    p.ID,
			Now:   new(formatTime(now)),
			Until: new(formatTime(now.Add(evidenceMemory))),
		})
		if err != nil {
			return nil, err
		}

		if err := q.RedoDataFiles(ctx, p.ID); err != nil {
			return nil, err
		}

		if err := blockContent(ctx, q, actor, p, ChildSafety); err != nil {
			return nil, err
		}

		if _, err := closeReports(ctx, q, p.ID, outcomeEvidence); err != nil {
			return nil, err
		}

		return nil, addLog(ctx, q, actor, "Kept a paste as evidence", name(p), p.ID)
	})
}

// each skips pastes that are gone already or kept as evidence.
func (s *Service) each(ctx context.Context, ids []string, fn func(q *sqlc.Queries, p sqlc.Paste) ([]string, error)) error {
	return s.inTx(
		ctx, func(q *sqlc.Queries) ([]string, error) {
			var gone []string
			for _, id := range ids {
				row, err := q.AdminGetPaste(ctx, id)
				if errors.Is(err, sql.ErrNoRows) || (err == nil && row.Paste.EvidenceUntil != nil) {
					continue
				}

				if err != nil {
					return nil, err
				}

				deleted, err := fn(q, row.Paste)
				if err != nil {
					return nil, err
				}

				gone = append(gone, deleted...)
			}

			return gone, nil
		},
	)
}

func closeReports(ctx context.Context, q *sqlc.Queries, id, outcome string) (int64, error) {
	return q.CloseReports(ctx, sqlc.CloseReportsParams{
		PasteID: id,
		Outcome: &outcome,
		Now:     new(formatTime(time.Now())),
	})
}

func blockContent(ctx context.Context, q *sqlc.Queries, actor string, p sqlc.Paste, reason string) error {
	return q.BlockContent(ctx, sqlc.BlockContentParams{
		Hash:      contentHash(p.Content),
		PasteID:   p.ID,
		PasteName: name(p),
		Reason:    reason,
		Actor:     actor,
		Now:       formatTime(time.Now()),
	})
}

func name(p sqlc.Paste) string {
	if p.Filename != nil && *p.Filename != "" {
		return *p.Filename
	}

	return "Untitled"
}
