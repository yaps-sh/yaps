package web

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/yaps-sh/yaps/internal/moderation"
	"github.com/yaps-sh/yaps/internal/web/templates"
)

const maxRequestMessage = 1000

func (h *Handler) YourData(w http.ResponseWriter, r *http.Request) {
	h.yourData(w, r, http.StatusOK, "")
}

func (h *Handler) yourData(w http.ResponseWriter, r *http.Request, status int, message string) {
	requests, err := h.moderationSvc.RequestsOf(r.Context(), viewerID(r))
	if err != nil {
		h.fail(w, r, "list data requests", err)
		return
	}

	writeTemplStatus(w, r, status, templates.YourData(requests, moderation.NextRequest(requests), message), "your data")
}

func (h *Handler) RequestData(w http.ResponseWriter, r *http.Request) {
	message, ok := shortText(r.PostForm.Get("message"), maxRequestMessage)
	if !ok {
		h.yourData(w, r, http.StatusBadRequest, "Those details are too long.")
		return
	}

	err := h.moderationSvc.RequestData(r.Context(), viewerID(r), r.PostForm.Get("kind"), message)
	switch {
	case errors.Is(err, moderation.ErrInvalidReason):
		h.yourData(w, r, http.StatusBadRequest, "Choose what you'd like.")
	case errors.Is(err, moderation.ErrTooManyRequests):
		h.yourData(w, r, http.StatusTooManyRequests, "")
	case err != nil:
		h.fail(w, r, "request data", err)
	default:
		http.Redirect(w, r, "/settings/data", http.StatusSeeOther)
	}
}

func (h *Handler) DownloadData(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "request"), 10, 64)
	if err != nil {
		h.NotFound(w, r)
		return
	}

	file, err := h.moderationSvc.OwnFile(r.Context(), viewerID(r), id)
	h.writeDataFile(w, r, sessionOf(r).Account.Username, file, err)
}

func (h *Handler) writeDataFile(w http.ResponseWriter, r *http.Request, username string, file []byte, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		h.NotFound(w, r)
		return
	}

	if err != nil {
		h.fail(w, r, "load data file", err)
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+username+`-data.zip"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(file)))
	_, _ = w.Write(file)
}

func shortText(s string, limit int) (string, bool) {
	s = strings.TrimSpace(s)
	return s, utf8.ValidString(s) && utf8.RuneCountInString(s) <= limit
}
