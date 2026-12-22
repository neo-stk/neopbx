package webpush

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Notifier follows the call engine's live events (engine.Sink) and pushes
// "a call is coming" to the browsers of the people a call rings for, when
// none of their web caller tabs is open. When the call stops ringing
// without being taken, it pushes "missed", so the notification changes.
//
// Publish never blocks: events go into a queue a goroutine works off
// (Run). A full queue drops the event; a missed push is better than a
// stuck engine.
type Notifier struct {
	s *Service
	// Connected reports whether a web caller tab holds the device's SIP
	// socket now: then the tab rings itself and no push goes out.
	connected func(deviceID string) bool
	// pushOff reports whether an extension's status has push for incoming
	// calls off (EXT-14); nil is never.
	pushOff func(extensionID string) bool

	events chan engine.LiveEvent
	mu     sync.Mutex
	pushed map[string]*pushedCall
	now    func() time.Time
}

// pushedCall is whom a ringing call was pushed to.
type pushedCall struct {
	accounts map[int64]bool
	at       time.Time
}

// queueSize is how many events wait at most.
const queueSize = 1024

// NewNotifier returns a notifier that sends through s.
func NewNotifier(s *Service) *Notifier {
	return &Notifier{s: s, events: make(chan engine.LiveEvent, queueSize), pushed: map[string]*pushedCall{}, now: s.o.Now,
		connected: func(string) bool { return false }}
}

// SetConnected gives the notifier the web caller's open sockets.
func (n *Notifier) SetConnected(fn func(deviceID string) bool) {
	n.mu.Lock()
	n.connected = fn
	n.mu.Unlock()
}

// SetPushOff gives the notifier the statuses' word on push for calls.
func (n *Notifier) SetPushOff(fn func(extensionID string) bool) {
	n.mu.Lock()
	n.pushOff = fn
	n.mu.Unlock()
}

var _ engine.Sink = (*Notifier)(nil)

// Publish takes a live event of the engine. It never blocks.
func (n *Notifier) Publish(ev engine.LiveEvent) {
	if ev.Call == nil {
		return
	}
	switch ev.Type {
	case engine.LiveCallRinging, engine.LiveCallChanged, engine.LiveCallEnded, engine.LiveCallAnswered:
	default:
		return
	}
	c := *ev.Call
	c.Ringing = append([]string(nil), c.Ringing...)
	ev.Call = &c
	select {
	case n.events <- ev:
	default:
		logging.Logf("push", "the push queue is full; an event of call %s is dropped", c.ID)
	}
}

// Run works off the queue until ctx ends.
func (n *Notifier) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-n.events:
			if err := n.handle(ctx, ev); err != nil {
				logging.Logf("push", "push for call %s: %v", ev.Call.ID, err)
			}
		}
	}
}

// Drain handles every queued event now, for tests.
func (n *Notifier) Drain(ctx context.Context) {
	for {
		select {
		case ev := <-n.events:
			if err := n.handle(ctx, ev); err != nil {
				logging.Logf("push", "push for call %s: %v", ev.Call.ID, err)
			}
		default:
			return
		}
	}
}

func (n *Notifier) handle(ctx context.Context, ev engine.LiveEvent) error {
	c := ev.Call
	switch ev.Type {
	case engine.LiveCallRinging:
		return n.ringing(ctx, c, ev.At)
	case engine.LiveCallChanged:
		// A queue offers its caller to agents, and someone is added to a
		// call that talks, without a call.ringing.
		if offered(c) || joining(c) {
			return n.ringing(ctx, c, ev.At)
		}
		if c.State == engine.CallTalking {
			n.forget(c.ID)
		}
	case engine.LiveCallAnswered:
		// Taken: nothing more to say about it; the app learns it from the
		// live calls when someone opens the notification. A call fax
		// detection took is answered by the fax: whether it was missed
		// is known at its end (MissedAsFax).
		if c.FaxDiverted {
			return nil
		}
		n.forget(c.ID)
	case engine.LiveCallEnded:
		n.mu.Lock()
		p := n.pushed[c.ID]
		delete(n.pushed, c.ID)
		n.mu.Unlock()
		if p == nil || !c.MissedAsFax && (c.AnsweredBy != nil || !c.AnsweredAt.IsZero()) {
			return nil
		}
		accounts := make([]int64, 0, len(p.accounts))
		for a := range p.accounts {
			accounts = append(accounts, a)
		}
		m, err := n.message(ctx, "missed", c, ev.At)
		if err != nil {
			return err
		}
		m.AsFax = c.MissedAsFax
		_, _, err = n.s.SendTo(ctx, accounts, m)
		return err
	}
	return nil
}

// offered reports whether a queue rings agents for the call now: the call
// waits in the queue, or a queue it went through, and is not answered.
func offered(c *engine.CallSnapshot) bool {
	return len(c.Queues) > 0 && c.State != engine.CallTalking && c.State != engine.CallEnded &&
		len(c.RingingForIDs)+len(c.WakeDevices) > 0
}

// joining reports whether someone rings to join the answered call.
func joining(c *engine.CallSnapshot) bool {
	return c.Adding != nil && c.Adding.State == engine.AddRinging
}

// forget drops whom a call was pushed to: it was taken, or the person who
// rang to join it did or did not, and the next one gets a push of their own.
func (n *Notifier) forget(callID string) {
	n.mu.Lock()
	delete(n.pushed, callID)
	n.mu.Unlock()
}

// target is an account a ringing call is for, with its web devices.
type target struct {
	account int64
	web     []string
}

// ringing pushes a ringing call to the accounts of the extensions it
// rings at, once per account and call.
func (n *Notifier) ringing(ctx context.Context, c *engine.CallSnapshot, at time.Time) error {
	st, err := ReadSettings(ctx, n.s.o.DB)
	if err != nil || !st.Enabled {
		return err
	}
	targets, err := n.targets(ctx, c)
	if err != nil {
		return err
	}
	n.mu.Lock()
	connected := n.connected
	p := n.pushed[c.ID]
	if p == nil {
		p = &pushedCall{accounts: map[int64]bool{}, at: n.now()}
		n.pushed[c.ID] = p
	}
	var accounts []int64
	for _, t := range targets {
		if p.accounts[t.account] {
			continue
		}
		open := false
		for _, d := range t.web {
			if connected(d) {
				open = true
			}
		}
		if open {
			continue
		}
		p.accounts[t.account] = true
		accounts = append(accounts, t.account)
	}
	n.forgetOld()
	n.mu.Unlock()
	if len(accounts) == 0 {
		return nil
	}
	m, err := n.message(ctx, "call", c, at)
	if err != nil {
		return err
	}
	_, _, err = n.s.SendTo(ctx, accounts, m)
	return err
}

// forgetOld drops calls pushed more than an hour ago whose end never came.
// The caller holds n.mu.
func (n *Notifier) forgetOld() {
	for id, p := range n.pushed {
		if n.now().Sub(p.at) > time.Hour {
			delete(n.pushed, id)
		}
	}
}

// targets are the accounts whose extension the call rings at: the called
// extension, the extensions of the ringing and the woken devices and the
// agents a queue offers the call to, without the caller's own and those
// whose status has push off. Of an answered call only the person who rings
// to join it.
func (n *Notifier) targets(ctx context.Context, c *engine.CallSnapshot) ([]target, error) {
	exts := map[string]bool{}
	switch {
	case joining(c):
		if c.Adding.Party.ExtensionID != "" {
			exts[c.Adding.Party.ExtensionID] = true
		}
	case offered(c):
		for _, x := range c.RingingForIDs {
			exts[x] = true
		}
	case c.To.ExtensionID != "":
		exts[c.To.ExtensionID] = true
	}
	var ids []any
	for _, d := range slices.Concat(c.Ringing, c.WakeDevices) {
		if id, err := strconv.ParseInt(d, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	db := n.s.o.DB
	if len(ids) > 0 {
		rows, err := db.Query(ctx, `SELECT extension_id FROM devices WHERE id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")+`)`, ids...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var x int64
			if err := rows.Scan(&x); err != nil {
				rows.Close()
				return nil, err
			}
			exts[strconv.FormatInt(x, 10)] = true
		}
		rows.Close()
	}
	delete(exts, c.From.ExtensionID)
	n.mu.Lock()
	off := n.pushOff
	n.mu.Unlock()
	if off != nil && !c.CallBack {
		// The emergency service calling back reaches everyone it rings for
		maps.DeleteFunc(exts, func(x string, _ bool) bool { return off(x) })
	}
	var out []target
	for x := range exts {
		id, err := strconv.ParseInt(x, 10, 64)
		if err != nil {
			continue
		}
		var account *int64
		var enabled int
		if err := db.QueryRow(ctx, `SELECT account_id, enabled FROM extensions WHERE id = ?`, id).Scan(&account, &enabled); err != nil {
			continue
		}
		if account == nil || enabled != 1 {
			continue
		}
		t := target{account: *account}
		rows, err := db.Query(ctx, `SELECT id FROM devices WHERE extension_id = ? AND kind = 'web'`, id)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var d int64
			if err := rows.Scan(&d); err != nil {
				rows.Close()
				return nil, err
			}
			t.web = append(t.web, strconv.FormatInt(d, 10))
		}
		rows.Close()
		out = append(out, t)
	}
	return out, nil
}

// message builds what is pushed: the caller only when the setting allows
// it.
func (n *Notifier) message(ctx context.Context, kind string, c *engine.CallSnapshot, at time.Time) (Message, error) {
	if at.IsZero() {
		at = n.now()
	}
	m := Message{Type: kind, CallID: c.ID, At: httpx.TimeOf(at).String()}
	st, err := ReadSettings(ctx, n.s.o.DB)
	if err != nil {
		return m, err
	}
	if st.ShowCaller {
		m.FromName = c.From.Name
		m.FromNumber = c.From.Number
		if m.FromNumber == "" {
			m.FromNumber = c.From.Extension
		}
		if joining(c) {
			// The person who adds them, as their phones show it
			m.FromName, m.FromNumber = c.WakeCaller.Name, c.WakeCaller.Number
		}
	}
	return m, nil
}
