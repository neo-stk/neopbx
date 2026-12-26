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
	"strings"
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
		return string(out), fmt.Errorf("control socket %s: %w", c.Path, err)
	}
	return string(out), nil
}

// KeepEmergencyAt writes engine.Config.KeepEmergencyAt's entry. ARI may not
// write to Asterisk's database.
func KeepEmergencyAt(c Controller) func(ctx context.Context, at time.Time) error {
	return func(ctx context.Context, at time.Time) error {
		out, err := c.Command(ctx, fmt.Sprintf("database put %s %s %d", astconf.EmergencyAtFamily, astconf.EmergencyAtKey, at.Unix()))
		if err == nil && !strings.Contains(out, "successfully") {
			err = fmt.Errorf("asterisk: %s", strings.TrimSpace(out))
		}
		return err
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

var errStoodStill = errors.New("asterisk stood still during the check of a line")

// LineAnswers is engine.Config.LineAnswers over the control socket. It asks again
// every second: the first check may go out over a TCP or TLS connection that died
// with the provider's server.
func LineAnswers(c Controller) func(ctx context.Context, endpoint string) (bool, error) {
	return func(ctx context.Context, endpoint string) (bool, error) {
		const again = int(lineAsked / lineLooks)
		n := 0                  // looks since the last check that counts
		var sent time.Time      // the first check
		var stands bool         // Asterisk stood still
		var stood time.Duration // for so long since then
		command := func(line string) (string, error) {
			began := time.Now()
			out, err := c.Command(ctx, line+endpoint)
			if took := time.Since(began); took >= lineAsked {
				// What was sent before may have run out
				n, stands, stood = 0, true, stood+took
			} else if err != nil && ctx.Err() != nil && took >= lineAsked/4 {
				stands = true
			}
			return out, err
		}
		no := func() (bool, error) {
			if stands && (sent.IsZero() || time.Since(sent)-stood < lineHeard) {
				return false, errStoodStill
			}
			return false, nil
		}
		for ; ; n++ {
			out, err := command("pjsip show aor ")
			switch status := ParseContactLines(out)[endpoint].Status; {
			case err == nil && status == "Avail":
				if !sent.IsZero() {
					go checkOnceMore(context.WithoutCancel(ctx), c, endpoint)
				}
				return true, nil
			case ctx.Err() != nil || errors.Is(err, ErrNotRunning) || errors.Is(err, fs.ErrPermission):
				return no()
			case err != nil:
				n-- // it says nothing of the provider: look again
			case status != "Unavail":
				return false, nil // Asterisk refused it for something else
			case n%again == 0:
				first := sent.IsZero()
				if first {
					sent, stood = time.Now(), 0
				}
				if _, err := command("pjsip qualify "); ctx.Err() != nil {
					return no()
				} else if err != nil {
					// Asterisk did not take it: again after a few looks
					n = again - 4
					if first {
						sent = time.Time{}
					}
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

// checkOnceMore has a line that answered checked again when the checks sent before
// that answer are over: Asterisk takes one that ran out for the line's state, also
// after a newer one was answered.
func checkOnceMore(ctx context.Context, c Controller, endpoint string) {
	time.Sleep(lineSettles)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, _ = c.Command(ctx, "pjsip qualify "+endpoint)
}

// listEndpoints is the command that lists the PJSIP endpoints, one line
// each.
const listEndpoints = "pjsip list endpoints"

// listContacts is the command that lists the PJSIP contacts, about 90 bytes
// each.
const listContacts = "pjsip show contacts"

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
