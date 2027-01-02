package pbx

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
)

// Controller runs commands on Asterisk's remote console.
type Controller interface {
	// Command runs one command and returns what it printed.
	Command(ctx context.Context, command string) (string, error)
	// Send hands Asterisk a command that may end its process, such as a
	// restart, and returns once Asterisk took it, without waiting for
	// the command to finish.
	Send(ctx context.Context, command string) error
}

// ErrNotRunning is what Control returns when no Asterisk listens on the
// control socket: the socket file is missing or refuses connections.
var ErrNotRunning = errors.New("asterisk is not running")

// errCutShort is Control's error for a list without its end: what is missing in
// it is not gone.
var errCutShort = errors.New("asterisk did not finish its answer")

// errUnanswered is Control's error for a command that went out and whose answer did
// not come: Asterisk may have run it.
var errUnanswered = errors.New("asterisk did not answer the command")

// Control is Asterisk's remote console over its control socket, the same
// way "asterisk -rx" talks to it: Asterisk sends a line with its host
// name, process id and version, the client sends the command after
// "cli quit after " with a NUL at the end, and Asterisk runs it, sends
// its output and closes the connection.
//
// The socket is a file both processes see: in Docker the shared volume
// /run/asterisk, natively /run/asterisk itself. Asterisk makes it with
// mode 0660 (asterisk.conf, [files]), so the server must be a member of
// Asterisk's group.
type Control struct {
	// Path is the socket, NEOPBX_ASTERISK_CONTROL.
	Path string
	// Timeout limits one command when ctx has no earlier deadline. Zero
	// means 15 seconds.
	Timeout time.Duration
	// places are those of NewControl, nil for none.
	places *places
}

// NewControl is the control socket for everything in a server, which shares its
// places: an emergency call's commands stand behind no other.
func NewControl(path string) Control {
	return Control{Path: path, places: &places{open: make(chan struct{}, 2), kept: make(chan struct{}, 1)}}
}

// places are for connections Asterisk has not greeted yet, together as many as
// it keeps waiting (its listen backlog of 2 holds three). One it has greeted runs
// in a thread of its own and takes no place, however long its command takes. So a
// command waits here only while Asterisk takes no connection, and the wait counts
// as Asterisk's own.
type places struct {
	// kept is for the commands of emergency calls, open for all.
	open, kept chan struct{}
}

// take waits for a place and returns what gives it back.
func (p *places) take(ctx context.Context) (leave func(), err error) {
	if p == nil {
		return func() {}, nil
	}
	var kept chan struct{} // nil is never ready
	if ctx.Value(emergencyKey{}) != nil {
		kept = p.kept
	}
	select {
	case p.open <- struct{}{}:
		return func() { <-p.open }, nil
	case kept <- struct{}{}:
		return func() { <-p.kept }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

type emergencyKey struct{}

// forEmergency marks the commands of an emergency call.
func forEmergency(ctx context.Context) context.Context {
	return context.WithValue(ctx, emergencyKey{}, true)
}

// Command runs command and returns its output.
func (c Control) Command(ctx context.Context, command string) (string, error) {
	conn, rd, cancel, err := c.send(ctx, command)
	if err != nil {
		return "", err
	}
	defer cancel()
	defer conn.Close()
	limit := int64(1 << 20)
	if command == "database show registrar/contact" || command == listEndpoints || command == listContacts {
		limit = 32 << 20
	}
	out, err := io.ReadAll(io.LimitReader(rd, limit+1))
	if int64(len(out)) > limit {
		return "", errors.New("control response too large")
	}
	if err != nil {
		return string(out), fmt.Errorf("control socket %s: %w: %w", c.Path, errUnanswered, err)
	}
	if !finished(command, string(out)) {
		return "", fmt.Errorf("control socket %s: %s: %w", c.Path, command, errCutShort)
	}
	return string(out), nil
}

// finished reports whether the answer to a command that lists something has its
// last line, and the one to "core show version" its start. An Asterisk that stops
// closes the connection as after an answer, and one that starts may not know the
// command yet.
func finished(command, answer string) bool {
	switch {
	case strings.HasPrefix(command, "database show "):
		return strings.HasSuffix(strings.TrimSpace(answer), "results found.")
	case strings.HasPrefix(command, "pjsip show aor "):
		return strings.Contains(answer, "Aor:") || strings.Contains(answer, "Unable to find object")
	case command == listEndpoints || command == listContacts || command == listRegistrations || command == listTransports:
		return strings.Contains(answer, "\nObjects found: ") || strings.Contains(answer, "No objects found.")
	case command == showVersion:
		return strings.HasPrefix(answer, "Asterisk ")
	}
	return true
}

// KeepEmergencyAt writes engine.Config.KeepEmergencyAt's entry. ARI may not
// write to Asterisk's database.
func KeepEmergencyAt(c Controller) func(ctx context.Context, at time.Time) error {
	return func(ctx context.Context, at time.Time) error {
		out, err := c.Command(forEmergency(ctx), fmt.Sprintf("database put %s %s %d", astconf.EmergencyAtFamily, astconf.EmergencyAtKey, at.Unix()))
		if err == nil && !strings.Contains(out, "successfully") {
			err = fmt.Errorf("asterisk: %s", strings.TrimSpace(out))
		}
		return err
	}
}

// FailsafeEmergencyAt reads engine.Config.FailsafeEmergencyAt's entry.
func FailsafeEmergencyAt(c Controller) func(ctx context.Context) (time.Time, error) {
	return func(ctx context.Context) (time.Time, error) {
		family, key, _ := strings.Cut(astconf.FailsafeEmergencyKey, "/")
		out, err := c.Command(ctx, "database get "+family+" "+key)
		if err != nil {
			return time.Time{}, err
		}
		if strings.Contains(out, "not found") {
			return time.Time{}, nil
		}
		_, v, ok := strings.Cut(out, "Value:")
		at, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if !ok || err != nil {
			return time.Time{}, fmt.Errorf("asterisk: %s", strings.TrimSpace(out))
		}
		return time.Unix(at, 0), nil
	}
}

const (
	// lineAsked is how often LineAnswers has a line checked. An Asterisk that takes
	// as long for one command stands still.
	lineAsked = time.Second
	// lineHeard is how long a provider had to answer while Asterisk did not stand
	// still, before its silence counts.
	lineHeard = 2 * time.Second
	// lineLooks is how often it looks for the answer.
	lineLooks = 100 * time.Millisecond
	// lineSettles is when every check it sent is over: Asterisk gives each 3 seconds.
	lineSettles = 3500 * time.Millisecond
)

// errStoodStill also stands for an Asterisk that turned the commands away, and for a
// time that was over before the line was checked once.
var errStoodStill = errors.New("asterisk stood still during the check of a line")

// LineAnswers is engine.Config.LineAnswers over the control socket. It asks again
// every second: the first check may go out over a TCP or TLS connection that died
// with the provider's server. The calls that wait for the same line share its looks
// and its checks.
//
// anew is for a line whose provider said nothing to a call, which Asterisk may call
// available until its next check: then only an answer from now on counts. Asterisk
// measures the time of every answer, so a new one shows in that.
func LineAnswers(c Controller) func(ctx context.Context, endpoint string, anew bool) (bool, error) {
	lines := &lineAsks{c: c, asks: map[string]*lineAsk{}, took: map[string]time.Time{}}
	return func(ctx context.Context, endpoint string, anew bool) (bool, error) {
		const again = int(lineAsked / lineLooks)
		n := 0                  // looks since the last check that counts
		var sent time.Time      // the first check
		var stands bool         // Asterisk stood still or turned a command away
		var stood time.Duration // for so long since then
		was := ""               // the time of the last answer from before
		timed := func(ask func() error) error {
			began := time.Now()
			err := ask()
			if took := time.Since(began); took >= lineAsked {
				// What was sent before may have run out
				n, stands, stood = 0, true, stood+took
			} else if err != nil {
				stood += took
				stands = stands || ctx.Err() != nil && took >= lineAsked/4
			}
			return err
		}
		no := func() (bool, error) {
			if sent.IsZero() && ctx.Err() != nil || stands && (sent.IsZero() || time.Since(sent)-stood < lineHeard) {
				return false, errStoodStill
			}
			return false, nil
		}
		for ; ; n++ {
			var out string
			err := timed(func() (err error) {
				out, err = lines.ask(ctx, "pjsip show aor "+endpoint, 0)
				return err
			})
			contact := ParseContactLines(out)[endpoint]
			status := contact.Status
			if err == nil && status == "Avail" && anew && sent.IsZero() {
				was = contact.RTT
			}
			switch {
			case err == nil && status == "Avail" && (!anew || !sent.IsZero() && (contact.RTT != was || time.Since(sent)-stood >= lineSettles)):
				if !sent.IsZero() {
					go lines.checkOnceMore(context.WithoutCancel(ctx), endpoint)
				}
				return true, nil
			case ctx.Err() != nil || errors.Is(err, ErrNotRunning) || errors.Is(err, fs.ErrPermission):
				return no()
			case err != nil:
				// It says nothing of the provider: look again
				n--
				stands, stood = true, stood+lineLooks
			case status != "Unavail" && (status != "Avail" || !anew):
				return false, nil // Asterisk refused it for something else
			case n%again == 0:
				first := sent.IsZero()
				if first {
					sent, stood = time.Now(), 0
				}
				var at time.Time
				if err := timed(func() (err error) {
					at, err = lines.check(ctx, endpoint)
					return err
				}); ctx.Err() != nil {
					return no()
				} else if err != nil {
					// Asterisk did not take it: again after a few looks
					n, stands = again-4, true
					if first {
						sent = time.Time{}
					}
				} else {
					// Another call may have had it checked a moment ago
					n = int(time.Since(at) / lineLooks)
				}
			}
			select {
			case <-ctx.Done():
				return no()
			case <-time.After(lineLooks):
			}
		}
	}
}

// lineAsks are the commands about lines that emergency calls wait for. Those that
// ask the same at the same moment share one.
type lineAsks struct {
	c  Controller
	mu sync.Mutex
	// asks are under way, by command
	asks map[string]*lineAsk
	// took is when Asterisk last took a command
	took map[string]time.Time
}

type lineAsk struct {
	waiting int
	cancel  context.CancelFunc
	done    chan struct{} // closed once out and err are there
	out     string
	err     error
}

// ask runs a command, or waits for the one under way, which ends with the last of
// those who wait for it. It does nothing when Asterisk took the same within pause.
func (l *lineAsks) ask(ctx context.Context, command string, pause time.Duration) (string, error) {
	l.mu.Lock()
	a := l.asks[command]
	if a == nil && time.Since(l.took[command]) < pause {
		l.mu.Unlock()
		return "", nil
	}
	if a == nil {
		one, cancel := context.WithCancel(forEmergency(context.WithoutCancel(ctx)))
		a = &lineAsk{cancel: cancel, done: make(chan struct{})}
		l.asks[command] = a
		go func() {
			a.out, a.err = l.c.Command(one, command)
			l.mu.Lock()
			defer l.mu.Unlock()
			if a.err == nil {
				l.took[command] = time.Now()
			}
			l.over(command, a)
			close(a.done)
		}()
	}
	a.waiting++
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if a.waiting--; a.waiting == 0 {
			l.over(command, a)
			a.cancel()
		}
	}()
	select {
	case <-a.done:
		return a.out, a.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// over has the next one who asks the same ask Asterisk again. mu is held.
func (l *lineAsks) over(command string, a *lineAsk) {
	if l.asks[command] == a {
		delete(l.asks, command)
	}
}

// check has a line checked, unless it was within the last second, and returns when
// it was.
func (l *lineAsks) check(ctx context.Context, endpoint string) (time.Time, error) {
	command := "pjsip qualify " + endpoint
	if _, err := l.ask(ctx, command, lineAsked); err != nil {
		return time.Time{}, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.took[command], nil
}

// checkOnceMore has a line that answered checked again when the checks sent before
// that answer are over: Asterisk takes one that ran out for the line's state, also
// after a newer one was answered.
func (l *lineAsks) checkOnceMore(ctx context.Context, endpoint string) {
	time.Sleep(lineSettles)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, _ = l.ask(ctx, "pjsip qualify "+endpoint, 0)
}

// listEndpoints is the command that lists the PJSIP endpoints, one line
// each.
const listEndpoints = "pjsip list endpoints"

// listContacts is the command that lists the PJSIP contacts, about 90 bytes
// each.
const listContacts = "pjsip show contacts"

// listRegistrations is the command that lists the sign-ins of the lines.
const listRegistrations = "pjsip show registrations"

// showVersion is the command that says which build of Asterisk runs.
const showVersion = "core show version"

// PJSIPEndpoints lists the PJSIP endpoints Asterisk runs, so an apply checks
// that a reload of res_pjsip.so took effect (astconf.EndpointLister).
func (c Control) PJSIPEndpoints(ctx context.Context) ([]string, error) {
	out, err := c.Command(ctx, listEndpoints)
	if err != nil {
		return nil, err
	}
	return ParseEndpoints(out), nil
}

// ParseEndpoints reads the endpoint names from "pjsip list endpoints" or
// "pjsip show endpoints": "Endpoint:  <name>[/<caller ID>]  <state> ...".
func ParseEndpoints(text string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		f := strings.Fields(l)
		if len(f) < 2 || f[0] != "Endpoint:" || strings.HasPrefix(f[1], "<") {
			continue
		}
		name, _, _ := strings.Cut(f[1], "/")
		out = append(out, name)
	}
	return out
}

// controlAgain is the pause before another try while Asterisk has as many
// connections waiting as it keeps.
const controlAgain = 20 * time.Millisecond

// sendWait is how long Send waits for Asterisk's first answer.
const sendWait = 2 * time.Second

// Send sends command and returns once Asterisk answered or closed the
// connection, or sendWait passed without either. "core restart when
// convenient" keeps the connection open until the restart happens, which
// can be long after the last call ends.
func (c Control) Send(ctx context.Context, command string) error {
	conn, rd, cancel, err := c.send(ctx, command)
	if err != nil {
		return err
	}
	defer cancel()
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(sendWait))
	_, err = rd.ReadByte()
	if err == nil || errors.Is(err, io.EOF) || errors.Is(err, os.ErrDeadlineExceeded) {
		return nil
	}
	return fmt.Errorf("control socket %s: %w", c.Path, err)
}

// send connects, reads the greeting and sends command. The caller closes
// the connection and calls cancel.
func (c Control) send(ctx context.Context, command string) (net.Conn, *bufio.Reader, func(), error) {
	if command == "" || strings.ContainsAny(command, "\x00\r\n") {
		return nil, nil, nil, fmt.Errorf("pbx: %q is not one console command", command)
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	ctx, cancelTimeout := context.WithTimeout(ctx, timeout)
	leave, err := c.places.take(ctx)
	if err != nil {
		cancelTimeout()
		return nil, nil, nil, fmt.Errorf("control socket %s: %w", c.Path, err)
	}
	defer leave()
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", c.Path)
	for errors.Is(err, syscall.EAGAIN) && ctx.Err() == nil {
		// Asterisk keeps three connections waiting and refuses the next one
		select {
		case <-ctx.Done():
		case <-time.After(controlAgain):
			conn, err = d.DialContext(ctx, "unix", c.Path)
		}
	}
	if err != nil {
		cancelTimeout()
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) {
			return nil, nil, nil, fmt.Errorf("%w: control socket %s: %w", ErrNotRunning, c.Path, err)
		}
		return nil, nil, nil, fmt.Errorf("control socket %s: %w", c.Path, err)
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	cancel := func() {
		stop()
		cancelTimeout()
	}
	fail := func(err error) (net.Conn, *bufio.Reader, func(), error) {
		cancel()
		conn.Close()
		return nil, nil, nil, err
	}
	rd := bufio.NewReader(conn)
	banner, err := rd.ReadString('\n')
	if err != nil {
		return fail(fmt.Errorf("control socket %s: no greeting: %w", c.Path, err))
	}
	if strings.Count(banner, "/") < 2 {
		return fail(fmt.Errorf("control socket %s: %q is not Asterisk's greeting", c.Path, strings.TrimSpace(banner)))
	}
	if _, err := io.WriteString(conn, "cli quit after "+command+"\x00"); err != nil {
		return fail(fmt.Errorf("control socket %s: %w", c.Path, err))
	}
	return conn, rd, cancel, nil
}
