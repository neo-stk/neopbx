// Package ami reads events from Asterisk's manager interface (AMI). NeoPBX
// drives calls over ARI; it uses AMI for two things ARI does not carry:
// Asterisk's security events (failed SIP authentication, unknown SIP
// users, refused requests), which the security event framework publishes
// to AMI's "security" class and to the "security" log channel, and the
// state of a running fax (res_fax's FAXSessions and FAXSession actions,
// docs/fax.md). The manager user the configuration writer makes may read
// the security class and send the actions of the "call" class, which the
// fax actions need (asterisk/astconf, AMIServer).
//
// The client logs in with "Events: security", reads messages and hands
// each event to a function; Action sends an action on the same connection
// and returns its answer. It sends a Ping every PingInterval and connects
// again with a growing pause when the connection breaks.
package ami

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Event is one AMI message: its header names (as Asterisk wrote them) and
// the first value of each. Event["Event"] is the event's name. Run hands on
// no event in which a name comes twice.
type Event map[string]string

// Name is the event's name, "" for a response.
func (e Event) Name() string { return e["Event"] }

// Config says where and how to log in.
type Config struct {
	// Addr is host:port of the manager interface.
	Addr     string
	Username string
	Secret   string
	// Events is the class list of the login; "security" by default.
	Events string
	// DialTimeout limits a connect and the login; 5 seconds by default.
	DialTimeout time.Duration
	// MinBackoff and MaxBackoff bound the pause before a reconnect;
	// 500 ms and 30 s by default.
	MinBackoff, MaxBackoff time.Duration
	// PingInterval is how often an idle connection is checked; 30 s by
	// default. A connection that answers nothing for three intervals is
	// closed.
	PingInterval time.Duration
	// OnState is told when the connection comes up (nil error) and goes
	// down (the error). Optional.
	OnState func(err error)
}

// ErrLogin is a login Asterisk refused.
var ErrLogin = errors.New("ami: login refused")

// Client keeps a connection to the manager interface.
type Client struct {
	cfg       Config
	connected atomic.Bool

	mu      sync.Mutex
	conn    net.Conn
	pending map[string]*pendingAction
	// ids starts every ActionID, random for each client
	ids string
	seq atomic.Uint64
}

// pendingAction collects the messages that answer one action.
type pendingAction struct {
	msgs []Event
	done func(Event) bool
	out  chan []Event
}

// ErrNotConnected is an action while the client is not logged in.
var ErrNotConnected = errors.New("ami: not connected")

// ErrAction is an action Asterisk answered with an error.
var ErrAction = errors.New("ami: action refused")

// Action sends an action with its header lines ("Name: value") and returns
// the messages that answer it, in order: the response and the events that
// carry its ActionID, until done reports the last one (nil: the response
// alone). A response with "Response: Error" ends it with ErrAction.
func (c *Client) Action(ctx context.Context, action string, done func(Event) bool, lines ...string) ([]Event, error) {
	id := c.ids + strconv.FormatUint(c.seq.Add(1), 10)
	p := &pendingAction{done: done, out: make(chan []Event, 1)}
	c.mu.Lock()
	conn := c.conn
	if conn == nil {
		c.mu.Unlock()
		return nil, ErrNotConnected
	}
	if c.pending == nil {
		c.pending = map[string]*pendingAction{}
	}
	c.pending[id] = p
	_ = conn.SetWriteDeadline(time.Now().Add(c.cfg.DialTimeout))
	err := write(conn, append([]string{"Action: " + action, "ActionID: " + id}, lines...)...)
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()
	if err != nil {
		return nil, err
	}
	select {
	case msgs := <-p.out:
		if msgs == nil {
			// The connection broke before the answer (setConn).
			return nil, ErrNotConnected
		}
		if msgs[0]["Response"] == "Error" {
			return msgs, fmt.Errorf("%w: %s", ErrAction, msgs[0]["Message"])
		}
		return msgs, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// answer hands a message with an ActionID to its action, and reports
// whether one waited for it.
func (c *Client) answer(m Event) bool {
	id := m["ActionID"]
	if id == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.pending[id]
	if !ok {
		return false
	}
	p.msgs = append(p.msgs, m)
	last := m["Response"] == "Error" || (p.done == nil && m["Response"] != "") || (p.done != nil && p.done(m))
	if last {
		delete(c.pending, id)
		p.out <- p.msgs
	}
	return true
}

func (c *Client) setConn(conn net.Conn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.conn = conn
	if conn == nil {
		// The actions on their way get no answer: they end with
		// ErrNotConnected, since a partial answer says nothing.
		for id, p := range c.pending {
			delete(c.pending, id)
			p.out <- nil
		}
	}
}

// New makes a client; Run connects it.
func New(cfg Config) *Client {
	if cfg.Events == "" {
		cfg.Events = "security"
	}
	if cfg.DialTimeout == 0 {
		cfg.DialTimeout = 5 * time.Second
	}
	if cfg.MinBackoff == 0 {
		cfg.MinBackoff = 500 * time.Millisecond
	}
	if cfg.MaxBackoff == 0 {
		cfg.MaxBackoff = 30 * time.Second
	}
	if cfg.PingInterval == 0 {
		cfg.PingInterval = 30 * time.Second
	}
	return &Client{cfg: cfg, ids: rand.Text() + "-"}
}

// Connected reports whether the client is logged in now.
func (c *Client) Connected() bool { return c.connected.Load() }

// Run connects, logs in and hands every event to handle until ctx ends.
// handle runs on Run's goroutine, one event after the other.
func (c *Client) Run(ctx context.Context, handle func(Event)) {
	pause := c.cfg.MinBackoff
	for ctx.Err() == nil {
		started := time.Now()
		err := c.session(ctx, handle)
		if ctx.Err() != nil {
			return
		}
		if c.cfg.OnState != nil {
			c.cfg.OnState(err)
		}
		if time.Since(started) > c.cfg.MaxBackoff {
			pause = c.cfg.MinBackoff
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
		pause = min(pause*2, c.cfg.MaxBackoff)
	}
}

// session is one connection: login, then events until it breaks.
func (c *Client) session(ctx context.Context, handle func(Event)) error {
	d := net.Dialer{Timeout: c.cfg.DialTimeout}
	conn, err := d.DialContext(ctx, "tcp", c.cfg.Addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	r := textproto.NewReader(bufio.NewReader(conn))
	_ = conn.SetDeadline(time.Now().Add(c.cfg.DialTimeout))
	banner, err := r.ReadLine()
	if err != nil {
		return fmt.Errorf("ami: read the greeting: %w", err)
	}
	if !strings.HasPrefix(banner, "Asterisk Call Manager/") {
		return fmt.Errorf("ami: %q is no manager greeting", banner)
	}
	if err := write(conn, "Action: Login", "ActionID: login", "Username: "+c.cfg.Username, "Secret: "+c.cfg.Secret,
		"Events: "+c.cfg.Events); err != nil {
		return err
	}
	for {
		m, _, err := read(r)
		if err != nil {
			return fmt.Errorf("ami: read the login answer: %w", err)
		}
		if m["ActionID"] != "login" {
			continue
		}
		if m["Response"] != "Success" {
			return fmt.Errorf("%w: %s", ErrLogin, m["Message"])
		}
		break
	}
	c.connected.Store(true)
	defer c.connected.Store(false)
	c.setConn(conn)
	defer c.setConn(nil)
	if c.cfg.OnState != nil {
		c.cfg.OnState(nil)
	}
	// Pings keep the connection checked; a read that waits longer than
	// three intervals means it is gone.
	pings := time.NewTicker(c.cfg.PingInterval)
	defer pings.Stop()
	errs := make(chan error, 1)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-pings.C:
				c.mu.Lock()
				_ = conn.SetWriteDeadline(time.Now().Add(c.cfg.DialTimeout))
				err := write(conn, "Action: Ping", "ActionID: ping")
				c.mu.Unlock()
				if err != nil {
					select {
					case errs <- err:
					default:
					}
					conn.Close()
					return
				}
			}
		}
	}()
	var told time.Time
	left := 0
	for {
		_ = conn.SetReadDeadline(time.Now().Add(3 * c.cfg.PingInterval))
		m, regular, err := read(r)
		if err != nil {
			select {
			case werr := <-errs:
				return werr
			default:
			}
			return err
		}
		if regular && (c.answer(m) || m.Name() == "" && m["Response"] != "") {
			// An action's answer; nobody waits for a Ping's
			continue
		}
		if !regular || m.Name() == "" {
			if left++; time.Since(told) >= irregularLogEvery {
				logging.Logf("ami", "WARN: messages of Asterisk's manager interface left out: %d. A field came twice, or a name is missing or no proper one", left)
				told, left = time.Now(), 0
			}
			continue
		}
		handle(m)
	}
}

// irregularLogEvery is how often the log says that events were left out.
const irregularLogEvery = time.Minute

// write sends one action.
func write(conn net.Conn, lines ...string) error {
	_, err := conn.Write([]byte(strings.Join(lines, "\r\n") + "\r\n\r\n"))
	return err
}

// maxHeaders is the most header lines one message may have; a longer one
// is a broken stream.
const maxHeaders = 200

// read reads one message: header lines up to a blank line. regular says
// that every line is a field with a proper name and none came twice, as in
// every event Asterisk writes itself.
func read(r *textproto.Reader) (m Event, regular bool, err error) {
	m, regular = Event{}, true
	for n := 0; ; n++ {
		line, err := r.ReadLine()
		if err != nil {
			return nil, false, err
		}
		if line == "" {
			if len(m) == 0 {
				continue
			}
			return m, regular, nil
		}
		if n >= maxHeaders {
			return nil, false, errors.New("ami: a message with too many lines")
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok || !properName(k) {
			regular = false
		}
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if _, seen := m[k]; !seen {
			m[k] = strings.TrimSpace(v)
		} else {
			regular = false
		}
	}
}

// properName reports whether a field's name is one Asterisk uses: letters
// and digits, with dashes or underscores.
func properName(k string) bool {
	for _, c := range []byte(k) {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return k != ""
}
