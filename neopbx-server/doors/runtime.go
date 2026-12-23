package doors

import (
	"context"
	"errors"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// Tune gives the engine the doors.
func (s *Store) Tune(c *engine.Config) {
	c.Doors, c.DoorOpened = s.Engine, s.Opened
}

// Opened writes an opening by a key in the call into the audit log. It
// answers engine.Config.DoorOpened, so it does not wait.
func (s *Store) Opened(o engine.DoorOpening) {
	if errors.Is(o.Err, engine.ErrDoorTooFast) || errors.Is(o.Err, engine.ErrDoorNoCode) {
		// Nothing went out
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		details := map[string]any{"device_id": o.DeviceID, "via": "key"}
		if o.Outside {
			details["via"] = "outside_phone"
			delete(details, "device_id")
		}
		if err := Audit(ctx, s.db, auditlog.Actor{Via: auditlog.ViaSystem, Name: "phone"}, o.DoorID, o.CallID, o.ExtensionID, o.Err, details); err != nil {
			logging.Logf("doors", "ERROR: the opening of a door is not in the audit log: %v", err)
		}
	}()
}

// Audit writes who opened which door on which call. The code is in no
// entry.
func Audit(ctx context.Context, q store.Querier, actor auditlog.Actor, doorID, callID, extensionID string, sent error, details map[string]any) error {
	door, _ := parseID(doorID)
	person, _ := parseID(extensionID)
	x, err := calling.GetExtension(ctx, q, door)
	if err != nil {
		return err
	}
	details["door"], details["call_id"], details["extension_id"] = x.Name, callID, extensionID
	if who, err := calling.GetExtension(ctx, q, person); err == nil {
		details["extension"] = who.Number
		if who.AccountName != "" {
			// Who held the extension at that moment: the next holder opens
			// the door too
			details["person"] = who.AccountName
		}
	}
	if sent != nil {
		details["result"] = "failed"
	}
	return auditlog.Write(ctx, q, actor, auditlog.Entry{Action: "door.opened", TargetType: "extension", TargetID: doorID,
		DepartmentID: x.DepartmentID, Details: details})
}

// Part is the pbx.Part of doors: a station's devices get their tones the
// way the door is set to, and none in a call the failsafe connects. Add it
// after core calling's part.
type Part struct{ s *Store }

var _ pbx.Part = Part{}

// Part returns the store's pbx.Part.
func (s *Store) Part() Part { return Part{s: s} }

// Fill marks the devices of door stations and sets their DTMF mode.
func (p Part) Fill(ctx context.Context, m *pbx.Model) error {
	// Without the doors no configuration is written: it would let tones
	// through to a station (#2783)
	doors, err := p.s.current(ctx)
	if err != nil || len(doors) == 0 {
		return err
	}
	of := map[string]string{}
	for _, d := range m.Devices {
		of[d.ID] = d.ExtensionID
	}
	for i := range m.Asterisk.Devices {
		d := &m.Asterisk.Devices[i]
		door, ok := doors[of[d.ID]]
		d.DoorStation = ok
		if ok && door.tones == TonesInfo && !d.WebRTC {
			d.DTMF = "info"
		}
	}
	return nil
}

func init() { calling.RegisterCompanyMove(companyMove) }

// companyMove takes, when an extension moves to another company, that
// extension off the doors of other companies and other companies' people
// off its own door.
func companyMove(ctx context.Context, tx *store.Tx, extension, department int64, _ time.Time) (calling.CompanyLeft, error) {
	var left calling.CompanyLeft
	rows, err := tx.Query(ctx, `SELECT x.id, x.name FROM door_people p JOIN extensions x ON x.id = p.door_id
		WHERE p.extension_id = ? AND x.department_id <> ? ORDER BY x.id`, extension, department)
	if err != nil {
		return left, err
	}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return left, err
		}
		left.Left = append(left.Left, calling.LeftMembership{Kind: "door_person", ID: idText(id), Name: name})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return left, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM door_people WHERE extension_id = ? AND door_id IN (SELECT id FROM extensions WHERE department_id <> ?)`,
		extension, department); err != nil {
		return left, err
	}
	_, err = tx.Exec(ctx, `DELETE FROM door_people WHERE door_id = ? AND extension_id IN (SELECT id FROM extensions WHERE department_id <> ?)`,
		extension, department)
	return left, err
}
