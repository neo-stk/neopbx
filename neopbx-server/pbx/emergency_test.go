package pbx

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// emergencyRouting sends emergency numbers of Germany out on a line.
type emergencyRouting struct{ r *engine.Routing }

func (e emergencyRouting) Routing(context.Context) (*engine.Routing, error) { return e.r, nil }

// emergencyHarness is a server over the configuration folder dir whose
// devices can leave, with a line for emergency calls.
func emergencyHarness(t *testing.T, dir string, kept KeptDevices) (*harness, *leavingPart) {
	t.Helper()
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	h := newHarnessIn(t, dir, func(o *Options) {
		o.KeptDevices = kept
		o.Routing = emergencyRouting{&engine.Routing{Plan: plan, Trunks: map[string]engine.Trunk{"1": {ID: "1", Enabled: true, Outbound: true, MainNumber: "+493023125000", Domain: "carrier.example", CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatE164}},
			Emergency: engine.EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"}}}
	})
	src := NewSettingsSource(func(context.Context) (*config.Config, error) {
		cfg := defaultSettings(t)
		cfg.AsteriskConfigDir = h.dir
		return cfg, nil
	}, testPassword)
	gone := &leavingPart{}
	src.Add(gone)
	h.svc.o.Source = src
	return h, gone
}

// memoryKept is KeptDevices in memory: what the database has over a restart.
type memoryKept struct {
	mu   sync.Mutex
	list []KeptDevice
	// unread is what reading it fails with
	unread error
}

func (m *memoryKept) LoadKeptDevices(context.Context) ([]KeptDevice, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.list), m.unread
}

func (m *memoryKept) SaveKeptDevices(_ context.Context, list []KeptDevice) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.list = slices.Clone(list)
	return nil
}

func (m *memoryKept) get() []KeptDevice {
	list, _ := m.LoadKeptDevices(context.Background())
	return list
}

// A device that left within the hour after its emergency call is there again
// after the server starts anew, with its own SIP password and for its own
// client alone, and is gone with its password when the hour is over: during
// the new server's run, or already at its start (#2854).
func TestADeviceKeptForACallBackSurvivesARestart(t *testing.T) {
	for _, tc := range []struct {
		name string
		// off is how long no server runs, onCall that the emergency call is
		// still up when the first one stops
		off    time.Duration
		onCall bool
		stays  bool
	}{
		{"within the hour", 10 * time.Minute, false, true},
		{"during the call", 10 * time.Minute, true, true},
		{"after the hour", 61 * time.Minute, false, false},
		// A backup made during the call, restored days later
		{"days after a call that was up", 49 * time.Hour, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, store := t.TempDir(), &memoryKept{}
			h, gone := emergencyHarness(t, dir, store)
			alice := h.link.AddPhone("dev-alice1", asterisk.Party{Name: "Alice", Number: "201"}, fake.Behaviour{})
			h.link.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Millisecond})
			h.svc.SetEmergencyDetails(func(context.Context, string) EmergencyDetails { return EmergencyDetails{Owner: "1:web:7"} })
			h.start()
			h.connect(time.Now())
			section := endpointSection(h.file(astconf.FilePJSIPDevices), "alice1")
			alice.Dial("112")
			h.eventually("the emergency call", func() bool { return len(store.get()) == 1 && store.get()[0].Memory.OnEmergency })
			if !tc.onCall {
				alice.HangUp()
				h.eventually("the end of the call", func() bool { return len(store.get()) == 1 && !store.get()[0].Memory.OnEmergency })
			}
			gone.gone.Store(true)
			h.change(func(*Model) {})
			h.svc.Stop()

			next, gone := emergencyHarness(t, dir, store)
			gone.gone.Store(true)
			next.clk.Advance(h.clk.Now().Add(tc.off).Sub(next.clk.Now()))
			next.start()
			has := func() bool {
				return strings.Contains(next.file(astconf.FilePJSIPDevices), astconf.DeviceEndpoint("alice1"))
			}
			if has() != tc.stays {
				t.Fatalf("after the start: device there %v, want %v", has(), tc.stays)
			}
			if tc.stays {
				if strings.Contains(next.file(astconf.FilePJSIPDevices), "dev-bob1") {
					t.Error("a device without an emergency call is back")
				}
				now := endpointSection(next.file(astconf.FilePJSIPDevices), "alice1")
				if p := passwordLine(section); p == "" || passwordLine(now) != p {
					t.Errorf("its password changed: %q, before %q", passwordLine(now), p)
				}
				d, err := next.svc.EmergencyDevices(context.Background())
				if err != nil || d["alice1"].Owner != "1:web:7" {
					t.Errorf("devices that stay: %+v, %v", d, err)
				}
				next.clk.Advance(61 * time.Minute)
				next.eventually("the device to leave by itself", func() bool { return !has() })
			}
			next.eventually("the memory to go", func() bool { return len(store.get()) == 0 })
			if d, err := next.svc.EmergencyDevices(context.Background()); err != nil || len(d) != 0 {
				t.Errorf("after the hour: %+v, %v", d, err)
			}
		})
	}
}

// What the server cannot read, such as a backup's memory sealed with another
// server's secret, brings no device back and does not stay in the database. A
// time ahead of the clock keeps a device no longer than an hour (#2854).
func TestAKeptDeviceComesBackOnlyFromAMemoryThatCanBeTrue(t *testing.T) {
	entry := func(at time.Time) KeptDevice {
		return KeptDevice{Memory: engine.EmergencyMemory{Device: engine.Device{ID: "gone1", ExtensionID: "alice"}, Began: at, At: at},
			Asterisk: &astconf.Device{ID: "gone1", Extension: "201", Password: "kept-for-the-call-back", Transport: astconf.TransportUDP, Codecs: []string{"alaw"}}}
	}
	t.Run("not readable", func(t *testing.T) {
		store := &memoryKept{unread: errors.New("sealed with another secret")}
		h, _ := emergencyHarness(t, t.TempDir(), store)
		store.list = []KeptDevice{entry(h.clk.Now())}
		h.start()
		if strings.Contains(h.file(astconf.FilePJSIPDevices), "gone1") {
			t.Error("a device came back")
		}
		h.eventually("the memory to go", func() bool {
			store.mu.Lock()
			defer store.mu.Unlock()
			return len(store.list) == 0
		})
	})
	t.Run("from the future", func(t *testing.T) {
		store := &memoryKept{}
		h, _ := emergencyHarness(t, t.TempDir(), store)
		store.list = []KeptDevice{entry(h.clk.Now().Add(48 * time.Hour))}
		h.start()
		has := func() bool { return strings.Contains(h.file(astconf.FilePJSIPDevices), "gone1") }
		if !has() {
			t.Fatal("the device did not come back")
		}
		h.clk.Advance(61 * time.Minute)
		h.eventually("the device to leave within the hour", func() bool { return !has() })
	})
}

// endpointSection is everything the devices' file says about a device.
func endpointSection(file, id string) string {
	var out strings.Builder
	in := false
	for _, line := range strings.Split(file, "\n") {
		if strings.HasPrefix(line, "[") {
			in = strings.HasPrefix(line, "["+astconf.DeviceEndpoint(id)+"]")
		}
		if in {
			out.WriteString(line + "\n")
		}
	}
	return out.String()
}

func passwordLine(section string) string {
	for _, line := range strings.Split(section, "\n") {
		if strings.HasPrefix(line, "password") {
			return line
		}
	}
	return ""
}

// A device that leaves the phone system stays in Asterisk while it is on an
// emergency call and for the hour after it, and then leaves (#2840). A device
// without one leaves at once.
func TestADeviceOnAnEmergencyCallStaysInAsterisk(t *testing.T) {
	h, gone := emergencyHarness(t, t.TempDir(), nil)
	alice := h.link.AddPhone("dev-alice1", asterisk.Party{Name: "Alice", Number: "201"}, fake.Behaviour{})
	h.link.AddPhone("dev-bob1", asterisk.Party{Name: "Bob", Number: "202"}, fake.Behaviour{})
	h.link.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Millisecond})
	h.start()
	h.connect(time.Now())
	alice.Dial("112")
	h.eventually("the emergency call", func() bool {
		d, err := h.svc.EmergencyDevices(context.Background())
		return err == nil && d["alice1"].OnCall
	})
	has := func(id string) bool {
		return strings.Contains(h.file(astconf.FilePJSIPDevices), "["+astconf.DeviceEndpoint(id)+"]")
	}
	apply := func() { t.Helper(); h.change(func(*Model) {}) }
	gone.gone.Store(true)
	apply()
	if !has("alice1") || has("bob1") {
		t.Fatalf("during the call: alice %v, bob %v; want her phone alone", has("alice1"), has("bob1"))
	}
	// Nobody's state and none of the extension's messages reach it any more
	if f := h.file(astconf.FilePJSIPDevices); strings.Contains(f, "mailboxes") || !strings.Contains(f, "subscribe_context = "+astconf.MessageContext) && !strings.Contains(f, "subscribe_context="+astconf.MessageContext) {
		t.Errorf("it still watches the extension or others:\n%s", f)
	}
	// and Asterisk ends the subscriptions it had (#2859)
	if s := endpointSection(h.file(astconf.FilePJSIPDevices), "alice1"); !strings.Contains(s, "allow_subscribe = no") {
		t.Errorf("it may still subscribe:\n%s", s)
	}
	alice.HangUp()
	h.eventually("the end of the call", func() bool { return h.status().ActiveCalls == 0 })
	apply()
	if !has("alice1") {
		t.Fatal("the device left within the hour of the call back")
	}
	h.clk.Advance(61 * time.Minute)
	h.eventually("the device to leave by itself", func() bool { return !has("alice1") })
}

// leavingPart is part whose devices can leave.
type leavingPart struct{ gone atomic.Bool }

func (p *leavingPart) Fill(ctx context.Context, m *Model) error {
	if err := (part{}).Fill(ctx, m); err != nil {
		return err
	}
	for i := range m.Asterisk.Devices {
		m.Asterisk.Devices[i].Mailbox = "201@" + astconf.MailboxContext
	}
	if p.gone.Load() {
		m.Asterisk.Devices, m.Devices = nil, nil
	}
	return nil
}
