package web

import (
	"net/http"
	"net/url"
	"regexp"
	"testing"

	"github.com/yaps-sh/yaps/internal/config"
	"github.com/yaps-sh/yaps/internal/moderation"
)

func (in *instance) admin(t *testing.T) *browser {
	t.Helper()
	token, err := in.accountSvc.NewAdminLink(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}

	b := in.browser(t)
	b.signUp()
	wantRedirect(t, "use the admin link", b.post("/link/"+token, nil), "/admin")
	return b
}

func (in *instance) accountID(t *testing.T, username string) string {
	t.Helper()
	a, err := in.accountSvc.ByUsername(t.Context(), username)
	if err != nil {
		t.Fatal(err)
	}

	return a.ID
}

func TestOnlyAdminsReachTheDashboard(t *testing.T) {
	in := newInstance(t)
	admin, user, visitor := in.admin(t), in.browser(t), in.browser(t)
	user.signUp()
	_, private := user.create(fields{"content": secret, "visibility": "private"})
	id := in.accountID(t, user.username)

	pages := []string{
		"/admin", "/admin/reports", "/admin/pastes", "/admin/pastes/" + private.ID, "/admin/accounts",
		"/admin/accounts/" + id, "/admin/accounts/" + id + "/recovery-link", "/admin/blocks", "/admin/log", "/admin/requests",
	}
	for _, path := range pages {
		wantStatus(t, "admin "+path, admin.get(path), http.StatusOK)
		wantStatus(t, "user "+path, user.get(path), http.StatusNotFound)
		wantStatus(t, "visitor "+path, visitor.get(path), http.StatusSeeOther)
	}

	for _, path := range []string{"/admin/pastes", "/admin/invites", "/admin/accounts/" + id + "/make-admin", "/admin/accounts/" + id + "/suspend"} {
		wantStatus(t, "user posts "+path, user.post(path, nil), http.StatusNotFound)
	}

	if !contains(admin.get("/admin/pastes/"+private.ID), secret) {
		t.Error("the admin can't read a private paste")
	}

	wantStatus(t, "remove the last admin", admin.post("/admin/accounts/"+in.accountID(t, admin.username)+"/remove-admin", nil), http.StatusBadRequest)

	if _, err := in.db.Writer().Exec("UPDATE session SET confirmed_at = '2026-01-01T00:00:00Z'"); err != nil {
		t.Fatal(err)
	}

	wantRedirect(t, "a day later", admin.get("/admin/pastes"), "/confirm?next=%2Fadmin%2Fpastes")
}

func TestLinksWorkOnce(t *testing.T) {
	in := newInstance(t)
	admin := in.admin(t)
	in.cfg.Accounts.Signups = config.SignupsInvite

	if token, err := in.accountSvc.NewAdminLink(t.Context(), false); err != nil || token != "" {
		t.Fatalf("a second admin link: %q, %v", token, err)
	}

	link := func(w string) string {
		path := regexp.MustCompile(`/link/[A-Za-z0-9_-]+`).FindString(w)
		if path == "" {
			t.Fatalf("no link on the page:\n%s", w)
		}

		return path
	}

	invite := link(admin.post("/admin/invites", nil).Body.String())
	guest, late := in.browser(t), in.browser(t)
	wantStatus(t, "sign up without an invite", guest.post("/signup/options", nil), http.StatusForbidden)
	wantStatus(t, "sign up", guest.passkey(guest.device.Create, invite+"/options", invite, nil), http.StatusOK)
	wantStatus(t, "use the invite again", late.post(invite+"/options", nil), http.StatusForbidden)
	wantStatus(t, "open the used invite", late.get(invite), http.StatusNotFound)
	wantStatus(t, "the guest isn't an admin", guest.get("/admin"), http.StatusNotFound)

	id := in.accountID(t, admin.username)
	recovery := link(admin.post("/admin/accounts/"+id+"/recovery-link", nil).Body.String())
	wantRedirect(t, "recover", late.post(recovery, nil), "/settings/passkeys/new")
	wantStatus(t, "recover again", in.browser(t).post(recovery, nil), http.StatusNotFound)
}

func TestReportsHideAndRestore(t *testing.T) {
	in := newInstance(t)
	admin, author, visitor := in.admin(t), in.browser(t), in.browser(t)
	author.signUp()
	_, p := author.create(fields{"content": secret, "visibility": "public"})
	path, change := "/"+p.ID, func(form url.Values) {
		t.Helper()
		form.Set("id", p.ID)
		wantRedirect(t, "change the paste", admin.post("/admin/pastes", form), "/admin/pastes")
	}

	wantStatus(t, "report spam", visitor.post(path+"/report", url.Values{"reason": {"spam"}}), http.StatusOK)
	wantStatus(t, "still up", visitor.get(path), http.StatusOK)

	wantStatus(t, "report child safety", visitor.post(path+"/report", url.Values{"reason": {moderation.ChildSafety}}), http.StatusOK)
	for name, b := range map[string]*browser{"visitor": visitor, "author": author} {
		for _, view := range []string{path, path + "?view=raw"} {
			w := b.get(view)
			if w.Code != http.StatusNotFound || contains(w, secret) {
				t.Errorf("%s got %s: status %d", name, view, w.Code)
			}
		}

		wantMissingImage(t, b, p.ID)
	}

	change(url.Values{"action": {"show"}})
	wantStatus(t, "restored", visitor.get(path), http.StatusOK)
	wantStatus(t, "report it again", in.browser(t).post(path+"/report", url.Values{"reason": {moderation.ChildSafety}}), http.StatusOK)
	wantStatus(t, "an admin checked it, so it stays up", visitor.get(path), http.StatusOK)

	change(url.Values{"action": {"hide"}, "hide_reason": {"malware"}})
	wantStatus(t, "hidden for visitors", visitor.get(path), http.StatusNotFound)
	w := author.get(path)
	if w.Code != http.StatusForbidden || contains(w, secret) {
		t.Errorf("the author of a hidden paste got %d", w.Code)
	}

	other := url.Values{"id": {p.ID}, "action": {"hide"}, "hide_reason": {moderation.Other}}
	wantStatus(t, "hide without saying why", admin.post("/admin/pastes", other), http.StatusBadRequest)
	other.Set("note", "Please remove the phone number")
	change(other)
	if !contains(author.get(path), "Please remove the phone number") {
		t.Error("the author can't see why the paste is hidden")
	}

	change(url.Values{"action": {"delete"}, "reason": {"malware"}, "block": {"on"}})
	wantStatus(t, "deleted", author.get(path), http.StatusNotFound)
	if w, _ := visitor.create(fields{"content": secret}); w.Code != http.StatusForbidden {
		t.Errorf("posting blocked text again: status %d", w.Code)
	}
}

func TestRestrictedAccounts(t *testing.T) {
	in := newInstance(t)
	admin, user, visitor := in.admin(t), in.browser(t), in.browser(t)
	user.signUp()
	_, p := user.create(fields{"content": secret, "visibility": "public"})
	account := "/admin/accounts/" + in.accountID(t, user.username)

	for action, status := range map[string]int{"block": http.StatusOK, "suspend": http.StatusNotFound} {
		wantRedirect(t, action, admin.post(account+"/"+action, nil), account)
		wantStatus(t, action+": the paste", visitor.get("/"+p.ID), status)
		wantStatus(t, action+": signing in", user.passkey(user.device.Use, "/login/options", "/login", nil), http.StatusForbidden)
		if w := user.get("/settings"); w.Code != http.StatusSeeOther {
			t.Errorf("%s: an old session still works", action)
		}

		wantRedirect(t, "undo "+action, admin.post(account+"/unblock", nil), account)
		wantStatus(t, "undo "+action, visitor.get("/"+p.ID), http.StatusOK)
	}
}

func TestDataFilesLeaveOutChildSafety(t *testing.T) {
	in := newInstance(t)
	admin, user, visitor := in.admin(t), in.browser(t), in.browser(t)
	user.signUp()
	_, p := user.create(fields{"content": secret, "visibility": "public"})
	wantStatus(t, "ask for a copy", user.post("/settings/data", url.Values{"kind": {"copy"}}), http.StatusSeeOther)
	wantStatus(t, "prepare", admin.post("/admin/requests/1/prepare", nil), http.StatusSeeOther)
	wantStatus(t, "send", admin.post("/admin/requests/1/ready", nil), http.StatusSeeOther)
	wantStatus(t, "download", user.get("/settings/data/1/file"), http.StatusOK)
	wantStatus(t, "someone else's file", admin.get("/settings/data/1/file"), http.StatusNotFound)

	wantStatus(t, "report", visitor.post("/"+p.ID+"/report", url.Values{"reason": {moderation.ChildSafety}}), http.StatusOK)
	wantStatus(t, "download the old file", user.get("/settings/data/1/file"), http.StatusNotFound)
	wantStatus(t, "send the old file", admin.post("/admin/requests/1/ready", nil), http.StatusNotFound)
	wantStatus(t, "prepare a new one", admin.post("/admin/requests/1/prepare", nil), http.StatusSeeOther)
}

func TestFormerAdminsLoseTheirLinks(t *testing.T) {
	in := newInstance(t)
	admin, other, guest := in.admin(t), in.browser(t), in.browser(t)
	other.signUp()
	id, otherID := in.accountID(t, admin.username), in.accountID(t, other.username)
	wantStatus(t, "make an admin", admin.post("/admin/accounts/"+otherID+"/make-admin", nil), http.StatusSeeOther)

	body := other.post("/admin/accounts/"+id+"/recovery-link", nil).Body.String()
	link := regexp.MustCompile(`/link/[A-Za-z0-9_-]+`).FindString(body)
	wantStatus(t, "the link works", guest.get(link), http.StatusOK)
	wantStatus(t, "remove the admin", admin.post("/admin/accounts/"+otherID+"/remove-admin", nil), http.StatusSeeOther)
	wantStatus(t, "take over the other admin", guest.post(link, nil), http.StatusNotFound)
}

func TestAuthorsCantDeleteWhatIsHeldForChildSafety(t *testing.T) {
	in := newInstance(t)
	admin, author := in.admin(t), in.browser(t)
	author.signUp()
	_, p := author.create(fields{"content": secret})
	wantStatus(t, "hide", admin.post("/admin/pastes", url.Values{"id": {p.ID}, "action": {"hide"}, "hide_reason": {moderation.ChildSafety}}), http.StatusSeeOther)
	wantStatus(t, "delete", author.post("/"+p.ID+"/delete", nil), http.StatusNotFound)
	wantStatus(t, "still there for admins", admin.get("/admin/pastes/"+p.ID), http.StatusOK)
}
