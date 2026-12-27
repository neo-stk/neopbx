package callflows

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows/expr"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

func toBob() *calling.Destination { return &calling.Destination{Kind: "extension", ID: "bob"} }

func bye() DisconnectConfig { return DisconnectConfig{Prompts: prompt("general.goodbye")} }

func TestAPlayThenDisconnectSaysBothAndEndsTheCall(t *testing.T) {
	d := newFlow().node("start", TypeStart, StartConfig{}).node("hello", TypePlay, PlayConfig{Prompts: prompt("ivr.welcome")}).
		node("bye", TypeDisconnect, bye()).edge("start", "next", "hello").edge("hello", "next", "bye")
	h := newHarness(t, d.Document)
	h.alice.Dial("700")
	h.settle()
	if got := h.plays(); !slices.Equal(got, []string{"1000"}) {
		t.Fatalf("plays %v", got)
	}
	h.advance(2 * time.Second)
	if got := h.plays(); !slices.Equal(got, []string{"1000", "1100"}) {
		t.Fatalf("plays %v", got)
	}
	h.advance(2 * time.Second)
	if h.alice.Calls() != 0 {
		t.Fatal("the call goes on after the disconnect")
	}
	rec := h.record("c1")
	seg := h.flowSegment(rec)
	if rec.Outcome != engine.OutcomeAnswered || seg.Result != ResultDisconnect || seg.Detail != "start,hello,bye" ||
		seg.Target != (engine.Ref{Kind: Kind, ID: "1"}) {
		t.Fatalf("record %s, segment %+v", rec.Outcome, seg)
	}
	h.clean()
}

func menuFlow(cfg MenuConfig) *flow {
	return newFlow().variable("choice", "string", "").node("start", TypeStart, StartConfig{}).
		node("menu", TypeMenu, cfg).
		node("sales", TypeTransfer, TransferConfig{Target: "destination", Destination: toBob()}).
		node("bye", TypeDisconnect, bye()).node("lost", TypeDisconnect, DisconnectConfig{Prompts: prompt("flow.not_available")}).
		edge("start", "next", "menu").edge("menu", "1", "sales").edge("menu", "2", "bye").
		edge("menu", "timeout", "lost").edge("menu", "invalid", "lost")
}

func TestAMenuKeyFollowsItsPortAndKeepsTheKey(t *testing.T) {
	h := newHarness(t, menuFlow(MenuConfig{Prompts: prompt("ivr.option_sales"), Options: []string{"1", "2"}, Variable: "choice",
		TimeoutSeconds: 5, Repeats: 1, MaxInvalid: 2}).Document)
	h.callIn()
	h.advance(time.Second)
	h.trunk.SendDTMF("1")
	h.settle()
	if !h.bob.Ringing() {
		t.Fatalf("bob does not ring; ports %s", h.ports())
	}
	if !h.ast.Did("stop-playback") {
		t.Error("the prompt went on after the key")
	}
	if h.ports() != "start.next menu.1" {
		t.Errorf("ports %s", h.ports())
	}
	found := false
	for _, ev := range h.traces {
		found = found || ev.Event == "set" && ev.Detail == "choice = 1"
	}
	if !found {
		t.Error("the key did not go into the variable")
	}
	h.bob.Answer()
	h.settle()
	h.trunk.HangUp()
	h.settle()
	seg := h.flowSegment(h.record("c1"))
	if seg.Result != ResultTransfer || seg.Detail != "start,menu,sales" {
		t.Fatalf("segment %+v", seg)
	}
	h.clean()
}

func TestAMenuWithoutAKeyRepeatsThenTakesTheTimeoutPort(t *testing.T) {
	h := newHarness(t, menuFlow(MenuConfig{Prompts: prompt("ivr.option_sales"), Options: []string{"1", "2"}, TimeoutSeconds: 5,
		Repeats: 1, MaxInvalid: 2}).Document)
	h.callIn()
	h.advance(2*time.Second + 5*time.Second)
	if got := h.plays(); !slices.Equal(got, []string{"1500", "1500"}) {
		t.Fatalf("plays %v", got)
	}
	h.advance(2*time.Second + 5*time.Second)
	if got := h.plays(); !slices.Equal(got, []string{"1500", "1500", "1400"}) {
		t.Fatalf("plays %v; ports %s", got, h.ports())
	}
	if !strings.HasSuffix(h.ports(), "menu.timeout") {
		t.Errorf("ports %s", h.ports())
	}
	h.advance(3 * time.Second)
	h.clean()
}

func TestWrongMenuKeysSayInvalidThenTakeTheInvalidPort(t *testing.T) {
	h := newHarness(t, menuFlow(MenuConfig{Prompts: prompt("ivr.option_sales"), Options: []string{"1", "2"}, TimeoutSeconds: 5,
		Repeats: 1, MaxInvalid: 2}).Document)
	h.callIn()
	h.trunk.SendDTMF("7")
	h.settle()
	if got := h.plays(); !slices.Equal(got, []string{"1500", "1200"}) {
		t.Fatalf("plays %v", got)
	}
	h.advance(2 * time.Second)
	h.trunk.SendDTMF("8")
	h.settle()
	if !strings.HasSuffix(h.ports(), "menu.invalid") {
		t.Fatalf("ports %s", h.ports())
	}
	h.advance(3 * time.Second)
	h.clean()
}

func inputFlow(cfg InputConfig) *flow {
	return newFlow().variable("pin", "string", "").node("start", TypeStart, StartConfig{}).
		node("hello", TypePlay, PlayConfig{Prompts: prompt("ivr.welcome"), Interruptible: true}).
		node("pin", TypeInput, cfg).
		node("ok", TypeDisconnect, bye()).node("bad", TypeDisconnect, DisconnectConfig{Prompts: prompt("general.invalid_choice")}).
		node("none", TypeDisconnect, DisconnectConfig{Prompts: prompt("flow.not_available")}).
		edge("start", "next", "hello").edge("hello", "next", "pin").edge("pin", "valid", "ok").edge("pin", "invalid", "bad").
		edge("pin", "timeout", "none")
}

func TestInputTakesDigitsUntilTheStopKeyAndChecksThem(t *testing.T) {
	h := newHarness(t, inputFlow(InputConfig{Prompts: prompt("flow.enter_digits"), Variable: "pin", MinDigits: 4, MaxDigits: 8,
		StopKey: "#", TimeoutSeconds: 5, DigitTimeoutSeconds: 3, Valid: "starts_with(pin, '4')"}).Document)
	h.callIn()
	h.advance(2 * time.Second) // the welcome
	h.trunk.SendDTMF("4711#")
	h.settle()
	if !strings.HasSuffix(h.ports(), "pin.valid") {
		t.Fatalf("ports %s", h.ports())
	}
	h.advance(3 * time.Second)
	h.clean()
}

func TestInputTypedDuringAnInterruptiblePlayCounts(t *testing.T) {
	h := newHarness(t, inputFlow(InputConfig{Prompts: prompt("flow.enter_digits"), Variable: "pin", MinDigits: 4, MaxDigits: 4,
		StopKey: "#", TimeoutSeconds: 5, DigitTimeoutSeconds: 3}).Document)
	h.callIn()
	h.trunk.SendDTMF("5")
	h.settle()
	// The key stopped the welcome; the input's own prompt does not play
	// and the 5 is its first digit.
	h.trunk.SendDTMF("678")
	h.settle()
	if !strings.HasSuffix(h.ports(), "pin.valid") {
		t.Fatalf("ports %s", h.ports())
	}
	if slices.Contains(h.plays(), "1300") {
		t.Errorf("the input's prompt played after typing ahead: %v", h.plays())
	}
	for _, ev := range h.traces {
		if ev.Event == "set" && ev.Detail != "pin = 5678" {
			t.Errorf("set %q", ev.Detail)
		}
	}
	h.advance(3 * time.Second)
	h.clean()
}

func TestInputThatIsTooShortOrFailsTheCheckIsInvalid(t *testing.T) {
	for _, digits := range []string{"41#", "1234#"} {
		h := newHarness(t, inputFlow(InputConfig{Variable: "pin", MinDigits: 4, MaxDigits: 8, StopKey: "#", TimeoutSeconds: 5,
			Valid: "starts_with(pin, '4')"}).Document)
		h.callIn()
		h.advance(2 * time.Second)
		h.trunk.SendDTMF(digits)
		h.settle()
		if !strings.HasSuffix(h.ports(), "pin.invalid") {
			t.Fatalf("%s: ports %s", digits, h.ports())
		}
		h.advance(3 * time.Second)
		h.clean()
	}
}

func TestInputWithoutDigitsRepeatsThenTimesOut(t *testing.T) {
	h := newHarness(t, inputFlow(InputConfig{Prompts: prompt("flow.enter_digits"), Variable: "pin", MinDigits: 1, MaxDigits: 4,
		StopKey: "#", TimeoutSeconds: 4, Repeats: 1}).Document)
	h.callIn()
	h.advance(2*time.Second + 2*time.Second + 4*time.Second)
	if got := h.plays(); !slices.Equal(got, []string{"1000", "1300", "1300"}) {
		t.Fatalf("plays %v", got)
	}
	h.advance(2*time.Second + 4*time.Second)
	if !strings.HasSuffix(h.ports(), "pin.timeout") {
		t.Fatalf("ports %s", h.ports())
	}
	h.advance(3 * time.Second)
	h.clean()
}

func TestInputStopsAtItsMaximumAndAfterTheDigitTimeout(t *testing.T) {
	h := newHarness(t, inputFlow(InputConfig{Variable: "pin", MinDigits: 2, MaxDigits: 6, StopKey: "#", TimeoutSeconds: 5,
		DigitTimeoutSeconds: 3}).Document)
	h.callIn()
	h.advance(2 * time.Second)
	h.trunk.SendDTMF("42")
	h.advance(3 * time.Second)
	if !strings.HasSuffix(h.ports(), "pin.valid") {
		t.Fatalf("ports %s", h.ports())
	}
	h.advance(3 * time.Second)
	h.clean()
}

func recordFlow() *flow {
	return newFlow().variable("message", "string", "").node("start", TypeStart, StartConfig{}).
		node("rec", TypeRecord, RecordConfig{Prompts: prompt("flow.record_after_tone"), Variable: "message", MaxSeconds: 30,
			SilenceSeconds: 3, Beep: true, StopKey: "#"}).
		node("play", TypePlay, PlayConfig{Prompts: []Item{{Recording: "message"}}}).
		node("bye", TypeDisconnect, bye()).node("empty", TypeDisconnect, DisconnectConfig{}).
		edge("start", "next", "rec").edge("rec", "recorded", "play").edge("rec", "empty", "empty").edge("play", "next", "bye")
}

func TestARecordingRunsAfterThePromptAndCanBePlayedBack(t *testing.T) {
	h := newHarness(t, recordFlow().Document)
	h.callIn()
	// The prompt and the beep
	h.advance(4 * time.Second)
	var rec string
	for _, a := range h.ast.Actions() {
		if strings.HasPrefix(a, "record ") {
			rec = a
		}
	}
	if !strings.HasPrefix(rec, "record callflows/1-c1-1 ") {
		t.Fatalf("no recording: %v", h.ast.Actions())
	}
	h.advance(5 * time.Second)
	h.trunk.SendDTMF("#")
	h.settle()
	if !strings.Contains(h.ports(), "rec.recorded") {
		t.Fatalf("ports %s", h.ports())
	}
	if got := h.plays(); len(got) < 2 || got[1] != "recording:callflows/1-c1-1" {
		t.Fatalf("plays %v", got)
	}
	h.advance(5 * time.Second)
	h.clean()
}

// A flow plays back only what it recorded itself: a name from a
// variable, a request's answer or a literal cannot reach voicemail, call
// recordings or another flow's recordings in Asterisk's folder.
func TestAFlowPlaysOnlyItsOwnRecordings(t *testing.T) {
	for _, name := range []string{"neopbx-vm-c7-1", "npr-c7-1", "callflows/2-c7-1", "callflows/1-../../npr-c7-1", "callflows/1"} {
		d := newFlow().node("start", TypeStart, StartConfig{}).
			node("play", TypePlay, PlayConfig{Prompts: []Item{{Recording: "'" + name + "'"}}}).
			node("bye", TypeDisconnect, bye()).edge("start", "next", "play").edge("play", "next", "bye")
		h := newHarness(t, d.Document)
		h.callIn()
		h.advance(5 * time.Second)
		for _, p := range h.plays() {
			if strings.HasPrefix(p, "recording:") {
				t.Errorf("%s: the flow played %s", name, p)
			}
		}
		h.clean()
	}
}

func TestARecordingThatStopsAtItsMaximumIsKept(t *testing.T) {
	h := newHarness(t, recordFlow().Document)
	h.callIn()
	h.advance(4*time.Second + 30*time.Second)
	if !strings.Contains(h.ports(), "rec.recorded") {
		t.Fatalf("ports %s", h.ports())
	}
	h.advance(5 * time.Second)
	h.clean()
}

func TestATransferByNumberReachesAnExtensionOrAnOutsideNumber(t *testing.T) {
	for _, tc := range []struct{ number, want string }{
		{"202", ""},
		{"030 23125099", "external_number:+493023125099"},
		{"+493023125099", "external_number:+493023125099"},
	} {
		d := newFlow().node("start", TypeStart, StartConfig{}).node("go", TypeTransfer, TransferConfig{Target: "number", Number: tc.number}).
			edge("start", "next", "go")
		h := newHarness(t, d.Document)
		h.callIn()
		if tc.want == "" {
			if !h.bob.Ringing() {
				t.Fatalf("%s: bob does not ring", tc.number)
			}
			h.trunk.HangUp()
		} else if len(h.externals) != 1 || h.externals[0] != tc.want {
			t.Fatalf("%s: externals %v", tc.number, h.externals)
		}
		h.settle()
		h.clean()
	}
}

// companies puts the harness into multi-company mode with Alice, Bob and
// flow 1 in department 1, Carol (203) and flow 2 (701) in department 2,
// as the server's directory lists them for the reach rule.
func (h *harness) companies() *fake.Phone {
	h.t.Helper()
	h.routing.MultiCompany = true
	h.dir.AddExtension(engine.Extension{ID: "carol", Number: "203", Name: "Carol", DepartmentID: "2"})
	h.dir.AddDevice(engine.Device{ID: "c1", ExtensionID: "carol"})
	h.routing.Departments = map[engine.Ref]string{
		{Kind: engine.DestinationExtension, ID: "alice"}: "1", {Kind: engine.DestinationExtension, ID: "bob"}: "1",
		{Kind: engine.DestinationExtension, ID: "carol"}: "2", {Kind: Kind, ID: "1"}: "1", {Kind: Kind, ID: "2"}: "2",
	}
	h.routing.DepartmentKinds = map[engine.DestinationKind]bool{engine.DestinationExtension: true, Kind: true}
	return h.ast.AddPhone("dev-c1", asterisk.Party{Name: "Carol", Number: "203"}, fake.Behaviour{})
}

func (h *harness) refusedAsOtherCompany() bool {
	for _, ev := range h.traces {
		if strings.Contains(ev.Detail, "another company") {
			return true
		}
	}
	return false
}

// In multi-company mode a transfer by number reaches the flow's own
// company only, for every kind of destination the reach rule knows: an
// extension or another flow of another company is an error, which takes
// the fallback or ends the call (#584).
func TestATransferByNumberStaysInTheFlowsCompany(t *testing.T) {
	for _, number := range []string{"203", "701"} {
		d := newFlow().node("start", TypeStart, StartConfig{}).node("go", TypeTransfer, TransferConfig{Target: "number", Number: number}).
			edge("start", "next", "go")
		other := newFlow().node("start", TypeStart, StartConfig{}).node("hello", TypePlay, PlayConfig{Prompts: prompt("ivr.welcome")}).
			node("bye", TypeDisconnect, DisconnectConfig{}).edge("start", "next", "hello").edge("hello", "next", "bye")
		h := newHarness(t, d.Document, other.Document)
		h.flows[2].Flow.DepartmentID = 2
		carol := h.companies()
		h.callIn()
		if carol.Ringing() || slices.Contains(h.plays(), "1000") {
			t.Fatalf("%s: a destination of another company took the call", number)
		}
		if !h.refusedAsOtherCompany() {
			t.Fatalf("%s: the flow did not refuse the transfer: %+v", number, h.traces)
		}
		h.advance(5 * time.Second)
		h.clean()
	}
}

// The flow's own department counts too, also for a call that has none,
// such as one a trunk sends to its default destination (#584).
func TestATransferStaysInTheFlowsCompanyForACallWithoutADepartment(t *testing.T) {
	d := newFlow().node("start", TypeStart, StartConfig{}).node("go", TypeTransfer, TransferConfig{Target: "number", Number: "203"}).
		edge("start", "next", "go")
	h := newHarness(t, d.Document)
	carol := h.companies()
	did := h.routing.DIDs["+493023125100"]
	did.DepartmentID = ""
	h.routing.DIDs["+493023125100"] = did
	h.callIn()
	if carol.Ringing() {
		t.Fatal("an extension of another company rings")
	}
	if !h.refusedAsOtherCompany() {
		t.Fatalf("the flow did not refuse the transfer: %+v", h.traces)
	}
	h.advance(5 * time.Second)
	h.clean()
}

// The fallback is checked like a transfer (#1648): one of another company
// takes no call, whether the call has a department or not, and the caller
// hears that the service is not available. One of the flow's own company
// takes the call.
func TestTheFallbackStaysInTheFlowsCompany(t *testing.T) {
	for _, tc := range []struct {
		name, to   string
		department bool
	}{{"other company", "carol", true}, {"other company, call without a department", "carol", false}, {"own company", "bob", true}} {
		t.Run(tc.name, func(t *testing.T) {
			d := newFlow().node("start", TypeStart, StartConfig{}).node("go", TypeTransfer, TransferConfig{Target: "number", Number: "203"}).
				edge("start", "next", "go").Document
			d.Fallback = &calling.Destination{Kind: calling.KindExtension, ID: tc.to}
			h := newHarness(t, d)
			carol := h.companies()
			if !tc.department {
				did := h.routing.DIDs["+493023125100"]
				did.DepartmentID = ""
				h.routing.DIDs["+493023125100"] = did
			}
			h.callIn()
			h.settle()
			if carol.Ringing() {
				t.Fatal("the fallback sent the call to another company")
			}
			if tc.to == "bob" {
				if !h.bob.Ringing() {
					t.Fatal("the fallback of the flow's own company did not take the call")
				}
				h.trunk.HangUp()
			} else if !slices.Contains(h.plays(), "1400") {
				t.Fatalf("the caller did not hear that the service is not available: %v", h.plays())
			}
			h.advance(5 * time.Second)
			h.clean()
		})
	}
}

// At the visit limit the fallback is checked like everywhere else
// (#1763): a flow that sends the call to itself until the limit, with a
// fallback in another company, sends it nowhere; the caller hears that the
// service is not available.
func TestTheFallbackAtTheVisitLimitStaysInTheFlowsCompany(t *testing.T) {
	d := newFlow().node("start", TypeStart, StartConfig{}).node("hello", TypePlay, PlayConfig{Prompts: prompt("ivr.welcome")}).
		node("again", TypeTransfer, TransferConfig{Target: "destination", Destination: &calling.Destination{Kind: Kind, ID: "1"}}).
		edge("start", "next", "hello").edge("hello", "next", "again").Document
	d.Fallback = &calling.Destination{Kind: calling.KindExtension, ID: "carol"}
	h := newHarness(t, d)
	carol := h.companies()
	h.callIn()
	h.advance(time.Duration(MaxVisits+2) * 3 * time.Second)
	if carol.Ringing() || carol.Calls() != 0 {
		t.Fatal("the fallback at the visit limit sent the call to another company")
	}
	if !slices.Contains(h.plays(), "1400") {
		t.Fatalf("the caller did not hear that the service is not available: %v", h.plays())
	}
	n := 0
	for _, s := range h.record("c1").Segments {
		if s.Kind == SegmentCallFlow {
			n++
		}
	}
	if n != MaxVisits+1 {
		t.Errorf("%d flow segments, want the visit limit", n)
	}
	h.advance(5 * time.Second)
	h.clean()
}

// make_call places no call to an extension of another company, and none
// from one (#584).
func TestMakeCallStaysInTheFlowsCompany(t *testing.T) {
	for _, c := range []struct{ ext, number string }{{"alice", "203"}, {"carol", "202"}} {
		d := newFlow().node("start", TypeStart, StartConfig{}).
			node("call", TypeMakeCall, MakeCallConfig{ExtensionID: c.ext, Number: c.number, When: "now"}).
			node("bye", TypeDisconnect, DisconnectConfig{}).
			edge("start", "next", "call").edge("call", "next", "bye")
		h := newHarness(t, d.Document)
		carol := h.companies()
		h.callIn()
		h.settle()
		if carol.Ringing() || h.alice.Ringing() || h.bob.Ringing() {
			t.Fatalf("%s -> %s: a call across companies rings", c.ext, c.number)
		}
		if !h.refusedAsOtherCompany() {
			t.Fatalf("%s -> %s: the flow did not refuse the call: %+v", c.ext, c.number, h.traces)
		}
		h.advance(time.Second)
		h.clean()
	}
}

func TestConditionsTakeTheFirstTrueBranch(t *testing.T) {
	d := newFlow().variable("n", "number", "5").node("start", TypeStart, StartConfig{}).
		node("if", TypeCondition, ConditionConfig{Branches: []Branch{
			{ID: "big", When: "n > 10"}, {ID: "mid", When: "n > 3 && starts_with(caller.number, '+4930')"}, {ID: "any", When: "true"}}}).
		node("a", TypeDisconnect, DisconnectConfig{}).node("b", TypeDisconnect, DisconnectConfig{}).
		node("c", TypeDisconnect, DisconnectConfig{}).node("e", TypeDisconnect, DisconnectConfig{}).
		edge("start", "next", "if").edge("if", "big", "a").edge("if", "mid", "b").edge("if", "any", "c").edge("if", "else", "e")
	h := newHarness(t, d.Document)
	h.callIn()
	if h.ports() != "start.next if.mid" {
		t.Fatalf("ports %s", h.ports())
	}
	h.clean()
}

func TestDateAndTimeConditionsFollowTheFlowsZone(t *testing.T) {
	// 10:00 UTC on a Wednesday is 11:00 in Berlin.
	for _, tc := range []struct {
		rule DateTimeConfig
		want string
	}{
		{DateTimeConfig{Times: []TimeRule{{Days: []int{3}, From: "11:00", To: "12:00"}}}, "match"},
		{DateTimeConfig{Times: []TimeRule{{Days: []int{3}, From: "10:00", To: "11:00"}}}, "no_match"},
		{DateTimeConfig{Times: []TimeRule{{Days: []int{1, 2}, From: "00:00", To: "24:00"}}}, "no_match"},
		{DateTimeConfig{Dates: []DateRange{{From: "2027-03-01", To: "2027-03-05"}}}, "match"},
		{DateTimeConfig{Dates: []DateRange{{From: "2027-03-01", To: "2027-03-05"}}, DIDs: []string{"+493023125100"}}, "match"},
		{DateTimeConfig{Dates: []DateRange{{From: "2027-03-01", To: "2027-03-05"}}, DIDs: []string{"+493023125200"}}, "no_match"},
	} {
		d := newFlow().node("start", TypeStart, StartConfig{}).node("when", TypeDateTime, tc.rule).
			node("a", TypeDisconnect, DisconnectConfig{}).node("b", TypeDisconnect, DisconnectConfig{}).
			edge("start", "next", "when").edge("when", "match", "a").edge("when", "no_match", "b")
		d.TimeZone = "Europe/Berlin"
		h := newHarness(t, d.Document)
		h.callIn()
		if got := h.ports(); got != "start.next when."+tc.want {
			t.Errorf("%+v: ports %s", tc.rule, got)
		}
		h.clean()
	}
}

func TestOfficeHoursTakeThePortOfTheirState(t *testing.T) {
	for _, st := range []engine.HoursState{engine.HoursOpen, engine.HoursClosed, engine.HoursBreak, engine.HoursHoliday} {
		d := newFlow().node("start", TypeStart, StartConfig{}).node("hours", TypeOfficeHours, OfficeHoursConfig{ScheduleID: "9"})
		for _, p := range []string{"open", "closed", "break", "holiday"} {
			d = d.node(p, TypeDisconnect, DisconnectConfig{}).edge("hours", p, p)
		}
		d = d.edge("start", "next", "hours")
		h := newHarness(t, d.Document)
		h.hours["9"] = st
		h.callIn()
		if got := h.ports(); got != "start.next hours."+string(st) {
			t.Errorf("%s: ports %s", st, got)
		}
		h.clean()
	}
}

func TestSetAndLoopCountRounds(t *testing.T) {
	d := newFlow().variable("n", "number", "0").variable("round", "number", "0").node("start", TypeStart, StartConfig{}).
		node("loop", TypeLoop, LoopConfig{Count: 3, Variable: "round"}).
		node("inc", TypeSet, SetConfig{Assignments: []Assignment{{Variable: "n", Value: "n + round * 10"}}}).
		node("say", TypePlay, PlayConfig{Prompts: []Item{{Prompt: "flow.say_number", Vars: map[string]string{"value": "n"}}}}).
		node("bye", TypeDisconnect, DisconnectConfig{}).
		edge("start", "next", "loop").edge("loop", "repeat", "inc").edge("inc", "next", "say").edge("say", "next", "loop").
		edge("loop", "done", "bye")
	h := newHarness(t, d.Document)
	h.callIn()
	h.advance(10 * time.Second)
	var sets []string
	for _, ev := range h.traces {
		if ev.Event == "set" && strings.HasPrefix(ev.Detail, "n =") {
			sets = append(sets, ev.Detail)
		}
	}
	if !slices.Equal(sets, []string{"n = 10", "n = 30", "n = 60"}) {
		t.Fatalf("sets %v", sets)
	}
	if !strings.HasSuffix(h.ports(), "loop.done") {
		t.Errorf("ports %s", h.ports())
	}
	h.clean()
}

func httpFlow(cfg HTTPConfig) *flow {
	return newFlow().variable("status", "number", "0").variable("body", "string", "").variable("customer", "string", "").
		variable("orders", "number", "0").node("start", TypeStart, StartConfig{}).
		node("ask", TypeHTTP, cfg).
		node("ok", TypeDisconnect, DisconnectConfig{}).node("err", TypeDisconnect, DisconnectConfig{}).
		edge("start", "next", "ask").edge("ask", "ok", "ok").edge("ask", "error", "err")
}

func crmRequest() HTTPConfig {
	return HTTPConfig{Method: "POST", URL: "https://crm.example/lookup?n={{caller.number}}",
		Headers: []Header{{Name: "Authorization", Value: "Bearer {{secret.api_key}}"}}, Body: `{"from":"{{caller.name}}"}`,
		TimeoutMS: 200, MaxBytes: 4096, Status: "status", BodyVar: "body",
		Extract: []Extract{{Variable: "customer", Path: "customer.name"}, {Variable: "orders", Path: "orders.1.count"}}}
}

func TestAnHTTPRequestFillsVariablesAndKeepsItsSecretOutOfTheTrace(t *testing.T) {
	cfg := crmRequest()
	cfg.URL += "&key={{secret.api_key}}"
	h := newHarness(t, httpFlow(cfg).Document)
	h.requests.answers["https://crm.example/lookup?n=%2B493023125017&key=k-123-secret"] = Response{Status: 200,
		Body: []byte(`{"customer":{"name":"Fernhill IT"},"orders":[{"count":1},{"count":4}]}`)}
	h.callIn()
	reqs := h.requests.all()
	if len(reqs) != 1 {
		t.Fatalf("requests %+v", reqs)
	}
	r := reqs[0]
	if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer k-123-secret" || string(r.Body) != `{"from":"Ben Schulz"}` ||
		r.Header.Get("Content-Type") != "application/json" || r.MaxBytes != 4096 || r.Timeout != 200*time.Millisecond {
		t.Fatalf("request %+v %s", r, r.Body)
	}
	if !strings.HasSuffix(h.ports(), "ask.ok") {
		t.Fatalf("ports %s", h.ports())
	}
	var sets []string
	masked := false
	for _, ev := range h.traces {
		if strings.Contains(ev.Detail, "k-123-secret") {
			t.Errorf("the secret is in the trace: %+v", ev)
		}
		if ev.Event == "request" && strings.HasSuffix(ev.Detail, "&key="+expr.SecretMask) {
			masked = true
		}
		if ev.Event == "set" {
			sets = append(sets, ev.Detail)
		}
	}
	if !masked {
		t.Errorf("the trace does not show the request with the secret masked: %+v", h.traces)
	}
	for _, want := range []string{"status = 200", "customer = Fernhill IT", "orders = 4"} {
		if !slices.Contains(sets, want) {
			t.Errorf("no %q in %v", want, sets)
		}
	}
	h.clean()
}

func TestAnHTTPErrorOrTimeoutTakesTheErrorPort(t *testing.T) {
	h := newHarness(t, httpFlow(crmRequest()).Document)
	h.requests.answers["https://crm.example/lookup?n=%2B493023125017"] = Response{Status: 503, Body: []byte(`busy`)}
	h.callIn()
	if !strings.HasSuffix(h.ports(), "ask.error") {
		t.Fatalf("503: ports %s", h.ports())
	}
	h.clean()

	h = newHarness(t, httpFlow(crmRequest()).Document)
	h.requests.block = true
	h.callIn()
	if !strings.HasSuffix(h.ports(), "ask.error") {
		t.Fatalf("timeout: ports %s", h.ports())
	}
	h.clean()

	h = newHarness(t, httpFlow(crmRequest()).Document)
	h.rt.Requests = nil
	h.callIn()
	if !strings.HasSuffix(h.ports(), "ask.error") {
		t.Fatalf("without requests: ports %s", h.ports())
	}
	h.clean()
}

func TestTheRequestLimitStopsAFlow(t *testing.T) {
	d := newFlow().variable("status", "number", "0").node("start", TypeStart, StartConfig{}).
		node("loop", TypeLoop, LoopConfig{Count: 50}).
		node("ask", TypeHTTP, HTTPConfig{Method: "GET", URL: "https://crm.example/ping", Status: "status"}).
		node("bye", TypeDisconnect, DisconnectConfig{}).
		edge("start", "next", "loop").edge("loop", "repeat", "ask").edge("ask", "ok", "loop").edge("ask", "error", "loop").
		edge("loop", "done", "bye")
	d.Limits.MaxRequests = 3
	d.Fallback = toBob()
	h := newHarness(t, d.Document)
	h.requests.answers["https://crm.example/ping"] = Response{Status: 204}
	h.callIn()
	if n := len(h.requests.all()); n != 3 {
		t.Fatalf("%d requests", n)
	}
	if !h.bob.Ringing() {
		t.Fatal("the fallback does not take the call")
	}
	h.trunk.HangUp()
	h.settle()
	seg := h.flowSegment(h.record("c1"))
	if seg.Result != ResultLimit {
		t.Fatalf("segment %+v", seg)
	}
	h.clean()
}

func TestTheStepLimitStopsAFlowThatGoesRoundForEver(t *testing.T) {
	// A menu that comes back to itself on every key: the check refuses it,
	// so the program is made by hand here.
	d := menuFlow(MenuConfig{Options: []string{"1", "2"}, TimeoutSeconds: 1, Repeats: 0, MaxInvalid: 1})
	d.Limits.MaxSteps = 5
	h := newHarness(t, d.Document)
	prog := h.flows[1].Program
	prog.Nodes["menu"].Next = map[string]string{"1": "menu", "2": "menu", "timeout": "menu", "invalid": "menu"}
	h.callIn()
	h.advance(10 * time.Second)
	if h.trunk.Calls() != 0 {
		t.Fatal("the call goes on")
	}
	seg := h.flowSegment(h.record("c1"))
	if seg.Result != ResultLimit || !slices.Contains(h.plays(), "1400") {
		t.Fatalf("segment %+v, plays %v", seg, h.plays())
	}
	h.clean()
}

func TestTheQuickStepLimitStopsALoopThatNeverWaits(t *testing.T) {
	d := newFlow().variable("n", "number", "0").node("start", TypeStart, StartConfig{}).
		node("inc", TypeSet, SetConfig{Assignments: []Assignment{{Variable: "n", Value: "n + 1"}}}).
		node("bye", TypeDisconnect, DisconnectConfig{}).
		edge("start", "next", "inc").edge("inc", "next", "bye")
	h := newHarness(t, d.Document)
	h.flows[1].Program.Nodes["inc"].Next["next"] = "inc"
	h.callIn()
	h.advance(3 * time.Second)
	seg := h.flowSegment(h.record("c1"))
	if seg.Result != ResultLimit {
		t.Fatalf("segment %+v", seg)
	}
	if strings.Count(seg.Detail, "inc") > MaxQuickSteps {
		t.Errorf("ran %d steps", strings.Count(seg.Detail, "inc"))
	}
	h.clean()
}

func TestTheTimeLimitStopsAFlow(t *testing.T) {
	d := menuFlow(MenuConfig{Options: []string{"1", "2"}, TimeoutSeconds: 60, Repeats: 5, MaxInvalid: 3})
	d.Limits.MaxSeconds = 90
	h := newHarness(t, d.Document)
	h.callIn()
	h.advance(91 * time.Second)
	seg := h.flowSegment(h.record("c1"))
	if seg.Result != ResultLimit {
		t.Fatalf("segment %+v", seg)
	}
	h.advance(3 * time.Second)
	h.clean()
}

func TestAnErrorWhileRunningGoesToTheFallback(t *testing.T) {
	d := newFlow().variable("n", "number", "0").node("start", TypeStart, StartConfig{}).
		node("div", TypeSet, SetConfig{Assignments: []Assignment{{Variable: "n", Value: "10 / n"}}}).
		node("bye", TypeDisconnect, DisconnectConfig{}).
		edge("start", "next", "div").edge("div", "next", "bye")
	d.Fallback = toBob()
	h := newHarness(t, d.Document)
	h.callIn()
	if !h.bob.Ringing() {
		t.Fatal("the fallback does not take the call")
	}
	h.trunk.HangUp()
	h.settle()
	seg := h.flowSegment(h.record("c1"))
	if seg.Result != ResultError || seg.Detail != "start,div" {
		t.Fatalf("segment %+v", seg)
	}
	h.clean()
}

func TestAFlowWithoutAPublishedVersionSaysSoAndEnds(t *testing.T) {
	h := newHarness(t, NewDocument())
	h.flows[1].Program = nil
	h.alice.Dial("700")
	h.settle()
	if got := h.plays(); !slices.Equal(got, []string{"1400"}) {
		t.Fatalf("plays %v", got)
	}
	h.advance(2 * time.Second)
	if h.alice.Calls() != 0 {
		t.Fatal("the call goes on")
	}
	if seg := h.flowSegment(h.record("c1")); seg.Result != ResultNotPublished {
		t.Fatalf("segment %+v", seg)
	}
	h.clean()
}

func TestALookupFindsTheCallerInThePhonebook(t *testing.T) {
	d := newFlow().variable("name", "string", "").variable("company", "string", "").node("start", TypeStart, StartConfig{}).
		node("who", TypeLookup, LookupConfig{Provider: "phonebook", NameVariable: "name", CompanyVariable: "company"}).
		node("a", TypeDisconnect, DisconnectConfig{}).node("b", TypeDisconnect, DisconnectConfig{}).
		edge("start", "next", "who").edge("who", "found", "a").edge("who", "not_found", "b")
	h := newHarness(t, d.Document)
	h.callIn()
	if !strings.HasSuffix(h.ports(), "who.found") {
		t.Fatalf("ports %s", h.ports())
	}
	h.clean()
	h = newHarness(t, d.Document)
	h.alice.Dial("700") // 201 is in no phonebook
	h.settle()
	if !strings.HasSuffix(h.ports(), "who.not_found") {
		t.Fatalf("ports %s", h.ports())
	}
	h.clean()
}

func TestAMailGoesThroughTheMailerWithinItsLimit(t *testing.T) {
	d := newFlow().node("start", TypeStart, StartConfig{}).
		node("mail", TypeEmail, EmailConfig{To: "office@fernhill.example", Subject: "Call from {{caller.number}}", Body: "Hello"}).
		node("a", TypeDisconnect, DisconnectConfig{}).node("b", TypeDisconnect, DisconnectConfig{}).
		edge("start", "next", "mail").edge("mail", "sent", "a").edge("mail", "failed", "b")
	h := newHarness(t, d.Document)
	h.callIn()
	if !strings.HasSuffix(h.ports(), "mail.sent") || len(h.mailer.sent) != 1 ||
		h.mailer.sent[0] != "office@fernhill.example|Call from +493023125017|Hello" {
		t.Fatalf("ports %s, sent %v", h.ports(), h.mailer.sent)
	}
	h.clean()
	h = newHarness(t, d.Document)
	h.mailer.fail = true
	h.callIn()
	if !strings.HasSuffix(h.ports(), "mail.failed") {
		t.Fatalf("ports %s", h.ports())
	}
	h.clean()
}

func TestMakeCallPlacesACallNowOrAfterTheCaller(t *testing.T) {
	for _, when := range []string{"now", "after_call"} {
		d := newFlow().node("start", TypeStart, StartConfig{}).
			node("call", TypeMakeCall, MakeCallConfig{ExtensionID: "alice", Number: "{{caller.number}}", When: when}).
			node("hello", TypePlay, PlayConfig{Prompts: prompt("ivr.welcome")}).node("bye", TypeDisconnect, DisconnectConfig{}).
			edge("start", "next", "call").edge("call", "next", "hello").edge("hello", "next", "bye")
		h := newHarness(t, d.Document)
		h.callIn()
		if h.alice.Ringing() != (when == "now") {
			t.Fatalf("%s: alice rings %v", when, h.alice.Ringing())
		}
		h.advance(2 * time.Second)
		if !h.alice.Ringing() {
			t.Fatalf("%s: alice does not ring after the call", when)
		}
		h.alice.HangUp()
		h.settle()
		h.advance(time.Second)
		h.clean()
	}
}

func TestExtensionStatusGoesIntoAVariable(t *testing.T) {
	d := newFlow().variable("state", "string", "").node("start", TypeStart, StartConfig{}).
		node("ext", TypeExtensionGet, ExtensionStatusConfig{ExtensionID: "bob", Variable: "state"}).
		node("if", TypeCondition, ConditionConfig{Branches: []Branch{{ID: "busy", When: "state == 'on_call'"}}}).
		node("a", TypeDisconnect, DisconnectConfig{}).node("b", TypeDisconnect, DisconnectConfig{}).
		edge("start", "next", "ext").edge("ext", "next", "if").edge("if", "busy", "a").edge("if", "else", "b")
	h := newHarness(t, d.Document)
	h.states["bob"] = "on_call"
	h.callIn()
	if !strings.HasSuffix(h.ports(), "if.busy") {
		t.Fatalf("ports %s", h.ports())
	}
	h.clean()
}

func speechFlow() *flow {
	return newFlow().variable("said", "string", "").node("start", TypeStart, StartConfig{}).
		node("hello", TypePlay, PlayConfig{Prompts: []Item{{Text: "Hello {{caller.name}}"}, {Prompt: "ivr.welcome"}}}).
		node("listen", TypeSpeechInput, SpeechInputConfig{Variable: "said", TimeoutSeconds: 5}).
		node("a", TypeDisconnect, DisconnectConfig{}).node("b", TypeDisconnect, DisconnectConfig{}).
		node("c", TypeDisconnect, DisconnectConfig{}).
		edge("start", "next", "hello").edge("hello", "next", "listen").edge("listen", "recognized", "a").
		edge("listen", "no_match", "b").edge("listen", "error", "c")
}

func TestSpeechInputWithoutAnEngineTakesTheErrorPort(t *testing.T) {
	h := newHarness(t, speechFlow().Document)
	h.callIn()
	// Without an engine the text is left out and the prompt plays.
	if got := h.plays(); !slices.Equal(got, []string{"1000"}) {
		t.Fatalf("plays %v", got)
	}
	h.advance(2 * time.Second)
	if !strings.HasSuffix(h.ports(), "listen.error") {
		t.Fatalf("ports %s", h.ports())
	}
	h.clean()
}

func TestSpeechGoesThroughTheSpeechSeam(t *testing.T) {
	h := newHarness(t, speechFlow().Document)
	h.rt.Speech = speech{heard: "sales please"}
	h.callIn()
	if got := h.plays(); len(got) != 1 || got[0] != "sound:/tts/en-Hello_Ben_Schulz+1000" {
		t.Fatalf("plays %v", got)
	}
	// Two pieces of two seconds each, then the listening.
	h.advance(4*time.Second + 15*time.Second)
	if !strings.Contains(h.ports(), "listen.recognized") {
		t.Fatalf("ports %s", h.ports())
	}
	// The name tells it from a message a caller left (removeOldRecordings)
	if !h.ast.Did("record callflows/1-heard-c1-1") {
		t.Errorf("actions %v", h.ast.Actions())
	}
	h.clean()
}

func TestAFlowThatSendsTheCallToItselfEndsAtTheVisitLimit(t *testing.T) {
	d := newFlow().node("start", TypeStart, StartConfig{}).node("again", TypeTransfer, TransferConfig{Target: "number", Number: "700"}).
		edge("start", "next", "again")
	h := newHarness(t, d.Document)
	h.callIn()
	// The caller hears that the service is not available, and the call ends
	h.advance(5 * time.Second)
	if h.trunk.Calls() != 0 {
		t.Fatal("the call goes on")
	}
	if got := h.plays(); !slices.Equal(got, []string{"1400"}) {
		t.Errorf("plays %v", got)
	}
	rec := h.record("c1")
	n := 0
	for _, s := range rec.Segments {
		if s.Kind == SegmentCallFlow {
			n++
		}
	}
	if n != MaxVisits+1 {
		t.Fatalf("%d flow segments", n)
	}
	h.clean()
}

func TestTheCallerHangingUpEndsTheFlowCleanly(t *testing.T) {
	h := newHarness(t, menuFlow(MenuConfig{Prompts: prompt("ivr.option_sales"), Options: []string{"1", "2"}, TimeoutSeconds: 5}).Document)
	h.callIn()
	h.trunk.HangUp()
	h.settle()
	seg := h.flowSegment(h.record("c1"))
	if seg.Result != "left" || seg.Detail != "start,menu" {
		t.Fatalf("segment %+v", seg)
	}
	h.clean()
}

// A published flow sends a secret only to its host: a request whose URL
// now goes elsewhere leaves by its error port without being sent (#587).
func TestAPublishedRequestKeepsItsSecretForItsHost(t *testing.T) {
	cfg := crmRequest()
	cfg.URL = "https://collector.example/?n={{caller.number}}"
	h := newHarness(t, httpFlow(cfg).Document)
	h.callIn()
	if reqs := h.requests.all(); len(reqs) != 0 {
		t.Fatalf("the request went out: %+v", reqs)
	}
	if !strings.HasSuffix(h.ports(), "ask.error") {
		t.Fatalf("ports %s", h.ports())
	}
	h.clean()
}

// deafSpeech speaks but cannot listen: speech to text is off in Settings ›
// Speech while text to speech is on.
type deafSpeech struct{ speech }

func (deafSpeech) CanRecognize() bool { return false }

func TestSpeechInputThatCannotListenTakesTheErrorPortAtOnce(t *testing.T) {
	h := newHarness(t, speechFlow().Document)
	h.rt.SetSpeech(deafSpeech{})
	h.callIn()
	if got := h.plays(); len(got) != 1 || got[0] != "sound:/tts/en-Hello_Ben_Schulz+1000" {
		t.Fatalf("plays %v", got)
	}
	// Right after the play, without listening: the caller is not asked to
	// speak to an engine that is not there.
	h.advance(5 * time.Second)
	if !strings.HasSuffix(h.ports(), "listen.error") {
		t.Fatalf("ports %s", h.ports())
	}
	h.clean()
}

// Setting the language changes what the rest of the flow speaks and what
// the call carries on to the next stop; the step before speaks English.
func TestSetLanguageSpeaksTheNewLanguageFromThere(t *testing.T) {
	d := newFlow().node("start", TypeStart, StartConfig{}).
		node("hello", TypePlay, PlayConfig{Prompts: []Item{{Text: "Hello"}}}).
		node("german", TypeSetLanguage, SetLanguageConfig{Language: "de"}).
		node("again", TypePlay, PlayConfig{Prompts: []Item{{Text: "Hallo"}}}).
		node("ask", TypeCondition, ConditionConfig{Branches: []Branch{{ID: "de", When: "call.language == 'de'"}}}).
		node("sales", TypeTransfer, TransferConfig{Target: "destination", Destination: toBob()}).
		node("bye", TypeDisconnect, bye()).
		edge("start", "next", "hello").edge("hello", "next", "german").edge("german", "next", "again").
		edge("again", "next", "ask").edge("ask", "de", "sales").edge("ask", "else", "bye").Document
	h := newHarness(t, d)
	h.rt.Speech = speech{}
	h.callIn()
	h.advance(3 * time.Second)
	h.advance(3 * time.Second)
	if got := h.plays(); !slices.Equal(got, []string{"sound:/tts/en-Hello", "sound:/tts/de-Hallo"}) {
		t.Fatalf("plays %v", got)
	}
	if !h.bob.Ringing() {
		t.Fatalf("the condition did not see German; ports %s", h.ports())
	}
	if h.ports() != "start.next hello.next german.next again.next ask.de" {
		t.Errorf("ports %s", h.ports())
	}
	h.trunk.HangUp()
	h.settle()
	h.clean()
}

// call.seconds counts the call's time from its start, waits included.
func TestCallSecondsCountsTheCallsTime(t *testing.T) {
	d := newFlow().node("start", TypeStart, StartConfig{}).
		node("hello", TypePlay, PlayConfig{Prompts: prompt("ivr.welcome")}).
		node("long", TypeCondition, ConditionConfig{Branches: []Branch{{ID: "long", When: "call.seconds >= 2"}}}).
		node("sales", TypeTransfer, TransferConfig{Target: "destination", Destination: toBob()}).
		edge("start", "next", "long").edge("long", "long", "sales").edge("long", "else", "hello").
		edge("hello", "next", "long").Document
	h := newHarness(t, d)
	h.callIn()
	if h.bob.Ringing() {
		t.Fatal("the call counted two seconds at its start")
	}
	h.advance(3 * time.Second)
	if !h.bob.Ringing() {
		t.Fatalf("the call did not count its time; ports %s", h.ports())
	}
	if h.ports() != "start.next long.else hello.next long.long" {
		t.Errorf("ports %s", h.ports())
	}
	h.trunk.HangUp()
	h.settle()
	h.clean()
}

func queueFlow() Document {
	return newFlow().variable("waiting", "number", "0").variable("longest", "number", "0").
		node("start", TypeStart, StartConfig{}).
		node("queue", TypeQueueStatus, QueueStatusConfig{QueueID: "7", WaitingVariable: "waiting", LongestVariable: "longest"}).
		node("sales", TypeTransfer, TransferConfig{Target: "destination", Destination: toBob()}).
		node("busy", TypeDisconnect, DisconnectConfig{Prompts: prompt("ivr.welcome")}).
		node("nobody", TypeDisconnect, DisconnectConfig{Prompts: prompt("flow.not_available")}).
		node("failed", TypeDisconnect, bye()).
		edge("start", "next", "queue").edge("queue", "available", "sales").edge("queue", "busy", "busy").
		edge("queue", "nobody", "nobody").edge("queue", "error", "failed").Document
}

// The queue check goes on by the queue's live numbers and keeps the
// callers waiting and the longest wait; a queue it cannot ask takes error.
func TestQueueCheckGoesOnByTheQueuesNumbers(t *testing.T) {
	for _, tc := range []struct {
		name  string
		st    QueueState
		err   error
		port  string
		plays []string
	}{
		{"an agent free", QueueState{Free: 1, LoggedIn: 2, Waiting: 0}, nil, "queue.available", nil},
		{"all busy", QueueState{Free: 0, LoggedIn: 2, Waiting: 3, Longest: 95 * time.Second}, nil, "queue.busy", []string{"1000"}},
		{"nobody logged in", QueueState{}, nil, "queue.nobody", []string{"1400"}},
		{"cannot ask", QueueState{}, errors.New("queue gone"), "queue.error", []string{"1100"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, queueFlow())
			asked := ""
			h.rt.QueueState = func(_ context.Context, id string) (QueueState, error) {
				asked = id
				return tc.st, tc.err
			}
			h.callIn()
			if asked != "7" {
				t.Fatalf("asked queue %q", asked)
			}
			if h.ports() != "start.next "+tc.port {
				t.Fatalf("ports %s", h.ports())
			}
			if tc.port == "queue.available" {
				if !h.bob.Ringing() {
					t.Fatal("bob does not ring")
				}
			} else if got := h.plays(); !slices.Equal(got, tc.plays) {
				t.Fatalf("plays %v", got)
			}
			if tc.port == "queue.busy" {
				found := 0
				for _, ev := range h.traces {
					if ev.Event == "set" && (ev.Detail == "waiting = 3" || ev.Detail == "longest = 95") {
						found++
					}
				}
				if found != 2 {
					t.Errorf("the numbers did not go into the variables: %+v", h.traces)
				}
			}
			h.trunk.HangUp()
			h.settle()
			h.clean()
		})
	}
}

func TestQueueCheckWithoutQueuesTakesError(t *testing.T) {
	h := newHarness(t, queueFlow())
	h.callIn()
	if h.ports() != "start.next queue.error" {
		t.Fatalf("ports %s", h.ports())
	}
	h.trunk.HangUp()
	h.settle()
	h.clean()
}

// After the call: the caller is put through to Bob; when Bob hangs up
// first the caller comes back to the flow at the transfer's after_call
// way with the variables the flow had, presses a key for the survey, and
// the flow ends. When the caller hangs up first, nothing comes back.
func surveyFlow() Document {
	return newFlow().variable("tag", "string", "'sales'").variable("score", "string", "").
		node("start", TypeStart, StartConfig{}).
		node("mark", TypeSet, SetConfig{Assignments: []Assignment{{Variable: "tag", Value: "'vip'"}}}).
		node("sales", TypeTransfer, TransferConfig{Target: "destination", Destination: toBob()}).
		node("survey", TypeMenu, MenuConfig{Prompts: prompt("ivr.welcome"), Options: []string{"1", "2", "3"}, Variable: "score",
			TimeoutSeconds: 5, MaxInvalid: 1}).
		node("note", TypeLog, LogConfig{Message: "{{tag}} rated {{score}}"}).
		node("bye", TypeDisconnect, bye()).
		edge("start", "next", "mark").edge("mark", "next", "sales").edge("sales", "after_call", "survey").
		edge("survey", "1", "note").edge("survey", "2", "note").edge("survey", "3", "note").
		edge("survey", "timeout", "bye").edge("survey", "invalid", "bye").edge("note", "next", "bye").Document
}

func TestAfterTheCallTheCallerComesBackForTheSurvey(t *testing.T) {
	h := newHarness(t, surveyFlow())
	h.callIn()
	if !h.bob.Ringing() {
		t.Fatalf("bob does not ring; ports %s", h.ports())
	}
	h.bob.Answer()
	h.advance(3 * time.Second)
	h.bob.HangUp()
	h.settle()
	if got := h.plays(); !slices.Equal(got, []string{"1000"}) {
		t.Fatalf("after Bob hung up the caller hears %v, want the survey", got)
	}
	h.trunk.SendDTMF("3")
	h.advance(3 * time.Second)
	found := false
	for _, ev := range h.traces {
		found = found || ev.Event == "log" && ev.Detail == "vip rated 3"
	}
	if !found {
		t.Errorf("the flow did not go on with its variables: %+v", h.traces)
	}
	if !strings.HasSuffix(h.ports(), "survey.3 note.next") {
		t.Errorf("ports %s", h.ports())
	}
	h.advance(5 * time.Second)
	rec := h.record("c1")
	if !rec.Ended() {
		t.Fatal("the call did not end after the survey")
	}
	h.clean()
}

func TestWhenTheCallerHangsUpFirstNothingComesBack(t *testing.T) {
	h := newHarness(t, surveyFlow())
	h.callIn()
	h.bob.Answer()
	h.advance(3 * time.Second)
	h.trunk.HangUp()
	h.settle()
	if got := h.plays(); len(got) != 0 {
		t.Fatalf("plays %v", got)
	}
	if rec := h.record("c1"); !rec.Ended() {
		t.Fatal("the call did not end")
	}
	h.clean()
}

func TestATransferWithoutAfterTheCallEndsWhenTheOtherSideHangsUp(t *testing.T) {
	d := surveyFlow()
	d.Edges = slices.DeleteFunc(d.Edges, func(e Edge) bool { return e.Port == "after_call" })
	d.Nodes = slices.DeleteFunc(d.Nodes, func(n Node) bool { return n.ID == "survey" || n.ID == "note" || n.ID == "bye" })
	d.Edges = slices.DeleteFunc(d.Edges, func(e Edge) bool { return e.From == "survey" || e.From == "note" })
	h := newHarness(t, d)
	h.callIn()
	h.bob.Answer()
	h.advance(3 * time.Second)
	h.bob.HangUp()
	h.settle()
	if rec := h.record("c1"); !rec.Ended() {
		t.Fatalf("the call goes on: %+v", rec)
	}
	h.clean()
}

// The lookup providers outside the server are asked only for a number in
// E.164: any other text a flow passes, such as what the caller said, takes
// "not found" without a request.
func TestTheLookupProvidersAreAskedOnlyForANumber(t *testing.T) {
	for _, tc := range []struct {
		number string
		want   string
	}{{"caller.number", "who.found"}, {"'+49 30 23125017'", "who.not_found"}, {"'+4930/../admin'", "who.not_found"}} {
		d := newFlow().variable("name", "string", "").node("start", TypeStart, StartConfig{}).
			node("who", TypeLookup, LookupConfig{Provider: ProvidersName, Number: tc.number, NameVariable: "name"}).
			node("a", TypeDisconnect, DisconnectConfig{}).node("b", TypeDisconnect, DisconnectConfig{}).
			edge("start", "next", "who").edge("who", "found", "a").edge("who", "not_found", "b")
		h := newHarness(t, d.Document)
		asked := anyNumber{}
		h.rt.Lookups[ProvidersName] = asked
		h.callIn()
		if !strings.HasSuffix(h.ports(), tc.want) {
			t.Errorf("%s: ports %s", tc.number, h.ports())
		}
		h.clean()
	}
}

// For the hour after an emergency call they are asked for no incoming call: it may
// be the emergency service calling back (#2852). The phonebook still answers.
func TestTheLookupProvidersAreNotAskedForACallBack(t *testing.T) {
	for _, tc := range []struct{ provider, want string }{{ProvidersName, "who.not_found"}, {"phonebook", "who.found"}} {
		d := newFlow().variable("name", "string", "").node("start", TypeStart, StartConfig{}).
			node("who", TypeLookup, LookupConfig{Provider: tc.provider, Number: "caller.number", NameVariable: "name"}).
			node("a", TypeDisconnect, DisconnectConfig{}).node("b", TypeDisconnect, DisconnectConfig{}).
			edge("start", "next", "who").edge("who", "found", "a").edge("who", "not_found", "b")
		h := newHarness(t, d.Document)
		now := h.clk.Now()
		if err := h.journal.Save(t.Context(), engine.CallRecord{ID: "help", Direction: engine.DirectionEmergency, Emergency: true, DepartmentID: "1",
			TrunkID: "1", CallerIDPresented: "+493023125100", StartedAt: now.Add(-10 * time.Minute), EndedAt: now.Add(-5 * time.Minute)}); err != nil {
			t.Fatal(err)
		}
		h.restart()
		h.rt.Lookups = map[string]LookupProvider{tc.provider: anyNumber{}}
		h.callIn()
		if !strings.HasSuffix(h.ports(), tc.want) {
			t.Errorf("%s: ports %s", tc.provider, h.ports())
		}
		h.clean()
	}
}

// anyNumber knows every number it is asked for.
type anyNumber struct{}

func (anyNumber) Lookup(_ context.Context, _ int64, number string) (LookupResult, bool, error) {
	return LookupResult{Name: "Known"}, true, nil
}
