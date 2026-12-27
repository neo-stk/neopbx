package pbx

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// downPasses counts the checks of the lines in now, a look every downLook.
type downPasses struct {
	down downLines
	at   time.Time
	now  map[string]lineCheck
}

func newDownPasses(lines int, at string) *downPasses {
	p := &downPasses{down: newDownLines(), at: testStart, now: map[string]lineCheck{}}
	for i := range lines {
		p.now[fmt.Sprintf("trk-%02d", i)] = lineCheck{at: at, down: true}
	}
	return p
}

func (p *downPasses) pass(d time.Duration) (checked []string) {
	for range d / downLook {
		for name := p.down.due(p.now, p.at); name != ""; name = p.down.due(p.now, p.at) {
			checked = append(checked, name)
		}
		p.at = p.at.Add(downLook)
	}
	return checked
}

// A line that is down is checked at once and then twice a minute, once a minute
// after five minutes and not at all after half an hour. One that goes down again
// starts anew. Twenty lines at one address get no more checks than one.
func TestLinesThatAreDownAreCheckedEverMoreRarely(t *testing.T) {
	for _, lines := range []int{1, 20} {
		p := newDownPasses(lines, "sip.example.net")
		for _, step := range []struct {
			d    time.Duration
			want int
		}{{downLook, 1}, {5*time.Minute - downLook, 9}, {25 * time.Minute, 25}, {time.Hour, 0}} {
			if n := len(p.pass(step.d)); n != step.want {
				t.Errorf("%d lines: %d checks in %s, want %d", lines, n, step.d, step.want)
			}
		}
		down := p.now
		p.now = map[string]lineCheck{}
		if n := len(p.pass(time.Minute)); n != 0 || len(p.down.lines) != 0 {
			t.Errorf("%d lines: %d checks of lines that are back, %d kept", lines, n, len(p.down.lines))
		}
		p.now = down
		if n := len(p.pass(downLook)); n != 1 {
			t.Errorf("%d lines: %d checks as they are down again, want 1", lines, n)
		}
	}
}

// The lines at one address are checked in turn, and once one answers the others
// follow at once, but for one a connection test has and one at another address. A
// line that is taken out has not answered.
func TestTheOtherLinesAtAnAddressFollowTheOneThatAnswers(t *testing.T) {
	p := newDownPasses(5, "sip.example.net")
	p.now["trk-03"] = lineCheck{at: "sip.example.net", down: true, held: true}
	p.now["trk-04"] = lineCheck{at: "sip.example.org", down: true}
	if got := p.pass(downLook); !slices.Equal(got, []string{"trk-00", "trk-04"}) {
		t.Fatalf("checked %v first", got)
	}
	delete(p.now, "trk-04")
	if got := p.pass(30 * time.Second); !slices.Equal(got, []string{"trk-01"}) {
		t.Fatalf("checked %v after the pause", got)
	}
	gone := p.now["trk-00"]
	delete(p.now, "trk-00")
	if got := p.pass(downLook); len(got) > 0 {
		t.Errorf("checked %v as a line was taken out", got)
	}
	p.now["trk-00"] = gone
	p.now["trk-01"] = lineCheck{at: "sip.example.net", up: true}
	if got := p.pass(downLook); !slices.Equal(got, []string{"trk-00", "trk-02"}) {
		t.Errorf("checked %v as one answered, want the two others", got)
	}
}

// A line's address is its proxy's, whatever the port, and a second server has one of
// its own.
func TestLinesShareTheAddressTheirRequestsGoTo(t *testing.T) {
	got := lineAddresses([]astconf.Trunk{
		{ID: "1", Host: "SIP.example.net."},
		{ID: "2", Host: "sip.example.net", Port: 5061, Transport: astconf.TransportTLS, Second: &astconf.TrunkServer{Host: "sip2.example.net"}},
		{ID: "3", Host: "other.example.org", OutboundProxy: "sip.example.net"},
		{ID: "4", Mode: astconf.TrunkPeer},
	})
	for name, want := range map[string]string{"trk-1": "sip.example.net", "trk-2": "sip.example.net", "trk-2-2": "sip2.example.net", "trk-3": "sip.example.net", "trk-4": "trk-4"} {
		if got[name] != want {
			t.Errorf("%s is at %q, want %q", name, got[name], want)
		}
	}
}

// lineModel puts the lines into the model, by id and host.
func lineModel(m *Model, hosts map[string]string) {
	m.Asterisk.Trunks = nil
	for id, host := range hosts {
		m.Asterisk.Trunks = append(m.Asterisk.Trunks, astconf.Trunk{ID: id, Mode: astconf.TrunkAddress, Host: host, Transport: astconf.TransportUDP, Codecs: []string{"alaw"}})
	}
}

// contact is the change of a line's contact.
func contact(endpoint, aor, host string, st asterisk.ContactStatus) asterisk.ContactStatusChange {
	return asterisk.ContactStatusChange{Endpoint: asterisk.Endpoint{Tech: "PJSIP", Resource: endpoint},
		Contact: asterisk.Contact{URI: "sip:" + host, AOR: aor, Status: st}}
}

// downNow are the lines the server holds for down.
func (h *harness) downNow() (out []string) {
	for name, c := range h.svc.lineChecks() {
		if c.down {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// The server has a line checked that Asterisk's list or an event calls unreachable,
// and no phone, no line in order and none without a check. The endpoint for a call
// on another way shares its line's contact, which is checked once.
func TestTheServerHasOnlyLinesThatAreDownChecked(t *testing.T) {
	h := newHarness(t)
	h.src.edit(func(m *Model) {
		lineModel(m, map[string]string{"1": "198.51.100.1", "2": "198.51.100.2", "3": "198.51.100.3", "4": "198.51.100.4"})
	})
	h.control.reply = func(command string) string {
		if command == listContacts {
			return "  Contact:  trk-1/sip:198.51.100.1 " + asterisk.ContactKey("sip:198.51.100.1") + " Unavail         nan\n" +
				"  Contact:  trk-2/sip:198.51.100.2 1123456789 Avail         9.1\n" +
				"  Contact:  trk-3/sip:198.51.100.3 2123456789 NonQual         nan\n" +
				"  Contact:  dev-alice1/sip:alice1@203.0.113.10 3123456789 Unavail         nan\n"
		}
		return ""
	}
	h.start()
	h.connect(time.Now())
	h.eventually("the contacts", func() bool { return h.svc.DevicesKnown() })
	h.eventually("the check of the line", func() bool { h.clk.Advance(downLook); return len(h.checked()) > 0 })
	h.link.out <- contact("trk-4-loc", "trk-4", "198.51.100.4", asterisk.ContactUnreachable)
	h.link.out <- contact("trk-4", "trk-4", "198.51.100.4", asterisk.ContactUnreachable)
	h.eventually("the check of the other line", func() bool { h.clk.Advance(downLook); return slices.Contains(h.checked(), "trk-4") })
	if got := slices.Compact(slices.Sorted(slices.Values(h.checked()))); !slices.Equal(got, []string{"trk-1", "trk-4"}) {
		t.Errorf("checked %v, want the two lines that are down", got)
	}
	h.svc.mu.Lock()
	shared := h.svc.st.contacts.Refused("trk-4-loc")
	h.svc.mu.Unlock()
	if shared {
		t.Error("the line's contact is kept for the other endpoint too")
	}
	// Both are back
	for _, id := range []string{"1", "4"} {
		h.link.out <- contact("trk-"+id, "trk-"+id, "198.51.100."+id, asterisk.ContactReachable)
	}
	h.eventually("the lines that are back", func() bool { return len(h.downNow()) == 0 })
}

// Asterisk tells nothing of the contact of a line that is taken out: it neither
// counts for the line once that is back at another address, nor is a line that was
// down checked any more.
func TestALineThatIsTakenOutLeavesNoContact(t *testing.T) {
	h := newHarness(t)
	lines := func(hosts map[string]string) func(*Model) { return func(m *Model) { lineModel(m, hosts) } }
	h.src.edit(lines(map[string]string{"1": "198.51.100.1", "2": "198.51.100.2"}))
	h.control.reply = func(string) string { return "No objects found." }
	h.start()
	h.connect(time.Now())
	h.eventually("the contacts", func() bool { return h.svc.DevicesKnown() })
	h.link.out <- contact("trk-1", "trk-1", "198.51.100.1", asterisk.ContactReachable)
	h.link.out <- contact("trk-2", "trk-2", "198.51.100.2", asterisk.ContactUnreachable)
	h.eventually("the line that is down", func() bool { return slices.Equal(h.downNow(), []string{"trk-2"}) })

	h.change(lines(nil))
	h.eventually("no line that is down", func() bool { return len(h.downNow()) == 0 })
	h.change(lines(map[string]string{"1": "198.51.100.9"}))
	h.link.out <- contact("trk-1", "trk-1", "198.51.100.9", asterisk.ContactUnreachable)
	h.eventually("the line at its new address", func() bool { return slices.Equal(h.downNow(), []string{"trk-1"}) })
}

// silentControl is an Asterisk that gives no answer.
type silentControl struct{ sent chan string }

func (c silentControl) Command(_ context.Context, command string) (string, error) {
	c.sent <- command
	return "", context.DeadlineExceeded
}

func (c silentControl) Send(context.Context, string) error { return nil }

// A control socket that gives no answer costs one command a look, however many lines
// are down.
func TestAStalledControlSocketEndsTheLook(t *testing.T) {
	clk, sent := clock.NewManual(testStart), make(chan string, 10)
	s := &Service{o: Options{Control: silentControl{sent}}, clock: clk}
	s.st.build = AsteriskBuild{Read: true, Level: LevelLineChecks - 1}
	s.st.lineAt = map[string]string{}
	for i := range 3 {
		name, host := fmt.Sprintf("trk-%d", i), fmt.Sprintf("198.51.100.%d", i)
		s.st.lineAt[name] = host
		s.st.contacts.Note(contact(name, name, host, asterisk.ContactUnreachable))
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); s.watchDownLines(ctx) }()
	defer func() { cancel(); <-done }()
	for look := range 4 {
		for end := time.Now().Add(testWait); clk.Waiting() == 0; time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the server does not look again")
			}
		}
		if len(sent) != look {
			t.Fatalf("%d commands after %d looks", len(sent), look)
		}
		clk.Advance(downLook)
	}
}

// Only one of the two asks a line that is down again. The server does on an Asterisk
// that does not do it by itself, and not before it knows which one runs. It follows
// when the one is replaced by the other while it runs.
func TestOnlyAsteriskOrTheServerAsksALineAgain(t *testing.T) {
	clk, ctrl := clock.NewManual(testStart), &scriptControl{failVersion: true}
	s := NewControlOnly(ctrl, nil)
	s.clock = clk
	s.st.lineAt = map[string]string{"trk-1": "198.51.100.1"}
	down := contact("trk-1", "trk-1", "198.51.100.1", asterisk.ContactUnreachable)
	s.st.contacts.Note(down)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); s.watchDownLines(ctx) }()
	defer func() { cancel(); <-done }()
	looked := func() {
		for end := time.Now().Add(testWait); clk.Waiting() == 0; time.Sleep(50 * time.Microsecond) {
			if time.Now().After(end) {
				t.Fatal("the server does not look again")
			}
		}
	}
	looked()
	older := strings.Replace(patchedVersion, "level 15", "level 14", 1)
	for _, step := range []struct {
		name, version string
		replaced      bool
		want          int
	}{
		{"Asterisk has not said which build it is", "", false, 0},
		{"it is an older one", older, false, 35},
		{"replaced by one that asks by itself", patchedVersion, true, 0},
		{"replaced by the older one again", older, true, 35},
	} {
		if step.replaced {
			s.observe(asterisk.ConnectionLost{Err: errors.New("test: Asterisk is replaced")})
			s.mu.Lock()
			s.st.contacts.Note(down)
			s.mu.Unlock()
		}
		ctrl.mu.Lock()
		ctrl.version, ctrl.failVersion, ctrl.commands = step.version, step.version == "", nil
		ctrl.mu.Unlock()
		for range time.Hour / downLook {
			clk.Advance(downLook)
			looked()
		}
		ctrl.mu.Lock()
		if n := len(ctrl.commands); n != step.want {
			t.Errorf("%s: the server had the line checked %d times in an hour, want %d", step.name, n, step.want)
		}
		ctrl.mu.Unlock()
	}
}
