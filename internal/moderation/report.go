package moderation

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/yaps-sh/yaps/internal/alert"
	"github.com/yaps-sh/yaps/internal/database/sqlc"
	"github.com/yaps-sh/yaps/internal/paste"
)

const accountReports = 20

type Report struct {
	PasteID   string
	PasteName string
	Reason    string
	Message   string
	// Reporter is empty for a visitor, and for an account that was deleted.
	Reporter   string
	ReporterID string
	ByAccount  bool
	Visitor    string
	CreatedAt  time.Time
	// Outcome is empty while the report is open.
	Outcome string
}

type NewReport struct {
	Reason  string
	Message string
	// Either an account or a visitor.
	ReporterID string
	Visitor    string
}

// Report hides the paste at once when it is about child safety, unless an admin
// has checked the paste before. Repeating a report changes nothing. It returns
// sql.ErrNoRows when the paste is gone.
func (s *Service) Report(ctx context.Context, entry *paste.Entry, r NewReport) error {
	if !ValidReason(r.Reason) {
		return ErrInvalidReason
	}

	if r.ReporterID == "" {
		if err := s.checkVisitor(ctx, r.Visitor); err != nil {
			return err
		}
	}

	var first, hidden bool
	err := s.inTx(
		ctx, func(q *sqlc.Queries) ([]string, error) {
			// Someone may have burned or deleted it in the meantime.
			row, err := q.AdminGetPaste(ctx, entry.ID)
			if err != nil {
				return nil, err
			}

			if row.Paste.RemovedAt != nil {
				return nil, sql.ErrNoRows
			}

			open, err := q.CountOpenReports(ctx, entry.ID)
			if err != nil {
				return nil, err
			}

			first = open == 0
			repeated, err := q.HasReported(ctx, sqlc.HasReportedParams{
				PasteID:    entry.ID,
				Reason:     r.Reason,
				ReporterID: nullable(r.ReporterID),
				Visitor:    nullable(r.Visitor),
			})
			if err != nil || repeated > 0 {
				return nil, err
			}

			err = q.CreateReport(ctx, sqlc.CreateReportParams{
				PasteID:    entry.ID,
				PasteName:  entry.Name(),
				AuthorID:   nullable(entry.AccountID),
				Reason:     r.Reason,
				Message:    r.Message,
				ByAccount:  boolToInt(r.ReporterID != ""),
				ReporterID: nullable(r.ReporterID),
				Visitor:    nullable(r.Visitor),
				Now:        formatTime(time.Now()),
			})
			if err != nil || r.Reason != ChildSafety {
				return nil, err
			}

			n, err := q.HideReportedPaste(ctx, entry.ID)
			if err != nil || n == 0 {
				return nil, err
			}

			if err := q.RedoDataFiles(ctx, entry.ID); err != nil {
				return nil, err
			}

			hidden = true
			return nil, addLog(ctx, q, "", "Hid a paste after a child safety report", entry.Name(), entry.ID)
		},
	)
	if err != nil {
		return err
	}

	if s.alerts != nil && (first || hidden) {
		s.alerts.Send(alert.Report{
			PasteID: entry.ID,
			Reason:  ReasonLabel(r.Reason),
			Hidden:  hidden,
		})
	}

	return nil
}

type ReportedPaste struct {
	Item
	Reports     int64
	Reasons     []string
	ChildSafety bool
	ReportedAt  time.Time
}

// Reported lists pastes with open reports, child safety first.
func (s *Service) Reported(ctx context.Context, page int) ([]ReportedPaste, bool, error) {
	rows, err := s.db.ReadQueries.ListReportedPastes(ctx, sqlc.ListReportedPastesParams{
		PageSize: PageSize + 1,
		Skip:     skip(page),
	})
	if err != nil {
		return nil, false, err
	}

	out := make([]ReportedPaste, 0, len(rows))
	for _, row := range rows[:min(len(rows), PageSize)] {
		p := ReportedPaste{
			Item: Item{
				ID:         row.ID,
				Name:       deref(row.Filename),
				Visibility: row.Visibility,
				Hidden:     deref(row.HiddenReason),
				Removed:    row.RemovedAt != nil,
				Author:     deref(row.Username),
				Former:     deref(row.FormerAuthor),
			},
			Reports:     row.Reports,
			ChildSafety: row.ChildSafety != 0,
		}

		for _, reason := range strings.Split(row.Reasons, ",") {
			p.Reasons = append(p.Reasons, ReasonLabel(reason))
		}

		err := times{
			{&row.ExpiresAt, &p.ExpiresAt},
			{&row.ReportedAt, &p.ReportedAt},
		}.parse()
		if err != nil {
			return nil, false, err
		}

		out = append(out, p)
	}

	return out, len(rows) > PageSize, nil
}

func (s *Service) ReportsOf(ctx context.Context, pasteID string) ([]Report, error) {
	rows, err := s.db.ReadQueries.ListReportsOfPaste(ctx, pasteID)
	if err != nil {
		return nil, err
	}

	out := make([]Report, 0, len(rows))
	for _, row := range rows {
		r, err := reportFromRow(row.Report)
		if err != nil {
			return nil, err
		}

		r.Reporter = deref(row.Username)
		out = append(out, r)
	}

	return out, nil
}

// ReportsAbout lists the newest reports about an account's pastes.
func (s *Service) ReportsAbout(ctx context.Context, accountID string) ([]Report, error) {
	rows, err := s.db.ReadQueries.ListReportsAboutAccount(ctx, sqlc.ListReportsAboutAccountParams{
		AccountID: &accountID,
		PageSize:  accountReports,
	})

	return reportsFromRows(rows, err)
}

// ReportsBy lists the newest reports an account made.
func (s *Service) ReportsBy(ctx context.Context, accountID string) ([]Report, error) {
	rows, err := s.db.ReadQueries.ListReportsByAccount(ctx, sqlc.ListReportsByAccountParams{
		AccountID: &accountID,
		PageSize:  accountReports,
	})

	return reportsFromRows(rows, err)
}

func reportsFromRows(rows []sqlc.Report, err error) ([]Report, error) {
	if err != nil {
		return nil, err
	}

	out := make([]Report, 0, len(rows))
	for _, row := range rows {
		r, err := reportFromRow(row)
		if err != nil {
			return nil, err
		}

		out = append(out, r)
	}

	return out, nil
}

func reportFromRow(row sqlc.Report) (Report, error) {
	r := Report{
		PasteID:    row.PasteID,
		PasteName:  row.PasteName,
		Reason:     row.Reason,
		Message:    row.Message,
		ReporterID: deref(row.ReporterID),
		ByAccount:  row.ByAccount != 0,
		Visitor:    deref(row.Visitor),
		Outcome:    deref(row.Outcome),
	}

	return r, times{{&row.CreatedAt, &r.CreatedAt}}.parse()
}

func boolToInt(b bool) int64 {
	if b {
		return 1
	}

	return 0
}
