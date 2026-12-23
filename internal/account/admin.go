package account

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/yaps-sh/yaps/internal/database/sqlc"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const (
	SigninBlocked = "sign_in"
	Suspended     = "suspended"

	AccountPageSize = 50
)

var (
	ErrInvalidName = errors.New("account: invalid username")
	ErrNameTaken   = errors.New("account: username taken")

	validName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

type Listed struct {
	Account
	Pastes     int64
	Reports    int64
	LastActive time.Time
}

// List reports whether there are more accounts after this page.
func (s *Service) List(ctx context.Context, search string, page int) ([]Listed, bool, error) {
	rows, err := s.db.ReadQueries.ListAccounts(ctx, sqlc.ListAccountsParams{
		Search:   normalizeUsername(search),
		PageSize: AccountPageSize + 1,
		Skip:     int64(max(page, 1)-1) * AccountPageSize,
	})
	if err != nil {
		return nil, false, err
	}

	out := make([]Listed, 0, len(rows))
	for _, row := range rows[:min(len(rows), AccountPageSize)] {
		a, err := fromRow(row.Account)
		if err != nil {
			return nil, false, err
		}

		active, err := time.Parse(time.RFC3339, row.LastActive)
		if err != nil {
			return nil, false, err
		}

		out = append(out, Listed{
			Account:    *a,
			Pastes:     row.Pastes,
			Reports:    row.Reports,
			LastActive: active,
		})
	}

	return out, len(rows) > AccountPageSize, nil
}

// Get also finds accounts that are blocked or waiting to be deleted.
func (s *Service) Get(ctx context.Context, id string) (*Account, error) {
	row, err := s.db.ReadQueries.GetAccount(ctx, id)
	if err != nil {
		return nil, err
	}

	return fromRow(row)
}

// Rename picks a random name when name is empty.
func (s *Service) Rename(ctx context.Context, actor string, a Account, name string) error {
	name = normalizeUsername(name)
	if name == "" {
		var err error
		if name, err = s.freeName(ctx); err != nil {
			return err
		}
	}

	if len(name) < 3 || len(name) > 40 || !validName.MatchString(name) {
		return ErrInvalidName
	}

	err := s.change(ctx, actor, "Renamed an account", name, "was "+a.Username, func(q *sqlc.Queries) error {
		err := q.RenameLinkCreator(ctx, sqlc.RenameLinkCreatorParams{
			AccountID: a.ID,
			Username:  name,
		})
		if err != nil {
			return err
		}

		return q.RenameAccount(ctx, sqlc.RenameAccountParams{
			ID:       a.ID,
			Username: name,
		})
	})

	var taken *sqlite.Error
	if errors.As(err, &taken) && taken.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE {
		return ErrNameTaken
	}

	return err
}

// Restrict lifts a restriction when it is empty.
func (s *Service) Restrict(ctx context.Context, actor string, a Account, restriction string) error {
	actions := map[string]string{
		"":            "Lifted the block on an account",
		SigninBlocked: "Blocked an account from signing in",
		Suspended:     "Suspended an account",
	}

	action, ok := actions[restriction]
	if !ok {
		return fmt.Errorf("account: unknown restriction %q", restriction)
	}

	return s.change(ctx, actor, action, a.Username, "", func(q *sqlc.Queries) error {
		err := q.SetRestriction(ctx, sqlc.SetRestrictionParams{
			ID:          a.ID,
			Restriction: restriction,
		})
		if err != nil || restriction == "" {
			return err
		}

		if err := keepOneAdmin(ctx, q, a.ID); err != nil {
			return err
		}

		// Links the account made could bring a bad admin back.
		if err := q.DeleteLinksBy(ctx, a.ID); err != nil {
			return err
		}

		return signOutEverywhere(ctx, q, a.ID)
	})
}

func (s *Service) SetAdmin(ctx context.Context, actor string, a Account, admin bool) error {
	action := "Removed an admin"
	if admin {
		action = "Made an account an admin"
	}

	return s.change(ctx, actor, action, a.Username, "", func(q *sqlc.Queries) error {
		err := q.SetAdmin(ctx, sqlc.SetAdminParams{
			ID:      a.ID,
			IsAdmin: flag(admin),
		})
		if err != nil || admin {
			return err
		}

		admins, err := q.CountActiveAdmins(ctx)
		if err != nil {
			return err
		}

		if admins == 0 {
			return ErrLastAdmin
		}

		return q.DeleteLinksBy(ctx, a.ID)
	})
}

func (s *Service) SignOutEverywhere(ctx context.Context, actor string, a Account) error {
	return s.change(ctx, actor, "Signed an account out everywhere", a.Username, "", func(q *sqlc.Queries) error {
		return signOutEverywhere(ctx, q, a.ID)
	})
}

// NewRecoveryLink replaces the one made before.
func (s *Service) NewRecoveryLink(ctx context.Context, actor string, a Account) (string, error) {
	var token string
	err := s.change(ctx, actor, "Created a recovery link", a.Username, "", func(q *sqlc.Queries) error {
		if err := q.DeleteRecoveryLinks(ctx, &a.ID); err != nil {
			return err
		}

		var err error
		token, err = createLink(ctx, q, LinkRecovery, a.ID, actor, linkLifetime)
		return err
	})

	return token, err
}

// AdminDelete works like ScheduleDeletion, but only an admin can undo it.
func (s *Service) AdminDelete(ctx context.Context, actor string, a Account) error {
	return s.change(ctx, actor, "Deleted an account", a.Username, "", func(q *sqlc.Queries) error {
		_, err := scheduleDeletion(ctx, q, a.ID, true)
		return err
	})
}

func (s *Service) AdminRestore(ctx context.Context, actor string, a Account) error {
	return s.change(ctx, actor, "Restored an account", a.Username, "", func(q *sqlc.Queries) error {
		return q.AdminRestoreAccount(ctx, a.ID)
	})
}

// change logs the action together with it, so neither happens alone.
func (s *Service) change(
	ctx context.Context, actor, action, subject, detail string, fn func(q *sqlc.Queries) error,
) error {
	return s.inTx(
		ctx, func(q *sqlc.Queries) error {
			if err := fn(q); err != nil {
				return err
			}

			return addLog(ctx, q, actor, action, subject, detail)
		},
	)
}

// keepOneAdmin runs after an account was blocked or deleted, and undoes that if
// nobody is left to run the instance.
func keepOneAdmin(ctx context.Context, q *sqlc.Queries, accountID string) error {
	row, err := q.GetAccount(ctx, accountID)
	if err != nil || row.IsAdmin == 0 {
		return err
	}

	admins, err := q.CountActiveAdmins(ctx)
	if err == nil && admins == 0 {
		return ErrLastAdmin
	}

	return err
}
