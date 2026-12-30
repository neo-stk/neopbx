package widget

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// A visitor's call (inventory CHAT-11, "call us" from the browser):
//
//  1. The widget asks for a grant (StartCall). The server checks that the
//     widget offers calls now, the visitor's limits, and that one of the
//     widget's guest slots is free, and answers a one-time token and the
//     slot's SIP user.
//  2. The browser opens the guest socket with the token (sipws, guest.go).
//     The socket takes the token once (OpenGrant), checks the page's
//     origin against the widget's list, and passes SIP to Asterisk's
//     WebSocket transport on the loopback address, where the slot's
//     endpoint is reachable and nowhere else.
//  3. The browser sends one INVITE to "call". Asterisk's dialplan has only
//     that extension for guests; the call engine asks ClaimGuest, which
//     answers the grant's destination once, and sends the call there.
//  4. When the call ends the engine tells GuestEnded; the grant ends, the
//     socket closes and the slot is free again.
//  5. A visitor whose page or network is gone may come back into the call
//     for a few seconds (sipws.GuestAwayFor). The widget asks for a new
//     one-time token with the visitor's own (CallBack); it opens the socket
//     of the same grant again. Else the server hangs the call up.

// GuestTarget is the one extension a guest dials.
const GuestTarget = engine.GuestTarget

// GuestSocketPath is the guest socket's address on the console's origin.
const GuestSocketPath = "/ws/widget-sip"

// SlotName is the endpoint of a widget's guest slot n (from 1).
func SlotName(widgetID int64, n int) string {
	return engine.GuestEndpointPrefix + "w" + strconv.FormatInt(widgetID, 10) + "-" + strconv.Itoa(n)
}

// Grant is what the browser gets for a call.
type Grant struct {
	Token      string     `json:"token"`
	User       string     `json:"user"`
	Target     string     `json:"target"`
	SocketPath string     `json:"socket_path"`
	ExpiresAt  httpx.Time `json:"expires_at"`
}

// grant is a call grant while it lives.
type grant struct {
	// id names the call for the engine: a slot has one call after another.
	id string
	// hash is the token that opens the socket, once; "" when it was used.
	// issued is when it was made.
	hash         string
	issued       time.Time
	slot         string
	widgetID     int64
	sessionID    int64
	departmentID int64
	addressKey   string
	origins      []string
	dest         calling.Destination
	name         string
	maxDuration  time.Duration
	opened       bool
	claimed      bool
	// away is true while the call is up and its page is gone, returned once
	// it is back: a page that was loaded again calls anew, into the same
	// call.
	away     bool
	returned bool
	done     chan struct{}
	once     sync.Once
}

func (g *grant) finish() { g.once.Do(func() { close(g.done) }) }

type callTable struct {
	mu     sync.Mutex
	bySlot map[string]*grant
	byHash map[string]*grant
}

func newCallTable() callTable {
	return callTable{bySlot: map[string]*grant{}, byHash: map[string]*grant{}}
}

func (t *callTable) remove(g *grant) {
	g.finish()
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.bySlot[g.slot] == g {
		delete(t.bySlot, g.slot)
	}
	if t.byHash[g.hash] == g {
		delete(t.byHash, g.hash)
	}
}

// sweep drops tokens nobody used within ttl, and with them the grants whose
// socket never opened. Called with mu held.
func (t *callTable) sweep(now time.Time, ttl time.Duration) {
	for slot, g := range t.bySlot {
		if g.hash == "" || now.Sub(g.issued) <= ttl {
			continue
		}
		delete(t.byHash, g.hash)
		g.hash = ""
		if !g.opened {
			g.finish()
			delete(t.bySlot, slot)
		}
	}
}

// ofSession is the session's grant, or nil. Called with mu held.
func (t *callTable) ofSession(sid int64) *grant {
	for _, g := range t.bySlot {
		if g.sessionID == sid {
			return g
		}
	}
	return nil
}

func (t *callTable) endSession(sid int64) {
	t.mu.Lock()
	var list []*grant
	for _, g := range t.bySlot {
		if g.sessionID == sid {
			list = append(list, g)
		}
	}
	t.mu.Unlock()
	for _, g := range list {
		t.remove(g)
	}
}

func (t *callTable) endDepartmentAddress(deptID int64, addr string) {
	t.mu.Lock()
	var list []*grant
	for _, g := range t.bySlot {
		if g.departmentID == deptID && g.addressKey == addr {
			list = append(list, g)
		}
	}
	t.mu.Unlock()
	for _, g := range list {
		t.remove(g)
	}
}

// ActiveCalls is the number of grants that hold a slot now.
func (s *Service) ActiveCalls() int {
	s.calls.mu.Lock()
	defer s.calls.mu.Unlock()
	return len(s.calls.bySlot)
}

// guestName is what the phones show for a visitor: the name they gave
// (made safe for a caller ID), else the widget's name.
func guestName(w Widget, x Session) string {
	n := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`"<>\;,`, r) {
			return -1
		}
		return r
	}, oneLine(x.Name))
	if n == "" {
		n = oneLine(w.Name)
	}
	return cut(n, 40)
}

// StartCall gives a visitor a grant for one call to the widget's call
// destination. A session has one grant at a time: a new one takes the place
// of one whose socket never opened, as after a hang-up before the call, and
// of one whose page is gone.
func (s *Service) StartCall(ctx context.Context, w Widget, x Session, v Visitor) (Grant, error) {
	if !s.CallOnline(ctx, w) {
		return Grant{}, ErrCallsOff
	}
	if x.EndedAt != nil {
		return Grant{}, ErrSessionEnded
	}
	wid, _ := ParseID(w.ID)
	sid, _ := ParseID(x.ID)
	dept, _ := ParseID(w.DepartmentID)
	now := s.now()
	s.calls.mu.Lock()
	s.calls.sweep(now, s.o.GrantTTL)
	unused := s.calls.ofSession(sid)
	if unused != nil && unused.opened && !unused.away {
		s.calls.mu.Unlock()
		return Grant{}, ErrBusy
	}
	slot := ""
	for n := 1; n <= w.Limits.CallsAtOnce; n++ {
		if g := s.calls.bySlot[SlotName(wid, n)]; g == nil || g == unused {
			slot = SlotName(wid, n)
			break
		}
	}
	if slot == "" {
		s.calls.mu.Unlock()
		return Grant{}, ErrBusy
	}
	if !s.limits.take("call|"+w.ID+"|"+addressKey(v.Address), w.Limits.CallsPerHour, time.Hour) {
		s.calls.mu.Unlock()
		return Grant{}, ErrRateLimited
	}
	if unused != nil {
		unused.finish()
		delete(s.calls.bySlot, unused.slot)
		delete(s.calls.byHash, unused.hash)
	}
	token := newToken()
	addrKey, _ := BlockAddress(v.Address)
	hash := HashToken(token)
	g := &grant{id: slot + "/" + hash, hash: hash, issued: now, slot: slot, widgetID: wid, sessionID: sid, departmentID: dept,
		addressKey: addrKey, origins: append([]string(nil), w.AllowedOrigins...), dest: *w.CallDestination, name: guestName(w, x),
		maxDuration: time.Duration(w.Limits.MaxCallSeconds) * time.Second, done: make(chan struct{})}
	s.calls.bySlot[slot] = g
	s.calls.byHash[g.hash] = g
	s.calls.mu.Unlock()
	if _, err := s.addMessage(ctx, s.o.DB, sid, DirectionSystem, "", "", CodeCallStarted, nil, 0); err == nil {
		s.notify(sid)
	}
	return s.grantFor(token, slot, now), nil
}

func (s *Service) grantFor(token, slot string, now time.Time) Grant {
	return Grant{Token: token, User: slot, Target: engine.GuestTarget, SocketPath: GuestSocketPath,
		ExpiresAt: httpx.TimeOf(now.Add(s.o.GrantTTL))}
}

// CallBack gives a visitor whose page or network was gone a new token for
// the socket of the call they are in. Without such a call it answers
// ErrCallOver. It starts no call, so the limit of calls does not count it.
func (s *Service) CallBack(x Session) (Grant, error) {
	sid, _ := ParseID(x.ID)
	now := s.now()
	s.calls.mu.Lock()
	defer s.calls.mu.Unlock()
	s.calls.sweep(now, s.o.GrantTTL)
	g := s.calls.ofSession(sid)
	if g == nil || !g.opened {
		return Grant{}, ErrCallOver
	}
	token := newToken()
	delete(s.calls.byHash, g.hash)
	g.hash, g.issued = HashToken(token), now
	s.calls.byHash[g.hash] = g
	return s.grantFor(token, g.slot, now), nil
}

// GuestCall is an opened grant, held by the guest socket.
type GuestCall struct {
	g *grant
	s *Service
}

// ID names the call: a second socket with the same one is the visitor who
// came back.
func (c *GuestCall) ID() string { return c.g.id }

// Away says whether the visitor's page is gone while the call goes on.
func (c *GuestCall) Away(away bool) {
	c.s.calls.mu.Lock()
	defer c.s.calls.mu.Unlock()
	c.g.away = away
}

// SIPUser is the slot's SIP user: the only From the socket lets through.
func (c *GuestCall) SIPUser() string { return c.g.slot }

// Ended is closed when the call ended or the grant was dropped.
func (c *GuestCall) Ended() <-chan struct{} { return c.g.done }

// Longest is the longest the call may last.
func (c *GuestCall) Longest() time.Duration { return c.g.maxDuration }

// Release frees the slot; the socket calls it when the call is over for it.
func (c *GuestCall) Release() { c.s.calls.remove(c.g) }

// OpenGrant takes a grant's token for the guest socket, once. The page's
// origin must be one of the widget's, and the address must not be blocked in
// the widget's department.
func (s *Service) OpenGrant(ctx context.Context, token, origin, address string) (*GuestCall, error) {
	if !ValidToken(token) {
		return nil, ErrSessionNotFound
	}
	hash := HashToken(token)
	now := s.now()
	s.calls.mu.Lock()
	s.calls.sweep(now, s.o.GrantTTL)
	g := s.calls.byHash[hash]
	if g == nil {
		s.calls.mu.Unlock()
		return nil, ErrSessionNotFound
	}
	n, ok := NormalizeOrigin(origin)
	found := false
	for _, o := range g.origins {
		if ok && o == n {
			found = true
		}
	}
	if !found {
		s.calls.mu.Unlock()
		return nil, ErrOriginRefused
	}
	dept := g.departmentID
	s.calls.mu.Unlock()

	if address != "" && s.o.DB != nil {
		blocked, err := s.IsBlocked(ctx, dept, address)
		if err != nil {
			return nil, err
		}
		if blocked {
			return nil, ErrBlocked
		}
	}

	s.calls.mu.Lock()
	defer s.calls.mu.Unlock()
	s.calls.sweep(s.now(), s.o.GrantTTL)
	g = s.calls.byHash[hash]
	if g == nil {
		return nil, ErrSessionNotFound
	}
	delete(s.calls.byHash, hash)
	g.returned = g.claimed
	g.hash, g.opened, g.away = "", true, false
	return &GuestCall{g: g, s: s}, nil
}

// ClaimGuest answers the call engine for a guest endpoint: the grant's
// destination, once, and only while its socket is open. A visitor who came
// back gets their own call, once each time.
func (s *Service) ClaimGuest(_ context.Context, resource string) (engine.Guest, bool) {
	s.calls.mu.Lock()
	defer s.calls.mu.Unlock()
	g := s.calls.bySlot[resource]
	if g == nil || !g.opened || g.claimed && !g.returned {
		return engine.Guest{}, false
	}
	back := g.claimed
	g.claimed, g.returned = true, false
	return engine.Guest{ID: g.id, Back: back, Name: g.name, DepartmentID: strconv.FormatInt(g.departmentID, 10),
		Destination: engine.Ref{Kind: engine.DestinationKind(g.dest.Kind), ID: g.dest.ID}, MaxDuration: g.maxDuration}, true
}

// GuestEnded ends the grant of a call that ended, not the one the slot
// has by then. It runs in the engine's loop and does not block.
func (s *Service) GuestEnded(id string) {
	slot, _, _ := strings.Cut(id, "/")
	s.calls.mu.Lock()
	g := s.calls.bySlot[slot]
	s.calls.mu.Unlock()
	if g != nil && g.id == id {
		go s.calls.remove(g)
	}
}

// Part writes the guest slots of every widget that offers calls into
// Asterisk's configuration.
type Part struct{ S *Service }

// Fill adds the guest endpoints.
func (p Part) Fill(ctx context.Context, m *pbx.Model) error {
	list, err := All(ctx, p.S.o.DB)
	if err != nil {
		return err
	}
	for _, w := range list {
		if !w.Enabled || !w.CallEnabled || w.CallDestination == nil {
			continue
		}
		id, _ := ParseID(w.ID)
		for n := 1; n <= w.Limits.CallsAtOnce; n++ {
			m.Asterisk.Guests = append(m.Asterisk.Guests, astconf.Guest{Name: SlotName(id, n), CallerName: "Website"})
		}
	}
	return nil
}

// Tune gives the call engine the guests.
func (s *Service) Tune(c *engine.Config) { c.Guests = s }
