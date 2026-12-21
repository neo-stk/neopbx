package calling

import (
	"context"
	"fmt"
	"strings"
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
// the messages in it), and what ties it to the old company ends (#2543:
// the old company's recording rules for it, its forwards to the old
// company, the old company's favourites of it, its hot desk logins there).
// It answers what it took away, for the old company's audit entry.
type CompanyMove func(ctx context.Context, tx *store.Tx, extensionID, department int64, now time.Time) (CompanyLeft, error)

// CompanyLeft is what a CompanyMove took away: the records it was taken
// out of, and the devices whose phones are to fetch their files again.
type CompanyLeft struct {
	Left    []LeftMembership
	Devices []int64
}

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

// LeftMembership is a place of the old company an extension was taken out
// of when it moved to another company (#512): a ring or paging group, a
// queue, a shared voicemail box or a conference room.
type LeftMembership struct {
	// Kind is ring_group_member, paging_group_member,
	// paging_group_sender, queue_agent, queue_supervisor,
	// voicemail_box_member or conference_moderator, and from the parts'
	// CompanyMove steps recording_rule, status_forward,
	// forward_exception, favourite (ID the account's) or hotdesk_login
	// (ID the shared phone's device).
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
	// Details are what it takes to set the record up again, for the old
	// company's audit entry (#2536): a forward's conditions and target, a
	// recording rule's settings, who was logged in at a shared phone.
	// Nothing in them is of the new company.
	Details map[string]any `json:"details,omitempty"`
	// ServerWide marks a record of no department (a server-wide recording
	// rule): its entry goes to the log outside any department, which only
	// readers of the whole log see.
	ServerWide bool `json:"-"`
	// Device and DeviceDepartment are a hot desk login's shared phone and
	// its department after the move, for the pages that show it.
	Device, DeviceDepartment int64 `json:"-"`
}

// companyMemberships are the tables that make an extension part of a
// record of its department: the record's table and the column that names
// it. The tables are other parts', listed here so that one move covers
// them all.
var companyMemberships = []struct{ kind, table, column, parent string }{
	{"ring_group_member", "ring_group_members", "ring_group_id", "ring_groups"},
	{"paging_group_member", "paging_group_members", "paging_group_id", "paging_groups"},
	{"paging_group_sender", "paging_group_senders", "paging_group_id", "paging_groups"},
	{"queue_agent", "queue_agents", "queue_id", "queues"},
	{"queue_supervisor", "queue_supervisors", "queue_id", "queues"},
	{"voicemail_box_member", "voicemail_box_members", "box_id", "voicemail_boxes"},
	{"conference_moderator", "conference_moderators", "room_id", "conference_rooms"},
}

// leaveCompany takes an extension that moves, in multi-company mode, to
// the department of another company out of everything of the company it
// leaves (#512), as its voicemail box stays there (#766): its memberships
// in records of any department but department, and the blf and intercom
// keys that link it with extensions of another department, on its own
// devices and on theirs. Those keys become empty keys in their place, so
// the other keys keep their positions. It answers the memberships, the
// number of keys and the devices whose keys went empty.
func leaveCompany(ctx context.Context, tx *store.Tx, extension, department int64) ([]LeftMembership, int, []int64, error) {
	var left []LeftMembership
	for _, m := range companyMemberships {
		where := ` WHERE m.extension_id = ? AND p.department_id <> ?`
		rows, err := tx.Query(ctx, `SELECT p.id, p.name FROM `+m.table+` m JOIN `+m.parent+` p ON p.id = m.`+m.column+where+` ORDER BY p.id`,
			extension, department)
		if err != nil {
			return nil, 0, nil, fmt.Errorf("memberships in %s: %w", m.table, err)
		}
		var ids []any
		for rows.Next() {
			var id int64
			var name string
			if err := rows.Scan(&id, &name); err != nil {
				rows.Close()
				return nil, 0, nil, err
			}
			ids = append(ids, id)
			left = append(left, LeftMembership{Kind: m.kind, ID: idText(id), Name: name})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, 0, nil, err
		}
		if len(ids) == 0 {
			continue
		}
		in := `(` + strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",") + `)`
		if _, err := tx.Exec(ctx, `DELETE FROM `+m.table+` WHERE extension_id = ? AND `+m.column+` IN `+in, append([]any{extension}, ids...)...); err != nil {
			return nil, 0, nil, fmt.Errorf("leave %s: %w", m.table, err)
		}
	}
	// A key's device is in the department of the device's extension; the
	// moving extension's own devices count as in the new department
	const deviceDept = `(SELECT CASE WHEN d.extension_id = ? THEN ? ELSE x.department_id END
		FROM devices d JOIN extensions x ON x.id = d.extension_id WHERE d.id = device_keys.device_id)`
	const targetDept = `(SELECT CASE WHEN t.id = ? THEN ? ELSE t.department_id END FROM extensions t WHERE t.id = device_keys.extension_id)`
	across := `WHERE kind IN ('blf', 'intercom') AND extension_id IS NOT NULL
		AND (extension_id = ? OR device_id IN (SELECT id FROM devices WHERE extension_id = ?))
		AND ` + deviceDept + ` <> ` + targetDept
	args := []any{extension, extension, extension, department, extension, department}
	// The phones of these devices keep the keys until they fetch again
	devices, err := deviceIDs(ctx, tx, `SELECT DISTINCT device_id FROM device_keys `+across+` ORDER BY device_id`, args...)
	if err != nil {
		return nil, 0, nil, fmt.Errorf("keys across companies: %w", err)
	}
	res, err := tx.Exec(ctx, `UPDATE device_keys SET kind = 'none', label = '', extension_id = NULL, value = '' `+across, args...)
	if err != nil {
		return nil, 0, nil, fmt.Errorf("keys across companies: %w", err)
	}
	keys, err := res.RowsAffected()
	return left, int(keys), devices, err
}
