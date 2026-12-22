package routeutil

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sort"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/pictures"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
)

// ReadPicture reads an uploaded profile picture (the image as the body)
// and makes the stored picture of it. A refusal is answered:
// 413 avatar_too_large, 400 avatar_type (not JPEG, PNG, WebP or GIF),
// avatar_broken or avatar_size.
func ReadPicture(w http.ResponseWriter, r *http.Request) (pictures.Picture, bool) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, pictures.MaxUploadBytes))
	var limit *http.MaxBytesError
	if errors.As(err, &limit) {
		err = pictures.ErrTooLarge
	}
	var p pictures.Picture
	if err == nil {
		p, err = pictures.Make(data, pictures.MaxUploadBytes)
	}
	if err == nil {
		return p, true
	}
	reason := pictures.ErrBroken.Error()
	for _, e := range []error{pictures.ErrTooLarge, pictures.ErrType, pictures.ErrSize} {
		if errors.Is(err, e) {
			reason = e.Error()
		}
	}
	status := http.StatusBadRequest
	if reason == pictures.ErrTooLarge.Error() {
		status = http.StatusRequestEntityTooLarge
	}
	kit.FailCode(w, r, status, kit.T(r, "api_errors.avatar_"+reason, kit.Vars{"max_mib": pictures.MaxUploadBytes >> 20}), "avatar_"+reason)
	return pictures.Picture{}, false
}

// Seen is whose pictures an account may see: the people whose name it
// sees in a directory.
type Seen struct {
	// All is set when the account sees every account (account.view
	// everywhere).
	All bool
	// Accounts are the accounts it sees otherwise.
	Accounts map[int64]bool
	// Numbers are the numbers of the extensions it sees, by account: its
	// presence directory.
	Numbers map[int64][]string
}

// Has reports whether the account is seen.
func (s Seen) Has(id int64) bool { return s.All || s.Accounts[id] }

// SeenBy is whose pictures an account with these grants may see, by the
// rule of a person's name: itself; the people of its directory (the
// members of its own departments, of those presence.view reaches, and
// outside multi-company mode of the published ones, as the team chat
// reaches them); the people of its presence directory (also the shared
// departments' extensions); and the members of the departments where it
// has account.view.
func SeenBy(ctx context.Context, q store.Querier, p *presence.Service, g *access.Grants) (Seen, error) {
	s := Seen{Accounts: map[int64]bool{}, Numbers: map[int64][]string{}}
	if g == nil {
		return s, nil
	}
	s.Accounts[g.AccountID] = true
	if p != nil {
		w, err := p.World(ctx)
		if err != nil {
			return s, err
		}
		dirs := w.DirectoryOf(g)
		for _, x := range w.Extensions {
			if x.AccountID != nil && dirs.Contains(x.DepartmentID) {
				s.Accounts[*x.AccountID] = true
				s.Numbers[*x.AccountID] = append(s.Numbers[*x.AccountID], x.Number)
			}
		}
		for _, n := range s.Numbers {
			sort.Strings(n)
		}
	}
	scope := g.Scope("account.view")
	if scope.All {
		s.All = true
		return s, nil
	}
	multi, err := access.MultiCompany(ctx, q)
	if err != nil {
		return s, err
	}
	published, err := access.PublishedDepartments(ctx, q)
	if err != nil {
		return s, err
	}
	for _, sc := range []access.Scope{g.Directory(published, multi), scope} {
		if err := s.members(ctx, q, sc); err != nil {
			return s, err
		}
	}
	return s, nil
}

// members adds the members of the scope's departments.
func (s Seen) members(ctx context.Context, q store.Querier, scope access.Scope) error {
	if scope.All {
		return s.membersWhere(ctx, q, "1=1", nil)
	}
	if scope.None() {
		return nil
	}
	cond, args := scope.SQL("department_id")
	return s.membersWhere(ctx, q, cond, args)
}

func (s Seen) membersWhere(ctx context.Context, q store.Querier, cond string, args []any) error {
	rows, err := q.Query(ctx, `SELECT DISTINCT account_id FROM memberships WHERE `+cond, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		s.Accounts[id] = true
	}
	return rows.Err()
}
