package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
)

// lineDetect gives trunk 1 fax detection into box1 for calls that match no
// DID, with def as its default destination (zero for none).
func lineDetect(def Ref) func(*Routing) {
	return func(r *Routing) {
		t := r.Trunks["1"]
		t.Default = def
		t.FaxDetect = Ref{Kind: DestinationFax, ID: "box1"}
		r.Trunks["1"] = t
	}
}

var toAlice = Ref{Kind: DestinationExtension, ID: "alice"}

func TestLineDetectionSendsAFaxForAnUnknownNumberToTheBox(t *testing.T) {
	h := newFaxHarness(t, lineDetect(toAlice))
	// 150 is what a provider sends for a direct-dial number: no DID.
	ch := h.carrierA.CallIn("150", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	if !h.set(ch, "FAXOPT(faxdetect)", "cng,5") {
		t.Fatalf("fax detection was not turned on: %v", h.ast.Actions())
	}
	if !h.a1.Ringing() {
		t.Fatal("Alice does not ring at once while the call listens")
	}
	if !h.ast.FaxTone(ch) {
		t.Fatal("detection is off")
	}
	h.settle()
	if got := h.in(ch); got != astconf.FaxReceiveContext {
		t.Fatalf("the detected fax went to %s", got)
	}
	if err := h.ast.ReturnToApp(ch, []string{astconf.FaxDoneArg}, successVars); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if len(h.results) != 1 || !h.results[0].Success {
		t.Fatalf("results %+v", h.results)
	}
	if h.a1.Ringing() || h.a2.Ringing() {
		t.Fatal("Alice rang for a fax")
	}
	h.assertClean()
}

func TestLineDetectionWithoutAToneRingsTheDefaultDestination(t *testing.T) {
	h := newFaxHarness(t, lineDetect(toAlice))
	ch := h.carrierA.CallIn("150", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	if !h.a1.Ringing() || !h.a2.Ringing() {
		t.Fatal("Alice does not ring at once")
	}
	h.advance(5 * time.Second)
	h.detectOff(ch)
	if !h.a1.Ringing() {
		t.Fatal("Alice stopped ringing when the listening ended")
	}
	h.a1.Answer()
	h.advance(time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatal("Alice does not talk to the caller")
	}
	h.carrierA.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.Outcome != OutcomeAnswered || rec.TrunkID != "1" || rec.DID != "150" {
		t.Fatalf("record %+v", rec)
	}
	if len(h.results) != 0 {
		t.Fatal("a fax result for a voice call")
	}
	h.assertClean()
}

func TestACallerHangingUpWhileTheLineListensEndsTheCall(t *testing.T) {
	h := newFaxHarness(t, lineDetect(toAlice))
	h.carrierA.CallIn("150", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	h.advance(2 * time.Second)
	h.carrierA.HangUp()
	h.settle()
	if h.a1.Ringing() {
		t.Fatal("Alice rings for a caller who hung up")
	}
	h.advance(5 * time.Second)
	if rec := h.call("c1"); rec.Outcome != OutcomeCancelled || rec.EndedBy != EndedByCaller {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

func TestALineWithoutDetectionSendsUnknownNumbersStraightToItsDefault(t *testing.T) {
	h := newFaxHarness(t, func(r *Routing) {
		tr := r.Trunks["1"]
		tr.Default = toAlice
		r.Trunks["1"] = tr
	})
	ch := h.carrierA.CallIn("150", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	if !h.a1.Ringing() {
		t.Fatal("Alice does not ring at once")
	}
	if h.set(ch, "FAXOPT(faxdetect)", "cng,5") {
		t.Fatal("a line without detection listened")
	}
	h.carrierA.HangUp()
	h.settle()
	h.assertClean()
}

func TestADIDKeepsItsOwnDetectionOnALineWithDetection(t *testing.T) {
	// The DID listens into box1; the line's own detection points at a box
	// that does not resolve, so a fax reaching it would fail the call.
	h := newFaxHarness(t, lineDetect(toAlice), func(r *Routing) {
		tr := r.Trunks["1"]
		tr.FaxDetect = Ref{Kind: DestinationFax, ID: "line-box"}
		r.Trunks["1"] = tr
		d := r.DIDs["+493023125001"]
		d.FaxDetect = Ref{Kind: DestinationFax, ID: "box1"}
		r.DIDs["+493023125001"] = d
	})
	ch := h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	if !h.ast.FaxTone(ch) {
		t.Fatal("the DID does not listen")
	}
	h.settle()
	if got := h.in(ch); got != astconf.FaxReceiveContext {
		t.Fatalf("the fax went to %s", got)
	}
	if err := h.ast.ReturnToApp(ch, []string{astconf.FaxDoneArg}, successVars); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if len(h.results) != 1 {
		t.Fatalf("results %+v", h.results)
	}
	h.assertClean()
}

func TestADIDWithoutDetectionIsNotListenedToOnALineWithDetection(t *testing.T) {
	h := newFaxHarness(t, lineDetect(toAlice))
	ch := h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	if !h.a1.Ringing() {
		t.Fatal("the DID's destination does not ring at once")
	}
	if h.set(ch, "FAXOPT(faxdetect)", "cng,5") {
		t.Fatal("the line's detection listened on an entered number")
	}
	h.carrierA.HangUp()
	h.settle()
	h.assertClean()
}

func TestALineWithoutDefaultTakesFaxesAndRefusesVoiceAfterListening(t *testing.T) {
	h := newFaxHarness(t, lineDetect(Ref{}))
	ch := h.carrierA.CallIn("150", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	if !h.ast.FaxTone(ch) {
		t.Fatal("the line does not listen")
	}
	h.settle()
	if got := h.in(ch); got != astconf.FaxReceiveContext {
		t.Fatalf("the fax went to %s", got)
	}
	if err := h.ast.ReturnToApp(ch, []string{astconf.FaxDoneArg}, successVars); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if len(h.results) != 1 {
		t.Fatalf("results %+v", h.results)
	}

	ch = h.carrierA.CallIn("151", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	if got := h.carrierA.Hears(); got != "ringback" {
		t.Fatalf("the caller hears %s while the line listens", got)
	}
	h.advance(5 * time.Second)
	// Answered for the listening, so the refusal is the congestion tone
	// before the hang-up.
	if !strings.Contains(strings.Join(h.ast.Actions(), "\n"), "tone:congestion") {
		t.Fatalf("no congestion tone: %v", h.ast.Actions())
	}
	h.advance(4 * time.Second)
	if rec := h.call("c2"); rec.Outcome != OutcomeUnknownNumber || rec.EndedBy != EndedBySystem {
		t.Fatalf("record %+v", rec)
	}
	if !h.ast.Did("hangup " + string(ch) + " unallocated") {
		t.Fatalf("the caller did not get the line's refusal cause: %v", h.ast.Actions())
	}
	h.assertClean()
}
