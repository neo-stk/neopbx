package engine

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// A provider that calls the registered contact puts its account's name in
// To and the called number in P-Called-Party-ID (#1308).
func contactCall(to, calledParty string) map[string]string {
	h := map[string]string{"To": "<sip:" + to + "@carrier-a.example>"}
	if calledParty != "" {
		h["P-Called-Party-ID"] = "<sip:" + calledParty + "@carrier-a.example>"
	}
	return h
}

func TestACallToTheContactIsForTheNumberInPCalledPartyID(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.CallIn("s", asterisk.Party{Number: "03023125950"}, contactCall("150", "+493023125001"))
	h.settle()
	if !h.a1.Ringing() {
		t.Fatal("the DID in P-Called-Party-ID does not ring Alice")
	}
	h.carrierA.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.DID != "+493023125001" || rec.DepartmentID != "d1" || rec.To.Number != "+493023125001" {
		t.Fatalf("record %+v", rec)
	}
	got := h.eng.CalledPlaces("1")
	if len(got) != 1 || got[0].Request != "s" || got[0].To != "150" || got[0].CalledParty != "+493023125001" || got[0].Used != PlaceCalledParty {
		t.Fatalf("places %+v", got)
	}
	h.assertClean()
}

func TestAnAccountNameInToIsNoCalledNumber(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		tr := r.Trunks["1"]
		tr.Default = Ref{Kind: DestinationExtension, ID: "bob"}
		tr.AccountUsers = []string{"150", "fernhill-login"}
		r.Trunks["1"] = tr
	})
	h.carrierA.CallIn("s", asterisk.Party{Number: "03023125950"}, contactCall("150", ""))
	h.settle()
	if !h.b1.Ringing() {
		t.Fatal("the line's default destination does not ring")
	}
	h.carrierA.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.DID != "" || rec.To.Number != "" {
		t.Fatalf("the account name shows as the called number: %+v", rec)
	}
	if got := h.eng.CalledPlaces("1"); len(got) != 1 || got[0].Used != PlaceTo || got[0].To != "150" {
		t.Fatalf("places %+v", got)
	}
	h.assertClean()
}

func TestANumberInToOfAContactCallStillCounts(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.CallIn("s", asterisk.Party{Number: "03023125950"}, contactCall("+493023125001", ""))
	h.settle()
	if !h.a1.Ringing() {
		t.Fatal("the DID in To does not ring Alice")
	}
	h.carrierA.HangUp()
	h.settle()
	h.assertClean()
}

func TestTheRequestAndAChosenPlaceWinOverPCalledPartyID(t *testing.T) {
	// A number in the request is read from there.
	h := newRoutingHarness(t)
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, contactCall("150", "+493023125002"))
	h.settle()
	if !h.a1.Ringing() || h.b1.Ringing() {
		t.Fatal("P-Called-Party-ID won over the number in the request")
	}
	h.carrierA.HangUp()
	h.settle()
	if got := h.eng.CalledPlaces("1"); len(got) != 1 || got[0].Used != PlaceRequest {
		t.Fatalf("places %+v", got)
	}
	h.assertClean()

	// A trunk that reads To (as templates do) keeps reading To.
	h = newRoutingHarness(t, func(r *Routing) {
		tr := r.Trunks["1"]
		tr.InboundSource = "to"
		r.Trunks["1"] = tr
	})
	h.carrierA.CallIn("s", asterisk.Party{Number: "03023125950"}, contactCall("+493023125001", "+493023125002"))
	h.settle()
	if !h.a1.Ringing() || h.b1.Ringing() {
		t.Fatal("P-Called-Party-ID won over To on a trunk that reads To")
	}
	h.carrierA.HangUp()
	h.settle()
	h.assertClean()
}

func TestTheListeningIsAStepOfTheCall(t *testing.T) {
	h := newFaxHarness(t, lineDetect(toAlice))
	h.carrierA.CallIn("150", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	h.advance(6 * time.Second)
	h.a1.Answer()
	h.advance(time.Second)
	h.carrierA.HangUp()
	h.settle()
	rec := h.call("c1")
	if len(rec.Segments) == 0 || rec.Segments[0].Kind != SegmentFaxDetect || rec.Segments[0].Result != "none" ||
		rec.Segments[0].Target != (Ref{Kind: DestinationFax, ID: "box1"}) {
		t.Fatalf("segments %+v", rec.Segments)
	}
	if d := rec.Segments[0].EndedAt.Sub(rec.Segments[0].StartedAt); d < 5*time.Second || d > 6*time.Second {
		t.Fatalf("listened for %s", d)
	}
	h.assertClean()

	h = newFaxHarness(t, lineDetect(toAlice))
	ch := h.carrierA.CallIn("150", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	h.ast.FaxTone(ch)
	h.settle()
	h.carrierA.HangUp()
	h.settle()
	rec = h.call("c1")
	if len(rec.Segments) < 2 || rec.Segments[0].Kind != SegmentFaxDetect || rec.Segments[0].Result != "fax" || rec.Segments[len(rec.Segments)-1].Kind != SegmentFax {
		t.Fatalf("segments %+v", rec.Segments)
	}

	h = newFaxHarness(t, lineDetect(toAlice))
	h.carrierA.CallIn("150", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	h.advance(time.Second)
	h.carrierA.HangUp()
	h.settle()
	if rec := h.call("c1"); len(rec.Segments) == 0 || rec.Segments[0].Result != "hung_up" {
		t.Fatalf("segments %+v", rec.Segments)
	}
	h.assertClean()
}

func TestADeletedLineForgetsWhatItsCallsCarried(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.CallIn("s", asterisk.Party{Number: "03023125950"}, contactCall("150", "+493023125001"))
	h.settle()
	h.carrierA.HangUp()
	h.settle()
	if got := h.eng.CalledPlaces("1"); len(got) != 1 {
		t.Fatalf("places %+v", got)
	}
	h.eng.ForgetCalledPlaces("1")
	if got := h.eng.CalledPlaces("1"); len(got) != 0 {
		t.Fatalf("places after the line was deleted %+v", got)
	}
	h.assertClean()
}

// A short number in To of a contact call that is not the line's account
// is shown as it came (#1344); it matches no entered number, so the call
// still takes the line's default destination.
func TestAShortNumberInToOfAContactCallIsShown(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		tr := r.Trunks["1"]
		tr.Default = Ref{Kind: DestinationExtension, ID: "bob"}
		tr.AccountUsers = []string{"fernhill-login"}
		r.Trunks["1"] = tr
	})
	h.carrierA.CallIn("s", asterisk.Party{Number: "03023125950"}, contactCall("150", ""))
	h.settle()
	if !h.b1.Ringing() {
		t.Fatal("the line's default destination does not ring")
	}
	h.carrierA.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.DID != "150" || rec.To.Number != "150" {
		t.Fatalf("the short number is not shown: %+v", rec)
	}
	h.assertClean()

	// Without any account user known, the same: nothing is dropped.
	h = newRoutingHarness(t)
	h.carrierA.CallIn("s", asterisk.Party{Number: "03023125950"}, contactCall("fernhill-login", ""))
	h.settle()
	h.carrierA.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.DID != "fernhill-login" {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

// A line whose login is its own phone number (#1344): To naming that
// number is a called number, shown and looked up, in either form.
func TestALoginThatIsTheLinesNumberStillCountsInTo(t *testing.T) {
	for _, to := range []string{"03023125001", "+493023125001"} {
		h := newRoutingHarness(t, func(r *Routing) {
			tr := r.Trunks["1"]
			tr.AccountUsers = []string{"03023125001", "+493023125001"}
			r.Trunks["1"] = tr
		})
		h.carrierA.CallIn("s", asterisk.Party{Number: "03023125950"}, contactCall(to, ""))
		h.settle()
		if !h.a1.Ringing() {
			t.Fatalf("To %s: the DID does not ring Alice", to)
		}
		h.carrierA.HangUp()
		h.settle()
		if rec := h.call("c1"); rec.DID != "+493023125001" || rec.To.Number != "+493023125001" {
			t.Fatalf("To %s: record %+v", to, rec)
		}
		h.assertClean()
	}
}
