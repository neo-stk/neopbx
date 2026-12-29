package pbx

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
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
}

// While Asterisk does not list its contacts, an app that is back is checked too,
// unless Asterisk calls it online: nobody knows whether Asterisk reaches it (#3377).
func TestAnAppThatIsBackIsCheckedWithoutAListOfContacts(t *testing.T) {
	h := newHarness(t, func(o *Options) {
		o.Kept = func(context.Context) map[string]time.Duration { return map[string]time.Duration{"1": 25 * time.Second} }
	})
	h.control.reply = func(command string) string {
		if command == listContacts {
			return "No such command 'pjsip show contacts'"
		}
		return ""
	}
	h.start()
	h.connect(time.Now())
	h.eventually("the end of the wait for the list", func() bool { h.clk.Advance(listAgain); return h.svc.DevicesKnown() })
	h.svc.mu.Lock()
	h.svc.st.online["dev-2"] = true
	h.svc.mu.Unlock()
	if got := h.svc.OnlineDevices(); !maps.Equal(got, map[string]bool{"dev-1": true, "dev-2": true}) {
		t.Errorf("registered: %v", got)
	}
	h.svc.DeviceBack("1")
	h.svc.DeviceBack("2")
	h.eventually("the end of the look", func() bool { h.clk.Advance(checkEvery); return h.lookedAfter() == 0 })
	if got := h.checked(); !slices.Equal(got, []string{"dev-1", "dev-1", "dev-1"}) {
		t.Errorf("Asterisk checks %v", got)
	}
}

// Asterisk's check that went out before the app was back may run out after it
// is, up to 3 seconds later: the app is checked then, also when its socket was
// there long before the server knew the contacts.
func TestAnAppACheckRunsOutForIsCheckedAgain(t *testing.T) {
	for _, first := range []bool{false, true} {
		h := newHarness(t)
		h.control.reply = func(command string) string {
			if command == "pjsip show contacts" {
				return "  Contact:  <Aor/ContactUri...> <Hash....> <Status> <RTT(ms)..>\n" +
					"  Contact:  dev-1/sip:dev-1@127.77.0.1:4001 0123456781 Avail         1.187\n"
			}
			return ""
		}
		// tick has watchBack look once more after every tenth of a second
		tick := func(d time.Duration) {
			for range d / checkEvery {
				h.clk.Advance(checkEvery)
				time.Sleep(2 * time.Millisecond)
			}
		}
		h.start()
		if first {
			h.svc.DeviceBack("1")
			tick(2 * backFor)
		}
		h.connect(time.Now())
		h.eventually("the contacts", func() bool { return h.svc.DevicesKnown() })
		if !first {
			h.svc.DeviceBack("1")
		}
		tick(3 * time.Second)
		h.link.out <- asterisk.ContactStatusChange{Endpoint: asterisk.Endpoint{Tech: "PJSIP", Resource: "dev-1"},
			Contact: asterisk.Contact{URI: "sip:dev-1@127.77.0.1:4001", Status: asterisk.ContactUnreachable}}
		h.eventually("Asterisk's word", func() bool {
			h.svc.mu.Lock()
			defer h.svc.mu.Unlock()
			return h.svc.st.contacts.Unreachable("dev-1")
		})
		tick(2 * checkEvery)
		h.eventually("the check", func() bool { return len(h.checked()) == 1 })
		tick(backAgain)
		h.eventually("the second check", func() bool { return len(h.checked()) == 2 })
		tick(backLast - 2*checkEvery)
		if n := len(h.checked()); n != 2 {
			t.Errorf("%d checks before the second ran out", n)
		}
		tick(4 * checkEvery)
		h.eventually("the last check", func() bool { return len(h.checked()) == 3 })
	}
}

// The call engine learns of an app that is back, and its five seconds begin with
// the app's first check: with hundreds of apps that is seconds later.
func TestAnAppsTimeBeginsWithItsFirstCheck(t *testing.T) {
	const apps = 600
	h := newHarness(t)
	list := "  Contact:  <Aor/ContactUri...> <Hash....> <Status> <RTT(ms)..>\n"
	for i := range apps {
		list += fmt.Sprintf("  Contact:  dev-%03d/sip:dev-%03d@127.77.0.1:%d 0123456%03d Unavail         nan\n", i, i, 4000+i, i)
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
	for i := range apps {
		h.svc.DeviceBack(fmt.Sprintf("%03d", i))
	}
	waits := func(id string) bool {
		may, err := h.svc.DeviceMoving(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		return !may
	}
	if !waits("000") || !waits("599") {
		t.Fatal("the engine does not know that the apps are back")
	}
	began := h.clk.Now()
	h.eventually("the last app's first check", func() bool {
		if slices.Contains(h.checked(), "dev-599") {
			return true
		}
		h.clk.Advance(checkEvery)
		return false
	})
	late := h.clk.Now().Sub(began)
	h.clk.Advance(engine.MoveWait - time.Second)
	if late < engine.MoveWait || !waits("599") {
		t.Errorf("checked after %v, and not waited for 4 s later", late)
	}
	h.clk.Advance(2 * time.Second)
	h.eventually("the end of the wait", func() bool { return !waits("599") })
}

// Without Asterisk's control socket the server says so once, not for each app.
func TestAppsThatAreBackWithoutTheControlSocketAreToldOnce(t *testing.T) {
	h := newHarness(t)
	list := "  Contact:  <Aor/ContactUri...> <Hash....> <Status> <RTT(ms)..>\n"
	for i := range 40 {
		list += fmt.Sprintf("  Contact:  dev-%d/sip:dev-%d@127.77.0.1:%d 01234567%02d Unavail         nan\n", i, i, 4000+i, i)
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
	h.control.mu.Lock()
	h.control.down = true
	h.control.mu.Unlock()
	var logged bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logged)
	for i := range 40 {
		h.svc.DeviceBack(strconv.Itoa(i))
	}
	// The first that fails ends the burst: the others keep their three checks
	h.eventually("the first try", func() bool { return h.asked() > 0 })
	if n := h.asked(); n != 1 {
		t.Errorf("%d checks are counted, one was tried", n)
	}
	h.eventually("the end of the look", func() bool { h.clk.Advance(checkEvery); return h.lookedAfter() == 0 })
	log.SetOutput(previous)
	if n := strings.Count(logged.String(), "whose app is back"); n != 1 {
		t.Errorf("the log says it %d times", n)
	}
}

// An app whose connection the SIP keeper holds counts as registered after the
// server's restart, although Asterisk calls it unreachable, until the keeper gives
// it up. One that is reachable, or that the keeper does not hold, is as before.
func TestAnAppTheKeeperHoldsCountsAsRegistered(t *testing.T) {
	h := newHarness(t, func(o *Options) {
		o.Kept = func(context.Context) map[string]time.Duration {
			return map[string]time.Duration{"1": 20 * time.Second, "2": 20 * time.Second, "3": 20 * time.Second}
		}
	})
	rec := &liveRecorder{devices: map[string]bool{}, trunks: map[string]live.Registration{}}
	h.svc.o.Live = rec
	h.control.reply = func(command string) string {
		if command == "pjsip show contacts" {
			return "  Contact:  <Aor/ContactUri...> <Hash....> <Status> <RTT(ms)..>\n" +
				"  Contact:  dev-1/sip:dev-1@127.77.0.1:4001 0123456781 Unavail         nan\n" +
				"  Contact:  dev-2/sip:dev-2@127.77.0.1:4002 0123456782 Unavail         nan\n" +
				"  Contact:  dev-4/sip:dev-4@127.77.0.1:4004 0123456784 Unavail         nan\n"
		}
		return ""
	}
	h.start()
	h.connect(time.Now())
	h.eventually("the contacts", func() bool { return h.svc.DevicesKnown() })
	if got := h.svc.OnlineDevices(); !maps.Equal(got, map[string]bool{"dev-1": true, "dev-2": true}) {
		t.Errorf("registered: %v", got)
	}
	// The second one's app is back, and does not answer Asterisk
	h.svc.DeviceBack("2")
	h.eventually("the end of the second", func() bool { h.clk.Advance(checkEvery); online, heard := rec.device("dev-2"); return heard && !online })
	if got := h.svc.OnlineDevices(); !maps.Equal(got, map[string]bool{"dev-1": true}) {
		t.Errorf("registered: %v", got)
	}
	h.eventually("the end of the first", func() bool {
		h.clk.Advance(keptEvery)
		online, heard := rec.device("dev-1")
		return heard && !online
	})
	if h.clk.Now().Sub(testStart) < 20*time.Second || len(h.svc.OnlineDevices()) != 0 {
		t.Errorf("after %v registered: %v", h.clk.Now().Sub(testStart), h.svc.OnlineDevices())
	}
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

// asked is how many checks of apps that are back were tried.
func (h *harness) asked() (n int) {
	h.svc.mu.Lock()
	defer h.svc.mu.Unlock()
	for _, d := range h.svc.st.back {
		n += d.asked
	}
	return n
}
