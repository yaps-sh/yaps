package web

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/yaps-sh/yaps/internal/account"
	"github.com/yaps-sh/yaps/internal/config"
	"github.com/yaps-sh/yaps/internal/moderation"
	"github.com/yaps-sh/yaps/internal/web/templates"
)

const (
	// adminConfirmedFor is how long the dashboard stays open before it asks for
	// the passkey again.
	adminConfirmedFor = 12 * time.Hour

	maxReply = 1000
	maxNote  = 300
)

func (h *Handler) adminRoutes(r chi.Router) {
	r.Use(noStore, noIndex, middleware.RequestSize(maxFormSize), parseForm, signedIn, h.admin)

	r.Get("/", h.Overview)
	r.Get("/reports", h.Reports)
	r.Get("/pastes", h.AdminPastes)
	r.Post("/pastes", h.ChangePastes)
	r.Get("/pastes/{id}", h.AdminPaste)
	r.Post("/pastes/{id}/evidence", h.KeepEvidence)
	r.Post("/pastes/{id}/rename", h.RenamePaste)
	r.Post("/pastes/{id}/reports", h.CloseReports)

	r.Get("/accounts", h.Accounts)
	r.Post("/invites", h.NewInvite)
	r.Post("/invites/{invite:[0-9]+}/revoke", h.RevokeInvite)
	r.Get("/blocks", h.Blocks)
	r.Post("/blocks/remove", h.Unblock)
	r.Post("/bans", h.Ban)
	r.Post("/bans/remove", h.Unban)
	r.Get("/log", h.Log)

	r.Route(
		"/accounts/{account}", func(r chi.Router) {
			r.Use(h.withAccount)

			r.Get("/", h.AdminAccount)
			r.Post("/rename", h.RenameAccount)
			r.Post("/delete", h.AdminDeleteAccount)
			r.Post("/{action:restore|sign-out|block|suspend|unblock|remove-admin}", h.ChangeAccount)
			r.With(confirmed).Get("/{action:recovery-link|make-admin}", h.AccountQuestion)
			r.With(confirmed).Post("/recovery-link", h.NewRecoveryLink)
			r.With(confirmed).Post("/make-admin", h.MakeAdmin)
		},
	)

	r.Get("/requests", h.Requests)
	r.Route(
		"/requests/{request:[0-9]+}", func(r chi.Router) {
			r.Use(h.withRequest)

			r.Get("/", h.Request)
			r.Post("/prepare", h.PrepareData)
			r.With(confirmed).Get("/file", h.CheckData)
			r.Post("/ready", h.SendData)
			r.Post("/close", h.CloseRequest)
		},
	)
}

// admin looks like a missing page to everyone else who is signed in.
func (h *Handler) admin(next http.Handler) http.Handler {
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			session := sessionOf(r)
			if !session.Account.Admin {
				h.NotFound(w, r)
				return
			}

			if !session.ConfirmedWithin(adminConfirmedFor) {
				redirectToAsk(w, r, "/confirm")
				return
			}

			counts, err := h.moderationSvc.Counts(r.Context())
			if err != nil {
				h.fail(w, r, "count reports", err)
				return
			}

			next.ServeHTTP(w, r.WithContext(templates.WithCounts(r.Context(), counts)))
		},
	)
}

func actor(r *http.Request) string {
	return sessionOf(r).Account.Username
}

// done answers a change with a redirect, or with what went wrong.
func (h *Handler) done(w http.ResponseWriter, r *http.Request, next string, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		h.NotFound(w, r)
	case errors.Is(err, moderation.ErrInvalidReason), errors.Is(err, moderation.ErrInvalidVisitor):
		http.Error(w, "invalid form", http.StatusBadRequest)
	case err != nil:
		h.fail(w, r, "make an admin change", err)
	default:
		http.Redirect(w, r, next, http.StatusSeeOther)
	}
}

func (h *Handler) Overview(w http.ResponseWriter, r *http.Request) {
	counts, err := h.moderationSvc.Overview(r.Context())
	if err != nil {
		h.fail(w, r, "load overview", err)
		return
	}

	limit := h.cfg.HTTP.RateLimits.Create
	data := templates.OverviewData{
		Overview:    counts,
		Version:     h.buildInfo.Version,
		StartedAt:   h.startedAt,
		Signups:     map[string]string{"off": "Off", "invite": "With an invite", "open": "Open"}[h.cfg.Accounts.Signups],
		CreateLimit: "Off",
		ImageBytes:  h.ogCache.Size(),
	}

	if limit.MaxRequests > 0 {
		data.CreateLimit = strconv.Itoa(limit.MaxRequests) + " per " + strings.TrimSuffix(strings.TrimSuffix(time.Duration(limit.Window).String(), "0s"), "0m")
	}

	if h.latestVersion != h.buildInfo.Version {
		data.Latest = h.latestVersion
	}

	// Recent changes are in a file of their own until SQLite merges them.
	for _, suffix := range []string{"", "-wal"} {
		if info, err := os.Stat(h.cfg.Database.Path + suffix); err == nil {
			data.DatabaseBytes += info.Size()
		}
	}

	writeTempl(w, r, templates.Overview(data), "overview")
}

func (h *Handler) Reports(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("status") == "completed" {
		h.completedReports(w, r)
		return
	}

	pastes, more, err := h.moderationSvc.Reported(r.Context(), pageNumber(r))
	if err != nil {
		h.fail(w, r, "list reports", err)
		return
	}

	writeTempl(w, r, templates.Reports(pastes, pageNumber(r), more), "reports")
}

func (h *Handler) completedReports(w http.ResponseWriter, r *http.Request) {
	completed, more, err := h.moderationSvc.Completed(r.Context(), pageNumber(r))
	if err != nil {
		h.fail(w, r, "list completed reports", err)
		return
	}

	writeTempl(w, r, templates.CompletedReports(completed, pageNumber(r), more), "completed reports")
}

func (h *Handler) AdminPastes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := moderation.Filter{
		Search:     strings.TrimSpace(q.Get("q")),
		Visibility: q.Get("type"),
		Author:     q.Get("author"),
		Status:     q.Get("status"),
		Sort:       q.Get("sort"),
	}

	pastes, more, err := h.moderationSvc.Pastes(r.Context(), filter, pageNumber(r))
	if err != nil {
		h.fail(w, r, "list all pastes", err)
		return
	}

	data := templates.PastesData{
		Pastes: pastes,
		Filter: filter,
		Page:   pageNumber(r),
		More:   more,
	}

	if id := q.Get("open"); id != "" {
		p, err := h.moderationSvc.Paste(r.Context(), id)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			h.fail(w, r, "load paste", err)
			return
		}

		if err == nil {
			if !h.mayOpen(w, r, p) {
				return
			}

			data.Open = p
			data.Highlighted, err = highlight(p.Entry.DetectedLanguage, "", p.Entry.Content)
			if err != nil {
				h.fail(w, r, "highlight paste", err)
				return
			}
		}
	}

	writeTempl(w, r, templates.AdminPastes(data), "all pastes")
}

func (h *Handler) ChangePastes(w http.ResponseWriter, r *http.Request) {
	ids := r.PostForm["id"]
	next := localPath(r.PostForm.Get("next"), "/admin/pastes")
	var err error
	switch r.PostForm.Get("action") {
	case "hide":
		note, ok := shortText(r.PostForm.Get("note"), maxNote)
		if !ok {
			err = moderation.ErrInvalidReason
			break
		}

		err = h.moderationSvc.Hide(r.Context(), actor(r), ids, r.PostForm.Get("hide_reason"), note)
	case "show":
		err = h.moderationSvc.Show(r.Context(), actor(r), ids)
	case "delete":
		err = h.moderationSvc.Delete(r.Context(), actor(r), ids, r.PostForm.Get("reason"), r.PostForm.Has("block"))
	default:
		err = moderation.ErrInvalidReason
	}

	h.done(w, r, next, err)
}

// mayOpen answers the request itself when it returns false.
func (h *Handler) mayOpen(w http.ResponseWriter, r *http.Request, p *moderation.Paste) bool {
	if p.Locked() && !sessionOf(r).Confirmed() {
		redirectToAsk(w, r, "/confirm")
		return false
	}

	if err := h.moderationSvc.LogOpened(r.Context(), actor(r), p); err != nil {
		h.fail(w, r, "log an opened paste", err)
		return false
	}

	return true
}

func (h *Handler) AdminPaste(w http.ResponseWriter, r *http.Request) {
	p, err := h.moderationSvc.Paste(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, sql.ErrNoRows) {
		h.NotFound(w, r)
		return
	}

	if err != nil {
		h.fail(w, r, "load paste", err)
		return
	}

	if !h.mayOpen(w, r, p) {
		return
	}

	if r.URL.Query().Get("view") == "raw" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(p.Entry.Content))
		return
	}

	highlighted, err := highlight(p.Entry.DetectedLanguage, "", p.Entry.Content)
	if err != nil {
		h.fail(w, r, "highlight paste", err)
		return
	}

	writeTempl(w, r, templates.AdminPaste(p, highlighted), "admin paste")
}

func (h *Handler) KeepEvidence(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	h.done(w, r, localPath(r.PostForm.Get("next"), "/admin/reports"), h.moderationSvc.KeepEvidence(r.Context(), actor(r), id))
}

func (h *Handler) RenamePaste(w http.ResponseWriter, r *http.Request) {
	filename, ok := h.filename(r)
	if !ok {
		http.Error(w, "invalid filename", http.StatusBadRequest)
		return
	}

	id := chi.URLParam(r, "id")
	err := h.moderationSvc.Rename(r.Context(), actor(r), id, filename)
	if err == nil {
		h.dropImages(r, id)
	}

	h.done(w, r, localPath(r.PostForm.Get("next"), "/admin/pastes/"+id), err)
}

func (h *Handler) CloseReports(w http.ResponseWriter, r *http.Request) {
	action := r.PostForm.Get("action")
	if action != "resolve" && action != "dismiss" {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}

	var reports []int64
	for _, value := range r.PostForm["report"] {
		report, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}

		reports = append(reports, report)
	}

	id := chi.URLParam(r, "id")
	done, err := h.moderationSvc.CloseReports(r.Context(), actor(r), id, reports, action == "resolve")
	next := "/admin/pastes/" + id
	if done {
		next = "/admin/reports"
	}

	h.done(w, r, localPath(r.PostForm.Get("next"), next), err)
}

func (h *Handler) Accounts(w http.ResponseWriter, r *http.Request) {
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	accounts, more, err := h.accountSvc.List(r.Context(), search, pageNumber(r))
	if err != nil {
		h.fail(w, r, "list accounts", err)
		return
	}

	invites, err := h.accountSvc.Invites(r.Context())
	if err != nil {
		h.fail(w, r, "list invites", err)
		return
	}

	writeTempl(w, r, templates.Accounts(accounts, invites, search, pageNumber(r), more), "accounts")
}

func (h *Handler) NewInvite(w http.ResponseWriter, r *http.Request) {
	if h.cfg.Accounts.Signups == config.SignupsOff {
		http.Error(w, "sign-ups are off", http.StatusForbidden)
		return
	}

	token, err := h.accountSvc.NewInvite(r.Context(), actor(r))
	if err != nil {
		h.fail(w, r, "create invite", err)
		return
	}

	writeTempl(
		w, r, templates.NewLink(
			"Your invite", "Send this link to one person. It works once, for 7 days, and it's only shown now.",
			h.linkURL(token), "/admin/accounts",
		), "invite",
	)
}

func (h *Handler) linkURL(token string) string {
	return h.cfg.HTTP.BaseURL + "/link/" + token
}

func (h *Handler) RevokeInvite(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "invite"), 10, 64)
	if err == nil {
		err = h.accountSvc.RevokeInvite(r.Context(), actor(r), id)
	}

	h.done(w, r, "/admin/accounts", err)
}

type accountKey struct{}

// withAccount loads the account in the URL.
func (h *Handler) withAccount(next http.Handler) http.Handler {
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			a, err := h.accountSvc.Get(r.Context(), chi.URLParam(r, "account"))
			if errors.Is(err, sql.ErrNoRows) {
				h.NotFound(w, r)
				return
			}

			if err != nil {
				h.fail(w, r, "load account", err)
				return
			}

			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), accountKey{}, a)))
		},
	)
}

func accountOf(r *http.Request) *account.Account {
	return r.Context().Value(accountKey{}).(*account.Account)
}

func (h *Handler) AdminAccount(w http.ResponseWriter, r *http.Request) {
	a := accountOf(r)
	h.accountPage(w, r, a, http.StatusOK, "")
}

func (h *Handler) accountPage(w http.ResponseWriter, r *http.Request, a *account.Account, status int, message string) {
	ctx := r.Context()
	passkeys, err := h.accountSvc.Passkeys(ctx, a.ID)
	if err != nil {
		h.fail(w, r, "list passkeys", err)
		return
	}

	sessions, err := h.accountSvc.Sessions(ctx, *a)
	if err != nil {
		h.fail(w, r, "list sessions", err)
		return
	}

	data := templates.AccountData{
		Account:  a,
		Self:     a.ID == viewerID(r),
		Passkeys: len(passkeys),
		Sessions: len(sessions),
		Message:  message,
	}

	if data.CodesLeft, err = h.accountSvc.RecoveryCodesLeft(ctx, a.ID); err != nil {
		h.fail(w, r, "count recovery codes", err)
		return
	}

	if data.Pastes, err = h.moderationSvc.PastesOf(ctx, a.ID); err != nil {
		h.fail(w, r, "list an account's pastes", err)
		return
	}

	if data.About, err = h.moderationSvc.ReportsAbout(ctx, a.ID); err != nil {
		h.fail(w, r, "list reports about an account", err)
		return
	}

	if data.By, err = h.moderationSvc.ReportsBy(ctx, a.ID); err != nil {
		h.fail(w, r, "list reports by an account", err)
		return
	}

	writeTemplStatus(w, r, status, templates.AdminAccount(data), "account")
}

// accountChanged explains what an admin can do about it on the account's page.
func (h *Handler) accountChanged(w http.ResponseWriter, r *http.Request, a *account.Account, err error) {
	message := ""
	switch {
	case errors.Is(err, account.ErrLastAdmin):
		message = "This is the last admin. Make someone else an admin first."
	case errors.Is(err, account.ErrNameTaken):
		message = "Someone already has that name."
	case errors.Is(err, account.ErrInvalidName):
		message = "Names are 3 to 40 letters and numbers, with single dashes between them."
	default:
		h.done(w, r, "/admin/accounts/"+a.ID, err)
		return
	}

	h.accountPage(w, r, a, http.StatusBadRequest, message)
}

func (h *Handler) RenameAccount(w http.ResponseWriter, r *http.Request) {
	a := accountOf(r)
	h.accountChanged(w, r, a, h.accountSvc.Rename(r.Context(), actor(r), *a, r.PostForm.Get("username")))
}

func (h *Handler) AdminDeleteAccount(w http.ResponseWriter, r *http.Request) {
	a := accountOf(r)

	if !strings.EqualFold(strings.TrimSpace(r.PostForm.Get("username")), a.Username) {
		h.accountPage(w, r, a, http.StatusBadRequest, "That isn't the username, so nothing was deleted.")
		return
	}

	h.accountChanged(w, r, a, h.accountSvc.AdminDelete(r.Context(), actor(r), *a))
}

func (h *Handler) ChangeAccount(w http.ResponseWriter, r *http.Request) {
	a := accountOf(r)

	ctx, svc := r.Context(), h.accountSvc
	var err error
	switch chi.URLParam(r, "action") {
	case "restore":
		err = svc.AdminRestore(ctx, actor(r), *a)
	case "sign-out":
		err = svc.SignOutEverywhere(ctx, actor(r), *a)
	case "block":
		err = svc.Restrict(ctx, actor(r), *a, account.SigninBlocked)
	case "suspend":
		err = svc.Restrict(ctx, actor(r), *a, account.Suspended)
	case "unblock":
		err = svc.Restrict(ctx, actor(r), *a, "")
	case "remove-admin":
		err = svc.SetAdmin(ctx, actor(r), *a, false)
	}

	h.accountChanged(w, r, a, err)
}

func (h *Handler) AccountQuestion(w http.ResponseWriter, r *http.Request) {
	a := accountOf(r)

	back := "/admin/accounts/" + a.ID
	page := templates.AdminQuestion(
		"Create a recovery link?",
		"It lets "+a.Username+" add a new passkey. It works once and lasts an hour. Only send it to someone you're sure owns the account.",
		"Create link", back,
	)

	if chi.URLParam(r, "action") == "make-admin" {
		page = templates.AdminQuestion(
			"Make "+a.Username+" an admin?", "They'll be able to see and manage every paste and account.", "Make admin", back,
		)
	}

	writeTempl(w, r, page, "account question")
}

func (h *Handler) NewRecoveryLink(w http.ResponseWriter, r *http.Request) {
	a := accountOf(r)

	token, err := h.accountSvc.NewRecoveryLink(r.Context(), actor(r), *a)
	if err != nil {
		h.fail(w, r, "create recovery link", err)
		return
	}

	writeTempl(
		w, r, templates.NewLink(
			"Recovery link for "+a.Username, "It works once, for an hour, and it's only shown now.",
			h.linkURL(token), "/admin/accounts/"+a.ID,
		), "recovery link",
	)
}

func (h *Handler) MakeAdmin(w http.ResponseWriter, r *http.Request) {
	a := accountOf(r)
	h.accountChanged(w, r, a, h.accountSvc.SetAdmin(r.Context(), actor(r), *a, true))
}

func (h *Handler) Blocks(w http.ResponseWriter, r *http.Request) {
	content, err := h.moderationSvc.BlockedContent(r.Context())
	if err != nil {
		h.fail(w, r, "list blocked content", err)
		return
	}

	bans, err := h.moderationSvc.Bans(r.Context())
	if err != nil {
		h.fail(w, r, "list bans", err)
		return
	}

	writeTempl(w, r, templates.Blocks(content, bans), "blocks")
}

func (h *Handler) Unblock(w http.ResponseWriter, r *http.Request) {
	h.done(w, r, "/admin/blocks", h.moderationSvc.Unblock(r.Context(), actor(r), r.PostForm.Get("hash")))
}

func (h *Handler) Ban(w http.ResponseWriter, r *http.Request) {
	days, err := strconv.Atoi(r.PostForm.Get("days"))
	if err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}

	err = h.moderationSvc.Ban(r.Context(), actor(r), r.PostForm.Get("visitor"), r.PostForm.Get("reason"), days)
	h.done(w, r, "/admin/blocks", err)
}

func (h *Handler) Unban(w http.ResponseWriter, r *http.Request) {
	h.done(w, r, "/admin/blocks", h.moderationSvc.Unban(r.Context(), actor(r), r.PostForm.Get("visitor")))
}

func (h *Handler) Log(w http.ResponseWriter, r *http.Request) {
	entries, more, err := h.moderationSvc.Log(r.Context(), pageNumber(r))
	if err != nil {
		h.fail(w, r, "list admin log", err)
		return
	}

	writeTempl(w, r, templates.Log(entries, pageNumber(r), more), "admin log")
}

func (h *Handler) Requests(w http.ResponseWriter, r *http.Request) {
	requests, err := h.moderationSvc.Requests(r.Context())
	if err != nil {
		h.fail(w, r, "list data requests", err)
		return
	}

	writeTempl(w, r, templates.Requests(requests), "data requests")
}

type requestKey struct{}

// withRequest loads the data request in the URL.
func (h *Handler) withRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			id, err := strconv.ParseInt(chi.URLParam(r, "request"), 10, 64)
			if err != nil {
				h.NotFound(w, r)
				return
			}

			req, err := h.moderationSvc.Request(r.Context(), id)
			if errors.Is(err, sql.ErrNoRows) {
				h.NotFound(w, r)
				return
			}

			if err != nil {
				h.fail(w, r, "load data request", err)
				return
			}

			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestKey{}, req)))
		},
	)
}

func requestOf(r *http.Request) *moderation.DataRequest {
	return r.Context().Value(requestKey{}).(*moderation.DataRequest)
}

func (h *Handler) Request(w http.ResponseWriter, r *http.Request) {
	req := requestOf(r)
	writeTempl(w, r, templates.Request(req), "data request")
}

func (h *Handler) PrepareData(w http.ResponseWriter, r *http.Request) {
	req := requestOf(r)
	err := h.moderationSvc.PrepareFile(r.Context(), actor(r), req)
	if errors.Is(err, moderation.ErrPastesChanged) {
		// The second try sees the change.
		err = h.moderationSvc.PrepareFile(r.Context(), actor(r), req)
	}

	h.requestChanged(w, r, err)
}

func (h *Handler) CheckData(w http.ResponseWriter, r *http.Request) {
	req := requestOf(r)

	file, err := h.moderationSvc.File(r.Context(), actor(r), req)
	h.writeDataFile(w, r, req.Username, file, err)
}

func (h *Handler) SendData(w http.ResponseWriter, r *http.Request) {
	req := requestOf(r)
	h.requestChanged(w, r, h.moderationSvc.CloseRequest(r.Context(), actor(r), req, moderation.RequestReady, ""))
}

func (h *Handler) CloseRequest(w http.ResponseWriter, r *http.Request) {
	reply, ok := shortText(r.PostForm.Get("reply"), maxReply)
	if !ok || reply == "" {
		http.Error(w, "invalid reply", http.StatusBadRequest)
		return
	}

	req := requestOf(r)
	h.requestChanged(w, r, h.moderationSvc.CloseRequest(r.Context(), actor(r), req, moderation.RequestClosed, reply))
}

func (h *Handler) requestChanged(w http.ResponseWriter, r *http.Request, err error) {
	h.done(w, r, "/admin/requests/"+chi.URLParam(r, "request"), err)
}
