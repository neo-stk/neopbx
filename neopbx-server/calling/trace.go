package calling

import (
	"context"
	"fmt"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// TraceStep is one decision about a call as the API answers it (#537). A
// target the viewer may not see is hidden: its kind stays, so the trace
// still reads, and its id and name are empty.
type TraceStep struct {
	At         httpx.Time `json:"at"`
	Kind       string     `json:"kind"`
	TargetKind string     `json:"target_kind"`
	TargetID   string     `json:"target_id"`
	TargetName string     `json:"target_name"`
	Hidden     bool       `json:"hidden"`
	Result     string     `json:"result"`
	Cause      int        `json:"cause"`
}

// writeTrace adds the steps of a call's trace that the journal does not
// have yet. The engine's record holds the steps since this server took the
// call over, so the ones from before a restart stay as they are; a call
// that became one to a help line loses what named a rule.
func writeTrace(ctx context.Context, tx *store.Tx, r engine.CallRecord) error {
	if r.HelpLine {
		if _, err := tx.Exec(ctx, `UPDATE call_trace SET target_id = '' WHERE call_id = ? AND target_kind = ? AND target_id <> ''`,
			r.ID, string(engine.TargetOutboundRule)); err != nil {
			return err
		}
	}
	for i, s := range engine.CleanTrace(r.Trace, r.HelpLine) {
		id := s.Target.ID
		if _, ok := parseID(id); !ok && s.Target.Kind != engine.TargetAddress {
			id = ""
		}
		if _, err := tx.Exec(ctx, `INSERT INTO call_trace (call_id, at, position, kind, target_kind, target_id, result, cause)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (call_id, at, position) DO NOTHING`,
			r.ID, store.TimeValue(s.At), i, string(s.Kind), string(s.Target.Kind), id, s.Result, s.Cause); err != nil {
			return err
		}
	}
	return nil
}

// TraceAccess says what a viewer may see named in a trace.
type TraceAccess struct {
	// May reports whether the viewer holds a permission in a department.
	May func(permission string, departmentID int64) bool
	// ServerWide reports whether they may see what belongs to the whole
	// server: a rule without a department.
	ServerWide bool
	// Trunk reports whether they may see a line named in a call.
	Trunk func(Trunk) bool
}

// traceTargets says where the name of a step's target is and which
// permission shows it. A target of a kind that is not here has no name.
var traceTargets = map[engine.DestinationKind]struct{ query, permission string }{
	engine.TargetInboundRule:         {`SELECT name, department_id FROM inbound_rules WHERE id = ?`, "route.view"},
	engine.TargetOutboundRule:        {`SELECT name, department_id FROM outbound_rules WHERE id = ?`, "route.view"},
	engine.DestinationSchedule:       {`SELECT name, department_id FROM schedules WHERE id = ?`, "officehours.view"},
	engine.DestinationExtension:      {`SELECT number || ' ' || name, department_id FROM extensions WHERE id = ?`, "call.view"},
	engine.DestinationConferenceRoom: {`SELECT number || ' ' || name, department_id FROM conference_rooms WHERE id = ?`, "conference.view"},
	engine.DestinationFax:            {`SELECT name, department_id FROM fax_boxes WHERE id = ?`, "fax.view"},
	"ring_group":                     {`SELECT number || ' ' || name, department_id FROM ring_groups WHERE id = ?`, "ringgroup.view"},
	"queue":                          {`SELECT number || ' ' || name, department_id FROM queues WHERE id = ?`, "queue.view"},
	"ivr_menu":                       {`SELECT number || ' ' || name, department_id FROM ivr_menus WHERE id = ?`, "ivr.view"},
	"call_flow":                      {`SELECT number || ' ' || name, department_id FROM call_flows WHERE id = ?`, "callflow.view"},
	"voicemail":                      {`SELECT name, department_id FROM voicemail_boxes WHERE id = ?`, "voicemail.view"},
	"route_point":                    {`SELECT number || ' ' || name, department_id FROM route_points WHERE id = ?`, "integration.view"},
}

// CallTrace reads the trace of a call, oldest step first, with the names
// acc may see. Whether the viewer may see the call is the caller's to ask.
func CallTrace(ctx context.Context, q store.Querier, callID string, acc TraceAccess) ([]TraceStep, error) {
	rows, err := q.Query(ctx, `SELECT at, kind, target_kind, target_id, result, cause FROM call_trace WHERE call_id = ?
		ORDER BY at, position`, callID)
	if err != nil {
		return nil, fmt.Errorf("read a call's trace: %w", err)
	}
	out := []TraceStep{}
	for rows.Next() {
		var s TraceStep
		if err := rows.Scan(&s.At, &s.Kind, &s.TargetKind, &s.TargetID, &s.Result, &s.Cause); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	type target struct{ kind, id string }
	type shown struct {
		name  string
		shown bool
	}
	seen := map[target]shown{}
	for i := range out {
		s := &out[i]
		if s.TargetID == "" {
			continue
		}
		k := target{s.TargetKind, s.TargetID}
		n, ok := seen[k]
		if !ok {
			if n.name, n.shown, err = traceTarget(ctx, q, engine.DestinationKind(s.TargetKind), s.TargetID, acc); err != nil {
				return nil, err
			}
			seen[k] = n
		}
		s.TargetName = n.name
		if !n.shown {
			s.TargetID, s.TargetName, s.Hidden = "", "", true
		}
	}
	return out, nil
}

// traceTarget is the name of a step's target and whether acc may see it. One
// that is gone has no name and stays hidden, since nobody can say whose it
// was.
func traceTarget(ctx context.Context, q store.Querier, kind engine.DestinationKind, id string, acc TraceAccess) (string, bool, error) {
	if kind == engine.TargetAddress {
		return id, acc.ServerWide, nil
	}
	n, ok := parseID(id)
	if !ok {
		return "", false, nil
	}
	if kind == engine.TargetTrunk {
		t, err := GetTrunk(ctx, q, n)
		if err == ErrTrunkNotFound {
			return "", false, nil
		}
		if err != nil || !acc.Trunk(t) {
			return "", false, err
		}
		return t.Name, true, nil
	}
	x, ok := traceTargets[kind]
	if !ok {
		return "", false, nil
	}
	var name string
	var dept *int64
	err := q.QueryRow(ctx, x.query, n).Scan(&name, &dept)
	if isNoRows(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if dept == nil && !acc.ServerWide || dept != nil && !acc.May(x.permission, *dept) {
		return "", false, nil
	}
	return name, true, nil
}
