package paste

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/yaps-sh/yaps/internal/database/sqlc"
)

const (
	alice = "account-alice"
	bob   = "account-bob"
	carol = "account-carol"
)

// newPeople adds the accounts above, named alice, bob and carol.
func newPeople(t *testing.T, svc *Paste) {
	t.Helper()
	for _, id := range []string{alice, bob, carol} {
		err := svc.db.WriteQueries.CreateAccount(
			t.Context(), sqlc.CreateAccountParams{ID: id, Username: id[len("account-"):], CreatedAt: now()},
		)
		if err != nil {
			t.Fatal(err)
		}
	}
}

func makePaste(t *testing.T, svc *Paste, params CreateParams) *Entry {
	t.Helper()
	params.Content, params.IDLength = "content", 10
	params.ExpiresIn = time.Hour
	e, err := svc.Create(t.Context(), params)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestWhoCanOpen(t *testing.T) {
	svc := newTestService(t)
	newPeople(t, svc)
	for _, burn := range []bool{false, true} {
		for _, tt := range []struct {
			visibility, viewer string
			want               bool
		}{
			{Private, "", false}, {Private, alice, true}, {Private, bob, true}, {Private, carol, false},
			{Unlisted, "", true}, {Unlisted, carol, true},
			{Public, "", true}, {Public, carol, true},
		} {
			for name, open := range map[string]func(context.Context, string, string) (*Entry, error){
				"Get": svc.Get, "Consume": svc.Consume,
			} {
				e := makePaste(t, svc, CreateParams{AccountID: alice, Visibility: tt.visibility, BurnAfterRead: burn})
				if err := svc.Share(t.Context(), e.ID, alice, "bob"); err != nil {
					t.Fatal(err)
				}
				got, err := open(t.Context(), e.ID, tt.viewer)
				if (err == nil) != tt.want || (err != nil && !errors.Is(err, sql.ErrNoRows)) {
					t.Errorf("%s of a %s paste by %q: %v, want it to open = %v", name, tt.visibility, tt.viewer, err, tt.want)
				}
				if err == nil && got.Author != "alice" {
					t.Errorf("author = %q", got.Author)
				}
				// A refused reader must not burn it either.
				if _, err := svc.Get(t.Context(), e.ID, alice); !tt.want && err != nil {
					t.Errorf("%s by %q used up the paste: %v", name, tt.viewer, err)
				}
			}
		}
	}
}

func TestDeletedAccountHidesPastes(t *testing.T) {
	svc := newTestService(t)
	newPeople(t, svc)
	mine := makePaste(t, svc, CreateParams{AccountID: alice, Visibility: Public})
	if err := svc.Share(t.Context(), mine.ID, alice, "bob"); err != nil {
		t.Fatal(err)
	}
	due := now()
	err := svc.db.WriteQueries.ScheduleAccountDeletion(t.Context(), sqlc.ScheduleAccountDeletionParams{ID: alice, DeletionDueAt: &due})
	if err != nil {
		t.Fatal(err)
	}
	for _, viewer := range []string{"", alice, bob} {
		if _, err := svc.Get(t.Context(), mine.ID, viewer); !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("viewer %q: %v", viewer, err)
		}
	}
	if page, _ := svc.ListShared(t.Context(), bob, 1); len(page.Pastes) != 0 {
		t.Error("still listed as shared")
	}
}

func TestOnlyTheAuthorChanges(t *testing.T) {
	svc := newTestService(t)
	newPeople(t, svc)
	var deleted []string
	svc.SetDeleteHook(func(id string) { deleted = append(deleted, id) })
	mine := makePaste(t, svc, CreateParams{AccountID: alice, Visibility: Private})
	anonymous := makePaste(t, svc, CreateParams{})
	name := "main.go"

	for _, id := range []string{mine.ID, anonymous.ID} {
		for _, who := range []string{bob, ""} {
			for what, err := range map[string]error{
				"edit":       svc.Edit(t.Context(), id, who, &name, "Go"),
				"visibility": svc.SetVisibility(t.Context(), id, who, Public),
				"delete":     svc.Delete(t.Context(), id, who),
			} {
				if !errors.Is(err, sql.ErrNoRows) {
					t.Errorf("%s by %q: %v", what, who, err)
				}
			}
			if err := svc.Share(t.Context(), id, who, "carol"); !errors.Is(err, ErrNotShared) {
				t.Errorf("share by %q: %v", who, err)
			}
		}
	}
	if anonymous.OwnedBy("") {
		t.Error("someone without an account owns every anonymous paste")
	}

	if err := svc.Edit(t.Context(), mine.ID, alice, &name, "Go"); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Get(t.Context(), mine.ID, alice)
	if err != nil || *got.Filename != name || got.DetectedLanguage != "Go" || got.Content != "content" || got.Visibility != Private {
		t.Errorf("after editing: %+v, %v", got, err)
	}
	if err := svc.Delete(t.Context(), mine.ID, alice); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(deleted, []string{mine.ID}) {
		t.Errorf("preview images deleted for %v", deleted)
	}
}

func TestSharing(t *testing.T) {
	svc := newTestService(t)
	newPeople(t, svc)
	e := makePaste(t, svc, CreateParams{AccountID: alice, Visibility: Private})
	for _, who := range []string{"alice", "nobody", ""} {
		if err := svc.Share(t.Context(), e.ID, alice, who); !errors.Is(err, ErrNotShared) {
			t.Errorf("sharing with %q: %v", who, err)
		}
	}
	if err := svc.Share(t.Context(), e.ID, alice, "bob"); err != nil {
		t.Fatal(err)
	}
	if err := svc.Unshare(t.Context(), e.ID, carol, "bob"); err != nil {
		t.Fatal(err)
	}
	if people, _ := svc.People(t.Context(), e.ID); !slices.Equal(people, []string{"bob"}) {
		t.Errorf("people = %v", people)
	}
	if err := svc.Unshare(t.Context(), e.ID, alice, "bob"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(t.Context(), e.ID, bob); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("after removing bob: %v", err)
	}

	for i := range MaxPeople + 1 {
		name := "person-" + string(rune('a'+i/26)) + string(rune('a'+i%26))
		err := svc.db.WriteQueries.CreateAccount(t.Context(), sqlc.CreateAccountParams{ID: name, Username: name, CreatedAt: now()})
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.Share(t.Context(), e.ID, alice, name); (err == nil) != (i < MaxPeople) {
			t.Errorf("person %d: %v", i+1, err)
		}
	}
}

func TestLists(t *testing.T) {
	svc := newTestService(t)
	newPeople(t, svc)
	name := "Deploy_100%.sh"
	private := makePaste(t, svc, CreateParams{AccountID: alice, Visibility: Private, Filename: &name})
	public := makePaste(t, svc, CreateParams{AccountID: alice, Visibility: Public})
	burn := makePaste(t, svc, CreateParams{AccountID: alice, Visibility: Public, BurnAfterRead: true, Filename: &name})
	makePaste(t, svc, CreateParams{AccountID: bob, Visibility: Private})
	makePaste(t, svc, CreateParams{})
	svc.RecordView(public.ID)

	ids := func(page *Page, err error) []string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, s := range page.Pastes {
			out = append(out, s.ID)
		}
		slices.Sort(out)
		return out
	}
	sorted := func(ids ...string) []string { slices.Sort(ids); return ids }

	for _, tt := range []struct {
		filter Filter
		want   []string
	}{
		{Filter{}, sorted(private.ID, public.ID, burn.ID)},
		{Filter{Visibility: Private}, sorted(private.ID)},
		{Filter{Search: "deploy_100%"}, sorted(private.ID, burn.ID)},
		{Filter{Search: "DEPLOY", Visibility: Private}, sorted(private.ID)},
		{Filter{Search: public.ID}, sorted(public.ID)},
		{Filter{Search: "%"}, sorted(private.ID, burn.ID)},
		{Filter{Search: "nope"}, nil},
	} {
		if got := ids(svc.ListOwn(t.Context(), alice, tt.filter, 1)); !slices.Equal(got, tt.want) {
			t.Errorf("%+v: %v, want %v", tt.filter, got, tt.want)
		}
	}

	page, err := svc.ListPublic(t.Context(), alice, 1)
	if got := ids(page, err); !slices.Equal(got, []string{public.ID}) {
		t.Errorf("profile lists %v", got)
	} else if page.Pastes[0].ViewCount != 1 {
		t.Errorf("views = %d", page.Pastes[0].ViewCount)
	}

	if err := svc.Share(t.Context(), burn.ID, alice, "bob"); err != nil {
		t.Fatal(err)
	}
	shared, err := svc.ListShared(t.Context(), bob, 1)
	if err != nil || len(shared.Pastes) != 1 || shared.Pastes[0].Author != "alice" || shared.Pastes[0].Filename != "" {
		t.Errorf("shared = %+v, %v", shared, err)
	}

	for range PageSize {
		makePaste(t, svc, CreateParams{AccountID: carol})
	}
	if page, _ := svc.ListOwn(t.Context(), carol, Filter{}, 1); len(page.Pastes) != PageSize || page.More {
		t.Errorf("full page: %d pastes, more = %v", len(page.Pastes), page.More)
	}
	makePaste(t, svc, CreateParams{AccountID: carol})
	if page, _ := svc.ListOwn(t.Context(), carol, Filter{}, 1); len(page.Pastes) != PageSize || !page.More {
		t.Errorf("first page: %d pastes, more = %v", len(page.Pastes), page.More)
	}
	if page, _ := svc.ListOwn(t.Context(), carol, Filter{}, 2); len(page.Pastes) != 1 || page.More {
		t.Errorf("second page: %d pastes, more = %v", len(page.Pastes), page.More)
	}
}
