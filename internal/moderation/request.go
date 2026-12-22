package moderation

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/yaps-sh/yaps/internal/database/sqlc"
	"github.com/yaps-sh/yaps/internal/paste"
)

const (
	RequestReceived = "received"
	RequestReady    = "ready"
	RequestClosed   = "closed"

	requestEvery = 30 * day
)

type RequestKind struct {
	Value string
	Label string
}

var RequestKinds = []RequestKind{
	{
		Value: "copy",
		Label: "A copy of my data",
	},
	{
		Value: "correction",
		Label: "Correct something",
	},
	{
		Value: "deletion",
		Label: "Delete something",
	},
	{
		Value: "other",
		Label: "Something else",
	},
}

func RequestKindLabel(value string) string {
	for _, k := range RequestKinds {
		if k.Value == value {
			return k.Label
		}
	}

	return value
}

// DataRequest is someone asking for what an instance knows about them, or for a
// change to it.
type DataRequest struct {
	ID        int64
	AccountID string
	Username  string
	Kind      string
	Message   string
	Status    string
	Reply     string
	HasFile   bool
	CreatedAt time.Time
	ClosedAt  time.Time
}

// DueAt is one month after the request, which is what the GDPR allows.
func (r *DataRequest) DueAt() time.Time {
	return r.CreatedAt.AddDate(0, 1, 0)
}

// NextRequest is zero when the account can make a request now.
func NextRequest(requests []DataRequest) time.Time {
	if len(requests) == 0 {
		return time.Time{}
	}

	next := requests[0].CreatedAt.Add(requestEvery)
	if !time.Now().Before(next) {
		return time.Time{}
	}

	return next
}

func (s *Service) RequestData(ctx context.Context, accountID, kind, message string) error {
	if RequestKindLabel(kind) == kind {
		return ErrInvalidReason
	}

	return s.inTx(
		ctx, func(q *sqlc.Queries) ([]string, error) {
			now := time.Now()
			recent, err := q.CountDataRequestsSince(ctx, sqlc.CountDataRequestsSinceParams{
				AccountID: accountID,
				Cutoff:    formatTime(now.Add(-requestEvery)),
			})
			if err != nil {
				return nil, err
			}

			if recent > 0 {
				return nil, ErrTooManyRequests
			}

			return nil, q.CreateDataRequest(ctx, sqlc.CreateDataRequestParams{
				AccountID: accountID,
				Kind:      kind,
				Message:   message,
				Now:       formatTime(now),
			})
		},
	)
}

// RequestsOf lists an account's requests, newest first.
func (s *Service) RequestsOf(ctx context.Context, accountID string) ([]DataRequest, error) {
	rows, err := s.db.ReadQueries.ListOwnDataRequests(ctx, accountID)
	if err != nil {
		return nil, err
	}

	out := make([]DataRequest, 0, len(rows))
	for _, row := range rows {
		r := DataRequest{
			ID:        row.ID,
			AccountID: accountID,
			Kind:      row.Kind,
			Status:    row.Status,
			Reply:     row.Reply,
			HasFile:   row.HasFile,
		}

		err := times{
			{&row.CreatedAt, &r.CreatedAt},
			{row.ClosedAt, &r.ClosedAt},
		}.parse()
		if err != nil {
			return nil, err
		}

		out = append(out, r)
	}

	return out, nil
}

// Requests lists everyone's requests, open ones first.
func (s *Service) Requests(ctx context.Context) ([]DataRequest, error) {
	rows, err := s.db.ReadQueries.ListDataRequests(ctx, maxBlocks)
	if err != nil {
		return nil, err
	}

	out := make([]DataRequest, 0, len(rows))
	for _, row := range rows {
		r := DataRequest{
			ID:       row.ID,
			Username: row.Username,
			Kind:     row.Kind,
			Status:   row.Status,
		}

		if err := (times{{&row.CreatedAt, &r.CreatedAt}}).parse(); err != nil {
			return nil, err
		}

		out = append(out, r)
	}

	return out, nil
}

func (s *Service) Request(ctx context.Context, id int64) (*DataRequest, error) {
	row, err := s.db.ReadQueries.GetDataRequest(ctx, id)
	if err != nil {
		return nil, err
	}

	r := &DataRequest{
		ID:        row.ID,
		AccountID: row.AccountID,
		Username:  row.Username,
		Kind:      row.Kind,
		Message:   row.Message,
		Status:    row.Status,
		Reply:     row.Reply,
		HasFile:   row.HasFile,
	}

	return r, times{
		{&row.CreatedAt, &r.CreatedAt},
		{row.ClosedAt, &r.ClosedAt},
	}.parse()
}

// CloseRequest hands over the prepared file when status is RequestReady.
func (s *Service) CloseRequest(ctx context.Context, actor string, r *DataRequest, status, reply string) error {
	action := "Closed a data request"
	if status == RequestReady {
		action = "Handed over a data file"
	}

	return s.inTx(
		ctx, func(q *sqlc.Queries) ([]string, error) {
			err := found(q.CloseDataRequest(ctx, sqlc.CloseDataRequestParams{
				ID:     r.ID,
				Status: status,
				Reply:  reply,
				Now:    new(formatTime(time.Now())),
			}))
			if err != nil {
				return nil, err
			}

			return nil, addLog(ctx, q, actor, action, r.Username, "")
		},
	)
}

// File is for admins who check it before handing it over.
func (s *Service) File(ctx context.Context, actor string, r *DataRequest) ([]byte, error) {
	file, err := s.db.ReadQueries.GetDataFile(ctx, r.ID)
	if err != nil {
		return nil, err
	}

	return file, addLog(ctx, s.db.WriteQueries, actor, "Opened a data file", r.Username, "")
}

func (s *Service) OwnFile(ctx context.Context, accountID string, id int64) ([]byte, error) {
	return s.db.ReadQueries.GetOwnDataFile(ctx, sqlc.GetOwnDataFileParams{
		ID:        id,
		AccountID: accountID,
	})
}

type exportedAccount struct {
	Username      string     `json:"username"`
	JoinedAt      time.Time  `json:"joined_at"`
	TermsVersion  *string    `json:"accepted_terms,omitempty"`
	TermsAccepted *string    `json:"accepted_terms_at,omitempty"`
	Passkeys      []exported `json:"passkeys"`
	Sessions      []exported `json:"sessions"`
	Reports       []exported `json:"reports_you_made"`
	Pastes        []exported `json:"pastes"`
}

type exported map[string]any

// PrepareFile collects an account's data in a ZIP file. It leaves out secrets
// and anything about other people.
func (s *Service) PrepareFile(ctx context.Context, actor string, r *DataRequest) error {
	// Built before the transaction, because a big account would hold up everyone
	// else's changes.
	file, pastes, err := s.export(ctx, r.AccountID)
	if err != nil {
		return err
	}

	return s.inTx(
		ctx, func(q *sqlc.Queries) ([]string, error) {
			allowed, err := q.ListPasteIDsForExport(ctx, &r.AccountID)
			if err != nil {
				return nil, err
			}

			stillAllowed := make(map[string]bool, len(allowed))
			for _, id := range allowed {
				stillAllowed[id] = true
			}

			for _, id := range pastes {
				if !stillAllowed[id] {
					return nil, ErrPastesChanged
				}
			}

			err = found(q.SetDataFile(ctx, sqlc.SetDataFileParams{
				ID:   r.ID,
				File: file,
				Now:  new(formatTime(time.Now())),
			}))
			if err != nil {
				return nil, err
			}

			return nil, addLog(ctx, q, actor, "Prepared a data file", r.Username, "")
		},
	)
}

// export also returns the IDs of the pastes in the file.
func (s *Service) export(ctx context.Context, accountID string) ([]byte, []string, error) {
	q := s.db.ReadQueries
	a, err := q.GetAccount(ctx, accountID)
	if err != nil {
		return nil, nil, err
	}

	out := exportedAccount{
		Username:      a.Username,
		TermsVersion:  a.TermsVersion,
		TermsAccepted: a.TermsAcceptedAt,
	}

	if err := (times{{&a.CreatedAt, &out.JoinedAt}}).parse(); err != nil {
		return nil, nil, err
	}

	passkeys, err := q.ListPasskeys(ctx, accountID)
	if err != nil {
		return nil, nil, err
	}

	for _, p := range passkeys {
		out.Passkeys = append(out.Passkeys, exported{
			"name":         p.Name,
			"added_at":     p.CreatedAt,
			"last_used_at": p.LastUsedAt,
		})
	}

	sessions, err := q.ListSessions(ctx, sqlc.ListSessionsParams{AccountID: accountID})
	if err != nil {
		return nil, nil, err
	}

	for _, session := range sessions {
		out.Sessions = append(out.Sessions, exported{
			"device":       session.Device,
			"signed_in_at": session.CreatedAt,
			"last_used_at": session.LastUsedAt,
		})
	}

	reports, err := q.ListReportsByAccount(ctx, sqlc.ListReportsByAccountParams{
		AccountID: &accountID,
		PageSize:  -1,
	})
	if err != nil {
		return nil, nil, err
	}

	for _, report := range reports {
		out.Reports = append(out.Reports, exported{
			"paste_id":   report.PasteID,
			"reason":     ReasonLabel(report.Reason),
			"message":    report.Message,
			"created_at": report.CreatedAt,
		})
	}

	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	ids, err := q.ListPasteIDsForExport(ctx, &accountID)
	if err != nil {
		return nil, nil, err
	}

	for _, id := range ids {
		row, err := q.AdminGetPaste(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrPastesChanged
		}

		if err != nil {
			return nil, nil, err
		}

		p, err := paste.FromRow(row.Paste, row.Username)
		if err != nil {
			return nil, nil, err
		}

		file := "pastes/" + p.ID + ".txt"
		if err := addFile(archive, file, []byte(p.Content)); err != nil {
			return nil, nil, err
		}

		out.Pastes = append(out.Pastes, exported{
			"id":              p.ID,
			"file":            file,
			"filename":        p.Filename,
			"language":        p.DetectedLanguage,
			"visibility":      p.Visibility,
			"burn_after_read": p.BurnAfterRead,
			"views":           p.ViewCount,
			"created_at":      p.CreatedAt,
			"expires_at":      p.ExpiresAt,
		})
	}

	details, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return nil, nil, err
	}

	if err := addFile(archive, "account.json", details); err != nil {
		return nil, nil, err
	}

	if err := archive.Close(); err != nil {
		return nil, nil, err
	}

	return buf.Bytes(), ids, nil
}

func addFile(archive *zip.Writer, name string, content []byte) error {
	w, err := archive.Create(name)
	if err != nil {
		return err
	}

	_, err = w.Write(content)
	return err
}
