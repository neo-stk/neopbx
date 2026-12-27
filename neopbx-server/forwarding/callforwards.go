package forwarding

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// The call forwards of a person (#3187) lie over the exceptions and the rules
// of the statuses: a number for all calls, for the ones nobody answers and for
// the ones while the extension is busy. Each is on or off in every status and
// keeps its number while it is off. People set them by dial code (RegisterForwardCodes),
// in the console, the apps and through the API.

// The cases of the call forwards. no_answer and busy take the place of the
// status's rule for that Condition.
const (
	CaseAll      = "all"
	CaseNoAnswer = string(NoAnswer)
	CaseBusy     = string(Busy)
)

// Cases lists the cases in the order people see them.
var Cases = []string{CaseAll, CaseNoAnswer, CaseBusy}

// CallForward is where one case sends the calls: an extension or an outside
// number. Without a target it was never set.
type CallForward struct {
	Enabled bool
	Target  Target
}

// CallForwards are the forwards of an extension by case, as the API answers
// them.
type CallForwards struct {
	All      ForwardInfo `json:"all"`
	NoAnswer ForwardInfo `json:"no_answer"`
	Busy     ForwardInfo `json:"busy"`
}

// ForwardInfo is one of them: Number is the extension's number or the outside
// number in E.164, "" when none was ever set.
type ForwardInfo struct {
	Enabled bool   `json:"enabled"`
	Number  string `json:"number"`
	// Kind is extension or external_number, "" without a number.
	Kind string `json:"kind"`
}

func (f *CallForwards) of(name string) *ForwardInfo {
	switch name {
	case CaseNoAnswer:
		return &f.NoAnswer
	case CaseBusy:
		return &f.Busy
	}
	return &f.All
}

var (
	// ErrForwardCase: no such case.
	ErrForwardCase = &calling.Problem{Status: http.StatusNotFound, Code: "forward_case_not_found"}
	// ErrForwardNumber: switched on without a number, and none was set before.
	ErrForwardNumber = &calling.Problem{Status: http.StatusBadRequest, Code: "forward_number_missing"}
	// ErrTargetBarred: the extension may not call the number, or no line
	// takes it, so a call forwarded there would end.
	ErrTargetBarred = &calling.Problem{Status: http.StatusBadRequest, Code: "forward_target_barred"}
)

// ErrNobodysPhone refuses a dial code that would send the calls of an
// extension without a person outside while no administrator allows it
// (nobodysphone.go): anybody can stand at a phone in reception, at a door or in
// a meeting room.
var ErrNobodysPhone = errors.New("forwarding: the phone of an extension without a person sends no calls outside")

func init() {
	calling.RegisterDestinationColumns(calling.DestinationColumns{Table: "call_forwards", KindColumn: "target_kind",
		IDColumn: "target_id", OnRelease: calling.ReleaseDelete, Department: calling.ExtensionDepartment("call_forwards"),
		Owner: calling.KindExtension, OwnerID: "extension_id"})
}

// EventForwardChanged is the bus event of a changed call forward. Data:
// extension_id, department_id and by.
const EventForwardChanged events.Type = "extension_forward_changed"

// forward returns the call forward of a case that is on.
func (s State) forward(name string) (Target, bool) {
	f := s.Forwards[name]
	return f.Target, f.Enabled && f.Target.Kind != ""
}

// over is the person's call forward that takes a condition in place of the
// status's rule. A person none of whose devices is online answers no call
// either, so without a rule of its own for that the forward for unanswered
// calls takes it.
func (s State) over(p Profile, cond Condition, caller Caller) (Target, bool) {
	if cond != Unregistered {
		return s.forward(string(cond))
	}
	if p.Forward.For(cond).For(caller) != nil {
		return Target{}, false
	}
	return s.forward(CaseNoAnswer)
}

// rule is where a condition sends a caller: the call forward for it while one
// is on, else the status's rule.
func (s State) rule(p Profile, cond Condition, caller Caller) *Target {
	if t, on := s.over(p, cond, caller); on {
		return &t
	}
	return p.Forward.For(cond).For(caller)
}

// ResolveForward reads a number as the person of extension from dials it on
// dev: another extension, or an outside number they may call, in E.164. It
// refuses emergency numbers and help lines, numbers the extension may not
// call, and every other number of the phone system.
func ResolveForward(ctx context.Context, dir engine.Directory, r *engine.Routing, from engine.Extension, dev engine.Device, dialled string) (Target, error) {
	if r == nil || r.Plan == nil {
		return Target{}, ErrTargetInvalid
	}
	d, err := engine.Decide(ctx, dir, r, from, dev, dialled, false)
	if err != nil {
		return Target{}, err
	}
	switch {
	case d.Kind == engine.DecideEmergency:
		return Target{}, ErrTargetEmergency
	case d.HelpLine:
		return Target{}, ErrTargetHelpLine
	case d.Kind == engine.DecideInternal:
		if d.Destination.Kind != engine.DestinationExtension || d.Destination.ID == from.ID {
			return Target{}, ErrTargetInvalid
		}
		return Target{Kind: calling.KindExtension, ID: d.Destination.ID}, nil
	case d.Anonymous || d.Tones != "" || d.Kind == engine.DecideUnknown || !numbering.ValidE164(d.Number):
		return Target{}, ErrTargetInvalid
	case d.Kind != engine.DecideOutbound:
		return Target{}, ErrTargetBarred
	}
	// A forward dials the whole number, without the outside line (decideOutside)
	again, err := engine.Decide(ctx, dir, r, from, engine.Device{}, r.Plan.Format(d.Number, numbering.FormatNational), false)
	if err != nil {
		return Target{}, err
	}
	if again.Kind != engine.DecideOutbound || again.Number != d.Number {
		return Target{}, ErrTargetBarred
	}
	return Target{Kind: KindExternal, ID: d.Number}, nil
}

// SetForward switches a call forward on or off. A target of kind "" keeps the
// one the forward had. It returns the forward as it is then.
func (s *Store) SetForward(ctx context.Context, tx *store.Tx, extensionID int64, name string, on bool, t Target) (ForwardInfo, error) {
	return s.setForward(ctx, tx, extensionID, name, on, t, false)
}

// setForward is SetForward; byPhone says that a dial code sets it.
func (s *Store) setForward(ctx context.Context, tx *store.Tx, extensionID int64, name string, on bool, t Target, byPhone bool) (ForwardInfo, error) {
	if !slices.Contains(Cases, name) {
		return ForwardInfo{}, ErrForwardCase
	}
	x, err := calling.GetExtension(ctx, tx, extensionID)
	if err != nil {
		return ForwardInfo{}, err
	}
	now := store.TimeValue(s.now())
	if t.Kind == "" {
		var old Target
		err := tx.QueryRow(ctx, `SELECT target_kind, target_id FROM call_forwards WHERE extension_id = ? AND forward_case = ?`, extensionID, name).
			Scan(&old.Kind, &old.ID)
		switch {
		case errors.Is(err, sql.ErrNoRows) && !on:
			return ForwardInfo{}, nil
		case errors.Is(err, sql.ErrNoRows):
			return ForwardInfo{}, ErrForwardNumber
		case err != nil:
			return ForwardInfo{}, err
		}
		if on {
			t = old
		}
	}
	if t.Kind != "" {
		if t.Kind != KindExternal && t.Kind != calling.KindExtension {
			return ForwardInfo{}, ErrTargetInvalid
		}
		if err := checkTarget(ctx, tx, x, &t); err != nil {
			return ForwardInfo{}, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO call_forwards (extension_id, forward_case, enabled, target_kind, target_id, by_phone, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (extension_id, forward_case) DO UPDATE SET enabled = excluded.enabled, target_kind = excluded.target_kind,
			target_id = excluded.target_id, by_phone = excluded.by_phone, updated_at = excluded.updated_at`, extensionID, name, boolInt(on), t.Kind, t.ID, boolInt(byPhone), now); err != nil {
			return ForwardInfo{}, err
		}
	} else if _, err := tx.Exec(ctx, `UPDATE call_forwards SET enabled = 0, updated_at = ? WHERE extension_id = ? AND forward_case = ?`,
		now, extensionID, name); err != nil {
		return ForwardInfo{}, err
	}
	all, err := getForwards(ctx, tx, extensionID)
	return *all.of(name), err
}

// getForwards reads the call forwards of an extension.
func getForwards(ctx context.Context, q store.Querier, extensionID int64) (CallForwards, error) {
	var out CallForwards
	rows, err := q.Query(ctx, `SELECT f.forward_case, f.enabled, f.target_kind, CASE WHEN f.target_kind = 'extension' THEN COALESCE(x.number, '') ELSE f.target_id END
		FROM call_forwards f LEFT JOIN extensions x ON f.target_kind = 'extension' AND CAST(x.id AS TEXT) = f.target_id WHERE f.extension_id = ?`, extensionID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var on int
		var f ForwardInfo
		if err := rows.Scan(&name, &on, &f.Kind, &f.Number); err != nil {
			return out, err
		}
		f.Enabled = on != 0
		*out.of(name) = f
	}
	return out, rows.Err()
}

// readForwards adds every extension's call forwards to the states.
func readForwards(ctx context.Context, q store.Querier, get func(id int64) State, put func(State)) error {
	rows, err := q.Query(ctx, `SELECT extension_id, forward_case, enabled, target_kind, target_id FROM call_forwards`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name string
		var on int
		var f CallForward
		if err := rows.Scan(&id, &name, &on, &f.Target.Kind, &f.Target.ID); err != nil {
			return err
		}
		f.Enabled = on != 0
		st := get(id)
		if st.Forwards == nil {
			st.Forwards = map[string]CallForward{}
		}
		st.Forwards[name] = f
		put(st)
	}
	return rows.Err()
}

// ForwardChange is a call forward somebody sets by dial code.
type ForwardChange struct {
	ExtensionID string
	Case        string
	On          bool
	// Target of kind "" keeps the number the forward had.
	Target Target
	// Code is the dial code, and Device and DeviceName the phone that dialled
	// it, for the audit entry.
	Code, Device, DeviceName string
}

// ForwardAudit is the audit entry of a changed call forward.
func ForwardAudit(extensionID, departmentID int64, name string, f ForwardInfo, details map[string]any) auditlog.Entry {
	d := map[string]any{"case": name, "enabled": f.Enabled, "number": f.Number}
	for k, v := range details {
		d[k] = v
	}
	return auditlog.Entry{Action: "extension.call_forward_changed", TargetType: "extension", TargetID: idText(extensionID), DepartmentID: departmentID, Details: d}
}

// SetForwardByCode saves a call forward somebody dialled and returns once the
// next call follows it, with the forward as it is then. The engine's loop must
// not run it (engine.Call.Background).
func (s *Store) SetForwardByCode(ctx context.Context, ch ForwardChange) (ForwardInfo, error) {
	id, err := parseExt(ch.ExtensionID)
	if err != nil {
		return ForwardInfo{}, calling.ErrExtensionNotFound
	}
	var f ForwardInfo
	var department int64
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		x, err := calling.GetExtension(ctx, tx, id)
		if err != nil {
			return err
		}
		department = x.DepartmentID
		outside, err := mayForwardOutside(ctx, tx, id)
		if err != nil {
			return err
		}
		if f, err = s.setForward(ctx, tx, id, ch.Case, ch.On, ch.Target, true); err != nil {
			return err
		}
		if f.Enabled && f.Kind == KindExternal && !outside {
			return ErrNobodysPhone
		}
		return auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaSystem}, ForwardAudit(id, x.DepartmentID, ch.Case, f, map[string]any{"by": "dial_code", "dial_code": ch.Code, "device_id": ch.Device, "device": ch.DeviceName}))
	})
	if err != nil {
		return f, err
	}
	s.Changed()
	s.PublishForward(id, department, "dial_code")
	if _, err := s.cache.FreshOrLast(ctx, 5*time.Second); err != nil {
		return f, err
	}
	return f, nil
}

// PublishForward says on the bus that a call forward changed, after the
// commit.
func (s *Store) PublishForward(extensionID, departmentID int64, by string) {
	s.bus.Publish(events.Event{Type: EventForwardChanged, Data: map[string]string{"extension_id": idText(extensionID), "department_id": idText(departmentID), "by": by}})
}
