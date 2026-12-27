package pbx

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// After a connect to an Asterisk that started again, a phone it has not
// checked counts as registered, and the server has it checked at once, a few
// phones at a time (#3064). One that turns out to be gone does not count.
func TestTheServerHasThePhonesCheckedAfterAConnect(t *testing.T) {
	const phones = 25
	uri := func(i int) string { return fmt.Sprintf("sip:p%02d@203.0.113.10:5060;transport=tcp;ob", i) }
	list := "  Contact:  <Aor/ContactUri...> <Hash....> <Status> <RTT(ms)..>\n"
	for i := range phones {
		list += fmt.Sprintf("  Contact:  dev-p%02d/%-20.20s %s NonQual         nan\n", i, uri(i), asterisk.ContactKey(uri(i)))
	}
	list += "  Contact:  dev-gone/sip:gone@203.0.113.11 0123456789 Unavail         nan\n"
	h := newHarness(t)
	rec := &liveRecorder{devices: map[string]bool{}, trunks: map[string]live.Registration{}}
	h.svc.o.Live = rec
	h.control.reply = func(command string) string {
		if command == "pjsip show contacts" {
			return list
		}
		return ""
	}
	h.start()
	h.connect(time.Now())
	h.eventually("the contacts", func() bool { return h.svc.DevicesKnown() })
	if got := h.svc.OnlineDevices(); len(got) != phones || got["dev-gone"] {
		t.Errorf("registered: %v", got)
	}
	checked := func() (n int) {
		for _, c := range h.control.got() {
			if strings.HasPrefix(c, "pjsip qualify ") {
				n++
			}
		}
		return n
	}
	h.eventually("the first checks", func() bool { return checked() == checkBurst })

	// Asterisk's own check found the last phone gone meanwhile
	last := fmt.Sprintf("dev-p%02d", phones-1)
	h.link.out <- asterisk.ContactStatusChange{Endpoint: asterisk.Endpoint{Tech: "PJSIP", Resource: last},
		Contact: asterisk.Contact{URI: uri(phones - 1), Status: asterisk.ContactUnreachable}}
	h.eventually("the phone that is gone", func() bool {
		online, heard := rec.device(last)
		return heard && !online && !h.svc.OnlineDevices()[last]
	})
	if n := checked(); n != checkBurst {
		t.Errorf("%d phones were checked at once", n)
	}
	h.eventually("the other checks", func() bool {
		h.clk.Advance(checkEvery)
		return checked() >= phones-1
	})
	for _, c := range h.control.got() {
		if c == "pjsip qualify dev-gone" || c == "pjsip qualify "+last {
			t.Errorf("%s although Asterisk had checked it", c)
		}
	}
}

// An Asterisk that has not loaded its SIP part yet cannot list its contacts:
// nobody is told that every phone is offline while the server asks again.
func TestNobodyIsOfflineWhileAsteriskLoadsItsSIPPart(t *testing.T) {
	h := newHarness(t)
	rec := &liveRecorder{devices: map[string]bool{}, trunks: map[string]live.Registration{}}
	h.svc.o.Live = rec
	var loaded atomic.Bool
	h.control.reply = func(command string) string {
		if command != listContacts {
			return ""
		}
		if !loaded.Load() {
			return "No such command 'pjsip show contacts'"
		}
		return "  Contact:  dev-alice1/sip:alice1@203.0.113.10 0123456789 Avail         1.0\n"
	}
	h.start()
	h.connect(time.Now())
	asked := func() (n int) {
		for _, c := range h.control.got() {
			if c == listContacts {
				n++
			}
		}
		return n
	}
	// The lines' state reads the list once too
	h.eventually("the first lists", func() bool { return asked() >= 2 })
	if h.svc.DevicesKnown() {
		t.Error("the devices count as known after a list that failed")
	}
	loaded.Store(true)
	h.eventually("the contacts", func() bool { h.clk.Advance(listAgain); return h.svc.DevicesKnown() })
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.connect) != 1 || !rec.connect[0]["dev-alice1"] {
		t.Errorf("told: %v", rec.connect)
	}
}

// Once a site's gateway is back, Asterisk is to ask the phones it did not
// reach meanwhile, and only those: its next round is up to a minute off.
func TestAsteriskAsksTheDevicesItDidNotReach(t *testing.T) {
	h := newHarness(t)
	h.control.reply = func(command string) string {
		if command == "pjsip show contacts" {
			return "  Contact:  <Aor/ContactUri...> <Hash....> <Status> <RTT(ms)..>\n" +
				"  Contact:  dev-1/sip:dev-1@127.77.0.1:4001 0123456781 Unavail         nan\n" +
				"  Contact:  dev-2/sip:dev-2@127.77.0.1:4002 0123456782 Avail         1.187\n" +
				"  Contact:  dev-4/sip:dev-4@127.77.0.2:4004 0123456784 Unavail         nan\n"
		}
		return ""
	}
	h.start()
	h.connect(time.Now())
	h.eventually("the contacts", func() bool { return h.svc.DevicesKnown() })
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); h.svc.CheckDevices(ctx, []string{"dev-1", "dev-2", "dev-3"}) }()
	asked := func() (out []string) {
		for _, c := range h.control.got() {
			if r, ok := strings.CutPrefix(c, "pjsip qualify "); ok {
				out = append(out, r)
			}
		}
		return out
	}
	h.eventually("the question", func() bool { return len(asked()) > 0 })
	cancel()
	<-done
	if got := asked(); !slices.Equal(got, []string{"dev-1"}) {
		t.Errorf("Asterisk asks %v, want dev-1 alone", got)
	}
}

// An app that is back while Asterisk calls it unreachable is checked at once,
// up to three times; one Asterisk reaches is not. A check of Asterisk's from
// before that runs out just after the app is back counts too (#3247).
func TestAnAppThatIsBackIsCheckedAtOnce(t *testing.T) {
	h := newHarness(t)
	h.control.reply = func(command string) string {
		if command == "pjsip show contacts" {
			return "  Contact:  <Aor/ContactUri...> <Hash....> <Status> <RTT(ms)..>\n" +
				"  Contact:  dev-1/sip:dev-1@127.77.0.1:4001 0123456781 Unavail         nan\n" +
				"  Contact:  dev-2/sip:dev-2@127.77.0.1:4002 0123456782 Avail         1.187\n"
		}
		return ""
	}
	h.start()
	// The socket can be there long before the server knows the contacts
	h.svc.DeviceBack("1")
	h.svc.DeviceBack("2")
	for range 2 * backFor / checkEvery {
		h.clk.Advance(checkEvery)
		time.Sleep(time.Millisecond)
	}
	h.connect(time.Now())
	h.eventually("three checks of dev-1", func() bool { h.clk.Advance(checkEvery); return len(h.checked()) == 3 })
	if got := h.checked(); !slices.Equal(got, []string{"dev-1", "dev-1", "dev-1"}) {
		t.Errorf("Asterisk checks %v", got)
	}
	h.eventually("the end of the look", func() bool { h.clk.Advance(checkEvery); return h.lookedAfter() == 0 })
	if got := h.checked(); len(got) != 3 {
		t.Errorf("Asterisk checks %v in the end", got)
	}
	h.svc.DeviceBack("2")
	h.link.out <- asterisk.ContactStatusChange{Endpoint: asterisk.Endpoint{Tech: "PJSIP", Resource: "dev-2"},
		Contact: asterisk.Contact{URI: "sip:dev-2@127.77.0.1:4002", Status: asterisk.ContactUnreachable}}
	h.eventually("the check of dev-2", func() bool { h.clk.Advance(checkEvery); return slices.Contains(h.checked(), "dev-2") })
}

// Hundreds of apps come back in the same moment after a restart: ten are checked
// every tenth of a second, and all of them are, also those whose turn comes after
// backFor.
func TestManyAppsThatAreBackAreCheckedSpreadOverTime(t *testing.T) {
	const apps = 450
	h := newHarness(t)
	list := "  Contact:  <Aor/ContactUri...> <Hash....> <Status> <RTT(ms)..>\n"
	for i := range apps {
		list += fmt.Sprintf("  Contact:  dev-%d/sip:dev-%d@127.77.0.1:%d 0123456%03d Unavail         nan\n", i, i, 4000+i, i)
	}
	h.control.reply = func(command string) string {
		if command == "pjsip show contacts" {
			return list
		}
		return ""
	}
	h.start()
	h.connect(time.Now())
	h.eventually("the contacts", func() bool { return h.svc.DevicesKnown() })
	h.svc.mu.Lock()
	h.svc.st.back = map[string]*backDevice{}
	for i := range apps {
		h.svc.st.back[fmt.Sprintf("dev-%d", i)] = &backDevice{until: h.clk.Now().Add(backFor), next: h.clk.Now()}
	}
	h.svc.mu.Unlock()
	h.svc.DeviceBack("0")
	seen := func() int {
		all := map[string]bool{}
		for _, r := range h.checked() {
			all[r] = true
		}
		return len(all)
	}
	for n := checkBurst; n <= apps; n += checkBurst {
		h.eventually(fmt.Sprintf("the check of %d apps", n), func() bool { return seen() >= n })
		time.Sleep(10 * time.Millisecond)
		if got := seen(); got != n {
			t.Fatalf("%d apps are checked at once, want %d", got, n)
		}
		h.clk.Advance(checkEvery)
	}
}

// checked are the endpoints Asterisk was asked to check, in order.
func (h *harness) checked() (out []string) {
	for _, c := range h.control.got() {
		if r, ok := strings.CutPrefix(c, "pjsip qualify "); ok {
			out = append(out, r)
		}
	}
	return out
}

func (h *harness) lookedAfter() int {
	h.svc.mu.Lock()
	defer h.svc.mu.Unlock()
	return len(h.svc.st.back)
}
