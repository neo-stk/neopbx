package calling

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/schedules"
)

func init() {
	// The destinations of office hours let go like the rest when their
	// destination goes.
	for _, table := range []string{"dids", "inbound_rules"} {
		for _, c := range []string{"closed", "break", "holiday"} {
			dept := "department_id"
			if table == "inbound_rules" {
				dept = InboundRuleDepartment
			}
			RegisterDestinationColumns(DestinationColumns{Table: table, KindColumn: c + "_kind", IDColumn: c + "_id",
				OnRelease: ReleaseClear, Department: dept})
		}
	}
}

// hoursColumns are the columns of OfficeHours in dids, inbound_rules and
// ivr_menus, after a table's alias and a dot.
func hoursColumns(alias string) string {
	a := alias + "."
	return a + "schedule_id, " + a + "closed_kind, " + a + "closed_id, " + a + "break_kind, " + a + "break_id, " +
		a + "holiday_kind, " + a + "holiday_id"
}

// HoursColumns is hoursColumns for packages with tables of their own.
func HoursColumns(alias string) string { return hoursColumns(alias) }

// hoursScan holds the columns of OfficeHours while a row is read.
type hoursScan struct {
	schedule                                     string
	closedK, closedI, breakK, breakI, holK, holI string
}

// Targets are the scan targets in the order of hoursColumns.
func (h *hoursScan) targets() []any {
	return []any{&h.schedule, &h.closedK, &h.closedI, &h.breakK, &h.breakI, &h.holK, &h.holI}
}

func optDest(kind, id string) *Destination {
	if kind == "" {
		return nil
	}
	return &Destination{Kind: kind, ID: id}
}

func (h *hoursScan) hours() OfficeHours {
	return OfficeHours{ScheduleID: h.schedule, ClosedDestination: optDest(h.closedK, h.closedI),
		BreakDestination: optDest(h.breakK, h.breakI), HolidayDestination: optDest(h.holK, h.holI)}
}

// ScanHours reads the columns of HoursColumns for packages with tables of
// their own: pass Targets to Scan, then call Hours.
type ScanHours struct{ h hoursScan }

// Targets are the scan targets in the order of HoursColumns.
func (s *ScanHours) Targets() []any { return s.h.targets() }

// Hours is what was read.
func (s *ScanHours) Hours() OfficeHours { return s.h.hours() }

// values are the column values in the order of hoursColumns.
func (o OfficeHours) values() []any {
	ck, ci := destParts(o.ClosedDestination)
	bk, bi := destParts(o.BreakDestination)
	hk, hi := destParts(o.HolidayDestination)
	return []any{o.ScheduleID, ck, ci, bk, bi, hk, hi}
}

// Values are the column values in the order of HoursColumns.
func (o OfficeHours) Values() []any { return o.values() }

// Check checks office hours of a record of a department: the schedule
// exists (and lies in the department in multi-company mode), each
// destination exists, and destinations come only with a schedule.
func (o OfficeHours) Check(ctx context.Context, q store.Querier, departmentID int64) error {
	dests := []*Destination{o.ClosedDestination, o.BreakDestination, o.HolidayDestination}
	if o.ScheduleID == "" {
		for _, d := range dests {
			if d != nil {
				return ErrScheduleInvalid
			}
		}
		return nil
	}
	sched, err := schedules.GetText(ctx, q, o.ScheduleID)
	if errors.Is(err, schedules.ErrNotFound) {
		return ErrScheduleInvalid
	}
	if err != nil {
		return err
	}
	multi, err := access.MultiCompany(ctx, q)
	if err != nil {
		return err
	}
	if multi && sched.DepartmentID != departmentID {
		return ErrScheduleInvalid
	}
	for _, d := range dests {
		if err := checkDestinationIn(ctx, q, d, departmentID); err != nil {
			return err
		}
	}
	return nil
}

func ref(d *Destination) engine.Ref {
	if d == nil {
		return engine.Ref{}
	}
	return engine.Ref{Kind: engine.DestinationKind(d.Kind), ID: d.ID}
}

// Engine is the office hours as the engine follows them.
func (o OfficeHours) Engine() engine.Hours {
	return engine.Hours{Schedule: o.ScheduleID, Closed: ref(o.ClosedDestination), Break: ref(o.BreakDestination),
		Holiday: ref(o.HolidayDestination)}
}

// DestPatch is a destination member of a PATCH: Set when the member was
// sent, Value nil when it was null.
type DestPatch struct {
	Set   bool
	Value *Destination
}

// UnmarshalJSON reads the member.
func (p *DestPatch) UnmarshalJSON(b []byte) error {
	p.Set = true
	if string(b) == "null" {
		p.Value = nil
		return nil
	}
	var d Destination
	if err := json.Unmarshal(b, &d); err != nil {
		return err
	}
	p.Value = &d
	return nil
}

// Apply puts a sent destination into dst.
func (p DestPatch) Apply(dst **Destination) {
	if p.Set {
		*dst = p.Value
	}
}

// HoursPatch reads the members of OfficeHours a create or a PATCH sends:
// a member that is there changes, null clears a destination, and an
// empty schedule_id clears the destinations it does not name.
type HoursPatch struct {
	ScheduleID         *string   `json:"schedule_id"`
	ClosedDestination  DestPatch `json:"closed_destination"`
	BreakDestination   DestPatch `json:"break_destination"`
	HolidayDestination DestPatch `json:"holiday_destination"`
}

// Apply changes o.
func (p HoursPatch) Apply(o *OfficeHours) {
	if p.ScheduleID != nil {
		o.ScheduleID = *p.ScheduleID
		if o.ScheduleID == "" {
			o.ClosedDestination, o.BreakDestination, o.HolidayDestination = nil, nil, nil
		}
	}
	for _, f := range []struct {
		p  DestPatch
		to **Destination
	}{{p.ClosedDestination, &o.ClosedDestination}, {p.BreakDestination, &o.BreakDestination}, {p.HolidayDestination, &o.HolidayDestination}} {
		if f.p.Set {
			*f.to = f.p.Value
		}
	}
}
