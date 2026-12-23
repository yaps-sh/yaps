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
	ID        int64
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

	var open int64
	var isNew, hidden bool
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
			if err != nil {
				return nil, err
			}

			isNew = true
			open, err = q.CountOpenReports(ctx, entry.ID)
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

	if s.alerts != nil && isNew {
		s.alerts.Send(alert.Report{
			PasteID: entry.ID,
			Reason:  ReasonLabel(r.Reason),
			Hidden:  hidden,
			Open:    open,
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
	// Message is the newest one that says something.
	Message string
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
			Reasons:     reasonLabels(row.Reasons),
			Message:     row.Message,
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

// Completed is what an admin decided about the reports on a paste.
type Completed struct {
	PasteID     string
	PasteName   string
	Reasons     []string
	Reports     int64
	Outcome     string
	CompletedAt time.Time
	// Stored is false once the paste is gone.
	Stored bool
}

func (s *Service) Completed(ctx context.Context, page int) ([]Completed, bool, error) {
	rows, err := s.db.ReadQueries.ListCompletedReports(ctx, sqlc.ListCompletedReportsParams{
		PageSize: PageSize + 1,
		Skip:     skip(page),
	})
	if err != nil {
		return nil, false, err
	}

	out := make([]Completed, 0, len(rows))
	for _, row := range rows[:min(len(rows), PageSize)] {
		c := Completed{
			PasteID:   row.PasteID,
			PasteName: row.PasteName,
			Reasons:   reasonLabels(row.Reasons),
			Reports:   row.Reports,
			Outcome:   row.Decision,
			Stored:    row.Available != 0,
		}

		if err := (times{{&row.CompletedAt, &c.CompletedAt}}).parse(); err != nil {
			return nil, false, err
		}

		out = append(out, c)
	}

	return out, len(rows) > PageSize, nil
}

func reasonLabels(reasons string) []string {
	var out []string
	for _, reason := range strings.Split(reasons, ",") {
		out = append(out, ReasonLabel(reason))
	}

	return out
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
		ID:         row.ID,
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
