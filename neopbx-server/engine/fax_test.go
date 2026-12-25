package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

const faxFile = "/var/spool/asterisk/fax/in-1.tif"

// faxHarness is the routing harness with a fax box "box1" behind the DID
// +493023125002 and a resolver that records each result.
type faxHarness struct {
	*routingHarness
	results []FaxResult
}

func newFaxHarness(t *testing.T, change ...func(*Routing)) *faxHarness {
	t.Helper()
	all := append([]func(*Routing){func(r *Routing) {
		d := r.DIDs["+493023125002"]
		d.Destination = Ref{Kind: DestinationFax, ID: "box1"}
		r.DIDs["+493023125002"] = d
	}}, change...)
	h := &faxHarness{routingHarness: newRoutingHarness(t, all...)}
	h.registerBox()
	return h
}

// registerBox makes the engine resolve the box "box1".
func (h *faxHarness) registerBox() {
	h.eng.dests.Register(DestinationFax, ResolverFunc(func(c *Call, ref Ref) (Application, error) {
		if ref.ID != "box1" {
			return nil, errors.New("no such box")
		}
		return NewFaxReceive(FaxReceiveSpec{
			File:     faxFile,
			Settings: FaxSettings{ECM: true, MaxRate: 9600, StationID: "+49 30 23125002", MaxDuration: 10 * time.Minute},
			Done:     func(r FaxResult) { h.results = append(h.results, r) },
		}), nil
	}))
}

// restart starts the engine again with a changed configuration.
func (h *faxHarness) restart(change func(*Config)) {
	h.stopEngine()
	change(&h.cfg)
	h.startEngine()
	h.registerBox()
}

// in returns where a channel is in the dialplan and fails the test when it
// is in the application.
func (h *faxHarness) in(ch asterisk.ChannelID) string {
	h.t.Helper()
	to, ok := h.ast.InDialplan(ch)
	if !ok {
		h.t.Fatalf("channel %s is not in the dialplan", ch)
	}
	return to.Context
}

func (h *faxHarness) set(ch asterisk.ChannelID, name, value string) bool {
	return h.ast.Did("set " + string(ch) + " " + name + "=" + value)
}

var successVars = map[string]string{
	astconf.FaxVarStatus: "SUCCESS", astconf.FaxVarError: "", astconf.FaxVarPages: "3", astconf.FaxVarRate: "14400",
	astconf.FaxVarRemoteID: "+49 30 23125950", astconf.FaxVarECMUsed: "yes", astconf.FaxVarMode: "T38",
}

func TestAFaxDIDReceivesThroughTheHelper(t *testing.T) {
	h := newFaxHarness(t)
	ch := h.carrierA.CallIn("03023125002", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	if got := h.in(ch); got != astconf.FaxReceiveContext {
		t.Fatalf("the call went to %s", got)
	}
	if st, _ := h.ast.ChannelState(ch); st != asterisk.StateUp {
		t.Fatalf("the caller was not answered: %s", st)
	}
	for name, value := range map[string]string{
		astconf.FaxVarFile: faxFile, astconf.FaxVarOptions: "f", astconf.FaxVarECM: "yes",
		astconf.FaxVarMaxRate: "9600", astconf.FaxVarModems: "v27,v29", astconf.FaxVarMinRate: "2400", astconf.FaxVarStationID: "+49 30 23125002",
	} {
		if !h.set(ch, name, value) {
			t.Errorf("%s was not set to %q: %v", name, value, h.ast.Actions())
		}
	}
	if h.b1.Ringing() {
		t.Fatal("Bob rings for a fax number")
	}
	if len(h.results) != 0 {
		t.Fatal("a result before the fax ended")
	}
	// The leg is still the call's while the fax runs.
	if calls := h.liveCalls(); len(calls) != 1 || calls[0].State != CallTalking {
		t.Fatalf("live calls during the fax: %+v", calls)
	}
	if err := h.ast.ReturnToApp(ch, []string{astconf.FaxDoneArg}, successVars); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if len(h.results) != 1 {
		t.Fatalf("%d results", len(h.results))
	}
	r := h.results[0]
	if !r.Success || r.Pages != 3 || r.RateBPS != 14400 || r.RemoteStationID != "+49 30 23125950" || !r.ECM || !r.T38 || r.CallID != "c1" || r.Error != "" {
		t.Fatalf("result %+v", r)
	}
	rec := h.call("c1")
	if rec.Outcome != OutcomeAnswered || rec.AnsweredAt.IsZero() || rec.DID != "+493023125002" {
		t.Fatalf("record %+v", rec)
	}
	seg := rec.Segments[len(rec.Segments)-1]
	if seg.Kind != SegmentFax || seg.Result != "fax_done" || seg.EndedAt.IsZero() {
		t.Fatalf("segments %+v", rec.Segments)
	}
	h.assertClean()
}

func TestACallerHangingUpDuringAFaxStillGivesTheResult(t *testing.T) {
	h := newFaxHarness(t)
	ch := h.carrierA.CallIn("03023125002", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	h.in(ch)
	// The far end hangs up; the hangup handler sets the result after the
	// hangup request and before the channel is destroyed.
	if err := h.ast.HangUpRunningHandler(ch, map[string]string{astconf.FaxVarStatus: "FAILED", astconf.FaxVarError: "HANGUP", astconf.FaxVarPages: "1"}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if len(h.results) != 1 {
		t.Fatalf("%d results", len(h.results))
	}
	if r := h.results[0]; r.Success || r.Pages != 1 || r.Error != "HANGUP" {
		t.Fatalf("result %+v", r)
	}
	rec := h.call("c1")
	if rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedByCaller || rec.Segments[len(rec.Segments)-1].Result != "fax_failed" {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

func TestAFaxThatNeverEndsIsCutOff(t *testing.T) {
	h := newFaxHarness(t)
	ch := h.carrierA.CallIn("03023125002", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	h.in(ch)
	h.advance(10*time.Minute + time.Second)
	if len(h.results) != 1 || h.results[0].Error != "TIMEOUT" || h.results[0].Success {
		t.Fatalf("results %+v", h.results)
	}
	if _, ok := h.ast.ChannelState(ch); ok {
		t.Fatal("the caller's channel is still there")
	}
	h.assertClean()
}

func TestFaxDetectionSendsAFaxMachineToTheFaxBox(t *testing.T) {
	h := newFaxHarness(t, func(r *Routing) {
		d := r.DIDs["+493023125001"]
		d.FaxDetect = Ref{Kind: DestinationFax, ID: "box1"}
		r.DIDs["+493023125001"] = d
	})
	ch := h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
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
	if h.a1.Ringing() || h.a2.Ringing() {
		t.Fatal("Alice still rings for a fax")
	}
	if err := h.ast.ReturnToApp(ch, []string{astconf.FaxDoneArg}, successVars); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if len(h.results) != 1 || !h.results[0].Success {
		t.Fatalf("results %+v", h.results)
	}
	h.assertClean()
}

func TestWithoutAFaxToneTheVoiceDestinationRings(t *testing.T) {
	h := newFaxHarness(t, func(r *Routing) {
		d := r.DIDs["+493023125001"]
		d.FaxDetect = Ref{Kind: DestinationFax, ID: "box1"}
		r.DIDs["+493023125001"] = d
	})
	ch := h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	if !h.a1.Ringing() || !h.a2.Ringing() {
		t.Fatal("Alice does not ring at once")
	}
	h.advance(5 * time.Second)
	h.detectOff(ch)
	// A tone now no longer counts.
	if h.ast.FaxTone(ch) {
		t.Fatal("detection still on while Alice rings")
	}
	h.a1.Answer()
	h.advance(time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatal("Alice does not talk to the caller")
	}
	h.carrierA.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.Outcome != OutcomeAnswered || rec.AnsweredBy == nil || rec.AnsweredBy.DeviceID != "a1" {
		t.Fatalf("record %+v", rec)
	}
	if len(h.results) != 0 {
		t.Fatal("a fax result for a voice call")
	}
	h.assertClean()
}

func (h *faxHarness) send(number string) (string, error) {
	return h.eng.SendFax(context.Background(), FaxSendRequest{
		ExtensionID: "alice", Number: number, File: "/var/lib/neopbx/media/fax/out-1.tif",
		Settings: FaxSettings{ECM: true, StationID: "+49 30 23125001", Header: "Fernhill IT, Alice"},
		Done:     func(r FaxResult) { h.results = append(h.results, r) },
	})
}

func TestSendingAFaxDialsThroughTheRulesAndRunsTheHelper(t *testing.T) {
	h := newFaxHarness(t)
	id, err := h.send("03023125950")
	if err != nil || id != "c1" {
		t.Fatalf("send: %q %v", id, err)
	}
	h.advance(time.Second)
	leg := asterisk.ChannelID("c1-1")
	if got := h.in(leg); got != astconf.FaxSendContext {
		t.Fatalf("the answered fax went to %s", got)
	}
	d := h.carrierA.Dials()
	if len(d) != 1 || d[0].Number != "+493023125950" || d[0].CallerID.Number != "+493023125001" {
		t.Fatalf("dials %+v", d)
	}
	// The helper's settings go along with the dial: the leg runs the
	// helper as soon as it is answered.
	if v := d[0].Variables; v[astconf.FaxVarOptions] != "fz" || v[astconf.FaxVarHeader] != "Fernhill IT  Alice" || v[astconf.FaxVarFile] != "/var/lib/neopbx/media/fax/out-1.tif" {
		t.Fatalf("send variables: %v", v)
	}
	if h.ast.Did("continue") {
		t.Fatal("the engine tried to continue a channel it made")
	}
	if err := h.ast.ReturnToApp(leg, []string{astconf.FaxDoneArg}, successVars); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if len(h.results) != 1 || !h.results[0].Success || h.results[0].TrunkID != "1" || h.results[0].Pages != 3 {
		t.Fatalf("results %+v", h.results)
	}
	rec := h.call("c1")
	if rec.Direction != DirectionOutbound || rec.Outcome != OutcomeAnswered || rec.From.ExtensionID != "alice" || rec.To.Number != "+493023125950" {
		t.Fatalf("record %+v", rec)
	}
	var kinds []string
	for _, s := range rec.Segments {
		kinds = append(kinds, s.Kind+":"+s.Result)
	}
	if strings.Join(kinds, " ") != "ring:answered fax:fax_done" && strings.Join(kinds, " ") != "fax:fax_done" {
		t.Fatalf("segments %v", kinds)
	}
	h.assertClean()
}

func TestASentFaxFailsOverOn503AndReportsBusy(t *testing.T) {
	h := newFaxHarness(t)
	h.carrierA.SetNumber("+493023125950", fake.Behaviour{FailCause: asterisk.CauseCongestion})
	h.carrierB.SetNumber("03023125950", fake.Behaviour{Busy: true}) // carrier B dials nationally
	if _, err := h.send("03023125950"); err != nil {
		t.Fatal(err)
	}
	h.advance(2 * time.Second)
	if len(h.carrierB.Dials()) != 1 {
		t.Fatal("no failover to the second trunk")
	}
	if len(h.results) != 1 || h.results[0].Outcome != OutcomeBusy || h.results[0].Success {
		t.Fatalf("results %+v", h.results)
	}
	if rec := h.call("c1"); rec.Outcome != OutcomeBusy {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

// A call limit refuses the sender, not the line: the fax ends with that
// reason, no other line is tried, and the lines keep their state (#2753).
func TestACallLimitRefusesAFaxAndLeavesTheLinesAlone(t *testing.T) {
	g := &testGuard{spent: map[string]bool{"+493023125950": true}}
	h := newFaxHarness(t, func(r *Routing) { r.Guard = g })
	if _, err := h.send("03023125950"); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Second)
	if n := len(h.carrierA.Dials()) + len(h.carrierB.Dials()); n != 0 {
		t.Fatalf("%d dials", n)
	}
	if len(h.results) != 1 || h.results[0].Outcome != OutcomeLimited || h.results[0].Success {
		t.Fatalf("results %+v", h.results)
	}
	if rec := h.call("c1"); rec.Outcome != OutcomeLimited || rec.Cause != asterisk.CauseRejected {
		t.Fatalf("record %+v", rec)
	}
	states, err := h.eng.TrunkStates(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for id, s := range states {
		if s.LastFailure != "" {
			t.Errorf("line %s is marked %s", id, s.LastFailure)
		}
	}
	h.assertClean()
}

func TestAFaxCannotGoToEmergencyInternalOrBarredNumbers(t *testing.T) {
	h := newFaxHarness(t)
	if _, err := h.send("112"); !errors.Is(err, ErrFaxEmergency) {
		t.Errorf("112: %v", err)
	}
	if _, err := h.send("202"); !errors.Is(err, ErrFaxInternal) {
		t.Errorf("202: %v", err)
	}
	alice := h.alice
	alice.OutboundCalls = OutboundInternal
	h.dir.AddExtension(alice)
	var refused *FaxRefusedError
	if _, err := h.send("03023125950"); !errors.As(err, &refused) || refused.Kind != DecideBarred {
		t.Errorf("barred: %v", err)
	}
	if _, err := h.eng.SendFax(context.Background(), FaxSendRequest{ExtensionID: "alice", Number: "03023125950", File: "/tmp/../etc/passwd.tif"}); err == nil {
		t.Error("a path with .. was taken")
	}
	if len(h.carrierA.Dials())+len(h.carrierB.Dials()) != 0 || len(h.results) != 0 {
		t.Fatal("a refused fax dialled or reported")
	}
	h.assertClean()
}

func TestFaxVariablesCannotCarryArguments(t *testing.T) {
	vars, err := faxVars("/var/spool/asterisk/fax/a.tif", FaxSettings{Header: "Acme, Inc. ${EXTEN} | x\nnext", StationID: "+49 30 23125000"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if h := vars[astconf.FaxVarHeader]; strings.ContainsAny(h, ",$|{}\n") {
		t.Errorf("header %q", h)
	}
	for _, bad := range []FaxSettings{{StationID: "abc"}, {MinRate: 14400, MaxRate: 9600}, {MaxRate: 3000}} {
		if _, err := faxVars("/var/spool/asterisk/fax/a.tif", bad, false); err == nil {
			t.Errorf("%+v was taken", bad)
		}
	}
	for _, file := range []string{"relative.tif", "/a,b.tif", "/a.pdf", "/a/../b.tif"} {
		if _, err := faxVars(file, FaxSettings{}, false); err == nil {
			t.Errorf("file %q was taken", file)
		}
	}
	if v, _ := faxVars("/f.tif", FaxSettings{AudioOnly: true}, true); v[astconf.FaxVarOptions] != "F" {
		t.Errorf("audio only options %q", v[astconf.FaxVarOptions])
	}
}

// CheckFax runs the same routing as SendFax without dialling.
func TestCheckingAFaxNumberUsesTheRulesAndDialsNothing(t *testing.T) {
	h := newFaxHarness(t)
	ctx := context.Background()
	if err := h.eng.CheckFax(ctx, "alice", "03023125950"); err != nil {
		t.Errorf("allowed number: %v", err)
	}
	if err := h.eng.CheckFax(ctx, "alice", "112"); !errors.Is(err, ErrFaxEmergency) {
		t.Errorf("112: %v", err)
	}
	if err := h.eng.CheckFax(ctx, "alice", "202"); !errors.Is(err, ErrFaxInternal) {
		t.Errorf("202: %v", err)
	}
	alice := h.alice
	alice.OutboundCalls = OutboundInternal
	h.dir.AddExtension(alice)
	var refused *FaxRefusedError
	if err := h.eng.CheckFax(ctx, "alice", "03023125950"); !errors.As(err, &refused) || refused.Kind != DecideBarred {
		t.Errorf("barred: %v", err)
	}
	if len(h.carrierA.Dials())+len(h.carrierB.Dials()) != 0 || len(h.results) != 0 {
		t.Fatal("checking dialled")
	}
	h.assertClean()
}

// A fax goes out under the call id its sender chose, so the sender can
// store it before the call is placed (#1497); an id a call has is
// refused.
func TestAFaxTakesTheCallIDItsSenderChose(t *testing.T) {
	h := newFaxHarness(t)
	req := FaxSendRequest{CallID: "fax-1", ExtensionID: "alice", Number: "03023125950", File: "/var/lib/neopbx/media/fax/out-1.tif",
		Done: func(r FaxResult) { h.results = append(h.results, r) }}
	if id, err := h.eng.SendFax(context.Background(), req); err != nil || id != "fax-1" {
		t.Fatalf("send: %q %v", id, err)
	}
	if _, err := h.eng.SendFax(context.Background(), req); err == nil {
		t.Fatal("a second fax took the id of a running call")
	}
	if d := h.carrierA.Dials(); len(d) != 1 {
		t.Fatalf("dials %+v", d)
	}
	if err := h.eng.CancelFax(context.Background(), "fax-1"); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Second)
	if rec := h.call("fax-1"); rec.ID != "fax-1" {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

// A sent fax names its key for the result Asterisk stores; a received one
// none (#1554).
func TestASentFaxNamesItsStoredResult(t *testing.T) {
	v, _ := faxVars("/var/spool/asterisk/fax/out/Ab3_x-9/fax.tif", FaxSettings{}, true)
	if v[astconf.FaxVarDBKey] != "Ab3_x-9" {
		t.Errorf("sent: %q", v[astconf.FaxVarDBKey])
	}
	if v, _ := faxVars("/var/spool/asterisk/fax/out/Ab3_x-9/fax.tif", FaxSettings{}, false); v[astconf.FaxVarDBKey] != "" {
		t.Errorf("received: %q", v[astconf.FaxVarDBKey])
	}
}

// A fax shows its box's number on a line that has it, whatever number the outbound
// rule sets; on another line, and when the box has no number of its own, the rule's
// (#2642).
func TestAFaxShowsItsBoxsNumberBeforeTheRules(t *testing.T) {
	const box, rule = "+493023125002", "+493023125001"
	for _, tc := range []struct {
		name, number, dept string
		own, companies     bool
		want               string
	}{
		{"the box's number", box, "d1", true, false, box},
		{"a number the line does not have", "+494066969002", "d1", true, false, rule},
		{"the sender's number", box, "d1", false, false, rule},
		{"the box's company", box, "d1", true, true, box},
		{"another company's number", box, "d2", true, true, rule},
	} {
		h := newFaxHarness(t, func(r *Routing) {
			r.Outbound = []OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}, Shown: ShownNumber, CallerID: rule}}
			if r.MultiCompany = tc.companies; tc.companies {
				tr := r.Trunks["1"]
				tr.Departments = map[string]int{"d1": 0}
				r.Trunks["1"] = tr
			}
		})
		if _, err := h.eng.SendFax(t.Context(), FaxSendRequest{ExtensionID: "alice", Number: "03023125950", File: "/var/lib/neopbx/media/fax/out-1.tif",
			CallerID: tc.number, BoxNumber: tc.own, BoxDepartment: tc.dept, Settings: FaxSettings{ECM: true}, Done: func(FaxResult) {}}); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		h.settle()
		if got := h.call("c1").CallerIDPresented; got != tc.want {
			t.Errorf("%s: the fax shows %s, want %s", tc.name, got, tc.want)
		}
	}
}
