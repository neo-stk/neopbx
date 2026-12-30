package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// A number a line sent that is no full number shows as it came, on the phones
// and in the call's record. When somebody else could be reached with it here,
// nobody gets it as a number: the name says it. Zeros, the words phone
// companies write in digits and what is no number stay hidden (#3580, #1944).
func TestANumberThatWasSentIsNotAnonymous(t *testing.T) {
	outsideLine := func(r *Routing) {
		r.Outbound = append(r.Outbound, OutboundRule{ID: "r9", Prefix: "9", StripDigits: 1, TrunkIDs: []string{"1"}})
	}
	areaCode := func(r *Routing) { r.AreaCode = "30" }
	for _, tc := range []struct {
		sent, name string
		change     func(*Routing)
		// What the phone shows, and the record's number, name and received number
		shown, shownName, number, received string
	}{
		{sent: "4502", shown: "4502", number: "4502", received: "4502"},
		{sent: "45-02", name: "Lab", shown: "4502", shownName: "Lab", number: "4502", received: "4502"},
		{sent: "0310", shown: "0310", number: "0310", received: "0310"},
		// Alice has 201
		{sent: "201", shown: "anonymous", shownName: "201 (Carrier A)", received: "201"},
		{sent: "201", name: `Max "M"`, shown: "anonymous", shownName: "Max 'M' 201 (Carrier A)", received: "201"},
		{sent: "0201", shown: "anonymous", shownName: "0201 (Carrier A)", received: "0201"},
		// Emergency numbers
		{sent: "112", shown: "anonymous", shownName: "112 (Carrier A)", received: "112"},
		{sent: "110", shown: "anonymous", shownName: "110 (Carrier A)", received: "110"},
		{sent: "+49112", shown: "anonymous", shownName: "+49112 (Carrier A)", received: "+49112"},
		{sent: "9112", change: outsideLine, shown: "anonymous", shownName: "9112 (Carrier A)", received: "9112"},
		// A stranger, through the area code or an outside line
		{sent: "23125150", change: areaCode, shown: "anonymous", shownName: "23125150 (Carrier A)", received: "23125150"},
		{sent: "903023125150", change: outsideLine, shown: "anonymous", shownName: "903023125150 (Carrier A)", received: "903023125150"},
		// A help line of another country in use
		{sent: "3114", change: func(r *Routing) { r.DepartmentCountry = map[string]string{"d9": "FR"} },
			shown: "anonymous", shownName: "3114 (Carrier A)", received: "3114"},
		{sent: "3114", name: "Lab", shown: "3114", shownName: "Lab", number: "3114", received: "3114"},
		// Hidden, or no number
		{sent: "0", shown: "anonymous", received: "anonymous"},
		{sent: "0000", shown: "anonymous", received: "anonymous"},
		{sent: "266696687", shown: "anonymous", received: "anonymous"},
		{sent: "alice", shown: "anonymous", received: "anonymous"},
	} {
		t.Run(tc.sent+tc.name, func(t *testing.T) {
			var change []func(*Routing)
			if tc.change != nil {
				change = append(change, tc.change)
			}
			h := newRoutingHarness(t, change...)
			h.carrierA.CallIn("03023125001", asterisk.Party{Number: tc.sent, Name: tc.name}, nil)
			h.settle()
			if !h.a1.Ringing() {
				t.Fatal("alice does not ring")
			}
			if got := h.a1.ShownCaller(); got.Number != tc.shown || got.Name != tc.shownName {
				t.Errorf("a1 shows %+v, want %q %q", got, tc.shown, tc.shownName)
			}
			h.carrierA.HangUp()
			h.settle()
			rec := h.call("c1")
			if rec.Anonymous != (tc.received == "anonymous") || rec.From.Number != tc.number || rec.From.Name != tc.shownName || rec.CallerIDReceived != tc.received {
				t.Errorf("record anonymous %v from %+v received %q", rec.Anonymous, rec.From, rec.CallerIDReceived)
			}
			h.assertClean()
		})
	}
}

// brokenDirectory cannot say who has a number.
type brokenDirectory struct{ *MemoryDirectory }

func (brokenDirectory) ResolveNumber(context.Context, string) (Destination, error) {
	return Destination{}, errors.New("the directory does not answer")
}

// While nobody can say whose number it is, it may be somebody's here: no phone
// gets it as a number.
func TestASentNumberIsNoNumberWhileTheDirectoryDoesNotAnswer(t *testing.T) {
	h := newRoutingHarnessWith(t, func(c *Config) { c.Directory = brokenDirectory{c.Directory.(*MemoryDirectory)} })
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "4502"}, nil)
	h.settle()
	if got := h.a1.ShownCaller(); got.Number != "anonymous" || got.Name != "4502 (Carrier A)" {
		t.Errorf("a1 shows %+v", got)
	}
	h.carrierA.HangUp()
	h.settle()
	h.assertClean()
}

// A caller who withholds a short number is as hidden as any other, whatever the
// line passes on.
func TestAWithheldShortNumberStaysHidden(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.CallInWith("03023125001", asterisk.Party{Number: "4502", Name: "Lab"}, nil, map[string]string{"CALLERID(num-pres)": "prohib_passed_screen"})
	h.settle()
	if got := h.a1.ShownCaller(); got.Number != "anonymous" || got.Name != "" {
		t.Errorf("a1 shows %+v", got)
	}
	h.carrierA.HangUp()
	h.settle()
	if rec := h.call("c1"); !rec.Anonymous || rec.From.Number != "" || rec.From.Name != "" || rec.CallerIDReceived != "anonymous" {
		t.Errorf("record anonymous %v from %+v received %q", rec.Anonymous, rec.From, rec.CallerIDReceived)
	}
	h.assertClean()
	// Also when the number is still with who calls
	c := &Call{e: h.eng, caller: &Leg{}, shownNumber: "anonymous"}
	if n, ok := c.takeSentNumber(outsideCaller{Party: asterisk.Party{Number: "4502"}, Hidden: true}, Trunk{}, nil); ok || c.rec.CallerIDReceived != "" {
		t.Errorf("a hidden caller's number was taken: %q", n)
	}
}

// Blocks and inbound rules read the number as it came, also when no phone
// gets it. What is meant for hidden callers takes only them.
func TestBlocksAndRulesReadASentNumber(t *testing.T) {
	block := func(pattern string) func(*Routing) {
		return func(r *Routing) { r.Blocked = []Block{{Pattern: pattern, Direction: "inbound"}} }
	}
	for _, tc := range []struct {
		sent, pattern string
		blocked       bool
	}{
		{"4502", "4502", true}, {"4502", "45*", true}, {"4502", "*", true}, {"201", "201", true}, {"112", "112", true},
		{"4502", "4503", false}, {"4502", "anonymous", false}, {"201", "anonymous", false}, {"4502", "+45*", false},
		{"0000", "anonymous", true}, {"alice", "anonymous", true},
		// Too long for a number, with a blocked start
		{"03023125150999999999", "+4930*", true}, {"004930231251509999999", "+4930*", true},
	} {
		t.Run(tc.sent+" "+tc.pattern, func(t *testing.T) {
			h := newRoutingHarness(t, block(tc.pattern))
			h.carrierA.CallIn("03023125001", asterisk.Party{Number: tc.sent}, nil)
			h.settle()
			if h.a1.Ringing() == tc.blocked {
				t.Errorf("rings %v", h.a1.Ringing())
			}
			h.carrierA.HangUp()
			h.settle()
			h.assertClean()
		})
	}
	for _, tc := range []struct {
		sent, pattern string
		bob           bool
	}{{"4502", "45*", true}, {"201", "201", true}, {"4502", "anonymous", false}, {"", "anonymous", true}} {
		t.Run("rule "+tc.sent+" "+tc.pattern, func(t *testing.T) {
			h := newRoutingHarness(t, func(r *Routing) {
				r.Inbound = []InboundRule{{ID: "r", DID: "+493023125001", Pattern: tc.pattern, Destination: Ref{Kind: DestinationExtension, ID: "bob"}}}
			})
			h.carrierA.CallIn("03023125001", asterisk.Party{Number: tc.sent}, nil)
			h.settle()
			if h.b1.Ringing() != tc.bob {
				t.Errorf("bob rings %v", h.b1.Ringing())
			}
			h.carrierA.HangUp()
			h.settle()
			h.assertClean()
		})
	}
}

// Within the hour after an emergency call, a call with a short emergency
// number as its caller, or with none, may be the service calling back: it
// rings through blocks and limits and shows as a hidden number. After the
// hour it is a call like any other.
func TestTheEmergencyServiceCallsBackWithItsShortNumber(t *testing.T) {
	for _, sent := range []string{"112", "110", "+49112", "49112", "0112", ""} {
		for _, pattern := range []string{"anonymous", "*", "112", "110", "49*"} {
			t.Run(sent+" "+pattern, func(t *testing.T) {
				h := callBackHarness(t)
				h.r.Blocked = []Block{{Pattern: pattern, Direction: "both"}}
				h.r.Inbound = []InboundRule{{ID: "r", DID: "+493023125001", Pattern: "anonymous", Destination: Ref{Kind: DestinationExtension, ID: "bob"}}}
				line := h.r.Trunks["1"]
				line.CallLimit, line.Inbound = 1, false
				h.r.Trunks["1"] = line
				blocks := h.r.Blocked
				h.r.Blocked = nil
				emergencyCall(t, h)
				h.r.Blocked = blocks
				h.carrierA.CallIn("03023125001", asterisk.Party{Number: sent}, nil)
				h.settle()
				if !h.a1.Ringing() {
					t.Fatal("the call back does not ring")
				}
				if got := h.a1.ShownCaller(); got.Number != "anonymous" || got.Name != "" {
					t.Errorf("a1 shows %+v", got)
				}
				h.a1.Answer()
				h.advance(3 * time.Minute)
				if h.a1.Calls() != 1 {
					t.Error("a limit ended the call back")
				}
				h.a1.HangUp()
				h.settle()
				rec := h.call("c2")
				if !rec.Anonymous || rec.From.Number != "" || sent != "" && rec.CallerIDReceived != "anonymous" {
					t.Errorf("record anonymous %v from %+v received %q", rec.Anonymous, rec.From, rec.CallerIDReceived)
				}
				h.assertClean()
			})
		}
	}
}

// A number of another phone system reaches nobody from here, so nobody
// promises to call it back; a full number and one over a bridge can be.
func TestTheCallerOnTheLineSaysWhetherACallBackReachesThem(t *testing.T) {
	for sent, want := range map[string]LineParty{
		"4502":        {Number: "4502", Original: true, NoCallBack: true},
		"201":         {Name: "201 (Carrier A)", Original: true, NoCallBack: true},
		"03023125150": {Number: "+493023125150", Original: true},
	} {
		h := newRoutingHarness(t)
		h.carrierA.CallIn("03023125001", asterisk.Party{Number: sent}, nil)
		h.settle()
		if got := h.lineCaller("c1"); got != want {
			t.Errorf("%s: %+v, want %+v", sent, got, want)
		}
		h.carrierA.HangUp()
		h.settle()
	}
	h := newRoutingHarness(t, withBridge())
	other := h.ast.AddPhone("trk-b7", asterisk.Party{}, fake.Behaviour{})
	other.CallIn("202", asterisk.Party{Number: "301"}, nil)
	h.settle()
	if got := h.lineCaller("c1"); got.Number != "8301" || got.NoCallBack {
		t.Errorf("over a bridge: %+v", got)
	}
}

// Only the server's own phonebook is asked who has a number of another phone
// system.
func TestASentNumberIsLookedUpOnTheServerOnly(t *testing.T) {
	h := newRoutingHarness(t)
	names := newSlowNames("Lab")
	close(names.release)
	withNames(h, names, time.Minute)
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "4502"}, nil)
	h.settle()
	names.wait(t)
	names.mu.Lock()
	defer names.mu.Unlock()
	if got := names.asked; len(got) != 1 || got[0] != "d1 4502 on the server" {
		t.Errorf("asked %q", got)
	}
	h.carrierA.HangUp()
	h.settle()
}

// Over a bridge the other side passes on what its line sent. An emergency
// number stays hidden there, as it may be the service calling back.
func TestASentNumberOverABridge(t *testing.T) {
	for _, tc := range []struct{ sent, shown, name string }{{"+49302312515099999999", "+49302312515099999999", ""}, {"+49112", "anonymous", ""}, {"+0201", "anonymous", "+0201 (Berlin office)"}} {
		t.Run(tc.sent, func(t *testing.T) {
			h := newRoutingHarness(t, withBridge())
			other := h.ast.AddPhone("trk-b7", asterisk.Party{}, fake.Behaviour{})
			other.CallIn("202", asterisk.Party{Number: tc.sent}, nil)
			h.settle()
			if got := h.b1.ShownCaller(); got.Number != tc.shown || got.Name != tc.name {
				t.Errorf("b1 shows %+v", got)
			}
			other.HangUp()
			h.settle()
			if rec := h.call("c1"); rec.Anonymous != (tc.sent == "+49112") {
				t.Errorf("record %+v", rec)
			}
			h.assertClean()
		})
	}
}

// lineCaller is who is on the line of a running call.
func (h *harness) lineCaller(id string) (p LineParty) {
	h.t.Helper()
	if err := h.eng.Exec(h.t.Context(), func() { p = h.eng.calls[id].LineCaller() }); err != nil {
		h.t.Fatal(err)
	}
	return p
}
