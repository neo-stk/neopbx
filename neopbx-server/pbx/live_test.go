package pbx

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// liveRecorder is a LiveListener that keeps what it heard.
type liveRecorder struct {
	mu      sync.Mutex
	devices map[string]bool
	connect []map[string]bool
	trunks  map[string]live.Registration
	testing map[string][]bool
}

func (r *liveRecorder) DeviceRegistered(resource string, online bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.devices[resource] = online
}

func (r *liveRecorder) DevicesRegistered(online map[string]bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.connect = append(r.connect, online)
}

func (r *liveRecorder) TrunksRegistered(regs map[string]live.Registration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, v := range regs {
		r.trunks[k] = v
	}
}

func (r *liveRecorder) device(resource string) (online, heard bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	online, heard = r.devices[resource]
	return online, heard
}

func (r *liveRecorder) trunk(resource string) (live.Registration, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	reg, ok := r.trunks[resource]
	return reg, ok
}

func TestTheLinkTellsTheLiveStateAboutRegistrations(t *testing.T) {
	h := newHarness(t)
	rec := &liveRecorder{devices: map[string]bool{}, trunks: map[string]live.Registration{}}
	h.svc.o.Live = rec
	src := NewSettingsSource(func(context.Context) (*config.Config, error) {
		cfg := defaultSettings(t)
		cfg.AsteriskConfigDir = h.dir
		return cfg, nil
	}, testPassword)
	src.Add(part{})
	h.svc.o.Source = src
	h.link.AddPhone("dev-alice1", asterisk.Party{Name: "Alice", Number: "201"}, fake.Behaviour{})
	bob := h.link.AddPhone("dev-bob1", asterisk.Party{Name: "Bob", Number: "202"}, fake.Behaviour{})
	trunk := h.link.AddPhone("trk-7", asterisk.Party{Name: "Provider"}, fake.Behaviour{})
	h.start()
	h.connect(time.Now())
	// Without a list of contacts the endpoints say who is there
	h.eventually("the registrations after the connect", func() bool {
		h.clk.Advance(listAgain)
		rec.mu.Lock()
		defer rec.mu.Unlock()
		return len(rec.connect) == 1 && rec.connect[0]["dev-alice1"] && rec.connect[0]["dev-bob1"]
	})
	bob.SetOnline(false)
	h.eventually("bob's phone offline", func() bool {
		online, heard := rec.device("dev-bob1")
		return heard && !online
	})
	if got := h.svc.RegisteredEndpoints(); got["dev-bob1"] || !got["dev-alice1"] {
		t.Errorf("registered now: %v", got)
	}
	trunk.SetOnline(false)
	h.eventually("the trunk unreachable", func() bool {
		reg, ok := rec.trunk("trk-7")
		return ok && reg.Reachable != nil && !*reg.Reachable
	})
	if _, heard := rec.device("trk-7"); heard {
		t.Error("a trunk was reported as a device")
	}
}

func (r *liveRecorder) TrunkTesting(resource string, testing bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.testing == nil {
		r.testing = map[string][]bool{}
	}
	r.testing[resource] = append(r.testing[resource], testing)
}

// After a connect the live state learns whether Asterisk reaches each
// line's provider from its contacts, also for a line that sends no change
// (an address line whose provider never answers), and leaves out a line
// Asterisk does not qualify (#876, #428).
func TestAConnectTellsTheLiveStateWhichProvidersAnswer(t *testing.T) {
	h := newHarness(t)
	rec := &liveRecorder{devices: map[string]bool{}, trunks: map[string]live.Registration{}}
	h.svc.o.Live = rec
	h.svc.o.Control = &commandControl{answers: map[string]string{"pjsip show contacts": contactsOutput +
		"  Contact:  trk-9/sip:192.0.2.98:5060                       0a1b2c3d4e Unavail         nan\n"}}
	h.start()
	h.connect(time.Now())
	h.eventually("the lines' reachability after the connect", func() bool {
		reg, ok := rec.trunk("trk-9")
		return ok && reg.Reachable != nil && !*reg.Reachable
	})
	if reg, ok := rec.trunk("trk-2"); !ok || reg.Reachable == nil || !*reg.Reachable {
		t.Errorf("trk-2: %+v %v", reg, ok)
	}
	if reg, ok := rec.trunk("trk-1"); ok && reg.Reachable != nil {
		t.Errorf("a line Asterisk does not qualify got a reachability: %+v", reg)
	}
	if _, heard := rec.trunk("dev-7"); heard {
		t.Error("a device was reported as a line")
	}
}
