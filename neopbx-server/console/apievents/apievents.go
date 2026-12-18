// Package apievents is the events socket of the call control API,
// /ws/api-events: a websocket for programs, opened with an API token in
// the Authorization header. It sends the live events (calls, device
// registrations, trunks, presence, the link to Asterisk) and the calls
// that wait at route points, each as an event of the webhook catalogue
// without its id, and only what the token may see: the account's grants
// under the token's permissions, as a request with the token gets them
// (docs/call-control.md).
//
// The socket checks its token every CheckEvery: a revoked or expired
// token, a disabled account or a change of the allow list closes it with
// 1008. Each event is its own frame, in the order it happened. A client
// that does not read fast enough loses events and gets {"type":"resync"}
// once, after which it reads the state again (GET
// /api/call-control/state).
package apievents

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/livepush"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ws"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/routepoints"
	"github.com/neodeskapp/neopbx/neopbx-server/webhooks"
)

// Path is the socket's address.
const Path = "/ws/api-events"

// Defaults of Options.
const (
	CheckEvery = 10 * time.Second
	// QueueSize is how many events wait for a slow client before it gets
	// resync instead.
	QueueSize = 1024
)

// CloseRefused is the close code when the token no longer passes.
const CloseRefused = 1008

// Auth runs the checks of a token socket; *authn.Service is one.
type Auth interface {
	OpenTokenSocket(r *http.Request) (authn.TokenSocket, string, bool)
	CheckTokenSocket(ctx context.Context, ts authn.TokenSocket) (authn.TokenSocket, string, bool)
	TokenSocketGrants(ctx context.Context, ts authn.TokenSocket) (*access.Grants, error)
}

var _ Auth = (*authn.Service)(nil)

// Options configure the service.
type Options struct {
	Bus  *events.Bus
	Auth Auth
	// Extension is the id of an account's extension, "" for none.
	Extension func(ctx context.Context, accountID int64) (string, error)
	// CheckEvery overrides the default (tests).
	CheckEvery time.Duration
}

// Frame is what the socket sends: an event of the webhook catalogue,
// without its id, or {"type":"resync"}.
type Frame struct {
	Type         string          `json:"type"`
	OccurredAt   *httpx.Time     `json:"occurred_at,omitempty"`
	DepartmentID *string         `json:"department_id,omitempty"`
	Data         json.RawMessage `json:"data,omitempty"`
}

// Item is an event with who may get it.
type Item struct {
	frame, unnamed []byte
	audience       live.Audience
	line           live.TrunkAccess
}

// Service holds the open sockets.
type Service struct {
	o       Options
	mu      sync.Mutex
	clients map[*client]struct{}
	// recheck asks every socket's watch to check now.
	recheck chan struct{}
}

// New makes the service. Register adds the socket, Run reads the bus.
func New(o Options) *Service {
	if o.CheckEvery <= 0 {
		o.CheckEvery = CheckEvery
	}
	if o.Extension == nil {
		o.Extension = func(context.Context, int64) (string, error) { return "", nil }
	}
	return &Service{o: o, clients: map[*client]struct{}{}, recheck: make(chan struct{})}
}

type client struct {
	out chan []byte
	mu  sync.Mutex
	g   *access.Grants
	ext string
	// lost is set when an event did not fit; the client gets resync.
	lost bool
}

func (c *client) who() (*access.Grants, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.g, c.ext
}

func (c *client) offer(it Item) {
	g, ext := c.who()
	if !livepush.Sees(it.audience, g, ext) {
		return
	}
	if it.unnamed != nil && !it.line.MayNameInCall(g) {
		it.frame = it.unnamed
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lost {
		return
	}
	select {
	case c.out <- it.frame:
	default:
		c.lost = true
		select {
		case <-c.out:
		default:
		}
		c.out <- resync
	}
}

var resync = []byte(`{"type":"resync"}`)

// Register adds the socket.
func (s *Service) Register(reg *ws.Registry) { reg.Handle(Path, s.serve) }

func (s *Service) serve(u *ws.Upgrade) {
	if !u.CheckOrigin() {
		return
	}
	ts, reason, ok := s.o.Auth.OpenTokenSocket(u.R)
	if !ok {
		switch reason {
		case authn.SocketRefusedAddress:
			u.Refuse(http.StatusForbidden)
		case authn.SocketRefusedNoAnswer:
			u.Refuse(http.StatusServiceUnavailable)
		default:
			u.Refuse(http.StatusUnauthorized)
		}
		return
	}
	ctx := u.R.Context()
	g, err := s.o.Auth.TokenSocketGrants(ctx, ts)
	if err != nil {
		u.Refuse(http.StatusServiceUnavailable)
		return
	}
	ext, err := s.ownExtension(ctx, g, ts.AccountID)
	if err != nil {
		u.Refuse(http.StatusServiceUnavailable)
		return
	}
	conn, ok := u.Accept(ws.AcceptOptions{Kind: "api-events"})
	if !ok {
		return
	}
	defer conn.Wait()
	c := &client{out: make(chan []byte, QueueSize), g: g, ext: ext}
	s.mu.Lock()
	s.clients[c] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.clients, c)
		s.mu.Unlock()
	}()
	go s.write(conn, c)
	go s.watch(conn, c, ts)
	if err := conn.Discard(); err != nil {
		logging.Logf("apievents", "api events: %v", err)
	}
}

// write sends the client's frames until the socket ends.
func (s *Service) write(conn *ws.Conn, c *client) {
	for {
		select {
		case <-conn.Context().Done():
			return
		case b := <-c.out:
			if string(b) == string(resync) {
				c.mu.Lock()
				c.lost = false
				c.mu.Unlock()
			}
			conn.SendText(string(b))
		}
	}
}

// recheckAll wakes every socket's watch, without waiting for one that is
// busy checking.
func (s *Service) recheckAll(ctx context.Context) {
	s.mu.Lock()
	n := len(s.clients)
	s.mu.Unlock()
	for range n {
		select {
		case s.recheck <- struct{}{}:
		case <-ctx.Done():
			return
		case <-time.After(100 * time.Millisecond):
			return
		}
	}
}

// watch checks the token every CheckEvery and when asked (recheckAll), and
// takes the account's current grants and extension.
func (s *Service) watch(conn *ws.Conn, c *client, ts authn.TokenSocket) {
	tick := time.NewTicker(s.o.CheckEvery)
	defer tick.Stop()
	for {
		select {
		case <-conn.Context().Done():
			return
		case <-tick.C:
		case <-s.recheck:
		}
		ctx, cancel := context.WithTimeout(conn.Context(), 5*time.Second)
		now, reason, ok := s.o.Auth.CheckTokenSocket(ctx, ts)
		if !ok {
			cancel()
			if reason == authn.SocketRefusedNoAnswer {
				continue
			}
			conn.Close(CloseRefused, "token refused")
			return
		}
		g, gerr := s.o.Auth.TokenSocketGrants(ctx, now)
		var ext string
		var eerr error
		if gerr == nil {
			ext, eerr = s.ownExtension(ctx, g, now.AccountID)
		}
		cancel()
		if gerr == nil && eerr == nil {
			c.mu.Lock()
			c.g, c.ext = g, ext
			c.mu.Unlock()
		}
	}
}

// Clients counts the open sockets.
func (s *Service) Clients() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.clients)
}

// Run reads the bus until ctx ends.
func (s *Service) Run(ctx context.Context) {
	if s.o.Bus == nil {
		return
	}
	liveSub := s.o.Bus.SubscribeBuffered(live.BusType, 4096)
	defer s.o.Bus.Unsubscribe(liveSub)
	offers := s.o.Bus.SubscribeBuffered(routepoints.BusType, 256)
	defer s.o.Bus.Unsubscribe(offers)
	// A move between companies or a settings change takes effect on open
	// sockets at once (#766), not at their next check
	moved := s.o.Bus.Subscribe(events.TypeAccessChanged)
	defer s.o.Bus.Unsubscribe(moved)
	settings := s.o.Bus.Subscribe(events.TypeSettingsChanged)
	defer s.o.Bus.Unsubscribe(settings)
	for {
		select {
		case <-ctx.Done():
			return
		case <-moved.Ch:
			s.recheckAll(ctx)
		case <-settings.Ch:
			s.recheckAll(ctx)
		case ev, ok := <-liveSub.Ch:
			if !ok {
				return
			}
			if m, ok := ev.Payload.(*live.Message); ok {
				s.Handle(FromLive(m))
			}
		case ev, ok := <-offers.Ch:
			if !ok {
				return
			}
			if o, ok := ev.Payload.(*routepoints.Offer); ok {
				s.Handle(FromOffer(o))
			}
		}
	}
}

// ownExtension is the extension whose events the socket gets without a
// permission: none for a scoped token, which sees only what its
// permissions reach (#354).
func (s *Service) ownExtension(ctx context.Context, g *access.Grants, accountID int64) (string, error) {
	if !g.ActsForSelf() {
		return "", nil
	}
	return s.o.Extension(ctx, accountID)
}

// Handle offers an event to every socket that may see it.
func (s *Service) Handle(it Item) {
	if it.frame == nil {
		return
	}
	s.mu.Lock()
	list := make([]*client, 0, len(s.clients))
	for c := range s.clients {
		list = append(list, c)
	}
	s.mu.Unlock()
	for _, c := range list {
		c.offer(it)
	}
}

func frameOf(typ string, at httpx.Time, dept string, data any) []byte {
	raw, err := json.Marshal(data)
	if err != nil {
		return nil
	}
	b, err := json.Marshal(Frame{Type: typ, OccurredAt: &at, DepartmentID: &dept, Data: raw})
	if err != nil {
		return nil
	}
	return b
}

// FromLive is a live message as the socket sends it.
func FromLive(m *live.Message) Item {
	var data any
	dept := ""
	switch {
	case m.Call != nil:
		data, dept = m.Call, m.Call.DepartmentID
	case m.Device != nil:
		data, dept = m.Device, m.Device.DepartmentID
	case m.Trunk != nil:
		data = m.Trunk
	case m.Extension != nil:
		data, dept = m.Extension, m.Extension.DepartmentID
	case m.Link != nil:
		data = m.Link
	default:
		return Item{}
	}
	item := Item{frame: frameOf(m.Type, m.At, dept, data), audience: m.Audience}
	if m.Call != nil && m.Call.TrunkName != "" {
		call := *m.Call
		call.TrunkName = ""
		item.unnamed = frameOf(m.Type, m.At, dept, call)
		item.line = m.CallLine
	}
	return item
}

// FromOffer is a call at a route point as the socket sends it: to
// whoever holds call.control in the route point's department.
func FromOffer(o *routepoints.Offer) Item {
	return Item{frame: frameOf(webhooks.TypeRoutePointOffered, o.At, strconv.FormatInt(o.Department, 10), o.Call),
		audience: live.Audience{Permission: "call.control", Department: o.Department}}
}
