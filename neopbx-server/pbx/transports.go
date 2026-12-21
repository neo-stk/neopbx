package pbx

import (
	"context"
	"errors"
	"net"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// A TLS listener written into pjsip_transports.conf is there once the
// reload of res_pjsip.so brought it up, or the next restart if Asterisk
// could not open it (docs/certificates.md). A device on TLS before that
// registers against a port nobody listens on (#2573). The service reads the transports the
// running Asterisk has from its control socket ("pjsip show transports")
// before the first apply, after every connect and after every reload of
// res_pjsip.so, and hands that to the parts' Fill through the context
// (ServesTLS). Core calling runs devices on TLS only while both the
// configuration writes the TLS listener and Asterisk has it.

type servesTLSKey struct{}

// ServesTLS says, inside a Part's Fill, whether the running Asterisk has
// the TLS transport: TLS written into the configuration is offered to
// devices only while it does. Outside an apply of the service it is true,
// and the configuration alone decides.
func ServesTLS(ctx context.Context) bool {
	v, ok := ctx.Value(servesTLSKey{}).(bool)
	return !ok || v
}

// WithServesTLS returns a context in which ServesTLS says served: what
// the service hands its source's Fill, and what a test hands a part.
func WithServesTLS(ctx context.Context, served bool) context.Context {
	return context.WithValue(ctx, servesTLSKey{}, served)
}

// listTransports is the command that lists Asterisk's SIP transports.
const listTransports = "pjsip show transports"

// ParseTransports reads "pjsip show transports":
// "Transport:  <name>  <type>  <cos>  <tos>  <bind>". It returns the
// transports by name with their type, and false when the text lists none
// (Asterisk always has at least one, so that is not its answer).
func ParseTransports(text string) (map[string]string, bool) {
	list, ok := parseTransportList(text)
	out := make(map[string]string, len(list))
	for name, t := range list {
		out[name] = t.Protocol
	}
	return out, ok
}

// parseTransportList reads "pjsip show transports" with each transport's
// protocol and address.
func parseTransportList(text string) (map[string]astconf.TransportBind, bool) {
	out := map[string]astconf.TransportBind{}
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || f[0] != "Transport:" || strings.HasPrefix(f[1], "<") {
			continue
		}
		t := astconf.TransportBind{Protocol: f[2]}
		if len(f) >= 6 {
			t.Bind = f[5]
		}
		out[f[1]] = t
	}
	return out, len(out) > 0
}

// transportsWait reports whether the transports file at path holds a
// change the running Asterisk did not take: one of NeoPBX's transports it
// runs (transport-*) has another protocol or address in the file, or the
// file no longer has it. Without the list (nil) it cannot tell: true.
func transportsWait(running map[string]astconf.TransportBind, path string) bool {
	if running == nil {
		return true
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return true
	}
	want := astconf.TransportBinds(data)
	for name, r := range running {
		if !strings.HasPrefix(name, "transport-") {
			continue
		}
		w, ok := want[name]
		if !ok || w.Protocol != r.Protocol || !sameBind(r.Bind, w.Bind) {
			return true
		}
	}
	return false
}

// sameBind compares Asterisk's address of a transport with the file's; a
// file's address without a port (the WebSocket transport's) compares by
// its host.
func sameBind(running, file string) bool {
	if running == file {
		return true
	}
	if _, _, err := net.SplitHostPort(file); err == nil {
		return false
	}
	host, _, err := net.SplitHostPort(running)
	return err == nil && strings.Trim(host, "[]") == strings.Trim(file, "[]")
}

// servesTLS reports whether the running Asterisk has the TLS transport
// devices use (astconf.TransportName(TransportTLS)).
//
//   - Without a control socket (a simulated Asterisk, tests) the
//     configuration alone decides: true.
//   - An Asterisk that is not running reads the files when it starts, so
//     it will serve what is written: true. The next connect reads the
//     list again.
//   - The list read: whether it names the TLS transport.
//   - Any other failure: the restart status decides. While
//     pjsip_transports.conf is not among the files that wait for a
//     restart, Asterisk runs the written one: true. Otherwise what was
//     known before stays.
func (s *Service) servesTLS(ctx context.Context) bool {
	if s.o.Control == nil {
		return true
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	text, err := s.o.Control.Command(cctx, listTransports)
	if errors.Is(err, ErrNotRunning) {
		s.mu.Lock()
		s.st.running = nil
		s.mu.Unlock()
		return true
	}
	if err == nil {
		if list, ok := parseTransportList(text); ok {
			s.mu.Lock()
			s.st.running = list
			s.mu.Unlock()
			return list[astconf.TransportName(astconf.TransportTLS)].Protocol == string(astconf.TransportTLS)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st.running = nil
	if s.st.info != nil && s.st.applied != nil && !slices.Contains(s.st.restartFiles, astconf.FilePJSIPTransport) {
		return true
	}
	return s.st.servesTLS
}

// learnTransports reads whether Asterisk has the TLS transport now and
// reports whether that changes where devices run: it changed while the
// applied configuration writes the TLS listener.
func (s *Service) learnTransports(ctx context.Context) bool {
	served := s.servesTLS(ctx)
	s.mu.Lock()
	changed := served != s.st.servesTLS && s.st.writesTLS
	s.st.servesTLS = served
	s.mu.Unlock()
	if changed {
		if served {
			logging.Logf("pbx", "Asterisk has the TLS transport: devices set to TLS move to it")
		} else {
			logging.Logf("pbx", "Asterisk has no TLS transport: devices set to TLS run on another transport until it has one")
		}
	}
	return changed
}

// OnApplied adds a function that runs after each apply that wrote
// Asterisk's configuration and reloaded what it touched, with the model
// it applied. It does not run for an apply that failed: Asterisk then
// still runs the configuration before it. It runs in the apply, one at a
// time, before Apply returns.
func (s *Service) OnApplied(fn func(Model)) {
	s.hmu.Lock()
	defer s.hmu.Unlock()
	s.onApplied = append(s.onApplied, fn)
}

func (s *Service) applied(m Model) {
	s.hmu.Lock()
	fns := slices.Clone(s.onApplied)
	s.hmu.Unlock()
	for _, fn := range fns {
		fn(m)
	}
}
