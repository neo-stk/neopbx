package callflows

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

func orderFlow() Document {
	f := newFlow().variable("pin", "string", "").variable("status", "number", "0").variable("customer", "string", "").
		node("start", TypeStart, StartConfig{}).
		node("menu", TypeMenu, MenuConfig{Prompts: prompt("ivr.option_sales"), Options: []string{"1", "2"}, TimeoutSeconds: 5, MaxInvalid: 2}).
		node("pin", TypeInput, InputConfig{Prompts: prompt("flow.enter_digits"), Variable: "pin", MinDigits: 4, MaxDigits: 6, StopKey: "#",
			TimeoutSeconds: 5}).
		node("ask", TypeHTTP, HTTPConfig{Method: "GET", URL: "https://crm.example/orders/{{pin}}", Status: "status",
			Headers: []Header{{Name: "X-Key", Value: "{{secret.api_key}}"}},
			Extract: []Extract{{Variable: "customer", Path: "customer"}}}).
		node("known", TypeCondition, ConditionConfig{Branches: []Branch{{ID: "yes", When: "customer != ''"}}}).
		node("mail", TypeEmail, EmailConfig{To: "orders@fernhill.example", Subject: "Order {{pin}}", Body: "{{customer}}"}).
		node("sales", TypeTransfer, TransferConfig{Target: "number", Number: "200"}).
		node("bye", TypeDisconnect, bye()).
		edge("start", "next", "menu").edge("menu", "1", "sales").edge("menu", "2", "pin").edge("menu", "timeout", "bye").
		edge("menu", "invalid", "bye").edge("pin", "valid", "ask").edge("pin", "invalid", "bye").edge("pin", "timeout", "bye").
		edge("ask", "ok", "known").edge("ask", "error", "bye").edge("known", "yes", "mail").edge("known", "else", "bye").
		edge("mail", "sent", "sales").edge("mail", "failed", "sales")
	return f.Document
}

func testRun(t *testing.T, d Document, s Script) Run {
	t.Helper()
	prog, fs := Check(d, Env{Secrets: []string{"api_key"}, Providers: []string{"phonebook"}})
	if HasErrors(fs) {
		t.Fatalf("%s", show(fs))
	}
	dbg := &Debugger{}
	run, err := dbg.Test(context.Background(), Flow{ID: 4, Number: "704", DepartmentID: 1}, prog, SecretSet{Values: map[string]string{"api_key": "k"}, Hosts: map[string]string{"api_key": "crm.example"}}, s)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func TestATestRunFollowsTheScriptedCaller(t *testing.T) {
	run := testRun(t, orderFlow(), Script{CallerNumber: "+493023125017", Inputs: []string{"2", "4711#"},
		Responses: []ScriptResponse{{NodeID: "ask", Status: 200, Body: `{"customer":"Fernhill IT"}`}}})
	if run.Result != ResultTransfer || !slices.Equal(run.Path, []string{"start", "menu", "pin", "ask", "known", "mail", "sales"}) {
		t.Fatalf("result %s, path %v, events %+v", run.Result, run.Path, run.Events)
	}
	if run.Variables["pin"].Text() != "4711" || run.Variables["status"].Text() != "200" || run.Variables["customer"].Text() != "Fernhill IT" {
		t.Errorf("variables %v", run.Variables)
	}
	if run.InputsUsed != 2 || len(run.Mails) != 1 || run.Mails[0] != "orders@fernhill.example: Order 4711" {
		t.Errorf("inputs %d, mails %v", run.InputsUsed, run.Mails)
	}
	transfer := false
	for _, ev := range run.Events {
		if strings.Contains(ev.Detail, "k") && ev.Event == "request" && strings.Contains(ev.Detail, "X-Key") {
			t.Errorf("the secret shows: %+v", ev)
		}
		transfer = transfer || ev.Event == "end" && ev.Detail == "transfer: extension number:200"
	}
	if !transfer {
		t.Errorf("the trace does not say where the call went: %+v", run.Events)
	}
}

func TestATestRunWithoutAScriptedAnswerTakesTheErrorPort(t *testing.T) {
	run := testRun(t, orderFlow(), Script{Inputs: []string{"2", "4711#"}})
	if run.Result != ResultDisconnect || !slices.Contains(run.Path, "bye") || slices.Contains(run.Path, "known") {
		t.Fatalf("result %s, path %v", run.Result, run.Path)
	}
}

func TestATestRunPressesNothingWhenTheScriptHasNoMoreKeys(t *testing.T) {
	// No key left at the PIN: the input times out, as on a real call
	run := testRun(t, orderFlow(), Script{Inputs: []string{"2"}})
	if run.Result != ResultDisconnect || !slices.Equal(run.Path, []string{"start", "menu", "pin", "bye"}) {
		t.Fatalf("result %s, path %v", run.Result, run.Path)
	}
	// An empty line, and an empty script, let the timeout happen.
	for _, in := range [][]string{{""}, nil} {
		run = testRun(t, orderFlow(), Script{Inputs: in})
		if run.Result != ResultDisconnect || !slices.Equal(run.Path, []string{"start", "menu", "bye"}) || portsOf(run) != "start.next menu.timeout" {
			t.Fatalf("%q: result %s, path %v, ports %s", in, run.Result, run.Path, portsOf(run))
		}
	}
}

func portsOf(run Run) string {
	var out []string
	for _, ev := range run.Events {
		if ev.Event == "port" {
			out = append(out, ev.NodeID+"."+ev.Port)
		}
	}
	return strings.Join(out, " ")
}

// A menu that asks again takes the next line each time (#1022): wrong
// keys line by line or on one line reach "if a wrong key comes", and
// "no key, then 1" reaches key 1.
func TestATestRunServesALineEachTimeAMenuAsks(t *testing.T) {
	d := orderFlow()
	for i := range d.Nodes {
		if d.Nodes[i].ID == "menu" {
			raw, _ := json.Marshal(MenuConfig{Prompts: prompt("ivr.option_sales"), Options: []string{"1", "2"}, TimeoutSeconds: 5,
				Repeats: 1, MaxInvalid: 3})
			d.Nodes[i].Config = raw
		}
	}
	for _, tc := range []struct {
		in    []string
		ports string
	}{
		{[]string{"9", "9", "9"}, "start.next menu.invalid"},
		{[]string{"999"}, "start.next menu.invalid"},
		{[]string{"", "1"}, "start.next menu.1"},
		{[]string{"9", "1"}, "start.next menu.1"},
	} {
		run := testRun(t, d, Script{Inputs: tc.in})
		if got := portsOf(run); got != tc.ports {
			t.Errorf("%q: ports %s, want %s", tc.in, got, tc.ports)
		}
	}
}

func TestScriptsAreChecked(t *testing.T) {
	for _, s := range []Script{
		{CallerNumber: "0301234"}, {Inputs: []string{"12a"}}, {Hours: map[string]string{"1": "maybe"}}, {StartAt: "tomorrow"},
		{MaxSeconds: 99999},
	} {
		if err := s.Check(); !errors.Is(err, ErrScriptInvalid) {
			t.Errorf("%+v: %v", s, err)
		}
	}
}

func TestATestRunUsesTheScriptedHoursAndTime(t *testing.T) {
	d := newFlow().node("start", TypeStart, StartConfig{}).node("hours", TypeOfficeHours, OfficeHoursConfig{ScheduleID: "3"}).
		node("when", TypeDateTime, DateTimeConfig{Times: []TimeRule{{Days: []int{6, 7}, From: "00:00", To: "24:00"}}}).
		node("a", TypeDisconnect, DisconnectConfig{}).node("b", TypeDisconnect, DisconnectConfig{}).
		node("c", TypeDisconnect, DisconnectConfig{}).
		edge("start", "next", "hours").edge("hours", "open", "when").edge("hours", "closed", "c").edge("hours", "break", "c").
		edge("hours", "holiday", "c").edge("when", "match", "a").edge("when", "no_match", "b")
	run := testRun(t, d.Document, Script{Hours: map[string]string{"3": "holiday"}})
	if run.Path[len(run.Path)-1] != "c" {
		t.Fatalf("path %v", run.Path)
	}
	run = testRun(t, d.Document, Script{StartAt: "2027-03-06T10:00:00Z"}) // a Saturday
	if run.Path[len(run.Path)-1] != "a" {
		t.Fatalf("path %v", run.Path)
	}
}

// A try asks the office hours themselves for a schedule the script names
// no state for, at the run's time; a state in the script wins.
func TestATestRunAsksTheOfficeHoursAtItsTime(t *testing.T) {
	d := newFlow().node("start", TypeStart, StartConfig{}).
		node("hours", TypeOfficeHours, OfficeHoursConfig{ScheduleID: "7"}).
		node("team", TypeTransfer, TransferConfig{Target: "number", Number: "200"}).
		node("closed", TypeDisconnect, bye()).
		edge("start", "next", "hours").edge("hours", "open", "team").edge("hours", "closed", "closed").
		edge("hours", "break", "closed").edge("hours", "holiday", "closed").Document
	prog, fs := Check(d, Env{})
	if HasErrors(fs) {
		t.Fatalf("%s", show(fs))
	}
	var asked time.Time
	dbg := &Debugger{Hours: func(_ context.Context, id string, at time.Time) (engine.HoursState, error) {
		asked = at
		if id == "7" && at.Hour() >= 18 {
			return engine.HoursClosed, nil
		}
		return engine.HoursOpen, nil
	}}
	run := func(s Script) Run {
		r, err := dbg.Test(context.Background(), Flow{ID: 4, Number: "704", DepartmentID: 1}, prog, SecretSet{}, s)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := run(Script{StartAt: "2026-12-09T22:00:00Z"}); r.Path[len(r.Path)-1] != "closed" {
		t.Errorf("at 22:00 the path is %v", r.Path)
	}
	if asked.Hour() != 22 {
		t.Errorf("the office hours were asked at %v", asked)
	}
	if r := run(Script{StartAt: "2026-12-09T10:00:00Z"}); r.Path[len(r.Path)-1] != "team" {
		t.Errorf("at 10:00 the path is %v", r.Path)
	}
	if r := run(Script{StartAt: "2026-12-09T22:00:00Z", Hours: map[string]string{"7": "open"}}); r.Path[len(r.Path)-1] != "team" {
		t.Errorf("the script's state did not win: %v", r.Path)
	}
}

// A try answers the lookup providers from the script, like the phonebook.
func TestATestRunAnswersTheLookupProvidersFromTheScript(t *testing.T) {
	d := newFlow().variable("name", "string", "").node("start", TypeStart, StartConfig{}).
		node("who", TypeLookup, LookupConfig{Provider: ProvidersName, Number: "caller.number", NameVariable: "name"}).
		node("known", TypeTransfer, TransferConfig{Target: "number", Number: "200"}).
		node("bye", TypeDisconnect, bye()).
		edge("start", "next", "who").edge("who", "found", "known").edge("who", "not_found", "bye").Document
	prog, fs := Check(d, Env{Providers: []string{"phonebook", ProvidersName}})
	if HasErrors(fs) {
		t.Fatalf("%s", show(fs))
	}
	run, err := (&Debugger{}).Test(context.Background(), Flow{ID: 4, Number: "704", DepartmentID: 1}, prog, SecretSet{},
		Script{Lookups: []ScriptLookup{{NodeID: "who", Found: true, Name: "Nora Vogel"}}})
	if err != nil {
		t.Fatal(err)
	}
	if run.Path[len(run.Path)-1] != "known" || run.Variables["name"].Text() != "Nora Vogel" {
		t.Fatalf("path %v, variables %v", run.Path, run.Variables)
	}
}

// A try plays the prompts as long as a call does, so call.seconds comes
// out the same (item 5 of the #941/#947 review): a four-second prompt
// passes three seconds; played as two it would not.
func TestATestRunPlaysPromptsAsLongAsACall(t *testing.T) {
	d := newFlow().node("start", TypeStart, StartConfig{}).
		node("hello", TypePlay, PlayConfig{Prompts: prompt("ivr.welcome")}).
		node("long", TypeCondition, ConditionConfig{Branches: []Branch{{ID: "yes", When: "call.seconds >= 3"}}}).
		node("sales", TypeTransfer, TransferConfig{Target: "number", Number: "200"}).node("bye", TypeDisconnect, bye()).
		edge("start", "next", "hello").edge("hello", "next", "long").edge("long", "yes", "sales").edge("long", "else", "bye").Document
	prog, fs := Check(d, Env{})
	if HasErrors(fs) {
		t.Fatal(show(fs))
	}
	speaker := ToneSpeaker{Dir: "/t", Tones: map[string]float64{"ivr.welcome": 1000, "general.goodbye": 1100}}
	for _, tc := range []struct {
		length time.Duration
		last   string
	}{{4 * time.Second, "sales"}, {0, "bye"}} {
		dbg := &Debugger{Speaker: speaker, Length: func(string) time.Duration { return tc.length }}
		run, err := dbg.Test(context.Background(), Flow{ID: 4, Number: "704", DepartmentID: 1}, prog, SecretSet{}, Script{})
		if err != nil {
			t.Fatal(err)
		}
		if run.Path[len(run.Path)-1] != tc.last {
			t.Errorf("prompts of %v: path %v", tc.length, run.Path)
		}
	}
}

// The try's caller speaks into a recording unless the script makes them
// stay silent; then the recording is no message, as on a call. Each recording takes
// its own answer (#3041), and the ones the script names none for the old one member.
func TestATestRunsCallerSpeaksUnlessToldToStaySilent(t *testing.T) {
	d := newFlow().variable("message", "string", "").node("start", TypeStart, StartConfig{}).
		node("rec", TypeRecord, RecordConfig{Prompts: prompt("flow.record_after_tone"), Variable: "message", MaxSeconds: 8,
			SilenceSeconds: 5, Beep: true, StopKey: "#"}).
		node("mail", TypeEmail, EmailConfig{To: "office@fernhill.example", Subject: "Message", Body: "{{message}}"}).
		node("name", TypeRecord, RecordConfig{Prompts: prompt("flow.record_after_tone"), Variable: "message", MaxSeconds: 8,
			SilenceSeconds: 5, Beep: true, StopKey: "#"}).
		node("bye", TypeDisconnect, bye()).node("empty", TypeDisconnect, DisconnectConfig{}).
		edge("start", "next", "name").edge("name", "recorded", "rec").edge("name", "empty", "rec").
		edge("rec", "recorded", "mail").edge("rec", "empty", "empty").
		edge("mail", "sent", "bye").edge("mail", "failed", "bye").Document
	message, none := []string{"start", "name", "rec", "mail", "bye"}, []string{"start", "name", "rec", "empty"}
	for _, tc := range []struct {
		recordings []string
		silent     bool
		path       []string
		quiet      int // recordings that hold nothing
	}{
		{nil, false, message, 0},
		{nil, true, none, 2},
		{[]string{ScriptSpeak, ScriptSilent}, false, none, 1},
		{[]string{ScriptSilent, ScriptSpeak}, true, message, 1},
		{[]string{ScriptSilent}, false, message, 1},
	} {
		run := testRun(t, d, Script{Inputs: []string{"", ""}, Recordings: tc.recordings, SilentCaller: tc.silent})
		quiet := 0
		for _, e := range run.Events {
			if e.Port == "empty" {
				quiet++
			}
		}
		if !slices.Equal(run.Path, tc.path) || quiet != tc.quiet {
			t.Errorf("%v, silent %v: path %v, %d without a word", tc.recordings, tc.silent, run.Path, quiet)
		}
	}
	if err := (&Script{Recordings: []string{"hum"}}).Check(); err == nil {
		t.Error("a script with an unknown answer at a recording was taken")
	}
}
