package pbx

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

const transportsUDPTCP = `
Transport:  <TransportId........>  <Type>  <cos>  <tos>  <BindAddress....................>
==========================================================================================

Transport:  transport-tcp             tcp      0      0  0.0.0.0:5060
Transport:  transport-udp             udp      0      0  0.0.0.0:5060

Objects found: 2
`

const transportsWithTLS = `
Transport:  <TransportId........>  <Type>  <cos>  <tos>  <BindAddress....................>
==========================================================================================

Transport:  transport-tcp             tcp      0      0  0.0.0.0:5060
Transport:  transport-tls             tls      0      0  0.0.0.0:5061
Transport:  transport-udp             udp      0      0  0.0.0.0:5060

Objects found: 3
`

// A TLS listener written while Asterisk runs is there only once Asterisk
// has it (#2573): the image starts it at the reload of res_pjsip.so, and
// owes no restart for it (#2587), but it may fail to open it. Here the
// fake Asterisk does not start it until a restart. The service hands Fill
// whether the running Asterisk has it (ServesTLS), read from its
// transports, and runs the OnApplied functions only after an apply that
// went through: TLS written does not move devices onto it, a failed apply
// is not reported, the restart that brings the listener up applies again
// with it, and an Asterisk that starts without it moves them off again.
func TestDevicesRunOnTLSOnlyOnceAsteriskHasTheListener(t *testing.T) {
	h := newHarness(t)
	var mu sync.Mutex
	list := transportsUDPTCP
	h.control.reply = func(command string) string {
		mu.Lock()
		defer mu.Unlock()
		if command == listTransports {
			return list
		}
		return ""
	}
	setList := func(l string) {
		mu.Lock()
		list = l
		mu.Unlock()
	}
	// The part of core calling: TLS for devices while written and served
	h.src.fill = func(ctx context.Context, m *Model) {
		o := m.Asterisk.System.Offers()
		o.TLS = o.TLS && ServesTLS(ctx)
		m.DeviceOffer = &o
	}
	var amu sync.Mutex
	var applied []bool
	h.svc.OnApplied(func(m Model) {
		amu.Lock()
		defer amu.Unlock()
		applied = append(applied, m.DeviceOffer.TLS)
	})
	got := func() []bool {
		amu.Lock()
		defer amu.Unlock()
		return slices.Clone(applied)
	}
	restart := func(l string) {
		t.Helper()
		setList(l)
		n := h.svc.applies.Load()
		time.Sleep(5 * time.Millisecond)
		h.link.setStarted(time.Now())
		h.link.Disconnect()
		h.link.Reconnect()
		h.waitApplies(n + 1)
	}

	h.start()
	h.connect(time.Now())
	if g := got(); !slices.Equal(g, []bool{false}) {
		t.Fatalf("the first apply reported %v, want [false]", g)
	}

	// SIP over TLS is switched on: written, not served
	h.change(func(m *Model) {
		m.Asterisk.System.TLS.Enabled = true
		m.Asterisk.System.TLSCertFile, m.Asterisk.System.TLSKeyFile = "/etc/asterisk/keys/test.pem", "/etc/asterisk/keys/test.pem"
	})
	if g := got(); !slices.Equal(g, []bool{false, false}) {
		t.Errorf("TLS written while Asterisk runs without it: reported %v, want [false false]", g)
	}
	if st := h.status(); st.Restart.Needed {
		t.Errorf("a TLS listener new in the file owes a restart: %+v", st.Restart)
	}

	// An apply that fails is not reported
	h.src.mu.Lock()
	h.src.err = errors.New("test: the store failed")
	h.src.mu.Unlock()
	h.change(func(*Model) {})
	if g := got(); len(g) != 2 {
		t.Errorf("a failed apply was reported: %v", g)
	}
	h.src.mu.Lock()
	h.src.err = nil
	h.src.mu.Unlock()

	// The restart brings up the listener: the apply after the connect
	// runs devices on TLS
	restart(transportsWithTLS)
	h.eventually("the apply with TLS", func() bool { g := got(); return len(g) > 0 && g[len(g)-1] })

	// An Asterisk that starts without the listener (it could not open
	// it) moves them off again
	restart(transportsUDPTCP)
	h.eventually("the apply without TLS", func() bool { g := got(); return !g[len(g)-1] })
}

// ParseTransports reads Asterisk's list and refuses a text without one.
func TestParseTransports(t *testing.T) {
	got, ok := ParseTransports(transportsWithTLS)
	if !ok || len(got) != 3 || got["transport-tls"] != "tls" || got["transport-udp"] != "udp" {
		t.Errorf("parsed %v, %v", got, ok)
	}
	if _, ok := ParseTransports("No such command 'pjsip show transports'\n"); ok {
		t.Error("a text without transports was taken for a list")
	}
}
