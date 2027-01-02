package overview

import (
	"context"
	"strconv"

	"github.com/neo-stk/neopbx/neopbx-server/console/access"
	"github.com/neo-stk/neopbx/neopbx-server/console/identity"
	"github.com/neo-stk/neopbx/neopbx-server/console/routes/people"
)

// The rows about sign-in, for those who may change accounts (account.edit),
// counted in their departments, each leading to People filtered to those
// accounts (people.FlagFilter). A provider links a local account by its
// address only when the address is confirmed and on no other local account
// (docs/identity.md, rule 2):
//
//   - AttentionEmailsUnconfirmed while a provider that is on has Link
//     accounts by e-mail address on and local accounts have an address
//     nobody confirmed, which links nobody (addresses from before
//     migration 0050 are such);
//   - AttentionEmailsDuplicate while local accounts share a confirmed
//     address, which links neither;
//   - AttentionDirectoryDisabled while directory accounts are disabled
//     because the directory check found their entry gone;
//   - AttentionDirectoryUnchecked while the check could not check the
//     entries of active directory accounts for longer than the directory's
//     unchecked_alert_hours (a search the directory refused, a directory
//     that cannot be reached, an answer that proved nothing).
//
// And for those who see the sign-in settings (integration.view):
// AttentionDirectoryCheckHeld while the last check held back because the
// directory said of too many entries at once that they are gone.

// accountAttention gives the rows about accounts in the scope.
func (h *homeHandlers) accountAttention(ctx context.Context, scope access.Scope) ([]AttentionItem, error) {
	var out []AttentionItem
	var linking int
	if err := h.d.Store.QueryRow(ctx, `SELECT COUNT(*) FROM oidc_providers WHERE enabled = 1 AND link_by_email = 1`).Scan(&linking); err != nil {
		return nil, err
	}
	dir, err := identity.LoadDirectory(ctx, h.d.Store)
	if err != nil {
		return nil, err
	}
	for _, f := range []struct {
		flag, kind string
		on         bool
	}{
		{people.FlagEmailUnconfirmed, AttentionEmailsUnconfirmed, linking > 0},
		{people.FlagEmailDuplicate, AttentionEmailsDuplicate, true},
		{people.FlagDirectoryEntryGone, AttentionDirectoryDisabled, true},
		{people.FlagDirectoryUnchecked, AttentionDirectoryUnchecked, dir.Enabled},
	} {
		if !f.on {
			continue
		}
		cond, args, _ := people.FlagFilter(f.flag, scope)
		query := `SELECT COUNT(*) FROM accounts a WHERE ` + cond
		if !scope.All {
			sc, a := scope.SQL("m.department_id")
			query += ` AND a.id IN (SELECT m.account_id FROM memberships m WHERE ` + sc + `)`
			args = append(args, a...)
		}
		var n int
		if err := h.d.Store.QueryRow(ctx, query, args...).Scan(&n); err != nil {
			return nil, err
		}
		if n > 0 {
			details := map[string]string{}
			if f.kind == AttentionDirectoryUnchecked {
				details["hours"] = strconv.Itoa(dir.UncheckedAlertHours)
			}
			out = append(out, AttentionItem{Kind: f.kind, Severity: SeverityWarning, Count: n,
				Href: "/admin/people?flag=" + f.flag, Details: details})
		}
	}
	return out, nil
}

// directoryCheckAttention is the row of a check that held back.
func (h *homeHandlers) directoryCheckAttention(ctx context.Context) (*AttentionItem, error) {
	set, err := identity.LoadDirectory(ctx, h.d.Store)
	if err != nil || !set.Enabled {
		return nil, err
	}
	st, ok, err := identity.ReadCheckState(ctx, h.d.Store)
	if err != nil || !ok || !st.Held {
		return nil, err
	}
	return &AttentionItem{Kind: AttentionDirectoryCheckHeld, Severity: SeverityWarning, Count: st.Gone,
		Href: "/admin/settings/security#ldap-enabled", Details: map[string]string{"accounts": strconv.Itoa(st.Accounts)}}, nil
}
