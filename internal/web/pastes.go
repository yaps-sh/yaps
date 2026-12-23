package web

import (
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/yaps-sh/yaps/internal/paste"
	"github.com/yaps-sh/yaps/internal/web/templates"
)

func pageNumber(r *http.Request) int {
	n, _ := strconv.Atoi(r.URL.Query().Get("page"))
	return max(n, 1)
}

func (h *Handler) OwnPastes(w http.ResponseWriter, r *http.Request) {
	filter := paste.Filter{
		Search:     strings.TrimSpace(r.URL.Query().Get("q")),
		Visibility: r.URL.Query().Get("type"),
	}

	list, err := h.pasteSvc.ListOwn(r.Context(), viewerID(r), filter, pageNumber(r))
	if err != nil {
		h.fail(w, r, "list pastes", err)
		return
	}

	writeTemplStatus(w, r, http.StatusOK, templates.OwnPastes(list, filter), "own pastes")
}

func (h *Handler) SharedPastes(w http.ResponseWriter, r *http.Request) {
	list, err := h.pasteSvc.ListShared(r.Context(), viewerID(r), pageNumber(r))
	if err != nil {
		h.fail(w, r, "list shared pastes", err)
		return
	}

	writeTemplStatus(w, r, http.StatusOK, templates.SharedPastes(list), "shared pastes")
}

func (h *Handler) Profile(w http.ResponseWriter, r *http.Request) {
	a, err := h.accountSvc.ByUsername(r.Context(), chi.URLParam(r, "name"))
	if errors.Is(err, sql.ErrNoRows) {
		h.NotFound(w, r)
		return
	}

	if err != nil {
		h.fail(w, r, "load profile", err)
		return
	}

	list, err := h.pasteSvc.ListPublic(r.Context(), a.ID, pageNumber(r))
	if err != nil {
		h.fail(w, r, "list public pastes", err)
		return
	}

	writeTempl(w, r, templates.Profile(a.Username, a.CreatedAt, list), "profile")
}

func (h *Handler) EditPaste(w http.ResponseWriter, r *http.Request) {
	filename, ok := h.filename(r)
	language := r.PostForm.Get("language")
	if !ok || h.authenticated.validator.Var(language, "omitempty,language") != nil {
		http.Error(w, "invalid filename or language", http.StatusBadRequest)
		return
	}

	if language != "" {
		language = paste.LookupLanguage(language).Config().Name
	}

	id := chi.URLParam(r, "id")
	err := h.pasteSvc.Edit(r.Context(), id, viewerID(r), filename, language)
	if err == nil {
		h.dropImages(r, id)
	}

	h.changed(w, r, "/"+id, err)
}

// filename is nil when the field is empty.
func (h *Handler) filename(r *http.Request) (*string, bool) {
	name := strings.TrimSpace(r.PostForm.Get("filename"))
	if name == "" {
		return nil, true
	}

	return &name, h.authenticated.validator.Var(name, "max=255,no_control") == nil
}

func (h *Handler) SetVisibility(w http.ResponseWriter, r *http.Request) {
	visibility := r.PostForm.Get("visibility")
	next := "/" + chi.URLParam(r, "id")
	switch visibility {
	case paste.Private:
		next += "#sharing"
	case paste.Unlisted, paste.Public:
	default:
		http.Error(w, "invalid visibility", http.StatusBadRequest)
		return
	}

	id := chi.URLParam(r, "id")
	err := h.pasteSvc.SetVisibility(r.Context(), id, viewerID(r), visibility)
	if err == nil && visibility == paste.Private {
		h.dropImages(r, id)
	}

	h.changed(w, r, next, err)
}

func (h *Handler) dropImages(r *http.Request, id string) {
	if err := h.ogCache.Delete(id); err != nil {
		slog.WarnContext(r.Context(), "failed to delete preview images", "id", id, "err", err)
	}
}

func (h *Handler) SharePaste(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	username := strings.ToLower(strings.TrimSpace(r.PostForm.Get("username")))
	err := h.pasteSvc.Share(r.Context(), id, viewerID(r), username)
	if errors.Is(err, paste.ErrNotShared) {
		http.Redirect(w, r, "/"+id+"?notshared#sharing", http.StatusSeeOther)
		return
	}

	h.changed(w, r, "/"+id+"#sharing", err)
}

func (h *Handler) UnsharePaste(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	h.changed(w, r, "/"+id+"#sharing", h.pasteSvc.Unshare(r.Context(), id, viewerID(r), r.PostForm.Get("username")))
}

func (h *Handler) DeletePaste(w http.ResponseWriter, r *http.Request) {
	h.changed(w, r, "/pastes", h.pasteSvc.Delete(r.Context(), chi.URLParam(r, "id"), viewerID(r)))
}

// LeavePaste takes a paste off the list of what others shared with someone.
func (h *Handler) LeavePaste(w http.ResponseWriter, r *http.Request) {
	h.changed(w, r, "/pastes/shared", h.pasteSvc.Leave(r.Context(), chi.URLParam(r, "id"), viewerID(r)))
}

func (h *Handler) changed(w http.ResponseWriter, r *http.Request, next string, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		h.notFound(w, r, true)
	case err != nil:
		h.fail(w, r, "change paste", err)
	default:
		http.Redirect(w, r, next, http.StatusSeeOther)
	}
}
