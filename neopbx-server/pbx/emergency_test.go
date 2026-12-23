package pbx

import (
	"context"
	"strings"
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

// A device that leaves the phone system stays in Asterisk while it is on an
// emergency call and for the hour after it, and then leaves (#2840). A device
// without one leaves at once.
func TestADeviceOnAnEmergencyCallStaysInAsterisk(t *testing.T) {
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, func(o *Options) {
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
