package engine

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
)

// EmergencyCallBackWindow is how long after an emergency call the longest
// internal or incoming call (#406) leaves the incoming outside calls of
// its department alone (#2581). The emergency service calls back the
// number the emergency call showed, and for the engine that is an
// ordinary incoming call: a limit must not cut the control room off. An
// hour covers a control room's call-backs. It is no setting, because no
// admin can weigh it against anything.
const EmergencyCallBackWindow = astconf.CallBackSeconds * time.Second

// recentEmergency is an emergency call the engine remembers for the
// call-back window: when it was last up and the departments whose number
// it showed. all is set when it showed the server's emergency number or
// left over the server's emergency line: then nobody knows which
// department the call-back reaches, and every incoming outside call is
// exempt. Nothing else about the call is kept for this.
type recentEmergency struct {
	at    time.Time
	depts []string
	all   bool
}

// EmergencyHistory is a Journal that can list the emergency calls that
// were up at or after since: DepartmentID, TrunkID, CallerIDPresented,
// StartedAt and EndedAt are enough. The engine reads the last
// EmergencyCallBackWindow at its start, so the exemption of a call-back
// holds over a restart.
type EmergencyHistory interface {
	EmergencyCallsSince(ctx context.Context, since time.Time) ([]CallRecord, error)
}

// EmergencyCallsSince lists the emergency calls up at or after since
// (EmergencyHistory).
func (j *MemoryJournal) EmergencyCallsSince(_ context.Context, since time.Time) ([]CallRecord, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []CallRecord
	for _, id := range j.order {
		r := j.calls[id]
		if (r.Emergency || r.EmergencyTime > 0) && (r.EndedAt.IsZero() || !r.EndedAt.Before(since)) {
			out = append(out, r.clone())
		}
	}
	return out, nil
}

// callBackScope is who an emergency call of department dept that went out
// on trunk showing the number shown can be called back at: the department
// and the department of the DID shown, or the whole server (all) when the
// number shown is the server's emergency number, a line's main number or a
// DID of no department, or when the call left over the server's emergency
// line rather than its department's.
func (r *Routing) callBackScope(dept, trunk, shown string) (depts []string, all bool) {
	if r == nil || shown == "" || shown == "anonymous" || shown == r.Emergency.CallerID {
		return nil, true
	}
	if trunk != "" && trunk == r.Emergency.TrunkID && trunk != r.DepartmentEmergency[dept].TrunkID {
		return nil, true
	}
	depts = []string{dept}
	if d, ok := r.DIDs[shown]; ok {
		if d.DepartmentID == "" {
			return nil, true
		}
		if d.DepartmentID != dept {
			depts = append(depts, d.DepartmentID)
		}
		return depts, false
	}
	for _, t := range r.Trunks {
		if t.MainNumber == shown {
			return nil, true
		}
	}
	return depts, false
}

// noteEmergency remembers an emergency call for the call-back window.
func (e *Engine) noteEmergency(dept, trunk, shown string, at time.Time) {
	now := e.now()
	e.emergencies = slices.DeleteFunc(e.emergencies, func(x recentEmergency) bool { return now.Sub(x.at) > EmergencyCallBackWindow })
	e.emergencies = append(e.emergencies, e.recentOf(dept, trunk, shown, at))
	e.tellFailsafe()
}

// tellFailsafe gives Asterisk the time of the last emergency call: with the
// server down the failsafe takes the call back, and keeps it from ending for
// silence (#2976). Asterisk's database has it too, for one that starts again while
// the server is down (#3018): beside the loop, as an emergency call goes on.
func (e *Engine) tellFailsafe() {
	var last time.Time
	for _, x := range e.emergencies {
		if x.at.After(last) {
			last = x.at
		}
	}
	if last.IsZero() || !e.connected {
		return // told once connected (ConnectionRestored)
	}
	e.tellEmergencyAt(strconv.FormatInt(last.Unix(), 10))
	if keep := e.cfg.KeepEmergencyAt; keep != nil {
		e.beside(func(ctx context.Context, _ asterisk.Port) error { return keep(ctx, last) }, func(err error) {
			if err != nil {
				e.log.Warn("Asterisk's database does not have when the last emergency call was", "err", err)
			}
		})
	}
}

// tellEmergencyAt sets the variable of tellFailsafe. One write is out at a time, so that an
// older time never comes after a newer one.
func (e *Engine) tellEmergencyAt(at string) {
	if e.tellNext = at; e.telling {
		return
	}
	e.telling = !e.soon(func(ctx context.Context, p asterisk.Port) error {
		return p.SetGlobalVariable(ctx, astconf.EmergencyAtVar, at)
	}, func(err error, late bool) {
		if err != nil {
			e.log.Warn("could not tell Asterisk when the last emergency call was", "err", err)
		}
		if late {
			if e.telling = false; e.tellNext != at {
				e.tellEmergencyAt(e.tellNext)
			}
		}
	})
}

// recentOf is who an emergency call that was last up at at can be called back at.
func (e *Engine) recentOf(dept, trunk, shown string, at time.Time) recentEmergency {
	ctx, cancel := e.command()
	r, err := e.routing(ctx)
	cancel()
	if err != nil {
		// Without the routing nobody knows the department: every
		// incoming outside call is exempt for the window.
		r = nil
	}
	depts, all := r.callBackScope(dept, trunk, shown)
	return recentEmergency{at: at, depts: depts, all: all}
}

// reaches reports whether a call that came in at at to one of the departments
// may be the emergency service calling back after this emergency call.
func (x recentEmergency) reaches(at time.Time, depts ...string) bool {
	return at.Sub(x.at) <= EmergencyCallBackWindow && (x.all || slices.ContainsFunc(depts, func(d string) bool { return slices.Contains(x.depts, d) }))
}

// noteEmergencyEnd remembers an emergency call again at its end: the
// window counts from the last moment it was up. A call adopted at the
// start has no scope of its own yet and takes it from its record.
func (c *Call) noteEmergencyEnd() {
	if c.rec.Emergency || c.rec.EmergencyTime > 0 {
		c.noteEmergencyDevices()
	}
	if c.callBack != nil {
		x := *c.callBack
		x.at = c.e.now()
		c.e.emergencies = append(c.e.emergencies, x)
		c.e.tellFailsafe()
		return
	}
	if (c.rec.Emergency || c.rec.EmergencyTime > 0) && c.rec.CallerIDPresented != "" {
		c.e.noteEmergency(c.rec.DepartmentID, c.rec.TrunkID, c.rec.CallerIDPresented, c.e.now())
	} else if c.rec.Emergency || c.rec.EmergencyTime > 0 {
		c.e.noteUnshown(c.e.now())
	}
}

// noteUnshown remembers an emergency call of which nobody knows the number it
// showed (Engine.unshownAt).
func (e *Engine) noteUnshown(at time.Time) {
	if at.After(e.unshownAt) {
		e.unshownAt = at
	}
}

// failsafeTries is how often askFailsafe asks for Asterisk's database, which
// the engine can do without.
const failsafeTries = 5

// askFailsafe asks Asterisk beside the loop when the failsafe last had an
// emergency call up: the journal has none of the calls it placed while no
// server ran. Until the answer every call may be the call back.
func (e *Engine) askFailsafe(tries int) {
	e.failsafeUnread = true
	var last time.Time
	var kept error
	e.beside(func(ctx context.Context, p asterisk.Port) error {
		v, err := p.GlobalVariable(ctx, astconf.FailsafeEmergencyVar)
		if err != nil {
			return err
		}
		if at, err := strconv.ParseInt(v, 10, 64); err == nil && at > 0 {
			last = time.Unix(at, 0)
		}
		if read := e.cfg.FailsafeEmergencyAt; read != nil {
			var at time.Time
			if at, kept = read(ctx); at.After(last) {
				last = at
			}
		}
		return nil
	}, func(err error) {
		if !last.IsZero() {
			e.noteUnshown(last)
		}
		switch {
		case !e.connected: // asked again once connected
		case err != nil || kept != nil && tries+1 < failsafeTries:
			e.after(journalPauseMax, func() {
				if e.connected && e.failsafeUnread {
					e.askFailsafe(tries + 1)
				}
			})
		default:
			e.failsafeUnread = false
			if kept != nil {
				e.log.Warn("Asterisk's database does not say when the failsafe had an emergency call", "err", kept)
			}
		}
	})
}

// journalWait is how long the engine waits at its start for what it reads from
// the journal, all of it together; journalTimeout is when a read gives up. One
// that gave up is tried again after journalPause, then after twice as long each
// time up to journalPauseMax.
const (
	journalWait     = 2 * time.Second
	journalTimeout  = 10 * time.Second
	journalPause    = 250 * time.Millisecond
	journalPauseMax = 5 * time.Second
)

// readJournal reads, once at the start and beside the loop, what the engine
// needs of the journal: the emergency calls of the last window and what the
// calls that are taken over did so far. The calls that are up do not wait for a
// database that stands still (#2922). The emergency calls are asked for until the
// journal says them (#2941); until then every incoming outside call counts as one
// that may call back. What a call did so far is asked for once: later the journal
// adds it by itself (CallRecord.Continued).
func (e *Engine) readJournal(ctx context.Context) {
	type read struct {
		of   string
		ask  func(ctx context.Context) (take func(), err error)
		once bool
	}
	var reads []read
	if h, ok := e.cfg.Journal.(EmergencyHistory); ok {
		e.emergenciesUnread = true
		now := e.now()
		reads = append(reads, read{of: "the last hour's emergency calls; until then every outside call that comes in may be the emergency service calling back",
			ask: func(ctx context.Context) (func(), error) {
				recs, err := h.EmergencyCallsSince(ctx, now.Add(-EmergencyCallBackWindow))
				return func() { e.takeEmergencies(recs, now) }, err
			}})
	}
	if h, ok := e.cfg.Journal.(JournalHistories); ok {
		e.noHistory = true
		reads = append(reads, read{of: "what the calls that were up did so far; the journal adds it later", once: true,
			ask: func(ctx context.Context) (func(), error) {
				all, err := h.OpenHistories(ctx)
				return func() { e.histories, e.noHistory = all, false }, err
			}})
	}
	late := make(chan struct{})
	answers := make(chan func()) // no buffer: what nobody takes any more goes to the loop
	for _, r := range reads {
		go func() {
			answer := func(take func()) {
				select {
				case <-late:
					e.post(take)
				case answers <- take:
				}
			}
			for pause := journalPause; ; pause = min(2*pause, journalPauseMax) {
				rctx, cancel := context.WithTimeout(ctx, journalTimeout)
				take, err := r.ask(rctx)
				cancel()
				if err == nil {
					answer(take)
					return
				}
				if ctx.Err() != nil {
					return
				}
				if pause == journalPause {
					e.log.Error("could not read "+r.of, "err", err)
					answer(func() {}) // the engine starts without it
				}
				if r.once {
					return
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(pause):
				}
			}
		}()
	}
	timeout := time.NewTimer(journalWait)
	defer timeout.Stop()
	defer close(late)
	for range reads {
		select {
		case take := <-answers:
			take()
		case <-timeout.C:
			e.log.Warn("the journal does not answer; the engine starts without it")
			return
		case <-ctx.Done():
			return
		}
	}
}

// takeEmergencies notes the emergency calls of the last window, as the journal
// had them at the start. A call still open there counts as up then: it ran when
// the server stopped. The calls that came in before the journal answered are
// decided about now.
func (e *Engine) takeEmergencies(recs []CallRecord, start time.Time) {
	e.emergenciesUnread = false
	all := slices.Clone(e.emergencies)
	for _, r := range recs {
		at := r.EndedAt
		if at.IsZero() {
			at = start
		}
		if r.CallerIDPresented == "" {
			e.noteUnshown(at)
			continue
		}
		all = append(all, e.recentOf(r.DepartmentID, r.TrunkID, r.CallerIDPresented, at))
	}
	e.emergencies = all
	e.tellFailsafe()
	for _, c := range e.calls {
		for _, l := range c.legs {
			if l.doubted != nil {
				l.calledBack = slices.ContainsFunc(all, func(x recentEmergency) bool { return x.reaches(l.StartedAt, l.doubted...) })
				l.doubted = nil
			}
		}
		waits := c.limitWaits && c.state == CallTalking && !c.ended
		if c.limitWaits = false; waits {
			c.startDurationLimit() // counts from now, unless it may be a call back
		}
	}
	if len(e.calls) > 0 {
		e.log.Info("the journal said which emergency calls the last hour had", "emergency_calls", len(recs))
	}
}

// MayBeCallBack reports whether the emergency service may be on the call,
// calling back: an outside caller who came in within the window
// (routeTrunkCall), however long they wait and whatever call they are
// handed to, or any outside caller while the window is open. Once that
// caller left (a conference of three goes on without them) it is an
// ordinary call. Such a call rings every device of whom it is for, whatever
// their status says (package forwarding, ring groups).
func (c *Call) MayBeCallBack() bool {
	return slices.ContainsFunc(c.legs, func(l *Leg) bool { return l.calledBack && !l.Gone }) || c.emergencyCallBack()
}

// emergencyCallBack reports whether the call is an incoming outside call
// that may be the emergency service calling back: one to a department
// that had an emergency call in the window, or any one after an emergency
// call that showed the server's number. The longest internal or incoming
// call leaves it alone.
func (c *Call) emergencyCallBack() bool {
	if c.rec.Direction != DirectionInbound || c.caller == nil || c.caller.Trunk == "" {
		return false
	}
	return c.e.mayCallBack(c.rec.DepartmentID)
}

// callBackToNobody reports whether a call that came in on a line for no
// department may be the emergency service calling back, as far as the limits of
// outside calls go: it came in, or is asked about, within the window of any
// emergency call. The number that call showed may be one no department has, so
// which department made it says nothing here.
func (c *Call) callBackToNobody() bool {
	return c.rec.Direction == DirectionInbound && c.rec.DepartmentID == "" && c.caller != nil && c.caller.Trunk != "" &&
		(c.cameInWindow || c.e.inCallBackWindow())
}

// inCallBackWindow reports whether any emergency call was up in the last
// EmergencyCallBackWindow, also one whose number nobody knows, or the journal
// or Asterisk has not said yet whether one was.
func (e *Engine) inCallBackWindow() bool {
	now := e.now()
	return e.emergenciesUnread || e.failsafeUnread || !e.unshownAt.IsZero() && now.Sub(e.unshownAt) <= EmergencyCallBackWindow ||
		slices.ContainsFunc(e.emergencies, func(x recentEmergency) bool { return now.Sub(x.at) <= EmergencyCallBackWindow })
}

// mayCallBack reports whether the emergency service may call back at a
// number of one of the departments now: one of them had an emergency call
// in the window, or one showed the server's number.
func (e *Engine) mayCallBack(depts ...string) bool {
	now := e.now()
	found := e.emergenciesUnread
	e.emergencies = slices.DeleteFunc(e.emergencies, func(x recentEmergency) bool {
		if now.Sub(x.at) > EmergencyCallBackWindow {
			return true
		}
		if x.reaches(now, depts...) {
			found = true
		}
		return false
	})
	return found
}
