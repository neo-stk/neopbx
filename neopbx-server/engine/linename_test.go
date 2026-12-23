package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// salesNumber makes the harness's first number one named Sales.
func salesNumber(show ShowName) func(*Routing) {
	return func(r *Routing) {
		d := r.DIDs["+493023125001"]
		d.Name, d.ShowName = "Sales", show
		r.DIDs["+493023125001"] = d
	}
}

// The number's name goes with the caller's on the phones that ring, and the
// caller's number and the call's record stay as they are (#2663).
func TestTheNumbersNameShowsWithTheCaller(t *testing.T) {
	for _, tc := range []struct {
		show         ShowName
		caller, want string
	}{
		{ShowNameBefore, "Max Weber", "Sales: Max Weber"},
		{ShowNameAfter, "Max Weber", "Max Weber (Sales)"},
		{ShowNameAfter, "", "Sales"},
		{ShowNameOff, "Max Weber", "Max Weber"},
		{"", "Max Weber", "Max Weber"},
	} {
		h := newRoutingHarness(t, salesNumber(tc.show))
		h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123", Name: tc.caller}, nil)
		h.settle()
		if got := h.a1.ShownCaller(); got.Name != tc.want || got.Number != "04066969123" {
			t.Errorf("%q with %q: a1 shows %+v, want %q", tc.show, tc.caller, got, tc.want)
		}
		h.a1.Answer()
		h.advance(time.Second)
		h.carrierA.HangUp()
		h.settle()
		if rec := h.call("c1"); rec.From.Name != tc.caller || rec.From.Number != "+494066969123" {
			t.Errorf("record from %+v", rec.From)
		}
		h.assertClean()
	}
}

// A name a lookup finds while the phones ring keeps the number's name.
func TestALateCallerNameKeepsTheNumbersName(t *testing.T) {
	h := newRoutingHarness(t, salesNumber(ShowNameBefore))
	names := newSlowNames("Clara Fernhill")
	withNames(h, names, time.Minute)
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	if got := h.a1.ShownCaller(); got.Name != "Sales" {
		t.Fatalf("a1 shows %+v", got)
	}
	close(names.release)
	waitFor(h, "the name", func() bool { return h.a1.ConnectedLine() != "" })
	if got := h.a1.ConnectedLine(); got != `"Sales: Clara Fernhill" <04066969123>` {
		t.Errorf("a1 shows %q", got)
	}
	h.carrierA.HangUp()
	h.settle()
}

// Nobody sees the name of another department's number, whatever rings.
func TestAnotherDepartmentsNumberIsNotNamed(t *testing.T) {
	h := newRoutingHarness(t, salesNumber(ShowNameBefore), func(r *Routing) {
		d := r.DIDs["+493023125001"]
		d.DepartmentID = "d2"
		r.DIDs["+493023125001"] = d
	})
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123", Name: "Max Weber"}, nil)
	h.settle()
	if got := h.a1.ShownCaller(); got.Name != "Max Weber" {
		t.Errorf("a1 shows %+v", got)
	}
	h.carrierA.HangUp()
	h.settle()
}

// A call that may be the emergency service calling back shows nothing added.
func TestAnEmergencyCallBackIsNotNamed(t *testing.T) {
	h := newRoutingHarness(t, salesNumber(ShowNameBefore))
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	h.a1.HangUp()
	h.settle()
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123", Name: "Max Weber"}, nil)
	h.settle()
	if got := h.a2.ShownCaller(); got.Name != "Max Weber" {
		t.Errorf("a2 shows %+v", got)
	}
	h.carrierA.HangUp()
	h.settle()
}

// A caller who withholds a number the line passes on all the same stays
// hidden, at once and when a lookup finds a name (#2663).
func TestTheNumbersNameHidesAHiddenCaller(t *testing.T) {
	for _, tc := range []struct {
		pres   string
		name   string
		number string
	}{
		{"prohib_passed_screen", "Sales", "anonymous"},
		{"unavailable", "Sales", "anonymous"},
		{"allowed", "Sales: Max Weber", "04066969123"},
	} {
		h := newRoutingHarness(t, salesNumber(ShowNameBefore))
		names := newSlowNames("Clara Fernhill")
		withNames(h, names, time.Minute)
		id := h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123", Name: "Max Weber"}, nil)
		if err := h.ast.SetVariable(t.Context(), id, "CALLERID(num-pres)", tc.pres); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if got := h.a1.ShownCaller(); got.Name != tc.name || got.Number != tc.number {
			t.Errorf("%s: a1 shows %+v", tc.pres, got)
		}
		close(names.release)
		h.advance(time.Second)
		if got := h.a1.ConnectedLine(); tc.number == "anonymous" && strings.Contains(got, "66969123") {
			t.Errorf("%s: a1 shows %q once the name is there", tc.pres, got)
		}
		h.carrierA.HangUp()
		h.settle()
	}
}
