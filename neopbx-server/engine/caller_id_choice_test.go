package engine

import (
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
	if got := call("04066969124", "+491701234567"); got != "+493023125001" {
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
