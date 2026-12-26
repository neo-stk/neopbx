package pbx

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
)

const lineName = "sip.example.net"

// lineAt is a Lookup whose one name leads to the address in says, "" for a
// name server that does not answer.
func lineAt(says *atomic.Value) astconf.Lookup {
	return func(_ context.Context, name string) ([]netip.Addr, error) {
		if v := says.Load().(string); v != "" {
			return []netip.Addr{netip.MustParseAddr(v)}, nil
		}
		return nil, &net.DNSError{Err: "i/o timeout", Name: name, IsTimeout: true}
	}
}

func namedLine(m *Model) {
	m.Asterisk.Trunks = append(m.Asterisk.Trunks, astconf.Trunk{ID: "7", Mode: astconf.TrunkAddress, Host: lineName, Port: 5060,
		Transport: astconf.TransportUDP, Codecs: []string{"alaw"}})
}

// knows reports whether Asterisk is told that the line's name leads to an
// address and that its calls come from there, without a name to look up.
func (h *harness) knows(ip string) bool {
	trunks := h.file(astconf.FilePJSIPTrunks)
	return strings.Contains(h.file(astconf.FileNames), "address = "+lineName+" "+ip+"\n") &&
		strings.Contains(trunks, "match = "+ip+"\n") && !strings.Contains(trunks, "match = "+lineName) &&
		strings.Contains(trunks, "contact = sip:"+lineName+":5060\n")
}

// A line at a name has the last address of the name over a restart of the
// server while the name server is silent, and follows a new one (#2991).
func TestALineKeepsTheAddressOfItsNameOverARestart(t *testing.T) {
	var says atomic.Value
	says.Store("203.0.113.20")
	dir := t.TempDir()
	setup := func(o *Options) { o.Lookup = lineAt(&says) }
	h := newHarnessIn(t, dir, setup)
	namedLine(&h.src.model)
	h.start()
	if !h.knows("203.0.113.20") {
		t.Fatalf("Asterisk is told:\n%s", h.file(astconf.FileNames))
	}
	h.svc.Stop()

	says.Store("")
	h = newHarnessIn(t, dir, setup)
	namedLine(&h.src.model)
	h.start()
	if !h.knows("203.0.113.20") {
		t.Fatalf("after a restart without an answer Asterisk is told:\n%s", h.file(astconf.FileNames))
	}
	says.Store("203.0.113.21")
	h.eventually("the line follows its name", func() bool {
		h.clk.Advance(5 * time.Second)
		return h.knows("203.0.113.21")
	})
}

// A server that starts without an answer tells Asterisk that nothing is known,
// and has the first answer in the configuration by itself (#2991).
func TestALineGetsTheFirstAnswerOfItsName(t *testing.T) {
	// In the bubble the clock moves on only once the server has nothing left to do
	synctest.Test(t, func(t *testing.T) {
		var says atomic.Value
		says.Store("")
		h := newHarness(t, func(o *Options) { o.Lookup = lineAt(&says) })
		namedLine(&h.src.model)
		h.start()
		if names, trunks := h.file(astconf.FileNames), h.file(astconf.FilePJSIPTrunks); !strings.Contains(names, "name = "+lineName+"\ncomplete = yes\n") ||
			!strings.Contains(trunks, "[trk-7]") || strings.Contains(trunks, "endpoint = trk-7") {
			t.Fatalf("nothing is known, and Asterisk is told:\n%s\n%s", names, trunks)
		}
		says.Store("203.0.113.20")
		asked := h.clk.Now()
		h.eventually("the first answer is written", func() bool {
			h.clk.Advance(time.Second)
			return h.knows("203.0.113.20")
		})
		if d := h.clk.Now().Sub(asked); d > time.Minute {
			t.Errorf("it took %s", d)
		}
	})
}

// Between two applies a name that leads to this server leaves the line at its
// provider; the next apply takes the line out, and it comes back by itself.
func TestANameThatLeadsHereBetweenAppliesIsNotUsed(t *testing.T) {
	var says atomic.Value
	says.Store("203.0.113.20")
	h := newHarness(t, func(o *Options) { o.Lookup = lineAt(&says) })
	namedLine(&h.src.model)
	h.start()
	never := func() {
		t.Helper()
		if strings.Contains(h.file(astconf.FileNames), "127.0.0.1") {
			t.Fatalf("Asterisk is sent to the server itself:\n%s", h.file(astconf.FileNames))
		}
	}
	applies := h.svc.applies.Load()
	says.Store("127.0.0.1")
	for range 30 {
		h.clk.Advance(10 * time.Second)
		time.Sleep(2 * time.Millisecond)
		never()
	}
	if n := h.svc.applies.Load(); n != applies || !h.knows("203.0.113.20") {
		t.Errorf("%d applies, and the line is at its provider: %v", n-applies, h.knows("203.0.113.20"))
	}
	h.change(func(m *Model) { m.Asterisk.System.RTPPortEnd = 12002 })
	never()
	if len(h.svc.LeftOut()) != 1 {
		t.Error("the apply kept a line whose name leads to the server")
	}
	says.Store("203.0.113.20")
	h.eventually("the line comes back", func() bool {
		h.clk.Advance(5 * time.Second)
		return len(h.svc.LeftOut()) == 0 && h.knows("203.0.113.20")
	})
}

// LineAddresses, which the attack protection spares, has every address a
// line's name led to within the last day, also while its name server is
// silent.
func TestLineAddressesAreAllTheNameLedToWithinADay(t *testing.T) {
	var says atomic.Value
	s := &Service{o: Options{Lookup: lineAt(&says)}}
	now := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	for i, address := range []string{"203.0.113.20", "203.0.113.21", ""} {
		says.Store(address)
		s.names.Look(t.Context(), s.o.Lookup, astconf.Look{Names: []string{lineName}, Now: now.Add(time.Duration(i) * 10 * time.Minute)})
	}
	got, err := s.LineAddresses(t.Context(), lineName)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"203.0.113.20", "203.0.113.21"} {
		if !slices.Contains(got, netip.MustParseAddr(want)) {
			t.Errorf("%v, want %s among them", got, want)
		}
	}
}
