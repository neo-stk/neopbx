package presence

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
)

// Number is an extra dialable number of an extension on GET /api/presence:
// an assigned DID ("did"), a forwarding mobile number ("mobile") when the
// caller may read that extension's forwarding, or a number from a
// phonebook entry the caller may read ("work", "mobile", "home", "fax",
// "other").
type Number struct {
	Kind   string `json:"kind"`
	Number string `json:"number"`
}

// fillNumbers populates Entry.Numbers for each entry in page with only
// what g may already read elsewhere:
//   - DIDs pointing directly at the extension whose department is in seen;
//   - the extension's forwarding mobile_number only for the caller's own
//     extension or when g holds status.edit, extension.view or
//     extension.edit in the extension's department;
//   - phonebook numbers matching the extension's name (or its linked
//     account's name/email when g may read that account) from the caller's
//     personal phonebook and the company phonebooks g reaches via
//     phonebook.view (and published departments outside multi-company mode).
func (s *Service) fillNumbers(ctx context.Context, g *access.Grants, w *World, seen Seen, page []Entry) error {
	for i := range page {
		page[i].Numbers = []Number{}
	}
	if len(page) == 0 || (g != nil && g.Restricted) {
		return nil
	}

	indexByExt := make(map[int64]int, len(page))
	extTextArgs := make([]any, 0, len(page))
	forwardingArgs := make([]any, 0, len(page))
	accountArgs := make([]any, 0, len(page))
	extByAccount := map[int64]int{}
	seenNumbers := make([]map[string]bool, len(page))
	addNumber := func(idx int, kind, number string) {
		number = strings.TrimSpace(number)
		if number == "" || number == page[idx].Number {
			return
		}
		if seenNumbers[idx][number] {
			return
		}
		seenNumbers[idx][number] = true
		page[idx].Numbers = append(page[idx].Numbers, Number{Kind: kind, Number: number})
	}

	for i, e := range page {
		indexByExt[e.ExtensionID] = i
		seenNumbers[i] = map[string]bool{}
		extTextArgs = append(extTextArgs, strconv.FormatInt(e.ExtensionID, 10))
		x := w.Extensions[e.ExtensionID]
		if x.AccountID != nil && mayReadAccountDetails(g, x) {
			accountArgs = append(accountArgs, *x.AccountID)
			extByAccount[*x.AccountID] = i
		}
		if mayReadForwarding(g, x) {
			forwardingArgs = append(forwardingArgs, e.ExtensionID)
		}
	}

	// 1. Direct DIDs assigned to these extensions, scoped to departments in seen.
	didRows, err := s.o.DB.Query(ctx,
		`SELECT destination_id, number, department_id FROM dids WHERE destination_kind = 'extension' AND destination_id IN (`+
			placeholders(len(extTextArgs))+`) ORDER BY number`, extTextArgs...)
	if err != nil {
		return err
	}
	for didRows.Next() {
		var destID, num string
		var deptID int64
		if err := didRows.Scan(&destID, &num, &deptID); err != nil {
			didRows.Close()
			return err
		}
		if !seen.Contains(deptID) {
			continue
		}
		if extID, err := strconv.ParseInt(destID, 10, 64); err == nil {
			if idx, ok := indexByExt[extID]; ok {
				addNumber(idx, "did", num)
			}
		}
	}
	didRows.Close()
	if err := didRows.Err(); err != nil {
		return err
	}

	// 2. Forwarding mobile_number (own extension or forwarding readers only).
	if len(forwardingArgs) > 0 {
		fwRows, err := s.o.DB.Query(ctx,
			`SELECT extension_id, mobile_number FROM extension_status WHERE extension_id IN (`+
				placeholders(len(forwardingArgs))+`) AND mobile_number <> ''`, forwardingArgs...)
		if err != nil {
			return err
		}
		for fwRows.Next() {
			var extID int64
			var mobile string
			if err := fwRows.Scan(&extID, &mobile); err != nil {
				fwRows.Close()
				return err
			}
			if idx, ok := indexByExt[extID]; ok {
				addNumber(idx, "mobile", mobile)
			}
		}
		fwRows.Close()
		if err := fwRows.Err(); err != nil {
			return err
		}
	}

	// 3. Phonebook numbers the caller may already see via GET /api/phonebook.
	if g == nil || g.Restricted || g.AccountID == 0 {
		return nil
	}
	byName := map[string][]int{}
	byEmail := map[string][]int{}
	addKey := func(m map[string][]int, key string, idx int) {
		key = strings.ToLower(strings.TrimSpace(key))
		if key == "" {
			return
		}
		if !slices.Contains(m[key], idx) {
			m[key] = append(m[key], idx)
		}
	}
	for i, e := range page {
		addKey(byName, e.Name, i)
	}
	if len(accountArgs) > 0 {
		accRows, err := s.o.DB.Query(ctx,
			`SELECT id, first_name, last_name, email FROM accounts WHERE id IN (`+placeholders(len(accountArgs))+`)`, accountArgs...)
		if err != nil {
			return err
		}
		for accRows.Next() {
			var id int64
			var first, last, email string
			if err := accRows.Scan(&id, &first, &last, &email); err != nil {
				accRows.Close()
				return err
			}
			if idx, ok := extByAccount[id]; ok {
				addKey(byName, strings.TrimSpace(first+" "+last), idx)
				addKey(byEmail, email, idx)
			}
		}
		accRows.Close()
		if err := accRows.Err(); err != nil {
			return err
		}
	}
	if len(byName) == 0 && len(byEmail) == 0 {
		return nil
	}

	comp := phonebookCompanyScope(g, w)
	cond, compArgs := comp.SQL("p.department_id")
	where := `(p.scope = 'personal' AND p.account_id = ?) OR (p.scope = 'company' AND ` + cond + `)`
	args := append([]any{g.AccountID}, compArgs...)
	pbRows, err := s.o.DB.Query(ctx,
		`SELECT p.first_name, p.last_name, p.email, n.kind, n.number
		FROM phonebook_entries p
		JOIN phonebook_numbers n ON n.entry_id = p.id
		WHERE `+where+`
		ORDER BY CASE WHEN p.scope = 'company' THEN 0 ELSE 1 END, p.id,
			CASE n.kind WHEN 'work' THEN 0 WHEN 'mobile' THEN 1 WHEN 'home' THEN 2 WHEN 'fax' THEN 3 ELSE 4 END`,
		args...)
	if err != nil {
		return err
	}
	defer pbRows.Close()
	for pbRows.Next() {
		var first, last, email, kind, num string
		if err := pbRows.Scan(&first, &last, &email, &kind, &num); err != nil {
			return err
		}
		var matched []int
		if k := strings.ToLower(strings.TrimSpace(first + " " + last)); k != "" {
			matched = append(matched, byName[k]...)
		}
		if k := strings.ToLower(strings.TrimSpace(email)); k != "" {
			for _, idx := range byEmail[k] {
				if !slices.Contains(matched, idx) {
					matched = append(matched, idx)
				}
			}
		}
		for _, idx := range matched {
			addNumber(idx, kind, num)
		}
	}
	return pbRows.Err()
}

func mayReadForwarding(g *access.Grants, x Ext) bool {
	if g == nil || g.Restricted {
		return false
	}
	if x.AccountID != nil && *x.AccountID == g.AccountID {
		return true
	}
	return g.HasIn("status.edit", x.DepartmentID) || g.HasIn("forwarding.edit", x.DepartmentID) ||
		g.HasIn("extension.view", x.DepartmentID) ||
		g.HasIn("extension.edit", x.DepartmentID)
}

func mayReadAccountDetails(g *access.Grants, x Ext) bool {
	if g == nil || g.Restricted || x.AccountID == nil {
		return false
	}
	if *x.AccountID == g.AccountID {
		return true
	}
	return g.HasIn("account.view", x.DepartmentID) || g.HasIn("account.edit", x.DepartmentID)
}

func phonebookCompanyScope(g *access.Grants, w *World) access.Scope {
	s := g.Scope("phonebook.view")
	if s.All || s.None() || w.MultiCompany {
		return s
	}
	have := map[int64]bool{}
	for _, id := range s.IDs {
		have[id] = true
	}
	for _, id := range w.Published {
		if !have[id] {
			have[id] = true
			s.IDs = append(s.IDs, id)
		}
	}
	slices.Sort(s.IDs)
	return s
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}
