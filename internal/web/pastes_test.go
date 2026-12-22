package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/yaps-sh/yaps/internal/config"
)

// Every way to read a paste has to follow the same rule.
func TestWhoCanOpenAPaste(t *testing.T) {
	in := newInstance(t, nil)
	author, friend, stranger, visitor := in.browser(t), in.browser(t), in.browser(t), in.browser(t)
	author.signUp()
	friend.signUp()
	stranger.signUp()

	_, private := author.create(fields{"content": secret, "visibility": "private"})
	_, burn := author.create(fields{"content": secret, "visibility": "private", "burn_after_read": true})
	for _, id := range []string{private.ID, burn.ID} {
		wantRedirect(t, "share", author.post("/"+id+"/people", url.Values{"username": {" " + friend.username + " "}}), "/"+id+"#sharing")
	}

	for _, id := range []string{private.ID, burn.ID} {
		for _, path := range []string{"/" + id, "/" + id + ".go", "/" + id + "?view=raw", "/" + id + "/og.png"} {
			for name, b := range map[string]*browser{"stranger": stranger, "visitor": visitor} {
				w := b.get(path)
				if w.Code != http.StatusNotFound || contains(w, secret) || w.Header().Get("Cache-Control") != "no-store" {
					t.Errorf("%s got %s: status %d, %q", name, path, w.Code, w.Header().Get("Cache-Control"))
				}
			}
		}
		wantStatus(t, "burn as a stranger", stranger.post("/"+id, nil), http.StatusNotFound)
	}

	for name, b := range map[string]*browser{"author": author, "friend": friend} {
		if !contains(b.get("/"+private.ID), secret) {
			t.Errorf("the %s can't open the paste", name)
		}
		raw := b.get("/" + private.ID + "?view=raw")
		if raw.Body.String() != secret || raw.Header().Get("Cache-Control") != "private, no-store" || raw.Header().Get("ETag") != "" {
			t.Errorf("raw for the %s: %q %v", name, raw.Body, raw.Header())
		}
		wantStatus(t, "preview image", b.get("/"+private.ID+"/og.png"), http.StatusNotFound)
	}

	if !contains(author.get("/"+burn.ID), secret) {
		t.Error("the author should see their burn paste without burning it")
	}
	if contains(friend.get("/"+burn.ID), secret) {
		t.Error("a GET gave away a burn paste")
	}
	if !contains(friend.post("/"+burn.ID, nil), secret) {
		t.Error("the friend can't read the burn paste")
	}
	wantStatus(t, "burned", author.get("/"+burn.ID), http.StatusNotFound)

	wantRedirect(t, "unshare", author.post("/"+private.ID+"/people/remove", url.Values{"username": {friend.username}}), "/"+private.ID+"#sharing")
	wantStatus(t, "friend after unsharing", friend.get("/"+private.ID), http.StatusNotFound)
}

func TestOnlyTheAuthorCanChangeAPaste(t *testing.T) {
	in := newInstance(t, nil)
	author, friend := in.browser(t), in.browser(t)
	author.signUp()
	friend.signUp()
	_, entry := author.create(fields{"content": "package main", "visibility": "private"})
	author.post("/"+entry.ID+"/people", url.Values{"username": {friend.username}})
	_, anonymous := in.browser(t).create(fields{"content": "anonymous"})

	changes := map[string]url.Values{
		"details":    {"filename": {"main.go"}, "language": {"golang"}},
		"visibility": {"visibility": {"public"}},
		"delete":     nil,
	}
	for action, form := range changes {
		wantStatus(t, action+" as a friend", friend.post("/"+entry.ID+"/"+action, form), http.StatusNotFound)
		wantStatus(t, action+" on an anonymous paste", friend.post("/"+anonymous.ID+"/"+action, form), http.StatusNotFound)
		wantStatus(t, action+" while signed out", in.browser(t).post("/"+entry.ID+"/"+action, form), http.StatusSeeOther)
	}
	wantRedirect(t, "share as a friend", friend.post("/"+entry.ID+"/people", url.Values{"username": {friend.username}}), "/"+entry.ID+"?notshared#sharing")
	if page := friend.get("/" + entry.ID); contains(page, "Edit details") || contains(page, "shared with") {
		t.Error("a friend sees what only the author should")
	}

	wantRedirect(t, "details", author.post("/"+entry.ID+"/details", changes["details"]), "/"+entry.ID)
	page := author.get("/" + entry.ID)
	if !contains(page, "<h1>main.go</h1>") || !contains(page, "<p>Go</p>") || !contains(page, "package") {
		t.Errorf("the change isn't on the page:\n%s", page.Body)
	}
	for _, bad := range []url.Values{{"filename": {"a\nb"}}, {"filename": {strings.Repeat("a", 256)}}, {"language": {"nope"}}} {
		wantStatus(t, "bad details", author.post("/"+entry.ID+"/details", bad), http.StatusBadRequest)
	}
	wantStatus(t, "bad visibility", author.post("/"+entry.ID+"/visibility", url.Values{"visibility": {"secret"}}), http.StatusBadRequest)
	if !contains(author.get("/"+entry.ID+"?notshared"), "Couldn't add them") {
		t.Error("the page doesn't say that sharing failed")
	}

	wantRedirect(t, "delete", author.post("/"+entry.ID+"/delete", nil), "/pastes")
	wantStatus(t, "deleted", author.get("/"+entry.ID), http.StatusNotFound)
}

func TestListsAndProfile(t *testing.T) {
	in := newInstance(t, nil)
	author, friend, visitor := in.browser(t), in.browser(t), in.browser(t)
	author.signUp()
	friend.signUp()
	for _, visibility := range []string{"public", "unlisted", "private"} {
		_, entry := author.create(fields{"content": "x", "filename": visibility + ".txt", "visibility": visibility})
		if visibility == "private" {
			author.post("/"+entry.ID+"/people", url.Values{"username": {friend.username}})
		}
	}
	author.create(fields{"content": "x", "filename": "burn.txt", "visibility": "public", "burn_after_read": true})

	tests := []struct {
		who       *browser
		path      string
		want, not []string
	}{
		{author, "/pastes", []string{"public.txt", "unlisted.txt", "private.txt", "burn.txt", "Private, shared with 1"}, nil},
		{author, "/pastes?q=unlis", []string{"unlisted.txt"}, []string{"public.txt", "private.txt"}},
		{author, "/pastes?type=private", []string{"private.txt"}, []string{"public.txt", "unlisted.txt"}},
		{author, "/pastes?q=zzz", []string{"No pastes match"}, []string{"public.txt"}},
		{friend, "/pastes", []string{"Nothing here yet"}, []string{"public.txt"}},
		{friend, "/pastes/shared", []string{"private.txt", author.username}, []string{"public.txt", "unlisted.txt"}},
		{visitor, "/u/" + author.username, []string{"public.txt"}, []string{"unlisted.txt", "private.txt", "burn.txt"}},
		{author, "/u/" + author.username, []string{"public.txt"}, []string{"unlisted.txt", "private.txt"}},
	}
	for _, tt := range tests {
		w := tt.who.get(tt.path)
		wantStatus(t, tt.path, w, http.StatusOK)
		for _, text := range tt.want {
			if !contains(w, text) {
				t.Errorf("%s doesn't show %q", tt.path, text)
			}
		}
		for _, text := range tt.not {
			if contains(w, text) {
				t.Errorf("%s shows %q", tt.path, text)
			}
		}
	}
	wantStatus(t, "unknown profile", visitor.get("/u/nobody-here"), http.StatusNotFound)
}

func TestLimitsWithAndWithoutAccount(t *testing.T) {
	in := newInstance(t, func(cfg *config.Config) {
		cfg.Paste.Defaults.Anonymous.MaxSize = 10
		cfg.Paste.Defaults.Authenticated.MaxSize = 20
	})
	member, visitor := in.browser(t), in.browser(t)
	member.signUp()
	body := fields{"content": strings.Repeat("a", 15)}
	w, _ := visitor.create(body)
	wantStatus(t, "without an account", w, http.StatusRequestEntityTooLarge)
	w, entry := member.create(body)
	wantStatus(t, "with an account", w, http.StatusCreated)
	if entry.Visibility != "unlisted" {
		t.Errorf("visibility is %q by default, want unlisted", entry.Visibility)
	}
	if !contains(visitor.get("/"+entry.ID), member.username) {
		t.Error("the paste doesn't show its author")
	}
	for _, visibility := range []string{"private", "public"} {
		w, _ = visitor.create(fields{"content": "x", "visibility": visibility})
		wantStatus(t, visibility+" without an account", w, http.StatusUnauthorized)
	}
	w, _ = member.create(fields{"content": "x", "visibility": "secret"})
	wantStatus(t, "unknown visibility", w, http.StatusBadRequest)
}
