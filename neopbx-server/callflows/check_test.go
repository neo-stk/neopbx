package callflows

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/callflows/expr"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// flow builds documents for tests.
type flow struct{ Document }

func newFlow() *flow {
	return &flow{Document{Format: Format, Version: FormatVersion, Variables: []Variable{}, Nodes: []Node{}, Edges: []Edge{}}}
}

func (f *flow) node(id, typ string, cfg any) *flow {
	raw, err := json.Marshal(cfg)
	if err != nil {
		panic(err)
	}
	f.Nodes = append(f.Nodes, Node{ID: id, Type: typ, Config: raw})
	return f
}

func (f *flow) edge(from, port, to string) *flow {
	f.Edges = append(f.Edges, Edge{From: from, Port: port, To: to})
	return f
}

func (f *flow) variable(name, typ, def string) *flow {
	f.Variables = append(f.Variables, Variable{Name: name, Type: typ, Default: def})
	return f
}

func prompt(key string) []Item { return []Item{{Prompt: key}} }

var testEnv = Env{
	Prompt: func(key string) (map[string]string, bool) {
		switch key {
		case "ivr.welcome", "general.goodbye", "general.invalid_choice", "flow.enter_digits", "flow.not_available",
			"general.no_choice", "general.too_many_attempts":
			return map[string]string{}, true
		case "ivr.option_sales":
			return map[string]string{"key": "key"}, true
		case "flow.say_number":
			return map[string]string{"value": "number"}, true
		}
		return nil, false
	},
	Destination: func(d calling.Destination) error {
		if (d.Kind == "extension" || d.Kind == "discord_channel") && d.ID == "1" {
			return nil
		}
		return errors.New("no")
	},
	Schedule:  func(id string) bool { return id == "1" },
	Extension: func(id string) bool { return id == "1" },
	Providers: []string{"phonebook"},
	Secrets:   []string{"api_key"},
}

func findings(t *testing.T, d Document) []Finding {
	t.Helper()
	_, fs := Check(d, testEnv)
	return fs
}

func hasFinding(fs []Finding, code, node, field string) bool {
	for _, f := range fs {
		if f.Code == code && f.NodeID == node && (field == "*" || f.Field == field) {
			return true
		}
	}
	return false
}

func show(fs []Finding) string {
	var b strings.Builder
	for _, f := range fs {
		fmt.Fprintf(&b, "\n  %s %s node=%s field=%s %v", f.Severity, f.Code, f.NodeID, f.Field, f.Params)
	}
	return b.String()
}

func TestTheNewDocumentHasNoProblems(t *testing.T) {
	if fs := findings(t, NewDocument()); len(fs) != 0 {
		t.Fatalf("findings: %s", show(fs))
	}
}

func TestEveryComponentOfTheSampleChecksClean(t *testing.T) {
	d := sampleFlow()
	_, fs := Check(d, Env{Prompt: testEnv.Prompt, Destination: testEnv.Destination, Schedule: testEnv.Schedule,
		Extension: testEnv.Extension, Providers: testEnv.Providers, Secrets: testEnv.Secrets, TextToSpeech: true, SpeechToText: true})
	if len(fs) != 0 {
		t.Fatalf("findings: %s", show(fs))
	}
	types := map[string]bool{}
	for _, n := range d.Nodes {
		types[n.Type] = true
	}
	for _, c := range Components {
		if !types[c.Type] {
			t.Errorf("the sample has no %s component", c.Type)
		}
	}
}

func TestUnreachableNodesAreErrors(t *testing.T) {
	d := newFlow().node("s", TypeStart, StartConfig{}).node("bye", TypeDisconnect, DisconnectConfig{}).
		node("lost", TypeDisconnect, DisconnectConfig{}).edge("s", "next", "bye")
	fs := findings(t, d.Document)
	if !hasFinding(fs, FindUnreachable, "lost", "") || hasFinding(fs, FindUnreachable, "bye", "") {
		t.Fatalf("%s", show(fs))
	}
	if !HasErrors(fs) {
		t.Fatal("an unreachable node is no error")
	}
}

func TestMissingBranchesAreNamedByPort(t *testing.T) {
	d := newFlow().node("s", TypeStart, StartConfig{}).
		node("m", TypeMenu, MenuConfig{Prompts: prompt("ivr.welcome"), Options: []string{"1", "2"}}).
		node("bye", TypeDisconnect, DisconnectConfig{}).
		edge("s", "next", "m").edge("m", "1", "bye").edge("m", "timeout", "bye")
	fs := findings(t, d.Document)
	for _, port := range []string{"2", "invalid"} {
		found := false
		for _, f := range fs {
			if f.Code == FindPortOpen && f.NodeID == "m" && f.Params["port"] == port {
				found = true
			}
		}
		if !found {
			t.Errorf("port %s is open and not named: %s", port, show(fs))
		}
	}
}

func TestLoopsWithoutAnExitAreErrors(t *testing.T) {
	// A menu whose every key leads back into the menu or a second menu that
	// leads back: no way out but a limit.
	d := newFlow().node("s", TypeStart, StartConfig{}).
		node("a", TypeMenu, MenuConfig{Prompts: prompt("ivr.welcome"), Options: []string{"1"}}).
		node("b", TypePlay, PlayConfig{Prompts: prompt("ivr.welcome")}).
		edge("s", "next", "a").edge("a", "1", "b").edge("a", "timeout", "a").edge("a", "invalid", "b").edge("b", "next", "a")
	fs := findings(t, d.Document)
	if !hasFinding(fs, FindLoop, "a", "") {
		t.Fatalf("%s", show(fs))
	}
	// With a way out the same loop is fine.
	d.Nodes = append(d.Nodes, Node{ID: "bye", Type: TypeDisconnect, Config: json.RawMessage(`{}`)})
	d.Edges[2] = Edge{From: "a", Port: "timeout", To: "bye"}
	if fs := findings(t, d.Document); len(fs) != 0 {
		t.Fatalf("%s", show(fs))
	}
}

func TestLoopsThatNeverWaitAreErrors(t *testing.T) {
	d := newFlow().variable("n", "number", "").node("s", TypeStart, StartConfig{}).
		node("inc", TypeSet, SetConfig{Assignments: []Assignment{{Variable: "n", Value: "n + 1"}}}).
		node("if", TypeCondition, ConditionConfig{Branches: []Branch{{ID: "big", When: "n > 1000"}}}).
		node("bye", TypeDisconnect, DisconnectConfig{}).
		edge("s", "next", "inc").edge("inc", "next", "if").edge("if", "big", "bye").edge("if", "else", "inc")
	fs := findings(t, d.Document)
	if !hasFinding(fs, FindQuickLoop, "if", "") {
		t.Fatalf("%s", show(fs))
	}
	// A loop component bounds it.
	d = d.node("loop", TypeLoop, LoopConfig{Count: 3})
	d.Edges[3] = Edge{From: "if", Port: "else", To: "loop"}
	d = d.edge("loop", "repeat", "inc").edge("loop", "done", "bye")
	if fs := findings(t, d.Document); len(fs) != 0 {
		t.Fatalf("%s", show(fs))
	}
}

func TestTypeErrorsInExpressionsNameTheFieldAndPosition(t *testing.T) {
	d := newFlow().variable("tries", "number", "0").variable("name", "string", "").node("s", TypeStart, StartConfig{}).
		node("if", TypeCondition, ConditionConfig{Branches: []Branch{
			{ID: "a", When: "tries == 'three'"},
			{ID: "b", When: "nobody > 1"},
			{ID: "c", When: "tries + 1"},
			{ID: "d", When: "tries >"},
		}}).
		node("set", TypeSet, SetConfig{Assignments: []Assignment{{Variable: "tries", Value: "name"}}}).
		node("bye", TypeDisconnect, DisconnectConfig{}).
		edge("s", "next", "if").edge("if", "a", "bye").edge("if", "b", "bye").edge("if", "c", "bye").edge("if", "d", "bye").
		edge("if", "else", "set").edge("set", "next", "bye")
	fs := findings(t, d.Document)
	want := []struct{ code, field, param, value string }{
		{expr.CodeType, "branches.0.when", "position", "7"},
		{expr.CodeUnknownName, "branches.1.when", "name", "nobody"},
		{expr.CodeType, "branches.2.when", "want", "boolean"},
		{expr.CodeUnexpectedEnd, "branches.3.when", "position", "8"},
		{expr.CodeType, "assignments.0.value", "want", "number"},
	}
	for _, w := range want {
		ok := false
		for _, f := range fs {
			if f.Code == w.code && f.Field == w.field && f.Params[w.param] == w.value {
				ok = true
			}
		}
		if !ok {
			t.Errorf("no %s on %s with %s=%s: %s", w.code, w.field, w.param, w.value, show(fs))
		}
	}
}

func TestStructuralMistakes(t *testing.T) {
	d := newFlow().node("s", TypeStart, StartConfig{}).node("s2", TypeStart, StartConfig{}).
		node("Bad ID", TypeDisconnect, DisconnectConfig{}).
		node("x", "teleport", map[string]any{}).
		node("typo", TypePlay, map[string]any{"prompt": "ivr.welcome"}).
		node("bye", TypeDisconnect, DisconnectConfig{}).
		node("bye", TypeDisconnect, DisconnectConfig{}).
		edge("s", "next", "bye").edge("s", "next", "typo").edge("s", "nowhere", "bye").edge("ghost", "next", "bye").
		edge("s2", "next", "ghost").edge("bye", "next", "s")
	d.Format = "other"
	fs := findings(t, d.Document)
	for _, w := range []struct{ code, node string }{
		{FindFormat, ""}, {FindManyStarts, ""}, {FindNodeID, ""}, {FindType, "x"}, {FindConfig, "typo"},
		{FindNodeIDTaken, "bye"}, {FindEdgeTwice, "s"}, {FindEdgePort, "s"}, {FindEdgeFrom, ""}, {FindEdgeTo, "s2"},
	} {
		if !hasFinding(fs, w.code, w.node, "*") {
			t.Errorf("no %s on %q: %s", w.code, w.node, show(fs))
		}
	}
}

func TestSettingsOfComponentsAreChecked(t *testing.T) {
	d := newFlow().variable("pin", "string", "").variable("flag", "boolean", "").node("s", TypeStart, StartConfig{}).
		node("play", TypePlay, PlayConfig{Prompts: []Item{{Prompt: "no.such"}, {Prompt: "ivr.option_sales"},
			{Prompt: "flow.say_number", Vars: map[string]string{"value": "'x'"}}, {}, {Text: "Hello {{caller.name}}"}}}).
		node("menu", TypeMenu, MenuConfig{Options: []string{"1", "1", "A"}, TimeoutSeconds: 99, Variable: "flag"}).
		node("rec", TypeRecord, RecordConfig{Variable: "pin", QuietLevel: 10, HeardMS: 600000}).
		node("in", TypeInput, InputConfig{Variable: "nothing", MinDigits: 5, MaxDigits: 2, StopKey: "x"}).
		node("tr", TypeTransfer, TransferConfig{Target: "destination", Destination: &calling.Destination{Kind: "queue", ID: "9"}}).
		node("hours", TypeOfficeHours, OfficeHoursConfig{ScheduleID: "7"}).
		node("dt", TypeDateTime, DateTimeConfig{Times: []TimeRule{{From: "17:00", To: "09:00"}, {Days: []int{8}, From: "09:00", To: "10:00"}},
			Dates: []DateRange{{From: "2027-02-30", To: "2027-03-01"}}, DIDs: []string{"030123"}}).
		node("http", TypeHTTP, HTTPConfig{Method: "GET", URL: "ftp://x/{{secret.other}}", Body: "{}",
			Headers: []Header{{Name: "Host", Value: "x"}, {Name: "X-Key", Value: "{{secret.api_key}}"}}, Extract: []Extract{{Variable: "pin", Path: "a..b"}}}).
		node("look", TypeLookup, LookupConfig{Provider: "crm"}).
		node("call", TypeMakeCall, MakeCallConfig{ExtensionID: "2", Number: "{{caller.number}}", When: "later"}).
		node("log", TypeLog, LogConfig{Message: "{{secret.api_key}}"}).
		node("bye", TypeDisconnect, DisconnectConfig{})
	d.Limits.MaxSteps = 5000
	d.TimeZone = "Mars/Olympus"
	fs := findings(t, d.Document)
	for _, w := range []struct{ code, node, field string }{
		{FindPrompt, "play", "prompts.0.prompt"},
		{FindPromptVar, "play", "prompts.1.vars"},
		{expr.CodeType, "play", "prompts.2.vars.value"},
		{FindItem, "play", "prompts.3"},
		{FindNoTTS, "play", "prompts.4.text"},
		{FindKey, "menu", "options.1"},
		{FindKey, "menu", "options.2"},
		{FindRange, "menu", "timeout_seconds"},
		{FindVariableType, "menu", "variable"},
		{FindRange, "rec", "quiet_level"},
		{FindRange, "rec", "heard_ms"},
		{FindVariableUnknown, "in", "variable"},
		{FindDigits, "in", "max_digits"},
		{FindKey, "in", "stop_key"},
		{FindDestination, "tr", "destination"},
		{FindSchedule, "hours", "schedule_id"},
		{FindTime, "dt", "times.0"},
		{FindTime, "dt", "times.1.days"},
		{FindDate, "dt", "dates.0"},
		{FindNumber, "dt", "dids.0"},
		{FindConfig, "http", "url"},
		{FindSecret, "http", "url"},
		{FindMethodBody, "http", "body"},
		{FindHeader, "http", "headers.0.name"},
		{FindPath, "http", "extract.0.path"},
		{FindProvider, "look", "provider"},
		{FindExtension, "call", "extension_id"},
		{FindChoice, "call", "when"},
		{expr.CodeSecret, "log", "message"},
		{FindLimits, "", "limits.max_steps"},
		{FindTimeZone, "", "time_zone"},
	} {
		if !hasFinding(fs, w.code, w.node, w.field) {
			t.Errorf("no %s on %s.%s: %s", w.code, w.node, w.field, show(fs))
		}
	}
	for _, f := range fs {
		if f.Code == FindNoTTS && f.Severity != SeverityWarning {
			t.Error("a missing text to speech engine is more than a warning")
		}
	}
}

func TestVariablesAreChecked(t *testing.T) {
	d := newFlow().variable("ok", "number", "3").variable("ok", "number", "").variable("Bad", "string", "").
		variable("n", "number", "three").variable("t", "time", "").variable("and", "string", "")
	fs := findings(t, d.Document)
	for _, w := range []struct{ code, field string }{
		{FindVariableTaken, "variables.1.name"}, {FindVariable, "variables.2.name"}, {FindVariableType, "variables.3.default"},
		{FindVariableType, "variables.4.type"}, {FindVariable, "variables.5.name"},
	} {
		if !hasFinding(fs, w.code, "", w.field) {
			t.Errorf("no %s on %s: %s", w.code, w.field, show(fs))
		}
	}
	prog, _ := Check(d.Document, testEnv)
	if prog.Defaults["ok"].Number() != 3 {
		t.Errorf("default %v", prog.Defaults["ok"])
	}
}

func TestTheStartTakesNoEdgeFromInside(t *testing.T) {
	d := newFlow().node("s", TypeStart, StartConfig{}).node("p", TypePlay, PlayConfig{Prompts: prompt("ivr.welcome")}).
		edge("s", "next", "p").edge("p", "next", "s")
	if fs := findings(t, d.Document); !hasFinding(fs, FindEdgeTo, "p", "edges.1") {
		t.Fatalf("%s", show(fs))
	}
}

// The document format's JSON Schema takes the documents the check takes,
// and refuses a node of an unknown type or with a member its component
// lacks.
func TestTheJSONSchemaTakesValidDocuments(t *testing.T) {
	schemas := Schemas(func(name string) string { return "#/components/schemas/" + name })
	schemas["Destination"] = DocumentSchema()["$defs"].(map[string]any)["Destination"]
	spec := map[string]any{"openapi": "3.1.0", "info": map[string]any{"title": "t", "version": "1"},
		"components": map[string]any{"schemas": schemas},
		"paths": map[string]any{"/doc": map[string]any{"post": map[string]any{"operationId": "doc",
			"requestBody": map[string]any{"content": map[string]any{"application/json": map[string]any{
				"schema": map[string]any{"$ref": "#/components/schemas/CallFlowDocument"}}}},
			"responses": map[string]any{"200": map[string]any{"description": "ok"}}}}}}
	raw, _ := json.Marshal(spec)
	s, err := contract.LoadSpec(raw)
	if err != nil {
		t.Fatal(err)
	}
	check := func(d Document) []string {
		var body any
		dec := json.NewDecoder(bytes.NewReader(d.JSON()))
		dec.UseNumber()
		_ = dec.Decode(&body)
		return s.CheckRequestBody("POST", "/doc", body)
	}
	for _, d := range []Document{NewDocument(), sampleFlow()} {
		if p := check(d); len(p) != 0 {
			t.Fatalf("%s", strings.Join(p, "\n"))
		}
	}
	bad := sampleFlow()
	bad.Nodes[1].Config = json.RawMessage(`{"prompts":[],"loud":true}`)
	if p := check(bad); len(p) == 0 {
		t.Error("a member the component lacks passed the schema")
	}
	bad = sampleFlow()
	bad.Nodes[1].Type = "teleport"
	if p := check(bad); len(p) == 0 {
		t.Error("an unknown type passed the schema")
	}
}

func TestEveryFieldOfEveryConfigIsInTheCatalogue(t *testing.T) {
	for _, c := range Components {
		m := map[string]bool{}
		for typ, i := reflect.TypeOf(c.config()).Elem(), 0; i < typ.NumField(); i++ {
			name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
			m[name] = true
		}
		var names []string
		for _, f := range c.Fields {
			names = append(names, f.Name)
			if !m[f.Name] {
				t.Errorf("%s: the catalogue names %s, the config lacks it", c.Type, f.Name)
			}
		}
		for k := range m {
			if !slices.Contains(names, k) {
				t.Errorf("%s: the config has %s, the catalogue lacks it", c.Type, k)
			}
		}
	}
}

func TestSetLanguageNeedsALanguageCode(t *testing.T) {
	for lang, want := range map[string]string{"de": "", "en-GB": "", "": FindRequired, "German": FindLanguage, "de_DE": FindLanguage} {
		d := newFlow().node("start", TypeStart, StartConfig{}).
			node("lang", TypeSetLanguage, SetLanguageConfig{Language: lang}).node("bye", TypeDisconnect, bye()).
			edge("start", "next", "lang").edge("lang", "next", "bye").Document
		_, fs := Check(d, Env{})
		got := ""
		for _, f := range fs {
			if f.NodeID == "lang" && f.Severity == SeverityError {
				got = f.Code
			}
		}
		if got != want {
			t.Errorf("%q: finding %q, want %q", lang, got, want)
		}
	}
}

func TestQueueCheckNeedsAQueueInReach(t *testing.T) {
	doc := func(id string) Document {
		return newFlow().node("start", TypeStart, StartConfig{}).
			node("q", TypeQueueStatus, QueueStatusConfig{QueueID: id}).node("bye", TypeDisconnect, bye()).
			edge("start", "next", "q").edge("q", "available", "bye").edge("q", "busy", "bye").edge("q", "nobody", "bye").
			edge("q", "error", "bye").Document
	}
	env := Env{Queue: func(id string) bool { return id == "7" }}
	for id, want := range map[string]string{"7": "", "": FindRequired, "8": FindQueue} {
		_, fs := Check(doc(id), env)
		got := ""
		for _, f := range fs {
			if f.NodeID == "q" && f.Severity == SeverityError {
				got = f.Code
			}
		}
		if got != want {
			t.Errorf("queue %q: finding %q, want %q", id, got, want)
		}
	}
}

// The language step refuses a language the server has no sounds for: the
// call would go on in English without a word (#1020).
func TestTheLanguageStepNeedsSoundsInItsLanguage(t *testing.T) {
	env := Env{Language: func(code string) bool { return code == "en" || code == "de" || code == "de-AT" }}
	for lang, want := range map[string]string{"de": "", "de-AT": "", "fr": FindLanguageSounds, "xx-YY": FindLanguageSounds, "german": FindLanguage} {
		d := newFlow().node("start", TypeStart, StartConfig{}).node("lang", TypeSetLanguage, SetLanguageConfig{Language: lang}).
			node("bye", TypeDisconnect, bye()).edge("start", "next", "lang").edge("lang", "next", "bye").Document
		_, fs := Check(d, env)
		got := ""
		for _, f := range fs {
			if f.NodeID == "lang" && f.Severity == SeverityError {
				got = f.Code
			}
		}
		if got != want {
			t.Errorf("%s: finding %q, want %q", lang, got, want)
		}
	}
}
