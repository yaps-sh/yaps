package web

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/dustin/go-humanize"
	"github.com/go-chi/chi/v5"
	"github.com/go-playground/validator/v10"
	"github.com/yaps-sh/yaps/internal/account"
	"github.com/yaps-sh/yaps/internal/build"
	"github.com/yaps-sh/yaps/internal/config"
	"github.com/yaps-sh/yaps/internal/moderation"
	"github.com/yaps-sh/yaps/internal/ogimage"
	"github.com/yaps-sh/yaps/internal/paste"
	"github.com/yaps-sh/yaps/internal/policy"
	"github.com/yaps-sh/yaps/internal/web/templates"
)

type Handler struct {
	pasteSvc *paste.Paste
	// Nil when passkeys can't work on this address.
	accountSvc    *account.Service
	moderationSvc *moderation.Service
	// Nil when policies are off.
	policies      *policy.Policies
	anonymous     tier
	authenticated tier
	cfg           *config.Config
	buildInfo     build.Info
	latestVersion string
	outdated      bool
	ogCache       *ogimage.Cache
	owners        *ownerSigner
	about         string
	startedAt     time.Time
}

type tier struct {
	maxSize   int64
	maxExpiry time.Duration
	validator *validator.Validate
}

func newTier(cfg config.PasteTierConfig) tier {
	return tier{
		maxSize:   int64(cfg.MaxSize),
		maxExpiry: time.Duration(cfg.ExpiryLength),
		validator: newValidator(int64(cfg.MaxSize)),
	}
}

func (t tier) limits() templates.Limits {
	return templates.Limits{
		Expiry:  t.maxExpiry,
		MaxSize: t.maxSize,
	}
}

func (h *Handler) tierOf(r *http.Request) tier {
	if viewerID(r) != "" {
		return h.authenticated
	}

	return h.anonymous
}

type CreatePasteRequest struct {
	Content       string  `json:"content" validate:"required,utf8,max_size"`
	Filename      *string `json:"filename" validate:"omitempty,max=255,no_control"`
	Language      *string `json:"language" validate:"omitempty,language"`
	ExpiresIn     *int64  `json:"expires_in" validate:"omitempty,gt=0"`
	BurnAfterRead *bool   `json:"burn_after_read" validate:"omitempty"`
	Visibility    *string `json:"visibility" validate:"omitempty,oneof=private unlisted public"`
}

type CreatePasteResponse struct {
	ID               string `json:"id"`
	URL              string `json:"url"`
	Language         string `json:"language"`
	LanguageDetected bool   `json:"language_detected"`
	SizeBytes        int64  `json:"size_bytes"`
	ExpiresAt        string `json:"expires_at"`
	CreatedAt        string `json:"created_at"`
	BurnAfterRead    bool   `json:"burn_after_read"`
	Visibility       string `json:"visibility"`
}

type ErrorResponse struct {
	Error      string `json:"error"`
	LimitBytes int64  `json:"limit_bytes,omitempty"`
	RetryAfter int64  `json:"retry_after,omitempty"`
}

func NewHandler(
	pasteSvc *paste.Paste, accountSvc *account.Service, moderationSvc *moderation.Service, policies *policy.Policies,
	cfg *config.Config, bld build.Info, latestVersion string, outdated bool, ogCache *ogimage.Cache,
) *Handler {
	h := &Handler{
		pasteSvc:      pasteSvc,
		accountSvc:    accountSvc,
		moderationSvc: moderationSvc,
		policies:      policies,
		anonymous:     newTier(cfg.Paste.Defaults.Anonymous),
		authenticated: newTier(cfg.Paste.Defaults.Authenticated),
		cfg:           cfg,
		buildInfo:     bld,
		latestVersion: latestVersion,
		outdated:      outdated,
		ogCache:       ogCache,
		owners:        newOwnerSigner(),
		startedAt:     time.Now(),
	}
	h.about = h.renderAbout()
	return h
}

func (h *Handler) Index(w http.ResponseWriter, r *http.Request) {
	if templates.ReadOnly(r.Context()) {
		w.Header().Set("Cache-Control", "no-store")
		writeTemplStatus(w, r, http.StatusOK, templates.TermsChanged(), "terms changed")
		return
	}

	id := r.URL.Query().Get("from")
	if id == "" {
		renderIndex(w, r, h.cfg.HTTP.BaseURL, h.tierOf(r).maxExpiry, nil)
		return
	}

	entry, err := h.pasteSvc.Get(r.Context(), id, viewerID(r))
	if err != nil {
		h.writeFetchError(w, r, id, err)
		return
	}

	// The copy would skip the confirmation that deletes the paste.
	if entry.BurnAfterRead {
		http.Redirect(w, r, "/"+id, http.StatusSeeOther)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	renderIndex(w, r, h.cfg.HTTP.BaseURL, h.tierOf(r).maxExpiry, entry)
}

func (h *Handler) Version(w http.ResponseWriter, r *http.Request) {
	writeJSON(
		w, http.StatusOK, map[string]string{
			"version":      h.buildInfo.Version,
			"commit":       h.buildInfo.Commit,
			"date":         h.buildInfo.Date,
			"latest_known": h.latestVersion,
		},
	)
}

func (h *Handler) HighlightCSS(w http.ResponseWriter, r *http.Request) {
	renderHighlightCSS(w, r)
}

func tooBigMessage(size, limit int64) string {
	sizeText := templates.Limits{MaxSize: size}.Size()
	limitText := templates.Limits{MaxSize: limit}.Size()
	// Just over the limit, both round to the same text.
	if sizeText == limitText {
		sizeText = humanize.Comma(size) + " bytes"
		limitText = humanize.Comma(limit) + " bytes"
	}

	return fmt.Sprintf("This paste is %s. The limit is %s.", sizeText, limitText)
}

func (h *Handler) CreatePaste(w http.ResponseWriter, r *http.Request) {
	tier := h.tierOf(r)
	limit := tier.maxSize
	// The size limit applies to the paste itself and is checked after decoding.
	// This only stops a request from being far bigger than any valid paste. JSON
	// can escape one byte as six ("\u000a"), and the other fields need some room.
	r.Body = http.MaxBytesReader(w, r.Body, limit*6+16*1024)

	var req CreatePasteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			writeJSON(
				w, http.StatusRequestEntityTooLarge, ErrorResponse{
					Error:      fmt.Sprintf("This paste is too big. The limit is %s.", tier.limits().Size()),
					LimitBytes: limit,
				},
			)

			return
		}

		writeJSON(
			w, http.StatusBadRequest, ErrorResponse{
				Error: "invalid request body",
			},
		)

		return
	}

	if err := tier.validator.Struct(req); err != nil {
		msg := "invalid request payload"
		var vErrs validator.ValidationErrors
		if errors.As(err, &vErrs) && len(vErrs) > 0 {
			fe := vErrs[0]
			if fe.Field() == "Content" && fe.Tag() == "max_size" {
				writeJSON(
					w, http.StatusRequestEntityTooLarge, ErrorResponse{
						Error:      tooBigMessage(int64(len(req.Content)), limit),
						LimitBytes: limit,
					},
				)
				return
			}
			switch {
			case fe.Field() == "Content" && fe.Tag() == "required":
				msg = "content is required"
			case fe.Field() == "Content" && fe.Tag() == "utf8":
				msg = "content must be valid UTF-8 text"
			case fe.Field() == "ExpiresIn" && fe.Tag() == "gt":
				msg = "expires_in must be greater than 0"
			case fe.Field() == "Language":
				msg = "unknown language, use a name or alias like \"Go\" or \"js\", or leave it out"
			case fe.Field() == "Filename" && fe.Tag() == "max":
				msg = "filename must be 255 characters or fewer"
			case fe.Field() == "Filename":
				msg = "filename can't contain line breaks or control characters"
			case fe.Field() == "Visibility":
				msg = "visibility must be private, unlisted or public"
			}
		}
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: msg})
		return
	}

	visibility := paste.Unlisted
	if req.Visibility != nil && *req.Visibility != "" {
		visibility = *req.Visibility
	}

	author := viewerID(r)
	if author == "" && visibility != paste.Unlisted {
		writeJSON(w, http.StatusUnauthorized, ErrorResponse{Error: "sign in to create a private or public paste"})
		return
	}

	if templates.ReadOnly(r.Context()) {
		writeJSON(
			w, http.StatusForbidden, ErrorResponse{Error: "Our policies have changed. Open the start page in a new tab to accept them, then try again."},
		)

		return
	}

	visitor := h.visitor(r)
	if err := h.moderationSvc.CheckPost(r.Context(), visitor, req.Content); err != nil {
		h.rejectPost(w, r, err)
		return
	}

	expiresIn := tier.maxExpiry
	// Compared in seconds, because a huge expires_in overflows as a Duration.
	if req.ExpiresIn != nil && *req.ExpiresIn <= int64(expiresIn/time.Second) {
		expiresIn = time.Duration(*req.ExpiresIn) * time.Second
	}

	// Store the language under its own name, so "golang" and "Go" are the same.
	if req.Language != nil && *req.Language != "" {
		name := paste.LookupLanguage(*req.Language).Config().Name
		req.Language = &name
	}
	if req.Filename != nil && strings.TrimSpace(*req.Filename) == "" {
		req.Filename = nil
	}

	burn := req.BurnAfterRead != nil && *req.BurnAfterRead

	entry, err := h.pasteSvc.Create(
		r.Context(), paste.CreateParams{
			Content:       req.Content,
			Filename:      req.Filename,
			Language:      req.Language,
			ExpiresIn:     expiresIn,
			IDLength:      h.cfg.Paste.IDLength,
			BurnAfterRead: burn,
			AccountID:     author,
			Visibility:    visibility,
			Visitor:       visitor,
		},
	)

	if err != nil {
		slog.ErrorContext(r.Context(), "failed to create paste", "error", err)
		writeJSON(
			w, http.StatusInternalServerError, ErrorResponse{
				Error: "failed to create paste",
			},
		)

		return
	}

	languageProvided := req.Language != nil && *req.Language != ""

	if entry.BurnAfterRead && author == "" {
		// Lets the creator look at their own paste (the web UI redirects to it
		// straight after creating) without burning it.
		maxAge := max(min(time.Until(entry.ExpiresAt), maxOwnerCookieAge), time.Second)
		h.setCookie(w, ownerCookiePrefix+entry.ID, h.owners.sign(entry.ID), int(maxAge.Seconds()))
	}

	writeJSON(
		w, http.StatusCreated, CreatePasteResponse{
			ID:               entry.ID,
			URL:              fmt.Sprintf("%s/%s", h.cfg.HTTP.BaseURL, entry.ID),
			Language:         entry.DetectedLanguage,
			LanguageDetected: !languageProvided,
			SizeBytes:        entry.SizeBytes,
			ExpiresAt:        entry.ExpiresAt.Format(time.RFC3339),
			CreatedAt:        entry.CreatedAt.Format(time.RFC3339),
			BurnAfterRead:    entry.BurnAfterRead,
			Visibility:       entry.Visibility,
		},
	)
}

func (h *Handler) rejectPost(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, moderation.ErrBanned):
		writeJSON(w, http.StatusForbidden, ErrorResponse{Error: bannedMessage})
	case errors.Is(err, moderation.ErrBlockedContent):
		writeJSON(w, http.StatusForbidden, ErrorResponse{Error: "An admin removed this text before, so it can't be posted again."})
	default:
		slog.ErrorContext(r.Context(), "failed to check a new paste", "err", err)
		writeJSON(w, http.StatusInternalServerError, ErrorResponse{Error: "failed to create paste"})
	}
}

func (h *Handler) GetPaste(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	entry, err := h.pasteSvc.Get(r.Context(), id, viewerID(r))
	if err != nil {
		h.writeFetchError(w, r, id, err)
		return
	}

	viewMode := r.URL.Query().Get("view")

	if viewMode != "" && viewMode != "raw" && viewMode != "preview" {
		http.Redirect(w, r, "/"+id, http.StatusFound)
		return
	}

	if entry.BurnAfterRead {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")

		if entry.OwnedBy(viewerID(r)) || h.owners.isOwner(r, id) {
			if viewMode == "raw" {
				writeRaw(w, r, entry)
				return
			}
			h.viewPaste(w, r, entry, templates.NoticeBurnOwner)
			return
		}

		// Never hand out a burn paste on a GET: link unfurlers, prefetchers and
		// scanners all issue GETs. The reader has to confirm with a POST, which
		// is what actually reads (and deletes) the paste.
		if viewMode == "raw" {
			h.rejectBurnRaw(w, id)
			return
		}
		writeTempl(w, r, templates.BurnConfirm(entry, h.cfg.HTTP.BaseURL), "burn confirm")
		return
	}

	if viewMode == "raw" {
		writeRaw(w, r, entry)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	h.pasteSvc.RecordView(id)
	h.viewPaste(w, r, entry, templates.NoticeNone)
}

func (h *Handler) viewPaste(w http.ResponseWriter, r *http.Request, entry *paste.Entry, notice templates.ViewNotice) {
	var owner *templates.Owner
	if entry.OwnedBy(viewerID(r)) {
		people, err := h.pasteSvc.People(r.Context(), entry.ID)
		if err != nil {
			h.fail(w, r, "list who a paste is shared with", err)
			return
		}

		owner = &templates.Owner{People: people}
		if r.URL.Query().Has("notshared") {
			owner.Message = fmt.Sprintf(
				"Couldn't add them. Check the username, and that they aren't on the list yet. A paste can be shared with up to %d people.",
				paste.MaxPeople,
			)
		}
	}

	renderView(w, r, entry, chi.URLParam(r, "ext"), h.cfg.HTTP.BaseURL, notice, owner)
}

// ConsumePaste handles the confirmation POST for burn-after-read pastes. It
// returns the content and deletes the paste in the same transaction, so only
// one reader ever gets it.
func (h *Handler) ConsumePaste(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	// Ordinary pastes have nothing to confirm: send the browser back to the
	// normal GET view without touching the writer.
	if peek, err := h.pasteSvc.Get(r.Context(), id, viewerID(r)); err != nil {
		h.writeFetchError(w, r, id, err)
		return
	} else if !peek.BurnAfterRead {
		http.Redirect(w, r, r.URL.RequestURI(), http.StatusSeeOther)
		return
	}

	// Raw is never available for burn pastes; check before Consume so a raw
	// request can't burn the paste either.
	if r.URL.Query().Get("view") == "raw" {
		h.rejectBurnRaw(w, id)
		return
	}

	entry, err := h.pasteSvc.Consume(r.Context(), id, viewerID(r))
	if err != nil {
		h.writeFetchError(w, r, id, err)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")

	renderView(w, r, entry, chi.URLParam(r, "ext"), h.cfg.HTTP.BaseURL, templates.NoticeBurned, nil)
}

// rejectBurnRaw refuses raw access to a burn-after-read paste. Raw has no
// confirmation step, so serving it would let anything that fetches the URL
// (preview bots, scripts) use up the paste's one read.
func (h *Handler) rejectBurnRaw(w http.ResponseWriter, id string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = fmt.Fprintf(
		w, "This is a burn-after-read paste, so it can't be viewed raw.\nOpen %s/%s in a browser to read it. It is deleted after it is read once.\n",
		h.cfg.HTTP.BaseURL, id,
	)
}

func (h *Handler) writeFetchError(w http.ResponseWriter, r *http.Request, id string, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		if h.hiddenPage(w, r, id) {
			return
		}

		h.notFound(w, r, true)
		return
	}
	slog.ErrorContext(r.Context(), "failed to fetch paste", "id", id, "error", err)
	http.Error(w, "internal server error", http.StatusInternalServerError)
}

func writeRaw(w http.ResponseWriter, r *http.Request, entry *paste.Entry) {
	const contentType = "text/plain; charset=utf-8"
	if entry.BurnAfterRead || entry.Visibility == paste.Private {
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "private, no-store")
		_, _ = w.Write([]byte(entry.Content))
		return
	}

	// Browsers have to check first, so edits and deletions show at once.
	serveRevalidated(w, r, contentType, entry.Content)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (h *Handler) RobotsTXT(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write([]byte("User-agent: *\nAllow: /$\nDisallow: /\n"))
}

func (h *Handler) OGImage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	entry, err := h.pasteSvc.Get(r.Context(), id, viewerID(r))
	if errors.Is(err, sql.ErrNoRows) {
		h.ogCache.ServeMissing(w)
		return
	}

	if err != nil {
		h.writeFetchError(w, r, id, err)
		return
	}

	h.ogCache.Serve(w, r, entry)
}
