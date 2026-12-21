package routepoints

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/webhooks"
)

// BusType is the bus type of an Offer: a call that came to a route point.
const BusType events.Type = "route_point"

// SegmentKind is the journal's segment while a call waits at a route
// point.
const SegmentKind = "route_point"

// The results of the segment.
const (
	ResultRouted   = "routed"
	ResultRejected = "rejected"
	ResultTimeout  = "timeout"
)

// Offer is a call that waits at a route point, as the bus carries it to
// the API's events socket.
type Offer struct {
	At   httpx.Time
	Call webhooks.RoutePointCall
	// Department is the route point's department: call.control there
	// reaches the offer.
	Department int64
}

// Runtime runs route points in the call engine: the destination kind's
// resolver and the calls that wait. It is safe to use before Attach;
// routing a call then answers ErrOff.
type Runtime struct {
	db    *store.DB
	bus   *events.Bus
	hooks *webhooks.Service

	mu  sync.Mutex
	eng *engine.Engine
	// waiting are the calls at a route point, by call id. Loop only.
	waiting map[string]*app
	// waitingCopy is what Waiting answers outside the loop.
	waitingCopy map[string]Waiting
}

// NewRuntime makes the runtime. bus and hooks may be nil.
func NewRuntime(db *store.DB, bus *events.Bus, hooks *webhooks.Service) *Runtime {
	return &Runtime{db: db, bus: bus, hooks: hooks, waiting: map[string]*app{}, waitingCopy: map[string]Waiting{}}
}

// Register adds the destination kind to the engine's registry.
func (r *Runtime) Register(dests *engine.Destinations) {
	dests.Register(Kind, engine.ResolverFunc(r.resolve))
}

// Attach gives the runtime the engine it runs in.
func (r *Runtime) Attach(e *engine.Engine) {
	r.mu.Lock()
	r.eng = e
	r.mu.Unlock()
}

func (r *Runtime) engine() *engine.Engine {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.eng
}

func (r *Runtime) resolve(c *engine.Call, ref engine.Ref) (engine.Application, error) {
	id, err := strconv.ParseInt(ref.ID, 10, 64)
	if err != nil {
		return nil, ErrNotFound
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	p, err := Get(ctx, r.db, id)
	if err != nil {
		return nil, err
	}
	return &app{r: r, p: p}, nil
}

// Waiting is a call that waits at a route point.
type Waiting struct {
	CallID       string     `json:"call_id"`
	RoutePointID string     `json:"route_point_id"`
	DepartmentID string     `json:"department_id"`
	From         live.Party `json:"from"`
	Since        httpx.Time `json:"since"`
	TimeoutAt    httpx.Time `json:"timeout_at"`
}

// app is a call at a route point.
type app struct {
	r       *Runtime
	p       RoutePoint
	c       *engine.Call
	since   time.Time
	timeout time.Time
}

const timerName = "route_point_timeout"

func (a *app) Name() string { return "route_point" }

// KeepsBridgeMusic: the caller waits here with the music (BridgeMusicKeeper).
func (a *app) KeepsBridgeMusic() bool { return true }

func (a *app) Enter(c *engine.Call) {
	a.c = c
	a.since = c.Now()
	a.timeout = a.since.Add(time.Duration(a.p.TimeoutSeconds) * time.Second)
	c.OpenSegment(SegmentKind, engine.Ref{Kind: Kind, ID: a.p.ID})
	c.RingCaller()
	c.After(timerName, time.Duration(a.p.TimeoutSeconds)*time.Second)
	a.r.waiting[c.ID] = a
	w := a.waiting()
	a.r.mu.Lock()
	a.r.waitingCopy[c.ID] = w
	a.r.mu.Unlock()
	a.r.offer(a, c)
}

func (a *app) waiting() Waiting {
	rec := a.c.Record()
	return Waiting{CallID: a.c.ID, RoutePointID: a.p.ID, DepartmentID: a.p.DepartmentID, From: partyOf(rec.From),
		Since: httpx.TimeOf(a.since), TimeoutAt: httpx.TimeOf(a.timeout)}
}

func (a *app) Event(c *engine.Call, leg *engine.Leg, ev asterisk.Event) {}

func (a *app) Timer(c *engine.Call, name string) {
	if name != timerName {
		return
	}
	c.CloseSegmentWith(ResultTimeout, "")
	if a.p.Fallback == nil {
		c.End(engine.OutcomeNoAnswer, engine.EndedBySystem, asterisk.CauseNoAnswer)
		return
	}
	// The fallback lies in the route point's company, also for a call
	// without one of its own
	c.SendToFrom(a.p.DepartmentID, engine.Ref{Kind: engine.DestinationKind(a.p.Fallback.Kind), ID: a.p.Fallback.ID})
}

func (a *app) Leave(c *engine.Call) {
	c.StopRingingCaller()
	c.Cancel(timerName)
	delete(a.r.waiting, c.ID)
	a.r.mu.Lock()
	delete(a.r.waitingCopy, c.ID)
	a.r.mu.Unlock()
}

func partyOf(p engine.Party) live.Party {
	return live.Party{ExtensionID: p.ExtensionID, Extension: p.Extension, Name: p.Name, DeviceID: p.DeviceID, Number: p.Number, TrunkID: p.TrunkID}
}

// offer tells the webhooks and the API's events socket that a call waits.
func (r *Runtime) offer(a *app, c *engine.Call) {
	rec := c.Record()
	lc := live.Call{ID: c.ID, State: "ringing", Direction: string(rec.Direction), DepartmentID: rec.DepartmentID, TrunkID: rec.TrunkID,
		Emergency: rec.Emergency, From: partyOf(rec.From), To: partyOf(rec.To), Ringing: []string{}, StartedAt: httpx.TimeOf(rec.StartedAt),
		Parties: []live.Party{}}
	if lc.To.Number == "" {
		lc.To.Number = a.p.Number
	}
	data := webhooks.RoutePointCall{RoutePointID: a.p.ID, RoutePointNumber: a.p.Number, TimeoutAt: httpx.TimeOf(a.timeout), Call: lc}
	if r.hooks != nil {
		r.hooks.Emit(context.Background(), webhooks.TypeRoutePointOffered, a.p.DepartmentID, data)
	}
	if r.bus != nil {
		r.bus.Publish(events.Event{Type: BusType, Payload: &Offer{At: httpx.TimeOf(c.Now()), Call: data, Department: a.p.Department()}})
	}
}

// Waiting lists the calls that wait at a route point, oldest first.
func (r *Runtime) Waiting(routePointID string) []Waiting {
	out := []Waiting{}
	if r == nil {
		return out
	}
	r.mu.Lock()
	for _, w := range r.waitingCopy {
		if w.RoutePointID == routePointID {
			out = append(out, w)
		}
	}
	r.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Since.Before(out[j].Since.Time) })
	return out
}

// WaitingCall finds a waiting call by its id.
func (r *Runtime) WaitingCall(callID string) (Waiting, bool) {
	if r == nil {
		return Waiting{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	w, ok := r.waitingCopy[callID]
	return w, ok
}

// Target is where an application sends a waiting call: a destination, or
// a number (internal, or an outside number in E.164).
type Target struct {
	Destination *engine.Ref
	Number      string
}

// Route sends a call that waits at the route point to the target. The
// segment closes with "routed" and the target as its detail.
func (r *Runtime) Route(ctx context.Context, routePointID, callID string, t Target) error {
	return r.act(ctx, routePointID, callID, func(a *app) error {
		ref, err := a.target(t)
		if err != nil {
			return err
		}
		a.c.CloseSegmentWith(ResultRouted, string(ref.Kind)+":"+ref.ID)
		a.c.SendTo(ref)
		return nil
	})
}

// Reject ends a call that waits at the route point as refused.
func (r *Runtime) Reject(ctx context.Context, routePointID, callID string) error {
	return r.act(ctx, routePointID, callID, func(a *app) error {
		a.c.CloseSegmentWith(ResultRejected, "")
		a.c.End(engine.OutcomeBusy, engine.EndedBySystem, asterisk.CauseRejected)
		return nil
	})
}

func (r *Runtime) act(ctx context.Context, routePointID, callID string, fn func(a *app) error) error {
	e := r.engine()
	if e == nil {
		return ErrOff
	}
	var err error
	run := e.Exec(ctx, func() {
		a, ok := r.waiting[callID]
		if !ok || a.p.ID != routePointID || a.c.Ended() {
			err = ErrNotWaiting
			return
		}
		err = fn(a)
	})
	if errors.Is(run, engine.ErrStopped) {
		return ErrOff
	}
	if run != nil {
		return run
	}
	return err
}

// target resolves where the call goes. Loop only.
func (a *app) target(t Target) (engine.Ref, error) {
	switch {
	case t.Destination != nil && t.Number == "":
		ref := *t.Destination
		if ref.Kind == "" || ref.ID == "" || (string(ref.Kind) == Kind && ref.ID == a.p.ID) {
			return ref, ErrTarget
		}
		return ref, nil
	case t.Destination == nil && t.Number != "":
		n := strings.TrimSpace(t.Number)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if d, err := a.c.Directory().ResolveNumber(ctx, n); err == nil {
			if string(d.Kind) == Kind && d.ID == a.p.ID {
				return engine.Ref{}, ErrTarget
			}
			return engine.Ref{Kind: d.Kind, ID: d.ID}, nil
		}
		if numbering.ValidE164(n) {
			return engine.Ref{Kind: "external_number", ID: n}, nil
		}
	}
	return engine.Ref{}, ErrTarget
}
