package engine

import (
	"context"
	"time"
)

// HoursState is the state of office hours at a moment.
type HoursState string

// The states of office hours. A schedule that is not open is closed, on a
// break or on a holiday.
const (
	HoursOpen    HoursState = "open"
	HoursClosed  HoursState = "closed"
	HoursBreak   HoursState = "break"
	HoursHoliday HoursState = "holiday"
)

// HoursSource answers the state of a schedule (package schedules). The
// engine asks it from its loop, so it must answer from memory.
type HoursSource interface {
	HoursState(ctx context.Context, schedule string, at time.Time) (HoursState, error)
}

// ScheduleState answers the state of a schedule now, without a segment in
// the call's record; ok is false when there is no such schedule or it does
// not read.
func (c *Call) ScheduleState(schedule string) (state HoursState, ok bool) {
	if schedule == "" {
		return "", false
	}
	ctx, cancel := c.e.command()
	defer cancel()
	routing, err := c.e.routing(ctx)
	if err != nil || routing == nil || routing.Hours == nil {
		return "", false
	}
	state, err = routing.Hours.HoursState(ctx, schedule, c.e.now())
	return state, err == nil && state != ""
}

// Hours sends calls by office hours. While Schedule is open, the call
// goes where it would go anyway; otherwise to the destination of the
// state. A break or a holiday without a destination of its own takes
// Closed.
type Hours struct {
	// Schedule is the schedule's id; "" means no office hours.
	Schedule string
	Closed   Ref
	Break    Ref
	Holiday  Ref
}

// For returns the destination of a state that is not open, or the zero
// Ref when there is none.
func (h Hours) For(state HoursState) Ref {
	switch state {
	case HoursOpen:
		return Ref{}
	case HoursBreak:
		if !h.Break.IsZero() {
			return h.Break
		}
	case HoursHoliday:
		if !h.Holiday.IsZero() {
			return h.Holiday
		}
	}
	return h.Closed
}

// SegmentHours is the journal segment of a check of office hours: its
// target is the schedule, its result the state.
const SegmentHours = "hours"

// DestinationSchedule is the kind of a schedule in a segment's target.
// A schedule is no destination: calls never go to it.
const DestinationSchedule DestinationKind = "schedule"

// Hours checks office hours for the call. It answers the state and the
// destination of that state, which is zero while the schedule is open
// or the state has no destination. Without a schedule, without a source
// of office hours or when the schedule cannot be read, the hours count
// as open. Each check is a segment of the call's journal.
func (c *Call) Hours(h Hours) (HoursState, Ref) {
	if h.Schedule == "" {
		return HoursOpen, Ref{}
	}
	ctx, cancel := c.e.command()
	defer cancel()
	routing, err := c.e.routing(ctx)
	if err != nil || routing == nil || routing.Hours == nil {
		return HoursOpen, Ref{}
	}
	state, err := routing.Hours.HoursState(ctx, h.Schedule, c.e.now())
	if err != nil {
		c.Logger().Warn("office hours do not read; the call goes on as during office hours", "schedule", h.Schedule, "err", err)
		state = HoursOpen
	}
	target := Ref{Kind: DestinationSchedule, ID: h.Schedule}
	c.Trace(TraceHours, target, string(state))
	if c.segment >= 0 {
		// An application that checks hours in the middle (a call flow)
		// keeps its open segment: the check is a finished stretch of its
		// own after it (#1012)
		now := c.e.now()
		c.AppendSegment(Segment{Kind: SegmentHours, StartedAt: now, EndedAt: now, Result: string(state), Target: target})
		return state, h.For(state)
	}
	c.OpenSegment(SegmentHours, target)
	c.CloseSegmentWith(string(state), "")
	return state, h.For(state)
}
