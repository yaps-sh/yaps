package web

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-playground/validator/v10"
	"github.com/yaps-sh/yaps/internal/build"
	"github.com/yaps-sh/yaps/internal/config"
	"github.com/yaps-sh/yaps/internal/httpheaders"
	"github.com/yaps-sh/yaps/internal/ogimage"
	"github.com/yaps-sh/yaps/internal/paste"
	"github.com/yaps-sh/yaps/internal/web/templates"
)

type Handler struct {
	pasteSvc      *paste.Paste
	validatorSvc  *validator.Validate
	cfg           *config.Config
	buildInfo     build.Info
	latestVersion string
	ogCache       *ogimage.Cache
	owners        *ownerSigner
}

type CreatePasteRequest struct {
	Content       string  `json:"content" validate:"required,utf8,max_size"`
	Filename      *string `json:"filename" validate:"omitempty,max=255,no_control"`
	Language      *string `json:"language" validate:"omitempty,language"`
	ExpiresIn     *int64  `json:"expires_in" validate:"omitempty,gt=0"`
	BurnAfterRead *bool   `json:"burn_after_read" validate:"omitempty"`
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
}

type ErrorResponse struct {
	Error      string `json:"error"`
	LimitBytes int64  `json:"limit_bytes,omitempty"`
	RetryAfter int64  `json:"retry_after,omitempty"`
}

func NewHandler(
	pasteSvc *paste.Paste, cfg *config.Config, bld build.Info, latestVersion string, ogCache *ogimage.Cache,
) *Handler {
	return &Handler{
		pasteSvc:      pasteSvc,
		validatorSvc:  newValidator(int64(cfg.Paste.Defaults.Anonymous.MaxSize)),
		cfg:           cfg,
		buildInfo:     bld,
		latestVersion: latestVersion,
		ogCache:       ogCache,
		owners:        newOwnerSigner(cfg.HTTP.BaseURL),
	}
}

func (h *Handler) Index(w http.ResponseWriter, r *http.Request) {
	renderIndex(w, r, h.cfg.HTTP.BaseURL, time.Duration(h.cfg.Paste.Defaults.Anonymous.ExpiryLength))
}

func (h *Handler) About(w http.ResponseWriter, r *http.Request) {
	renderAbout(w, r, h.buildInfo, h.latestVersion, h.cfg.HTTP.BaseURL)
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

func (h *Handler) CreatePaste(w http.ResponseWriter, r *http.Request) {
	// TODO switch this based on the auth status
	limit := int64(h.cfg.Paste.Defaults.Anonymous.MaxSize)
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
					Error:      "paste exceeds size limit for upload",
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

	if err := h.validatorSvc.Struct(req); err != nil {
		msg := "invalid request payload"
		var vErrs validator.ValidationErrors
		if errors.As(err, &vErrs) && len(vErrs) > 0 {
			fe := vErrs[0]
			if fe.Field() == "Content" && fe.Tag() == "max_size" {
				writeJSON(
					w, http.StatusRequestEntityTooLarge, ErrorResponse{
						Error:      "paste exceeds size limit for upload",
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
				msg = "unknown language, use a name or alias like \"Go\" or \"js\", or leave it out to detect it"
			case fe.Field() == "Filename" && fe.Tag() == "max":
				msg = "filename must be 255 characters or fewer"
			case fe.Field() == "Filename":
				msg = "filename can't contain line breaks or control characters"
			}
		}
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: msg})
		return
	}

	expiresIn := time.Duration(h.cfg.Paste.Defaults.Anonymous.ExpiryLength)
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

	if entry.BurnAfterRead {
		// Lets the creator look at their own paste (the web UI redirects to it
		// straight after creating) without burning it.
		http.SetCookie(w, h.owners.cookie(entry.ID, entry.ExpiresAt))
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
		},
	)
}

func (h *Handler) GetPaste(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	entry, err := h.pasteSvc.Get(r.Context(), id)
	if err != nil {
		h.writeFetchError(w, r, id, err)
		return
	}

	w.Header().Set("X-Robots-Tag", "noindex, nofollow")

	extension := chi.URLParam(r, "ext")
	viewMode := r.URL.Query().Get("view")

	if viewMode != "" && viewMode != "raw" && viewMode != "preview" {
		http.Redirect(w, r, "/"+id, http.StatusFound)
		return
	}

	if entry.BurnAfterRead {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")

		if h.owners.isOwner(r, id) {
			if viewMode == "raw" {
				writeRaw(w, r, entry)
				return
			}
			renderView(w, r, entry, extension, h.cfg.HTTP.BaseURL, templates.NoticeBurnOwner)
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
	renderView(w, r, entry, extension, h.cfg.HTTP.BaseURL, templates.NoticeNone)
}

// ConsumePaste handles the confirmation POST for burn-after-read pastes. It
// returns the content and deletes the paste in the same transaction, so only
// one reader ever gets it.
func (h *Handler) ConsumePaste(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	// Ordinary pastes have nothing to confirm: send the browser back to the
	// normal GET view without touching the writer.
	if peek, err := h.pasteSvc.Get(r.Context(), id); err != nil {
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

	entry, err := h.pasteSvc.Consume(r.Context(), id)
	if err != nil {
		h.writeFetchError(w, r, id, err)
		return
	}

	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")

	renderView(w, r, entry, chi.URLParam(r, "ext"), h.cfg.HTTP.BaseURL, templates.NoticeBurned)
}

// rejectBurnRaw refuses raw access to a burn-after-read paste. Raw has no
// confirmation step, so serving it would let anything that fetches the URL
// (preview bots, scripts) use up the paste's one read.
func (h *Handler) rejectBurnRaw(w http.ResponseWriter, id string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = fmt.Fprintf(
		w, "This is a burn-after-read paste, so it can't be viewed raw.\nOpen %s/%s in a browser to read it. It is deleted after it is read once.\n",
		h.cfg.HTTP.BaseURL, id,
	)
}

func (h *Handler) writeFetchError(w http.ResponseWriter, r *http.Request, id string, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	slog.ErrorContext(r.Context(), "failed to fetch paste", "id", id, "error", err)
	http.Error(w, "internal server error", http.StatusInternalServerError)
}

func writeRaw(w http.ResponseWriter, r *http.Request, entry *paste.Entry) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	if entry.BurnAfterRead {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(entry.Content))
		return
	}

	ttl := time.Until(entry.ExpiresAt)
	if ttl <= 0 {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(entry.Content))
		return
	}

	maxAge := int(ttl.Seconds())
	if maxAge > 86400 {
		maxAge = 86400
	}
	w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d, must-revalidate", maxAge))

	etag := rawETag([]byte(entry.Content))
	w.Header().Set("ETag", etag)
	if httpheaders.ETagMatches(r.Header.Values("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(entry.Content))
}

func rawETag(b []byte) string {
	sum := sha256.Sum256(b)
	return fmt.Sprintf("%q", hex.EncodeToString(sum[:8]))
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

	entry, err := h.pasteSvc.Get(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		slog.ErrorContext(r.Context(), "ogimage: fetch paste", "id", id, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	h.ogCache.Serve(w, r, entry)
}
