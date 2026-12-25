// Package ari implements asterisk.Port against Asterisk's REST Interface
// (ARI) as Asterisk 24 offers it.
//
// The client opens the event WebSocket to Asterisk (GET /ari/events with
// app=neopbx) and sends every command as a plain HTTP request to the same
// HTTP server, which listens on 127.0.0.1 only (decision P8).
//
// Why this way, and not ARI's newer options:
//
//   - REST over the WebSocket (requests as RESTRequest messages on the
//     event socket) would save the HTTP connection, but it cannot carry
//     binary bodies (recordings), it needs request ids matched by hand,
//     and every command would wait while the socket reconnects. HTTP
//     keeps commands independent of the event stream and gives each one
//     its own timeout.
//   - Outbound WebSockets (Asterisk connects to the application) would
//     need a listener and a second set of credentials in the Go server
//     and more generated configuration in Asterisk, for no gain on a
//     single host. Per-call connections would also make every call
//     depend on a new connection.
//
// # Connection rule
//
// Run keeps the WebSocket open. When it breaks, the stream gets
// ConnectionLost and Run dials again with a growing pause: from MinBackoff
// to MaxBackoff, but at most ConnectPauseMax while Asterisk does not take
// the connection at all, so the server is back within seconds of Asterisk
// (#2357). After each successful dial it subscribes the application
// to the configured event sources again and sends ConnectionRestored. When
// Asterisk refuses the subscription (it refuses endpoint:PJSIP while there
// is no PJSIP endpoint), Run tries again with a growing pause while the
// connection lasts.
//
// When another client registers the application, Asterisk sends
// ApplicationReplaced and from then on sends that client the events. Run
// passes the event on, closes its socket, sends ConnectionLost with
// ErrReplaced and connects again after MaxBackoff, so two server processes
// that both run do not take the application from each other every moment.
//
// The other client may be gone, though: an Asterisk that stalled also
// answers a dial the client, or a server before it, gave up, and gives that
// closed connection the application (#2520). So every connection registers a
// second application, neopbx-holder, which nothing uses. Asterisk removes it
// as soon as the connection that holds it is closed, while neopbx stays for
// its channels and subscriptions. A replaced client asks for it and connects
// again at once when it is gone.
// The pause before a reconnect starts at MinBackoff again only after a
// connection stayed up for MaxBackoff.
//
// Asterisk keeps the application's channels and bridges while no client
// is connected: bridged calls go on talking, events in between are lost,
// and the engine checks its calls against Asterisk after the reconnect.
// Channels that would enter the application while it is gone fail out of
// Stasis() and take the failsafe dialplan.
package ari

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// ErrReplaced is the error of the ConnectionLost the client sends after
// Asterisk gave the application to another client (ApplicationReplaced).
var ErrReplaced = errors.New("ari: another client took over the application")

// Config says where Asterisk is and how to connect.
type Config struct {
	// URL is ARI's base URL, such as http://127.0.0.1:8088/ari.
	URL string
	// Username and Password are the ARI user's credentials.
	Username string
	Password string
	// App is the Stasis application. The default is asterisk.AppName.
	App string
	// Subscriptions are event sources the application subscribes to
	// after every connect. The default is endpoint:PJSIP, which brings
	// EndpointStateChange and ContactStatusChange for every PJSIP
	// endpoint.
	Subscriptions []string
	// HTTPClient sends the REST requests. The default has no timeout of
	// its own; each operation's context limits it, and RequestTimeout
	// limits a request whose context has no deadline. Its idle
	// connections close after IdleTimeout, before Asterisk closes them.
	HTTPClient *http.Client
	// RequestTimeout limits every REST request whose context has no
	// deadline of its own, and each clean-up request the client sends by
	// itself (see Originate). No request waits for Asterisk without a
	// deadline. The default is ten seconds.
	RequestTimeout time.Duration
	// Logger gets connection problems. Nil means slog.Default.
	Logger *slog.Logger
	// Clock times the pauses between reconnects. Nil means the real
	// clock.
	Clock clock.Clock
	// MinBackoff and MaxBackoff bound the pause between reconnects. The
	// defaults are 500 ms and 30 s. A dial Asterisk does not take waits at
	// most ConnectPauseMax.
	MinBackoff time.Duration
	MaxBackoff time.Duration
	// PingInterval is how often the client pings Asterisk over the
	// WebSocket; a ping without an answer within the interval drops the
	// connection. The default is 15 s.
	PingInterval time.Duration
	// EventBuffer is the size of the event channel. The default is 1024.
	// When the channel is full the client stops reading from Asterisk
	// until there is room, so no event is dropped.
	EventBuffer int
}

// Client is an ARI connection. Make one with New and start Run.
type Client struct {
	cfg    Config
	base   *url.URL
	http   *http.Client
	log    *slog.Logger
	clock  clock.Clock
	events chan asterisk.Event
	// kick wakes a waiting resubscribe at once (Resubscribe).
	kick chan struct{}

	mu      sync.Mutex
	running bool
	// over is closed when Run ended.
	over chan struct{}
	// eventsUp is true while the event connection is up and its events
	// reach the client.
	eventsUp atomic.Bool
	// dialFor is how long a dial of the event connection may take.
	dialFor time.Duration
	// starting holds, per channel Originate made and has not dialled yet,
	// a channel that closes when the channel's StasisStart arrives.
	startMu  sync.Mutex
	starting map[asterisk.ChannelID]chan struct{}
}

var _ asterisk.Port = (*Client)(nil)

// New checks the configuration and returns a client. It does not
// connect; Run does.
func New(cfg Config) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(cfg.URL, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("ari: URL %q is not an http or https URL", cfg.URL)
	}
	if cfg.App == "" {
		cfg.App = asterisk.AppName
	}
	if cfg.Subscriptions == nil {
		cfg.Subscriptions = []string{"endpoint:PJSIP"}
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Transport: newTransport()}
	}
	if cfg.RequestTimeout <= 0 {
		cfg.RequestTimeout = 10 * time.Second
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Clock == nil {
		cfg.Clock = clock.Real()
	}
	if cfg.MinBackoff <= 0 {
		cfg.MinBackoff = 500 * time.Millisecond
	}
	if cfg.MaxBackoff < cfg.MinBackoff {
		cfg.MaxBackoff = 30 * time.Second
		if cfg.MaxBackoff < cfg.MinBackoff {
			cfg.MaxBackoff = cfg.MinBackoff
		}
	}
	if cfg.PingInterval <= 0 {
		cfg.PingInterval = 15 * time.Second
	}
	if cfg.EventBuffer <= 0 {
		cfg.EventBuffer = 1024
	}
	return &Client{
		cfg:    cfg,
		base:   u,
		http:   cfg.HTTPClient,
		log:    cfg.Logger,
		clock:  cfg.Clock,
		events: make(chan asterisk.Event, cfg.EventBuffer),
		kick:   make(chan struct{}, 1),

		dialFor: 10 * time.Second,
	}, nil
}

// ended is closed once Run ended; nil, which never is, before it ran.
func (c *Client) ended() <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.over
}

// Events returns the event stream.
func (c *Client) Events() <-chan asterisk.Event { return c.events }

// Run keeps the event connection up until ctx ends, then returns nil. It
// may run once at a time.
func (c *Client) Run(ctx context.Context) error {
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return errors.New("ari: Run is already running")
	}
	c.running, c.over = true, make(chan struct{})
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.running = false
		close(c.over)
		c.mu.Unlock()
	}()

	up := true // as the stream's reader assumes before the first event
	backoff := c.cfg.MinBackoff
	// failingSince is when the dials began to fail, and logged when that
	// was last logged
	var failingSince, logged time.Time
	// stood: Asterisk stood still for a dial since the last connection, so the
	// next one may bring no events (hearsNothing). hurried: one was replaced for
	// that at once, and none has brought an event since. A machine that is only
	// slow is not hurried again until then
	stood, hurried := false, false
	for {
		dialled := c.clock.Now()
		conn, err := c.dial(ctx)
		stood = stood || errors.Is(err, context.DeadlineExceeded) || c.clock.Now().Sub(dialled) >= stoodStill
		if ctx.Err() != nil {
			if conn != nil {
				conn.CloseNow()
			}
			return nil
		}
		if err != nil {
			pause := min(backoff, ConnectPauseMax)
			now := c.clock.Now()
			switch {
			case failingSince.IsZero():
				failingSince, logged = now, now
				c.log.Warn("could not connect to Asterisk", "err", err, "retry_ms", pause.Milliseconds())
			case now.Sub(logged) >= connectLogEvery:
				logged = now
				c.log.Warn("still cannot connect to Asterisk", "err", err, "for_s", int(now.Sub(failingSince).Seconds()), "retry_ms", pause.Milliseconds())
			}
			if up {
				up = false
				if !c.emit(ctx, asterisk.ConnectionLost{At: c.at(), Err: err}) {
					return nil
				}
			}
			if !c.sleep(ctx, pause) {
				return nil
			}
			backoff = min(backoff*2, c.cfg.MaxBackoff)
			continue
		}
		failingSince = time.Time{}
		connectedAt := c.clock.Now()
		subscribed := c.subscribe(ctx, true)
		up = true
		c.eventsUp.Store(true)
		if !c.emit(ctx, asterisk.ConnectionRestored{At: c.at()}) {
			conn.CloseNow()
			return nil
		}
		soon := stood && !hurried
		stood = false
		heard, err := c.read(ctx, conn, subscribed, soon)
		if heard {
			hurried = false
		}
		c.eventsUp.Store(false)
		conn.CloseNow()
		if ctx.Err() != nil {
			return nil
		}
		up = false
		pause := c.cfg.MinBackoff
		if c.clock.Now().Sub(connectedAt) < c.cfg.MaxBackoff {
			// A connection that broke soon after it was made: keep the
			// pause growing, so a server that is refused or replaced again
			// and again does not hammer Asterisk.
			pause = backoff
			backoff = min(backoff*2, c.cfg.MaxBackoff)
		} else {
			backoff = c.cfg.MinBackoff
		}
		replaced := errors.Is(err, ErrReplaced)
		if replaced {
			c.log.Error("another client took over the Asterisk application; connecting again once it is gone, or later", "app", c.cfg.App, "retry_ms", c.cfg.MaxBackoff.Milliseconds())
		} else {
			c.log.Warn("lost the connection to Asterisk", "err", err)
		}
		if !c.emit(ctx, asterisk.ConnectionLost{At: c.at(), Err: err}) {
			return nil
		}
		if replaced {
			if !c.waitForHolder(ctx) {
				return nil
			}
			continue
		}
		if errors.Is(err, errDeaf) {
			// Asterisk is there: a pause that grew while it was not is over
			pause = min(pause, ConnectPauseMax)
			if soon && !heard {
				// A call between devices waits some five seconds for the server
				// (astconf.ServerWaitTries): hardly a pause on top, once
				hurried = true
				pause = min(pause, replacePause)
			}
		}
		if !c.sleep(ctx, pause) {
			return nil
		}
	}
}

func (c *Client) at() asterisk.At { return asterisk.At{At: c.clock.Now().UTC()} }

// emit sends an event, waiting for room. It reports false when ctx ended.
func (c *Client) emit(ctx context.Context, ev asterisk.Event) bool {
	select {
	case c.events <- ev:
		return true
	case <-ctx.Done():
		return false
	}
}

func (c *Client) sleep(ctx context.Context, d time.Duration) bool {
	t := c.clock.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C():
		return true
	case <-ctx.Done():
		return false
	}
}

// holderSuffix makes the name of the application that lives exactly as long
// as the connection that holds the client's application.
const holderSuffix = "-holder"

// waitForHolder waits until the client that took the application over is
// gone, but at most MaxBackoff. It reports false when ctx ended.
func (c *Client) waitForHolder(ctx context.Context) bool {
	until := c.clock.Now().Add(c.cfg.MaxBackoff)
	pause := c.cfg.MinBackoff
	for {
		if !c.sleep(ctx, min(pause, until.Sub(c.clock.Now()))) {
			return false
		}
		left := until.Sub(c.clock.Now())
		if left <= 0 {
			return true
		}
		hctx, cancel := context.WithTimeout(ctx, left)
		err := c.do(hctx, "get application", http.MethodGet, "applications/"+seg(c.cfg.App+holderSuffix), nil, nil, nil, nil)
		cancel()
		if errors.Is(err, asterisk.ErrNotFound) {
			c.log.Info("the client that took over the Asterisk application is gone; connecting again", "app", c.cfg.App)
			return true
		}
		pause = min(pause*2, ConnectPauseMax)
	}
}

// dial opens the event WebSocket.
func (c *Client) dial(ctx context.Context) (*websocket.Conn, error) {
	u := *c.base
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	default:
		u.Scheme = "ws"
	}
	u.Path += "/events"
	u.RawQuery = url.Values{"app": {c.cfg.App + "," + c.cfg.App + holderSuffix}, "subscribeAll": {"false"}}.Encode()
	h := http.Header{}
	h.Set("Authorization", basicAuth(c.cfg.Username, c.cfg.Password))
	dctx, cancel := context.WithTimeout(ctx, c.dialFor)
	defer cancel()
	conn, resp, err := websocket.Dial(dctx, u.String(), &websocket.DialOptions{HTTPClient: c.http, HTTPHeader: h})
	if err != nil {
		if resp != nil {
			return nil, fmt.Errorf("ari: events: HTTP %d: %w", resp.StatusCode, err)
		}
		return nil, fmt.Errorf("ari: events: %w", err)
	}
	conn.SetReadLimit(4 << 20)
	return conn, nil
}

// ConnectPauseMax is the longest pause between two dials Asterisk does not
// take. While the engine is not connected, Asterisk sends every call between
// devices to its failsafe, which refuses it, although the devices register
// and show as ready: an Asterisk that is back must not wait for a pause that
// grew while it was away.
const ConnectPauseMax = 2 * time.Second

// connectLogEvery is how often a dial that keeps failing is logged again.
const connectLogEvery = time.Minute

// appWait is how long the client waits for Asterisk to register the
// application of a new event connection.
const appWait = 2 * time.Second

// subscribe subscribes the application to the configured event sources
// and reports whether that worked. Asterisk 24 refuses endpoint:PJSIP with
// 422 while no PJSIP endpoint exists, as on a new server without devices.
//
// Asterisk answers the event WebSocket's upgrade before it registers the
// application, and refuses the subscription with 404 until then. A channel
// sent to the application in that time gets no StasisStart, so the client
// tries again for up to appWait before it reports the connection (#326).
func (c *Client) subscribe(ctx context.Context, warn bool) bool {
	if len(c.cfg.Subscriptions) == 0 {
		return true
	}
	q := url.Values{"eventSource": {strings.Join(c.cfg.Subscriptions, ",")}}
	until := time.Now().Add(appWait)
	pause := 5 * time.Millisecond
	for {
		sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := c.do(sctx, "subscribe", http.MethodPost, "applications/"+seg(c.cfg.App)+"/subscription", q, nil, nil, nil)
		cancel()
		if err == nil {
			return true
		}
		if errors.Is(err, asterisk.ErrNotFound) && time.Now().Add(pause).Before(until) {
			select {
			case <-time.After(pause):
			case <-ctx.Done():
				return false
			}
			pause = min(pause*2, 100*time.Millisecond)
			continue
		}
		switch {
		case !warn:
		case noEventSource(err):
			// Expected on a server without devices and lines (#175).
			c.log.Info("no PJSIP endpoint yet: registration events start once the first device or line is set up",
				"sources", c.cfg.Subscriptions)
		default:
			c.log.Warn("could not subscribe to event sources; trying again while connected", "sources", c.cfg.Subscriptions, "err", err)
		}
		return false
	}
}

// resubscribe tries the subscription again until it works or ctx ends, so
// registration events start once the first PJSIP endpoint exists. It tries
// at once when Resubscribe is called, as after a change of Asterisk's
// configuration, and otherwise with a pause that grows to five times
// MaxBackoff: each refusal is a line in Asterisk's log (#175).
func (c *Client) resubscribe(ctx context.Context) {
	pause := c.cfg.MinBackoff
	for {
		if !c.sleepOrKick(ctx, pause) {
			return
		}
		if c.subscribe(ctx, false) {
			c.log.Info("subscribed to event sources", "sources", c.cfg.Subscriptions)
			return
		}
		pause = min(pause*2, 5*c.cfg.MaxBackoff)
	}
}

// Resubscribe asks a connection whose subscription Asterisk refused to try
// again now: the pbx service calls it after each apply, which may have
// made the first PJSIP endpoint. It does nothing otherwise.
func (c *Client) Resubscribe() {
	select {
	case c.kick <- struct{}{}:
	default:
	}
}

// The client asks Asterisk for hearEvent (hearsNothing) hearFirst
// after it connected and then every hearEvery, and waits hearWait for it. Right
// after Asterisk stood still it waits hearSoon until the first one came: that is
// when a connection is deaf, and Asterisk refuses calls between devices after some
// five seconds without the server.
const (
	hearEvery = 5 * time.Second
	hearFirst = 500 * time.Millisecond
	hearWait  = 2 * time.Second
	hearSoon  = 500 * time.Millisecond
)

// replacePause is between the end of a connection without events and the next dial
// after Asterisk stood still. Asterisk switches an application off by its name as a
// connection ends: one that registers before that would be without events too
// (#2841).
const replacePause = 100 * time.Millisecond

// stoodStill is how long a dial takes when Asterisk stood still; else it takes
// milliseconds.
const stoodStill = time.Second

// hearEvent is the name of that event, which nothing else uses.
const hearEvent = "neopbx-hears"

// errDeaf is a connection that is up and brings no events.
var errDeaf = errors.New("ari: Asterisk no longer sends events on this connection")

// hearing is what the reader of an event connection tells hearsNothing.
type hearing struct {
	// heard gets one for an event the client asked for.
	heard chan struct{}
	// once is set when the first of them came.
	once atomic.Bool
	// waitsSince is how long after start the reader began to wait for the
	// next message; 0 while it handles one. Against start, so that a step of
	// the machine's clock changes no wait.
	waitsSince atomic.Int64
	start      time.Time
}

// note takes an event the client asked for off the stream.
func (h *hearing) note(data []byte) bool {
	if !bytes.Contains(data, []byte(hearEvent)) {
		return false
	}
	var ev struct {
		Type string `json:"type"`
		Name string `json:"eventname"`
	}
	if json.Unmarshal(data, &ev) != nil || ev.Type != "ChannelUserevent" || ev.Name != hearEvent {
		return false
	}
	select {
	case h.heard <- struct{}{}:
	default:
	}
	return true
}

// hearsNothing reports that Asterisk sends no events on the client's event
// connection although it is up; false once ctx ends. It happens after Asterisk
// stood still for longer than a dial waits: it then takes the abandoned
// connection and the new one at once, and the end of the abandoned one switches
// off the application of both. Nothing is said on the new connection, so
// without this look the engine would hear of no hang-up and no new call until
// it broke.
//
// Asterisk removes an application that is switched off only once it has no
// channel, bridge or endpoint left, and answers questions about it until then as
// if it were in use (#3013). So the client does not ask whether the application
// is there (#2841) but for an event, and looks whether it comes. The connection
// is deaf when two in a row do not come while nothing else does either: events
// that wait their turn behind others are late, not lost.
// With soon it does not wait long for the first one.
func (c *Client) hearsNothing(ctx context.Context, h *hearing, soon bool) bool {
	pause, wait, missed := hearFirst, hearWait, 0
	if soon {
		wait = hearSoon
	}
	for {
		if !c.sleep(ctx, pause) {
			return false
		}
		pause = hearEvery
		actx, cancel := context.WithTimeout(ctx, hearEvery)
		err := c.do(actx, "ask for an event", http.MethodPost, "events/user/"+hearEvent, url.Values{"application": {c.cfg.App}}, nil, nil, nil)
		cancel()
		switch {
		case ctx.Err() != nil:
			return false
		case errors.Is(err, asterisk.ErrNotFound):
			return true
		case err != nil:
			// Asterisk does not answer: the ping looks after that. Later on
			// the connection is no new one any more
			wait = hearWait
			continue
		case c.hears(ctx, h, wait):
			h.once.Store(true)
			missed, wait = 0, hearWait
			continue
		}
		if missed++; missed == 2 {
			return ctx.Err() == nil
		}
		pause = 0
	}
}

// hears waits for the event; a late one to an earlier request counts too. It
// reports false when the reader waited that long for a message and none came, and
// when ctx ended.
func (c *Client) hears(ctx context.Context, h *hearing, wait time.Duration) bool {
	asked := c.clock.Now()
	for left := wait; left > 0; {
		t := c.clock.NewTimer(left)
		select {
		case <-h.heard:
			t.Stop()
			return true
		case <-ctx.Done():
			t.Stop()
			return false
		case <-t.C():
		}
		left = wait
		if since := h.waitsSince.Load(); since != 0 {
			quiet := h.start.Add(time.Duration(since))
			if quiet.Before(asked) {
				quiet = asked
			}
			left -= c.clock.Now().Sub(quiet)
		}
	}
	return false
}

// sleepOrKick is sleep that a Resubscribe ends early.
func (c *Client) sleepOrKick(ctx context.Context, d time.Duration) bool {
	t := c.clock.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C():
		return true
	case <-c.kick:
		return true
	case <-ctx.Done():
		return false
	}
}

// noEventSource reports Asterisk's refusal of a subscription to a source
// that does not exist yet, such as endpoint:PJSIP without any endpoint.
func noEventSource(err error) bool {
	return errors.Is(err, asterisk.ErrInvalid) && strings.Contains(strings.ToLower(err.Error()), "does not exist")
}

// read reads events until the connection breaks or ctx ends. A ping
// that gets no answer within PingInterval breaks the connection. When ctx
// ends the client closes with a close frame (status 1000), so Asterisk
// sees the application leave normally and not a socket that broke. heard says
// that an event the client asked for came; with soon it waits only a moment for
// the first one (hearsNothing).
func (c *Client) read(ctx context.Context, conn *websocket.Conn, subscribed, soon bool) (heard bool, err error) {
	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	closed := make(chan struct{})
	stopClose := context.AfterFunc(ctx, func() {
		defer close(closed)
		_ = conn.Close(websocket.StatusNormalClosure, "")
	})
	defer func() {
		if !stopClose() {
			<-closed
		}
	}()
	var wg sync.WaitGroup
	if !subscribed {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.resubscribe(rctx)
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		t := c.clock.NewTicker(c.cfg.PingInterval)
		defer t.Stop()
		for {
			select {
			case <-rctx.Done():
				return
			case <-t.C():
				pctx, pcancel := context.WithTimeout(rctx, c.cfg.PingInterval)
				err := conn.Ping(pctx)
				pcancel()
				if err != nil && rctx.Err() == nil {
					c.log.Warn("Asterisk did not answer a ping", "err", err)
					conn.CloseNow()
					return
				}
			}
		}
	}()
	h := &hearing{heard: make(chan struct{}, 1), start: c.clock.Now()}
	var deaf atomic.Bool
	wg.Add(1)
	go func() {
		defer wg.Done()
		if c.hearsNothing(rctx, h, soon) {
			deaf.Store(true)
			conn.CloseNow()
		}
	}()
	defer wg.Wait()
	defer cancel()
	var recent recentMessages
	for {
		// The read itself is not cancelled: a cancelled read drops the
		// connection without a close frame. The close above ends it.
		h.waitsSince.Store(max(1, int64(c.clock.Now().Sub(h.start))))
		typ, data, err := conn.Read(context.WithoutCancel(rctx))
		h.waitsSince.Store(0)
		if err != nil {
			if deaf.Load() {
				return h.once.Load(), errDeaf
			}
			return h.once.Load(), err
		}
		if typ != websocket.MessageText {
			continue
		}
		if h.note(data) || recent.seen(data) {
			continue
		}
		ev, err := decodeEvent(data)
		if err != nil {
			c.log.Warn("could not read an Asterisk event", "err", err)
			continue
		}
		if ev == nil {
			continue
		}
		if st, ok := ev.(asterisk.StasisStart); ok {
			c.started(st.Channel.ID)
		}
		if !c.emit(rctx, ev) {
			return h.once.Load(), rctx.Err()
		}
		if _, ok := ev.(asterisk.ApplicationReplaced); ok {
			// Asterisk sends this connection nothing more.
			return h.once.Load(), ErrReplaced
		}
	}
}

// dedupWindow is how many messages of a connection recentMessages
// remembers.
const dedupWindow = 4096

// recentMessages remembers the last messages of a connection, so the
// second copy of an event is dropped. Asterisk 24 sends every event of a
// channel in the application twice: once for the channel and once for its
// PJSIP endpoint, because the application also subscribes to endpoint:PJSIP
// for registration events. Both copies are the same message, byte for
// byte; two different events always differ at least in their contents or
// their timestamps' milliseconds.
//
// The two copies come through two different forwards in Asterisk, and
// nothing keeps them next to each other: with many calls at once, other
// messages come between them (#139). So the window is large, and keeps a
// SHA-256 of each message instead of the message.
type recentMessages struct {
	sums  map[[sha256.Size]byte]struct{}
	order [][sha256.Size]byte
	next  int
}

// seen reports whether msg is one of the last dedupWindow messages, and
// remembers it when it is not.
func (r *recentMessages) seen(msg []byte) bool {
	sum := sha256.Sum256(msg)
	if _, ok := r.sums[sum]; ok {
		return true
	}
	if r.sums == nil {
		r.sums = make(map[[sha256.Size]byte]struct{}, dedupWindow)
	}
	if len(r.order) < dedupWindow {
		r.order = append(r.order, sum)
	} else {
		delete(r.sums, r.order[r.next])
		r.order[r.next] = sum
		r.next = (r.next + 1) % dedupWindow
	}
	r.sums[sum] = struct{}{}
	return false
}

func basicAuth(user, pass string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
}

// seg escapes one path segment.
func seg(s string) string { return url.PathEscape(s) }

// do sends one REST request. path is relative to the base URL with each
// segment escaped (seg). body, when not nil, is sent as JSON; out,
// when not nil, receives the JSON answer. overrides maps HTTP statuses to
// error kinds where an operation's statuses differ from the usual
// meaning.
func (c *Client) do(ctx context.Context, op, method, path string, q url.Values, body, out any, overrides map[int]error) error {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.cfg.RequestTimeout)
		defer cancel()
	}
	target := c.base.String() + "/" + path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	var payload []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return &asterisk.Error{Op: op, Kind: asterisk.ErrInvalid, Err: err}
		}
		payload = b
	}
	rule, again := repeatOf(op, method)
	repeated := false
	var resp *http.Response
	for {
		var rd io.Reader
		if payload != nil {
			rd = bytes.NewReader(payload)
		}
		// Whether the connection served a request before and whether any
		// of the answer came: a reused connection that closes before the
		// answer is Asterisk closing it as idle (repeat.go)
		// The trace runs on the transport's goroutines
		var reused, answered atomic.Bool
		trace := &httptrace.ClientTrace{
			GotConn:              func(i httptrace.GotConnInfo) { reused.Store(i.Reused) },
			GotFirstResponseByte: func() { answered.Store(true) },
		}
		req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), method, target, rd)
		if err != nil {
			return &asterisk.Error{Op: op, Kind: asterisk.ErrInvalid, Err: err}
		}
		req.Header.Set("Authorization", basicAuth(c.cfg.Username, c.cfg.Password))
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err = c.http.Do(req)
		if err == nil {
			break
		}
		if again && !repeated && reused.Load() && !answered.Load() && ctx.Err() == nil && closedUnder(err) {
			// Once more, on a new connection
			repeated = true
			c.http.CloseIdleConnections()
			c.log.Debug("Asterisk closed the connection under a request; sending it again", "op", op, "err", err)
			continue
		}
		var ue *url.Error
		if errors.As(err, &ue) {
			// Its text names the whole address, and the query may hold a
			// door's code
			err = ue.Err
		}
		return &asterisk.Error{Op: op, Kind: asterisk.ErrUnavailable, Err: err}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrUnavailable, Err: err}
	}
	if repeated && rule.isDone(resp.StatusCode, data) {
		// Only on the repeat after a connection failure: the first request
		// went through before its connection closed. A first request's
		// 404 or 422 stays an error below.
		if rule.get && out != nil {
			if at := createdAt(path, q); at != "" {
				return c.do(ctx, op, http.MethodGet, at, nil, nil, out, nil)
			}
		}
		return nil
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if out != nil && len(bytes.TrimSpace(data)) > 0 {
			if err := json.Unmarshal(data, out); err != nil {
				return &asterisk.Error{Op: op, Kind: asterisk.ErrFailed, Status: resp.StatusCode, Message: "unreadable answer", Err: err}
			}
		}
		return nil
	}
	var msg struct {
		Message string `json:"message"`
		Error   string `json:"error"`
	}
	_ = json.Unmarshal(data, &msg)
	m := msg.Message
	if m == "" {
		m = msg.Error
	}
	return &asterisk.Error{Op: op, Kind: kindFor(resp.StatusCode, m, overrides), Status: resp.StatusCode, Message: m}
}

// kindFor maps an ARI status to an error kind.
func kindFor(status int, message string, overrides map[int]error) error {
	if k, ok := overrides[status]; ok {
		return k
	}
	lower := strings.ToLower(message)
	switch status {
	case http.StatusBadRequest:
		return asterisk.ErrInvalid
	case http.StatusNotFound:
		return asterisk.ErrNotFound
	case http.StatusConflict:
		if strings.Contains(lower, "not in") && strings.Contains(lower, "stasis application") {
			return asterisk.ErrNotInApplication
		}
		return asterisk.ErrConflict
	case http.StatusPreconditionFailed:
		return asterisk.ErrInvalidState
	case http.StatusUnprocessableEntity:
		return asterisk.ErrInvalid
	case http.StatusNotImplemented:
		return asterisk.ErrNotImplemented
	case http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusGatewayTimeout:
		return asterisk.ErrUnavailable
	}
	return asterisk.ErrFailed
}

func seconds(d time.Duration) string {
	s := int64(d / time.Second)
	if d%time.Second != 0 {
		s++
	}
	return strconv.FormatInt(s, 10)
}

func millis(d time.Duration) string { return strconv.FormatInt(d.Milliseconds(), 10) }
