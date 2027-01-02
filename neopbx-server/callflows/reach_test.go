package callflows

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
)

// asks is a flow that takes digits into the variable n and goes on at next.
func asks(next string) *flow {
	return newFlow().variable("n", "string", "").node("start", TypeStart, StartConfig{}).
		node("ask", TypeInput, InputConfig{Variable: "n", MaxDigits: 20, TimeoutSeconds: 5, DigitTimeoutSeconds: 1}).
		node("none", TypeDisconnect, bye()).
		edge("start", "next", "ask").edge("ask", "valid", next).edge("ask", "invalid", "none").edge("ask", "timeout", "none")
}

func goTo(number, reach string) TransferConfig {
	return TransferConfig{Target: "number", Number: number, Reach: reach}
}

// linesOut lets the test's calls out over its line.
func (h *harness) linesOut() {
	h.routing.Outbound = []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}}
}

// enters calls flow 1 from outside and enters digits.
func (h *harness) enters(digits string) {
	h.t.Helper()
	h.callIn()
	h.trunk.SendDTMF(digits)
	h.advance(2 * time.Second)
}

func TestATransferToANumberFromTheCallerReachesInternalNumbers(t *testing.T) {
	// Each flow transfers to a number made from the digits
	flows := map[string][]Document{
		"entered": {asks("go").node("go", TypeTransfer, goTo("{{n}}", "")).Document},
		"chosen":  {asks("go").node("go", TypeTransfer, goTo("{{n}}", ReachInternal)).Document},
		"set": {asks("set").variable("m", "string", "").variable("k", "string", "").
			node("set", TypeSet, SetConfig{Assignments: []Assignment{{Variable: "k", Value: "n"}, {Variable: "m", Value: "trim(k)"}}}).
			node("go", TypeTransfer, goTo("{{m}}", "")).edge("set", "next", "go").Document},
		"past a request": {asks("http").variable("m", "string", "").
			node("http", TypeHTTP, HTTPConfig{Method: "GET", URL: "https://crm.example/{{n}}", BodyVar: "m"}).
			node("go", TypeTransfer, goTo("{{n}}", "")).edge("http", "ok", "go").edge("http", "error", "none").Document},
		"set after a request": {asks("http").variable("m", "string", "").
			node("http", TypeHTTP, HTTPConfig{Method: "GET", URL: "https://crm.example/{{n}}", BodyVar: "m"}).
			node("set", TypeSet, SetConfig{Assignments: []Assignment{{Variable: "m", Value: "n"}}}).
			node("go", TypeTransfer, goTo("{{m}}", "")).
			edge("http", "ok", "set").edge("http", "error", "none").edge("set", "next", "go").Document},
		"handed over": {asks("sub").node("sub", TypeSubFlow, SubFlowConfig{FlowID: "2", Inputs: []string{"n"}}).
			edge("sub", "done", "none").edge("sub", "error", "none").Document,
			newFlow().variable("n", "string", "").node("start", TypeStart, StartConfig{}).
				node("go", TypeTransfer, goTo("{{n}}", "")).edge("start", "next", "go").Document},
		"given back": {newFlow().variable("n", "string", "").node("start", TypeStart, StartConfig{}).
			node("sub", TypeSubFlow, SubFlowConfig{FlowID: "2", Outputs: []string{"n"}}).node("none", TypeDisconnect, bye()).
			node("go", TypeTransfer, goTo("{{n}}", "")).
			edge("start", "next", "sub").edge("sub", "done", "go").edge("sub", "error", "none").Document,
			asks("back").node("back", TypeGoBack, GoBackConfig{}).Document},
	}
	for name, docs := range flows {
		t.Run(name, func(t *testing.T) {
			run := func(digits string, fallback bool) *harness {
				docs := slices.Clone(docs)
				if fallback {
					for i := range docs {
						docs[i].Fallback = toBob()
					}
				}
				h := newHarness(t, docs...)
				h.linesOut()
				h.requests.answers["https://crm.example/"+digits] = Response{Status: 200, Body: []byte(digits)}
				h.enters(digits)
				return h
			}
			h := run("04066969100", false)
			if len(h.externals) != 0 {
				t.Fatalf("went out to %v", h.externals)
			}
			if p := h.plays(); len(p) == 0 || !strings.Contains(p[len(p)-1], "1400") {
				t.Fatalf("the caller does not hear that it is not possible: %v", p)
			}
			if !slices.ContainsFunc(h.traces, func(ev TraceEvent) bool {
				return ev.Event == "end" && ev.Detail == "error: "+errOutsideNotAllowed.Error()
			}) {
				t.Fatalf("the trace does not say why: %+v", h.traces)
			}
			h.advance(5 * time.Second)
			h.clean()
			if h := run("04066969100", true); len(h.externals) != 0 || !h.bob.Ringing() {
				t.Fatalf("the fallback did not take the call: %v", h.externals)
			}
			if h := run("202", false); !h.bob.Ringing() {
				t.Fatal("202 does not ring")
			}
		})
	}
}

func TestATransferAllowedOutsideTakesOrdinaryNumbersFromTheCaller(t *testing.T) {
	doc := asks("go").node("go", TypeTransfer, goTo("{{n}}", ReachOutside)).Document
	doc.Fallback = toBob()
	for digits, want := range map[string]string{
		"04066969100":   "external_number:+494066969100",
		"00431012345":   "external_number:+431012345",
		"0900012345":    "", // premium
		"01800123456":   "", // shared cost
		"0700123456":    "", // personal
		"0043810123456": "", // shared cost abroad
		"04066969666":   "", // on the block list
	} {
		t.Run(digits, func(t *testing.T) {
			h := newHarness(t, doc)
			h.linesOut()
			h.routing.Blocked = []engine.Block{{Pattern: "+494066969666", Direction: "both"}}
			h.enters(digits)
			switch {
			case want != "" && !slices.Equal(h.externals, []string{want}):
				t.Fatalf("went out to %v, want %s", h.externals, want)
			case want == "" && (len(h.externals) != 0 || !h.bob.Ringing()):
				t.Fatalf("went out to %v, bob rings %v", h.externals, h.bob.Ringing())
			}
		})
	}
}

// naming is a guard whose allowed countries name Sweden for department 1.
type naming struct{ names bool }

func (naming) CountryAllowed(engine.Extension, string) bool                { return true }
func (naming) Admit(engine.Extension, string, []engine.LiveOutside) string { return "" }
func (naming) OutsideEnded(string, string, engine.LiveOutside)             {}
func (naming) MaxDuration(engine.Extension) time.Duration                  { return 0 }
func (naming) MaxInternalDuration(engine.Extension) time.Duration          { return 0 }
func (n naming) CountryNamed(u engine.Extension, e164 string) bool {
	return n.names && u.DepartmentID == "1" && strings.HasPrefix(e164, "+46")
}

// A caller's number goes to a country without a number plan here only when the
// allowed countries name it. The caller's own number is called back without that.
func TestACallersNumberGoesToACountryWithoutAPlanOnlyWhenItIsNamed(t *testing.T) {
	doc := asks("go").node("go", TypeTransfer, goTo("{{n}}", ReachOutside)).Document
	doc.Fallback = toBob()
	call := asks("call").node("call", TypeMakeCall, MakeCallConfig{ExtensionID: "alice", Number: "{{n}}", When: "now", Reach: ReachOutside}).
		edge("call", "next", "none").Document
	for _, named := range []bool{false, true} {
		run := func(d Document, digits string) *harness {
			h := newHarness(t, d)
			h.linesOut()
			h.routing.Guard = naming{named}
			h.enters(digits)
			return h
		}
		if h := run(doc, "0046701740605"); (len(h.externals) == 1) != named || h.bob.Ringing() == named {
			t.Errorf("named %v: went out to %v, the fallback rings %v", named, h.externals, h.bob.Ringing())
		}
		if h := run(call, "0046701740605"); h.alice.Ringing() != named {
			t.Errorf("named %v: make_call rings %v", named, h.alice.Ringing())
		}
		if h := run(doc, "0018765550123"); len(h.externals) != 0 {
			t.Errorf("named %v: another country went out to %v", named, h.externals)
		}
	}
	back := newFlow().node("start", TypeStart, StartConfig{}).
		node("call", TypeMakeCall, MakeCallConfig{ExtensionID: "alice", Number: "{{caller.number}}", When: "now"}).node("bye", TypeDisconnect, bye()).
		edge("start", "next", "call").edge("call", "next", "bye").Document
	h := newHarness(t, back)
	h.linesOut()
	h.trunk.CallIn("+493023125100", asterisk.Party{Number: "+46701740605"}, nil)
	h.settle()
	if !h.alice.Ringing() {
		t.Error("a caller from Sweden is not called back")
	}
}

// A rule that takes an outside-line digit off decides which number goes out.
func TestTheNumberThatGoesOutCountsForACallersTransfer(t *testing.T) {
	doc := asks("go").node("go", TypeTransfer, goTo("{{n}}", ReachOutside)).Document
	doc.Fallback = toBob()
	h := newHarness(t, doc)
	h.routing.Outbound = []engine.OutboundRule{{ID: "r1", Prefix: "0", StripDigits: 1, TrunkIDs: []string{"1"}}}
	h.enters("0" + "01800123456")
	if len(h.externals) != 0 || !h.bob.Ringing() {
		t.Fatalf("went out to %v, bob rings %v", h.externals, h.bob.Ringing())
	}
}

func TestATransferToANumberFromElsewhereGoesOutUnlessTheStepSaysInternal(t *testing.T) {
	for _, tc := range []struct {
		reach string
		out   int
	}{{"", 1}, {ReachOutside, 1}, {ReachInternal, 0}} {
		d := newFlow().variable("duty", "string", "").node("start", TypeStart, StartConfig{}).
			node("http", TypeHTTP, HTTPConfig{Method: "GET", URL: "https://crm.example/duty", Extract: []Extract{{Variable: "duty", Path: "number"}}}).
			node("go", TypeTransfer, goTo("{{duty}}", tc.reach)).node("none", TypeDisconnect, bye()).
			edge("start", "next", "http").edge("http", "ok", "go").edge("http", "error", "none").Document
		h := newHarness(t, d)
		h.requests.answers["https://crm.example/duty"] = Response{Status: 200, Body: []byte(`{"number":"+494066969100"}`)}
		h.callIn()
		if len(h.externals) != tc.out {
			t.Errorf("reach %q: went out to %v", tc.reach, h.externals)
		}
	}
	h := newHarness(t, newFlow().node("start", TypeStart, StartConfig{}).
		node("go", TypeTransfer, goTo("+4940669691{{40 + 2}}", "")).edge("start", "next", "go").Document)
	h.callIn()
	if !slices.Equal(h.externals, []string{"external_number:+494066969142"}) {
		t.Errorf("a number the admin wrote: %v", h.externals)
	}
}

// A number a service names goes out without a choice, and the check says so at
// the step.
func TestANumberAServiceNamesForTheCallerGoesOut(t *testing.T) {
	d := asks("http").variable("agent", "string", "").
		node("http", TypeHTTP, HTTPConfig{Method: "POST", URL: "https://crm.example/agent", Body: "{{caller.number}} {{n}}",
			Extract: []Extract{{Variable: "agent", Path: "mobile"}}}).
		node("go", TypeTransfer, goTo("{{agent}}", "")).edge("http", "ok", "go").edge("http", "error", "none").Document
	h := newHarness(t, d)
	h.requests.answers["https://crm.example/agent"] = Response{Status: 200, Body: []byte(`{"mobile":"+491713920000"}`)}
	h.enters("4711")
	if !slices.Equal(h.externals, []string{"external_number:+491713920000"}) {
		t.Fatalf("went out to %v", h.externals)
	}
	if _, fs := Check(d, Env{}); !hasFinding(fs, FindReachOpen, "go", "reach") {
		t.Errorf("the check does not say it: %s", show(fs))
	}
}

// Where a value came from stays known when the caller comes back after a
// call, and after a restart.
func TestTheOriginOfAValueStaysKnownInTheCall(t *testing.T) {
	d := asks("say").node("say", TypePlay, PlayConfig{Prompts: prompt("ivr.welcome")}).
		node("go", TypeTransfer, goTo("{{n}}", "")).edge("say", "next", "go").Document
	h := newHarness(t, d)
	h.callIn()
	h.trunk.SendDTMF("04066969100")
	h.advance(1500 * time.Millisecond)
	h.restart()
	h.advance(3 * time.Second)
	if len(h.externals) != 0 || !strings.HasSuffix(h.ports(), "say.next") {
		t.Fatalf("after a restart: went out to %v, ports %s", h.externals, h.ports())
	}
	// The flow is published anew while the caller talks to Bob: now a request
	// fills n, but the caller's n is still the one they entered
	d = asks("bob").node("bob", TypeTransfer, TransferConfig{Target: "destination", Destination: toBob()}).
		node("go", TypeTransfer, goTo("{{n}}", "")).edge("bob", "after_call", "go").Document
	h = newHarness(t, d)
	h.enters("04066969100")
	h.bob.Answer()
	h.settle()
	edited := newFlow().variable("n", "string", "").node("start", TypeStart, StartConfig{}).
		node("bob", TypeTransfer, TransferConfig{Target: "destination", Destination: toBob()}).
		node("go", TypeTransfer, goTo("{{n}}", "")).edge("start", "next", "bob").edge("bob", "after_call", "go").Document
	h.flows[1].Program, _ = Check(edited, Env{})
	h.bob.HangUp()
	h.advance(time.Second)
	if len(h.externals) != 0 || !slices.ContainsFunc(h.traces, func(ev TraceEvent) bool { return ev.NodeID == "go" }) {
		t.Fatalf("after a call: went out to %v, trace %+v", h.externals, h.traces)
	}
}

func TestMakeCallFollowsTheSameRuleForNumbersFromTheCaller(t *testing.T) {
	for _, tc := range []struct {
		name, number, reach, digits string
		strip                       bool
		rings                       bool
	}{
		{"the caller's own number", "{{caller.number}}", "", "1", false, true},
		{"the caller's own number, internal chosen", "{{caller.number}}", ReachInternal, "1", false, false},
		{"the caller's own number, outside chosen", "{{caller.number}}", ReachOutside, "1", false, true},
		{"an entered number of a country without a plan", "{{n}}", ReachOutside, "0046701740605", false, false},
		{"an entered number", "{{n}}", "", "04066969100", false, false},
		{"an entered extension", "{{n}}", "", "202", false, true},
		{"an entered number, outside chosen", "{{n}}", ReachOutside, "04066969100", false, true},
		{"an entered premium number", "{{n}}", ReachOutside, "0900012345", false, false},
		{"an entered premium number after an outside line", "{{n}}", ReachOutside, "90900012345", true, false},
		{"a fixed number", "04066969100", "", "1", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := asks("call").node("call", TypeMakeCall, MakeCallConfig{ExtensionID: "alice", Number: tc.number, When: "now", Reach: tc.reach}).
				edge("call", "next", "none").Document
			h := newHarness(t, d)
			h.linesOut()
			if tc.strip {
				h.routing.Outbound[0].Prefix, h.routing.Outbound[0].StripDigits = "9", 1
			}
			h.enters(tc.digits)
			if h.alice.Ringing() != tc.rings {
				t.Fatalf("alice rings %v, trace %+v", h.alice.Ringing(), h.traces)
			}
			if !strings.HasSuffix(h.ports(), "call.next") {
				t.Fatalf("ports %s", h.ports())
			}
		})
	}
	// A caller whose number is a premium one is not called back
	d := newFlow().node("start", TypeStart, StartConfig{}).
		node("call", TypeMakeCall, MakeCallConfig{ExtensionID: "alice", Number: "{{caller.number}}", When: "now"}).node("bye", TypeDisconnect, bye()).
		edge("start", "next", "call").edge("call", "next", "bye").Document
	h := newHarness(t, d)
	h.linesOut()
	h.trunk.CallIn("+493023125100", asterisk.Party{Number: "+49900012345"}, nil)
	h.settle()
	if h.alice.Ringing() {
		t.Fatal("a premium number is called back")
	}
}

// An emergency number a caller enters is the engine's to handle, whatever the
// step may reach. make_call places the emergency call from its extension.
func TestAnEmergencyNumberEnteredInAFlowIsLeftToTheEngine(t *testing.T) {
	for _, reach := range []string{"", ReachInternal, ReachOutside} {
		for digits, want := range map[string]struct {
			out  []string
			ends engine.Outcome
		}{
			"112":     {[]string{"030112"}, engine.OutcomeAnswered},
			"110":     {[]string{"030110"}, engine.OutcomeAnswered},
			"00112":   {nil, engine.OutcomeBarred},
			"0043133": {nil, engine.OutcomeBarred},
			"0112":    {nil, engine.OutcomeAnswered}, // no number: hears that it is not possible
		} {
			h := newHarness(t, asks("go").node("go", TypeTransfer, goTo("{{n}}", reach)).Document)
			h.linesOut()
			tr := h.routing.Trunks["1"]
			tr.DialFormat = "national"
			h.routing.Trunks["1"] = tr
			forwarding.Register(h.dests, forwarding.Options{Source: forwarding.NewMemorySource()})
			h.trunk.SetNumber("030112", fake.Behaviour{AnswerAfter: time.Second})
			h.trunk.SetNumber("030110", fake.Behaviour{AnswerAfter: time.Second})
			h.enters(digits)
			h.advance(5 * time.Second)
			var out []string
			for _, d := range h.trunk.Dials() {
				out = append(out, d.Number)
			}
			h.trunk.HangUp()
			h.settle()
			if rec := h.record("c1"); !slices.Equal(out, want.out) || rec.Emergency || rec.Outcome != want.ends {
				t.Errorf("transfer, reach %q, %s: dialled %v, emergency %v, %s", reach, digits, out, rec.Emergency, rec.Outcome)
			}
		}
		for _, digits := range []string{"112", "0112", "00112", "0049112"} {
			h := newHarness(t, asks("call").
				node("call", TypeMakeCall, MakeCallConfig{ExtensionID: "alice", Number: "{{n}}", When: "now", Reach: reach}).
				edge("call", "next", "none").Document)
			h.linesOut()
			h.enters(digits)
			h.alice.Answer()
			h.advance(time.Second)
			if rec := h.record("c2"); !rec.Emergency {
				t.Errorf("make_call, reach %q, %s: %+v", reach, digits, rec)
			}
		}
	}
}

func TestTheCheckNamesStepsWithoutAChoiceOfWhatTheyReach(t *testing.T) {
	from := func(name string) string {
		// Each variable gets its value from what its name says
		d := newFlow().node("start", TypeStart, StartConfig{}).
			node("menu", TypeMenu, MenuConfig{Options: []string{"1"}, Variable: "menu"}).
			node("speech", TypeSpeechInput, SpeechInputConfig{Variable: "speech"}).
			node("lookup", TypeLookup, LookupConfig{Provider: "phonebook", CompanyVariable: "lookup"}).
			node("desk", TypeLookup, LookupConfig{Provider: "phonebook", Number: "'+494066969100'", CompanyVariable: "desk"}).
			node("duty", TypeHTTP, HTTPConfig{Method: "GET", URL: "https://crm.example/duty", BodyVar: "duty"}).
			node("post", TypeHTTP, HTTPConfig{Method: "POST", URL: "https://crm.example/", Body: "{{caller.name}}", BodyVar: "post"}).
			node("set", TypeSet, SetConfig{Assignments: []Assignment{{Variable: "both", Value: "if(hour() > 12, duty, menu)"}, {Variable: "copy", Value: "duty"}}}).
			node("sub", TypeSubFlow, SubFlowConfig{FlowID: "9", Outputs: []string{"sub"}}).
			node("go", TypeTransfer, goTo("{{"+name+"}}", "")).
			node("ok", TypeTransfer, goTo("{{"+name+"}}", ReachInternal)).
			node("call", TypeMakeCall, MakeCallConfig{ExtensionID: "1", Number: "{{" + name + "}}", When: "now"})
		for _, v := range []string{"menu", "speech", "lookup", "desk", "duty", "post", "both", "copy", "sub", "fixed"} {
			d.variable(v, "string", "")
		}
		_, fs := Check(d.Document, Env{Providers: Providers})
		var out []string
		for _, f := range fs {
			if f.Code == FindReachInternal || f.Code == FindReachOpen {
				if f.Severity != SeverityWarning || f.Field != "reach" {
					t.Errorf("%+v", f)
				}
				out = append(out, f.NodeID+":"+strings.TrimPrefix(f.Code, "number_reach_"))
			}
		}
		return strings.Join(out, " ")
	}
	for name, want := range map[string]string{
		"menu": "go:internal call:internal", "speech": "go:internal call:internal", "lookup": "go:open call:open",
		"post": "go:open call:open", "both": "go:internal call:internal", "sub": "go:internal call:internal",
		"caller.name": "go:internal call:internal", "call.did": "go:internal call:internal",
		"caller.number": "go:internal", "caller.original": "go:internal",
		"desk": "go:open call:open", "duty": "go:open call:open", "copy": "go:open call:open", "fixed": "go:open call:open",
		"'+494066969100'": "", "40 + 2": "",
	} {
		if got := from(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

// The console's home names the published flows that reach internal numbers
// without anybody having chosen it, also one that gets the number from
// another flow, until a version with a choice is published.
func TestTheStoreListsFlowsWhoseNumbersFromTheCallerStayInside(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s, err := New(db, testSecret)
		if err != nil {
			t.Fatal(err)
		}
		dept, _ := access.DefaultDepartment(ctx, db)
		in := func(fn func(tx *store.Tx) error) {
			t.Helper()
			if err := db.InTx(ctx, fn); err != nil {
				t.Fatal(err)
			}
		}
		add := func(number, name string) (id int64) {
			in(func(tx *store.Tx) (err error) {
				id, err = s.Create(ctx, tx, Flow{Number: number, DepartmentID: dept, Name: name}, NewDocument(), "owner")
				return err
			})
			return id
		}
		publish := func(id int64, d Document) {
			t.Helper()
			in(func(tx *store.Tx) error { _, err := s.Publish(ctx, tx, id, d, "", "owner"); return err })
		}
		list := func(want ...string) {
			t.Helper()
			fs, err := LimitedNumbers(ctx, db, access.Scope{All: true})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range fs {
				got = append(got, f.Name)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("limited %v, want %v", got, want)
			}
		}
		ask, put := add("690", "Ask"), add("691", "Put through")
		puts := func(reach string) Document {
			return newFlow().variable("n", "string", "").node("start", TypeStart, StartConfig{}).
				node("go", TypeTransfer, goTo("{{n}}", reach)).edge("start", "next", "go").Document
		}
		publish(put, puts(""))
		list()
		handsOver := asks("sub").node("sub", TypeSubFlow, SubFlowConfig{FlowID: strconv.FormatInt(put, 10), Inputs: []string{"n"}}).
			edge("sub", "done", "none").edge("sub", "error", "none").Document
		publish(ask, handsOver)
		list("Put through")
		env, err := ScopedEnv(ctx, db, put, dept)
		if err != nil {
			t.Fatal(err)
		}
		if _, fs := Check(puts(""), env); !hasFinding(fs, FindReachInternal, "go", "reach") {
			t.Errorf("the flow's own page does not say it: %s", show(fs))
		}
		publish(ask, asks("go").node("go", TypeTransfer, goTo("{{n}}", "")).Document)
		list("Ask")
		if fs, _ := LimitedNumbers(ctx, db, access.Scope{}); len(fs) != 0 {
			t.Errorf("listed for somebody who sees no flow: %v", fs)
		}
		publish(ask, asks("go").node("go", TypeTransfer, goTo("{{n}}", ReachOutside)).Document)
		publish(put, puts(ReachInternal))
		list()
		// A stored version that cannot be read stops nothing
		publish(ask, asks("go").node("go", TypeTransfer, goTo("{{n}}", "")).Document)
		if _, err := db.Exec(ctx, `UPDATE call_flow_versions SET document = '{' WHERE flow_id = ?`, put); err != nil {
			t.Fatal(err)
		}
		list("Ask")
	})
}

// counting is a guard that says whom outside calls are asked for.
type counting struct {
	naming
	asked *[]string
}

func (g counting) Admit(u engine.Extension, _ string, _ []engine.LiveOutside) string {
	*g.asked = append(*g.asked, u.ID)
	return ""
}

// A call for no department that came in within an hour of an emergency call and
// waits in a flow past it meets no limit when it goes outside, also when the
// server started again meanwhile. One that came in later meets it.
func TestACallThatMayBeACallBackWaitsInAFlowOverARestart(t *testing.T) {
	d := newFlow().node("start", TypeStart, StartConfig{}).
		node("wait", TypeMenu, MenuConfig{Prompts: prompt("ivr.welcome"), Options: []string{"1"}, TimeoutSeconds: 60}).
		node("go", TypeTransfer, goTo("+494066969100", "")).
		edge("start", "next", "wait").edge("wait", "timeout", "wait").edge("wait", "invalid", "wait").edge("wait", "1", "go").Document
	h := newHarness(t, d)
	h.linesOut()
	var asked []string
	h.routing.Guard = counting{asked: &asked}
	h.routing.Emergency = engine.EmergencyRoute{TrunkID: "1"}
	h.routing.DepartmentEmergency = map[string]engine.EmergencyRoute{"1": {TrunkID: "1", CallerID: "+493023125199"}}
	did := h.routing.DIDs["+493023125100"]
	did.DepartmentID = ""
	h.routing.DIDs[did.Number] = did
	forwarding.Register(h.dests, forwarding.Options{Source: forwarding.NewMemorySource()})
	h.trunk.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.trunk.SetNumber("+494066969100", fake.Behaviour{AnswerAfter: time.Second})
	goes := func() (string, []string) {
		h.trunk.SendDTMF("1")
		h.advance(3 * time.Second)
		return h.record("c2").OutsideFor, asked
	}
	h.alice.Dial("112")
	h.advance(10 * time.Second)
	h.alice.HangUp()
	h.advance(55 * time.Minute)
	h.callIn()
	h.advance(10 * time.Minute)
	h.restart()
	h.advance(time.Second)
	if who, asked := goes(); who != "" || len(asked) != 0 || len(h.trunk.Dials()) != 2 {
		t.Fatalf("counts for %q, asked for %v, dials %v", who, asked, h.trunk.Dials())
	}
	h.trunk.HangUp()
	h.settle()
	h.callIn()
	h.advance(time.Second)
	h.trunk.SendDTMF("1")
	h.advance(3 * time.Second)
	if !slices.Contains(asked, engine.OutsideNobody) {
		t.Errorf("a call after the window is asked for %v", asked)
	}
}
