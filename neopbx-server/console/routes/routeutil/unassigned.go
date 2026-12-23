package routeutil

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// UnassignedExtension names an extension a change took from its person, in
// the answer of that change.
type UnassignedExtension struct {
	ID     string `json:"id"`
	Number string `json:"number"`
}

// AuditUnassigned writes what an extension that lost its person let go:
// the devices removed, the SIP passwords renewed and the change itself,
// with the reason ("account_deleted", "left_company").
func AuditUnassigned(ctx context.Context, tx *store.Tx, actor auditlog.Actor, x calling.Extension, effect calling.MoveEffect, reason string) error {
	ext := IDText(x.ID)
	for _, d := range effect.Removed {
		if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "device.deleted", TargetType: "device",
			TargetID: IDText(d.ID), DepartmentID: x.DepartmentID,
			Details: map[string]any{"name": d.Name, "reason": "extension_reassigned", "extension_id": ext}}); err != nil {
			return err
		}
	}
	for _, id := range effect.Renewed {
		if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "device.password_regenerated", TargetType: "device",
			TargetID: IDText(id), DepartmentID: x.DepartmentID,
			Details: map[string]any{"reason": "extension_reassigned", "extension_id": ext}}); err != nil {
			return err
		}
	}
	for _, d := range effect.Added {
		if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "device.created", TargetType: "device",
			TargetID: IDText(d.ID), DepartmentID: x.DepartmentID,
			Details: map[string]any{"extension": x.Number, "name": d.Name, "kind": d.Kind, "reason": "extension_reassigned"}}); err != nil {
			return err
		}
	}
	prev := ""
	if effect.PreviousAccount != nil {
		prev = IDText(*effect.PreviousAccount)
	}
	return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "extension.updated", TargetType: "extension", TargetID: ext,
		DepartmentID: x.DepartmentID, Details: map[string]any{"number": x.Number, "previous_account_id": prev, "account_id": "",
			"reason": reason}})
}

// ReleaseUnassigned is calling.Store.ReleaseOutsideCompany with the audit
// entries of each extension it unassigned, by actor.
func ReleaseUnassigned(ctx context.Context, tx *store.Tx, c *calling.Store, actor auditlog.Actor, account int64) ([]calling.Unassigned, error) {
	if c == nil {
		return nil, nil
	}
	list, err := c.ReleaseOutsideCompany(ctx, tx, account)
	if err != nil {
		return nil, err
	}
	for _, u := range list {
		if err := AuditUnassigned(ctx, tx, actor, u.Extension, u.Effect, "left_company"); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// ReleaseOutsideCompany unassigns, in multi-company mode, the extensions
// whose person no longer belongs to their company after a change in tx
// (calling.Store.ReleaseOutsideCompany; account 0 is everyone), audits
// each and returns them for the answer. Call Released after the commit.
func ReleaseOutsideCompany(r *http.Request, d *kit.Deps, tx *store.Tx, account int64) ([]calling.Unassigned, error) {
	return ReleaseUnassigned(r.Context(), tx, d.Calling, authn.Actor(r), account)
}

// Released runs after the commit of a change that may have unassigned
// extensions (ReleaseOutsideCompany) or changed who belongs where: the web
// callers of the removed devices close, calling and Asterisk read the
// extensions again, and what holds grants or a company's view drops them
// (kit.Deps.AccessChanged). It returns the extensions for the answer,
// never nil.
func Released(d *kit.Deps, list []calling.Unassigned) []UnassignedExtension {
	out := []UnassignedExtension{}
	if d.Calling != nil {
		for _, u := range list {
			d.Calling.DevicesRemoved(u.Effect.Removed)
		}
		if len(list) > 0 {
			d.Calling.Changed()
		}
	}
	d.AccessChanged()
	for _, u := range list {
		out = append(out, UnassignedExtension{ID: IDText(u.Extension.ID), Number: u.Extension.Number})
	}
	return out
}

// PhoneKeys finds the desk phones whose blf and intercom keys a change
// turns on or off in multi-company mode (#766): a phone's file empties the
// keys to extensions of another company (provisioning.Companies), and a
// phone keeps the keys it fetched until it fetches again. Read Before in
// the change's transaction before it, After after it, and call Resync
// after the commit.
type PhoneKeys struct {
	before, after map[string]string
	// also are phones whose keys the change emptied in the database
	also []string
}

// crossKeysSQL lists per phone the positions of its device's keys that
// watch an extension of another company than the device's.
var crossKeysSQL = `SELECT p.id, k.position FROM phones p JOIN devices d ON d.id = p.device_id
	JOIN extensions x ON x.id = d.extension_id JOIN device_keys k ON k.device_id = d.id
	WHERE k.kind IN ('blf', 'intercom') AND k.extension_id IS NOT NULL
	AND NOT ` + access.ExtensionInCompanySQL("k.extension_id", "x.department_id") + ` ORDER BY p.id, k.position`

func readCrossKeys(ctx context.Context, q store.Querier) (map[string]string, error) {
	rows, err := q.Query(ctx, crossKeysSQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var phone, position int64
		if err := rows.Scan(&phone, &position); err != nil {
			return nil, err
		}
		out[IDText(phone)] += IDText(position) + ","
	}
	return out, rows.Err()
}

// Before reads the keys before the change.
func (p *PhoneKeys) Before(ctx context.Context, q store.Querier) (err error) {
	p.before, err = readCrossKeys(ctx, q)
	return err
}

// After reads the keys after the change.
func (p *PhoneKeys) After(ctx context.Context, q store.Querier) (err error) {
	p.after, err = readCrossKeys(ctx, q)
	return err
}

// Emptied adds the phones of devices whose keys the change emptied in
// the database (an extension that left the company, #512): their files
// change as well, without a key across companies before or after.
func (p *PhoneKeys) Emptied(ctx context.Context, q store.Querier, devices []int64) error {
	for _, d := range devices {
		var phone int64
		err := q.QueryRow(ctx, `SELECT id FROM phones WHERE device_id = ?`, d).Scan(&phone)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		p.also = append(p.also, IDText(phone))
	}
	return nil
}

// Told adds a phone whose own keys the change emptied (#2576).
func (p *PhoneKeys) Told(phone string) { p.also = append(p.also, phone) }

// Changed lists the phones whose keys the change turned on or off.
func (p *PhoneKeys) Changed() []string {
	out := slices.Clone(p.also)
	for id, keys := range p.before {
		if p.after[id] != keys {
			out = append(out, id)
		}
	}
	for id := range p.after {
		if _, ok := p.before[id]; !ok {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Resync tells those phones to fetch their files again (check-sync), with
// the reason in their audit entries.
func (p *PhoneKeys) Resync(r *http.Request, d *kit.Deps, reason string) {
	if phones := p.Changed(); len(phones) > 0 && d.ResyncPhones != nil {
		d.ResyncPhones(r, phones, reason)
	}
}
