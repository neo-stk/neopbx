package engine

import (
	"context"
	"slices"
	"testing"
	"time"
)

// The person may choose the number an outside call shows (#402): one of
// the numbers of the lines their department may use, their own first. The
// web caller names it in X-NeoPBX-Caller-ID; a number not in the list is
// ignored, and an emergency call always shows what the emergency rules say.
func TestAnOutsideCallShowsTheNumberThePersonChose(t *testing.T) {
	h := newRoutingHarness(t)
	want := []string{"+493023125001", "+493023125000", "+493023125002", "+494066969000", "+494066969002"}
	if got := h.r.CallerIDs(h.alice); !slices.Equal(got, want) {
		t.Fatalf("caller ids %v, want %v", got, want)
	}
	call := func(number, chosen string) string {
		t.Helper()
		before := len(h.carrierA.Dials())
		h.a1.DialHeaders(number, map[string]string{CallerIDHeader: chosen})
		h.advance(time.Second)
		dials := h.carrierA.Dials()
		if len(dials) != before+1 {
			t.Fatalf("%s with %q: carrier A got %+v", number, chosen, dials[before:])
		}
		h.a1.HangUp()
		h.settle()
		return dials[before].CallerID.Number
	}
	if got := call("04066969123", "+493023125002"); got != "+493023125002" {
		t.Errorf("the chosen number shows %s", got)
	}
	if got := call("04066969124", "+491713920067"); got != "+493023125001" {
		t.Errorf("a number not in the list shows %s, want the extension's own", got)
	}
	if got := call("04066969125", ""); got != "+493023125001" {
		t.Errorf("without a choice the call shows %s, want the extension's own", got)
	}
	if got := call("112", "+493023125002"); got == "+493023125002" {
		t.Error("an emergency call showed the chosen number")
	}
	h.assertClean()
}

// The list holds only numbers of the extension's own department and
// company: another department's DID on a shared line never, and on a line
// two companies share no number without a department either. A number
// left out is ignored in the header as well (review 78 of #2189).
func TestTheListHoldsNoOtherDepartmentsOrCompanysNumber(t *testing.T) {
	theirs := DID{Number: "+493023125005", TrunkID: "1", DepartmentID: "d2", Destination: Ref{Kind: DestinationExtension, ID: "bob"}}
	t.Run("one company", func(t *testing.T) {
		h := newRoutingHarness(t, func(r *Routing) { r.DIDs[theirs.Number] = theirs })
		h.r.Trunks["1"] = withNumber(h.r.Trunks["1"], theirs.Number)
		list := h.r.CallerIDs(h.alice)
		if slices.Contains(list, theirs.Number) {
			t.Fatalf("d1's list %v holds d2's number", list)
		}
		if !slices.Contains(list, "+493023125000") {
			t.Fatalf("d1's list %v lacks the company's main number", list)
		}
		if got := placeShowing(t, h, "04066969123", theirs.Number); got != "+493023125001" {
			t.Errorf("d2's number in the header shows %s, want the extension's own", got)
		}
		h.assertClean()
	})
	t.Run("two companies on one line", func(t *testing.T) {
		h := newRoutingHarness(t, func(r *Routing) {
			r.MultiCompany = true
			r.DIDs[theirs.Number] = theirs
		})
		shared := withNumber(h.r.Trunks["1"], theirs.Number)
		shared.Departments = map[string]int{"d1": 0, "d2": 0}
		h.r.Trunks["1"] = shared
		own := h.r.Trunks["2"]
		own.Departments = map[string]int{"d1": 0}
		h.r.Trunks["2"] = own
		list := h.r.CallerIDs(h.alice)
		for _, n := range []string{theirs.Number, "+493023125000"} {
			if slices.Contains(list, n) {
				t.Errorf("d1's list %v holds %s of the shared line", list, n)
			}
		}
		if !slices.Contains(list, "+494066969000") {
			t.Errorf("d1's list %v lacks the main number of its own line", list)
		}
		if got := placeShowing(t, h, "04066969123", "+493023125000"); got == "+493023125000" {
			t.Error("the shared line's main number in the header was shown")
		}
		h.assertClean()
	})
}

// A call placed through the API (Call from) to an emergency number shows
// what the emergency rules say, not the chosen number.
func TestAnEmergencyCallFromTheAPIIgnoresTheChosenNumber(t *testing.T) {
	h := newRoutingHarness(t)
	before := len(h.carrierA.Dials())
	if _, err := h.eng.MakeCall(context.Background(), CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "112",
		CallerID: "+493023125002", Own: true, Personal: true}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.a1.Answer()
	h.advance(time.Second)
	dials := h.carrierA.Dials()
	if len(dials) != before+1 {
		t.Fatalf("carrier A got %+v", dials[before:])
	}
	if got := dials[before].CallerID.Number; got == "+493023125002" {
		t.Errorf("the emergency call showed the chosen number %s", got)
	}
	h.a1.HangUp()
	h.settle()
	h.assertClean()
}

func withNumber(t Trunk, n string) Trunk {
	t.Numbers = append(slices.Clone(t.Numbers), n)
	return t
}

// placeShowing dials number from a1 with chosen in the header and returns
// the number the carrier that took the call saw.
func placeShowing(t *testing.T, h *routingHarness, number, chosen string) string {
	t.Helper()
	beforeA, beforeB := len(h.carrierA.Dials()), len(h.carrierB.Dials())
	h.a1.DialHeaders(number, map[string]string{CallerIDHeader: chosen})
	h.advance(time.Second)
	newDials := append(h.carrierA.Dials()[beforeA:], h.carrierB.Dials()[beforeB:]...)
	if len(newDials) != 1 {
		t.Fatalf("%s with %q: the carriers got %+v, want one dial", number, chosen, newDials)
	}
	h.a1.HangUp()
	h.settle()
	return newDials[0].CallerID.Number
}

// The live call says which number its line really shows, so the web
// caller can say it when the routing took another line (review 78).
func TestALiveOutsideCallSaysTheNumberItShows(t *testing.T) {
	h := newRoutingHarness(t)
	h.a1.DialHeaders("04066969123", map[string]string{CallerIDHeader: "+493023125002"})
	h.advance(time.Second)
	calls, err := h.eng.Calls(context.Background())
	if err != nil || len(calls) != 1 {
		t.Fatalf("calls %+v, %v", calls, err)
	}
	if got := calls[0].CallerIDPresented; got != "+493023125002" {
		t.Errorf("the live call shows %q, want +493023125002", got)
	}
	h.a1.HangUp()
	h.settle()
	h.assertClean()
}
