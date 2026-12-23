package dbstore

import (
	"context"
	"fmt"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/phonebook"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
	prov "github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// Contacts implements provisioning.Phonebooks (#2664): the extensions and
// the phonebook entries a phone may show.
//
//   - A phone of one person has what their account sees: the colleagues, the
//     company phonebooks and their personal phonebook.
//   - A phone people take turns at has the same for whoever is logged in,
//     without the personal phonebook, because a phone keeps what it loaded;
//     nobody logged in is nothing.
//   - A phone whose extension has no account, and a DECT base with several
//     handsets, whose people all see it, have the extensions and the company
//     phonebook of the extension's own department.
func (s *Store) Contacts(ctx context.Context, ph prov.Phone) ([]prov.Contact, error) {
	b, err := s.book(ctx, ph)
	if err != nil || b.extension == 0 {
		return nil, err
	}

	cond, args := `x.department_id = ?`, []any{b.department}
	entries := func(limit int) ([]phonebook.Entry, error) {
		return phonebook.OfDepartment(ctx, s.db, b.department, limit)
	}
	if b.account != 0 {
		g, err := access.Load(ctx, s.db, b.account)
		if err != nil {
			return nil, err
		}
		seen, err := presence.DirectoryOf(ctx, s.db, g)
		if err != nil {
			return nil, err
		}
		v, err := phonebook.ViewerOf(ctx, s.db, b.account, g)
		if err != nil {
			return nil, err
		}
		cond, args = seen.SQL("x.department_id")
		scope := ""
		if b.shared {
			scope = phonebook.ScopeCompany
		}
		entries = func(limit int) ([]phonebook.Entry, error) {
			list, _, err := phonebook.List(ctx, s.db, v, phonebook.Filter{Scope: scope}, limit, 0)
			return list, err
		}
	}
	out, err := s.colleagues(ctx, cond, args, b.extension)
	if err != nil || len(out) >= prov.MaxContacts {
		return out, err
	}
	list, err := entries(prov.MaxContacts - len(out))
	if err != nil {
		return nil, err
	}
	plan, err := calling.Plan(ctx, s.db)
	if err != nil {
		return nil, err
	}
	for _, e := range list {
		c := prov.Contact{Name: e.Name()}
		if e.Company != c.Name {
			c.Company = e.Company
		}
		for _, n := range e.Numbers {
			// Nobody calls a fax machine from a desk phone
			if n.Kind != "fax" {
				c.Numbers = append(c.Numbers, prov.ContactNumber{Kind: n.Kind, Number: plan.Display(n.Number)})
			}
		}
		if len(c.Numbers) > 0 {
			out = append(out, c)
		}
	}
	return out, nil
}

// colleagues lists the extensions that are on under cond, by name, without
// the phone's own. One hidden in the phonebook is in nobody's list, as in
// the web caller's directory (presence.Service.List).
func (s *Store) colleagues(ctx context.Context, cond string, args []any, own int64) ([]prov.Contact, error) {
	rows, err := s.db.Query(ctx, `SELECT x.name, x.number FROM extensions x WHERE x.enabled = 1 AND x.hide_in_phonebook = 0 AND x.id <> ? AND (`+cond+`)
		ORDER BY lower(x.name), x.number LIMIT ?`, append(append([]any{own}, args...), prov.MaxContacts)...)
	if err != nil {
		return nil, fmt.Errorf("the phonebook's extensions: %w", err)
	}
	defer rows.Close()
	var out []prov.Contact
	for rows.Next() {
		var name, number string
		if err := rows.Scan(&name, &number); err != nil {
			return nil, err
		}
		if name == "" {
			name = number
		}
		out = append(out, prov.Contact{Name: name, Numbers: []prov.ContactNumber{{Number: number}}})
	}
	return out, rows.Err()
}

// book is whose list a phone shows. No extension: nobody's, the phone may
// show nothing. No account: that of the department.
type book struct {
	extension, account, department int64
	shared                         bool
}

func (s *Store) book(ctx context.Context, ph prov.Phone) (book, error) {
	n, ok := parseID(ph.DeviceID)
	if !ok {
		return book{}, prov.ErrNotFound
	}
	d, err := calling.GetDevice(ctx, s.db, n)
	if err != nil {
		return book{}, err
	}
	shared, person, err := s.sharedPhone(ctx, n)
	if err != nil {
		return book{}, err
	}
	b := book{extension: d.ExtensionID, shared: shared != nil}
	if b.shared {
		if person == 0 {
			return book{}, nil
		}
		b.extension = person
	}
	var enabled int
	var status string
	if err := s.db.QueryRow(ctx, `SELECT e.department_id, e.enabled, COALESCE(a.id, 0), COALESCE(a.status, '')
		FROM extensions e LEFT JOIN accounts a ON a.id = e.account_id WHERE e.id = ?`, b.extension).
		Scan(&b.department, &enabled, &b.account, &status); err != nil {
		return book{}, fmt.Errorf("phonebook of extension %d: %w", b.extension, err)
	}
	if enabled != 1 || b.account != 0 && status != access.StatusActive {
		return book{}, nil
	}
	if len(ph.Devices()) != 1 {
		b.account = 0
	}
	return b, nil
}

// PhonebookOf implements provisioning.Phonebooks: the extension, the
// account and the department the list is made for.
func (s *Store) PhonebookOf(ctx context.Context, ph prov.Phone) (string, error) {
	b, err := s.book(ctx, ph)
	if err != nil || b.extension == 0 {
		return "", err
	}
	return fmt.Sprintf("%d-%d-%d", b.extension, b.account, b.department), nil
}

var _ prov.Phonebooks = (*Store)(nil)
