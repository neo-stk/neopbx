package access

import (
	"context"
	"fmt"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The company rule (#766). In multi-company mode every department is a
// company, and a link across companies grants nothing while the mode is
// on: a member of one company does not read, hear of or get mail about
// another company's boxes, chats, queues or reports, whatever rows link
// them. The rows stay; with the mode off they count again.
//
// An account belongs to the company of its department (it has one
// membership while the mode is on); an account with a system role belongs
// to every company, one with neither to none. An extension belongs to the
// company of its department, and only while its person, if it has one,
// belongs there too.
//
// Every area asks the functions of this file. They read the mode and the
// memberships each time and keep nothing, so a move between departments
// counts from the moment it is saved.

// companyModeOff is the condition that multi-company mode is off.
const companyModeOff = `NOT EXISTS (SELECT 1 FROM server_config WHERE key = '` + MultiCompanyKey + `' AND value = '1')`

// AccountInCompanySQL is the SQL condition that the account in the column
// (or placeholder) account belongs to the company of the department in
// department. It always holds with the mode off. Each argument appears
// once, account first, so either may be a placeholder.
func AccountInCompanySQL(account, department string) string {
	return `(` + companyModeOff + ` OR EXISTS (SELECT 1 FROM accounts co_a
		LEFT JOIN memberships co_m ON co_m.account_id = co_a.id
		WHERE co_a.id = ` + account + ` AND (co_a.system_role <> '' OR co_m.department_id = ` + department + `)))`
}

// SameCompanySQL is the SQL condition that the accounts in a and b share a
// company: one of them has a system role, or both are members of one
// department. It always holds with the mode off. Each argument appears
// once, a first.
func SameCompanySQL(a, b string) string {
	return `(` + companyModeOff + ` OR EXISTS (SELECT 1 FROM accounts co_a CROSS JOIN accounts co_b
		LEFT JOIN memberships co_ma ON co_ma.account_id = co_a.id
		LEFT JOIN memberships co_mb ON co_mb.account_id = co_b.id
		WHERE co_a.id = ` + a + ` AND co_b.id = ` + b + `
		AND (co_a.system_role <> '' OR co_b.system_role <> '' OR co_ma.department_id = co_mb.department_id)))`
}

// ExtensionInCompanySQL is the SQL condition that the extension in
// extension belongs to the company of the department in department: it
// is in that department, and its person, if it has one, belongs to the
// company too. It always holds with the mode off. Each argument appears
// once, extension first.
func ExtensionInCompanySQL(extension, department string) string {
	return `(` + companyModeOff + ` OR EXISTS (SELECT 1 FROM extensions co_x
		LEFT JOIN accounts co_xa ON co_xa.id = co_x.account_id
		LEFT JOIN memberships co_xm ON co_xm.account_id = co_xa.id
		WHERE co_x.id = ` + extension + ` AND co_x.department_id = ` + department + `
		AND (co_x.account_id IS NULL OR co_xa.system_role <> '' OR co_xm.department_id = co_x.department_id)))`
}

// AccountInCompany reports whether the account belongs to the company of
// the department (AccountInCompanySQL).
func AccountInCompany(ctx context.Context, q store.Querier, account, department int64) (bool, error) {
	return holds(ctx, q, AccountInCompanySQL("?", "?"), account, department)
}

// OneCompany reports whether every two of the accounts share a company
// (SameCompanySQL): the ones without a system role are all members of one
// department. It always holds with the mode off.
func OneCompany(ctx context.Context, q store.Querier, accounts []int64) (bool, error) {
	multi, err := MultiCompany(ctx, q)
	accounts = slices.Compact(slices.Sorted(slices.Values(accounts)))
	if err != nil || !multi || len(accounts) < 2 {
		return true, err
	}
	in, args := store.In(accounts)
	// Per department, how many of the accounts without a system role are
	// members; and how many accounts without a system role there are.
	var people int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM accounts WHERE system_role = '' AND id IN `+in, args...).Scan(&people); err != nil {
		return false, fmt.Errorf("company rule: %w", err)
	}
	if people < 2 {
		return true, nil
	}
	var shared int
	err = q.QueryRow(ctx, `SELECT COUNT(*) FROM (SELECT m.department_id FROM memberships m JOIN accounts a ON a.id = m.account_id
		WHERE a.system_role = '' AND a.id IN `+in+` GROUP BY m.department_id HAVING COUNT(*) = ?) d`, append(args, people)...).Scan(&shared)
	if err != nil {
		return false, fmt.Errorf("company rule: %w", err)
	}
	return shared > 0, nil
}

func holds(ctx context.Context, q store.Querier, cond string, args ...any) (bool, error) {
	var n int
	if err := q.QueryRow(ctx, `SELECT CASE WHEN `+cond+` THEN 1 ELSE 0 END`, args...).Scan(&n); err != nil {
		return false, fmt.Errorf("company rule: %w", err)
	}
	return n == 1, nil
}
