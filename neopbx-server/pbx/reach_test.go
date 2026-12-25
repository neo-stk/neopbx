package pbx

import (
	"fmt"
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
