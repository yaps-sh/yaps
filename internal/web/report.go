package web

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/yaps-sh/yaps/internal/moderation"
	"github.com/yaps-sh/yaps/internal/paste"
	"github.com/yaps-sh/yaps/internal/web/templates"
)

const (
	maxReportMessage = 500
	bannedMessage    = "Posting and reporting without an account is blocked on your network."
)

// visitor is empty for someone who is signed in.
func (h *Handler) visitor(r *http.Request) string {
	if viewerID(r) != "" {
		return ""
	}

	return h.moderationSvc.Visitor(clientIP(r))
}

func (h *Handler) ReportPage(w http.ResponseWriter, r *http.Request) {
	if entry := h.reportable(w, r); entry != nil {
		writeTemplStatus(w, r, http.StatusOK, templates.Report(entry, ""), "report")
	}
}

func (h *Handler) Report(w http.ResponseWriter, r *http.Request) {
	entry := h.reportable(w, r)
	if entry == nil {
		return
	}

	message, ok := shortText(r.PostForm.Get("message"), maxReportMessage)
	if !ok {
		writeTemplStatus(w, r, http.StatusBadRequest, templates.Report(entry, "That message is too long."), "report")
		return
	}

	err := h.moderationSvc.Report(r.Context(), entry, moderation.NewReport{
		Reason:     r.PostForm.Get("reason"),
		Message:    message,
		ReporterID: viewerID(r),
		Visitor:    h.visitor(r),
	})

	switch {
	case errors.Is(err, moderation.ErrInvalidReason):
		writeTemplStatus(w, r, http.StatusBadRequest, templates.Report(entry, "Choose what's wrong with it."), "report")
	case errors.Is(err, moderation.ErrBanned):
		writeTemplStatus(w, r, http.StatusForbidden, templates.Report(entry, bannedMessage), "report")
	case errors.Is(err, sql.ErrNoRows):
		h.writeFetchError(w, r, entry.ID, err)
	case err != nil:
		h.fail(w, r, "report paste", err)
	default:
		writeTemplStatus(
			w, r, http.StatusOK,
			templates.Message("Report sent", "Thanks. An admin will look at it. You won't get a reply."), "report sent",
		)
	}
}

// reportable answers the request itself when it returns nil.
func (h *Handler) reportable(w http.ResponseWriter, r *http.Request) *paste.Entry {
	id := chi.URLParam(r, "id")
	entry, err := h.pasteSvc.Get(r.Context(), id, viewerID(r))
	if err != nil {
		h.writeFetchError(w, r, id, err)
		return nil
	}

	if entry.OwnedBy(viewerID(r)) {
		http.Redirect(w, r, "/"+id, http.StatusSeeOther)
		return nil
	}

	return entry
}

// hiddenPage tells an author why their paste is hidden. It returns false when
// the paste should look like it doesn't exist.
func (h *Handler) hiddenPage(w http.ResponseWriter, r *http.Request, id string) bool {
	author := viewerID(r)
	if author == "" || r.URL.Query().Get("view") == "raw" || r.URL.Path != "/"+id {
		return false
	}

	reason, note, err := h.pasteSvc.HiddenReason(r.Context(), id, author)
	if errors.Is(err, sql.ErrNoRows) {
		return false
	}

	if err != nil {
		h.fail(w, r, "load why a paste is hidden", err)
		return true
	}

	w.Header().Set("Cache-Control", "no-store")
	writeTemplStatus(w, r, http.StatusForbidden, templates.HiddenPaste(reason, note), "hidden paste")
	return true
}
