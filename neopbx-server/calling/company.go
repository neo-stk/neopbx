package calling

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// CompanyLeaving runs in the transaction when, in multi-company mode, an
// extension's person leaves the extension's company (#766), before the
// extension is unassigned: what the extension holds of its company stays
// with it instead of going with the person (its voicemail box and the
// messages A's callers left there).
type CompanyLeaving func(ctx context.Context, tx *store.Tx, extensionID int64, now time.Time) error

var companyLeaving []CompanyLeaving

// RegisterCompanyLeaving adds a part's step for an extension whose person
// left its company. A package calls it from init.
func RegisterCompanyLeaving(fn CompanyLeaving) {
	companyLeaving = append(companyLeaving, fn)
}

// CompanyMove runs in the transaction when, in multi-company mode, an
// extension moves to a department of another company (department),
// whether it has a person or not, before it is moved (#766): what the
// extension holds of its old company stays there (its voicemail box and
// the messages in it).
type CompanyMove func(ctx context.Context, tx *store.Tx, extensionID, department int64, now time.Time) error

var companyMoving []CompanyMove

// RegisterCompanyMove adds a part's step for an extension moving to
// another company. A package calls it from init.
func RegisterCompanyMove(fn CompanyMove) {
	companyMoving = append(companyMoving, fn)
}

// AccountsLeaving runs at the end of ReleaseOutsideCompany for what a
// person held of a company they no longer belong to without an extension
// (the box of an extension they held there earlier). account is the person
// ReleaseOutsideCompany was asked about, 0 for everyone.
type AccountsLeaving func(ctx context.Context, tx *store.Tx, account int64) error

var accountsLeaving []AccountsLeaving

// RegisterAccountsLeaving adds a part's AccountsLeaving. A package calls
// it from init.
func RegisterAccountsLeaving(fn AccountsLeaving) {
	accountsLeaving = append(accountsLeaving, fn)
}

// Unassigned is an extension ReleaseOutsideCompany took from its person,
// with what that did to its devices.
type Unassigned struct {
	Extension Extension
	Effect    MoveEffect
}

// ReleaseOutsideCompany unassigns, in multi-company mode, every extension
// whose person no longer belongs to the extension's company
// (access.ExtensionInCompanySQL): after the person left the department,
// lost a system role or the mode went on (#766). The extension and its
// number stay in the department; an administrator there assigns it to
// someone else. Each is unassigned as UpdateExtension does it (the
// person's own devices go, the others get new SIP passwords). account
// limits it to one person's extensions, 0 is everyone's. With the mode off
// it does nothing.
func (s *Store) ReleaseOutsideCompany(ctx context.Context, tx *store.Tx, account int64) ([]Unassigned, error) {
	query := `SELECT e.id FROM extensions e WHERE e.account_id IS NOT NULL AND NOT ` +
		access.ExtensionInCompanySQL("e.id", "e.department_id")
	var args []any
	if account != 0 {
		query += ` AND e.account_id = ?`
		args = append(args, account)
	}
	ids, err := deviceIDs(ctx, tx, query+` ORDER BY e.id`, args...)
	if err != nil {
		return nil, err
	}
	var out []Unassigned
	for _, id := range ids {
		x, err := GetExtension(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		for _, fn := range companyLeaving {
			if err := fn(ctx, tx, id, s.now()); err != nil {
				return nil, err
			}
		}
		x.AccountID = nil
		effect, err := s.UpdateExtension(ctx, tx, x)
		if err != nil {
			return nil, err
		}
		x.AccountName = ""
		out = append(out, Unassigned{Extension: x, Effect: effect})
	}
	for _, fn := range accountsLeaving {
		if err := fn(ctx, tx, account); err != nil {
			return nil, err
		}
	}
	return out, nil
}
