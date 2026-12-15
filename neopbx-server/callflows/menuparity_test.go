package callflows

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
)

// parityMenu is a voice menu with a key of each action, direct dial and
// the defaults of a new menu.
func parityMenu() ivr.Menu {
	return ivr.Menu{ID: 1, Number: "500", DepartmentID: 1, Name: "Main menu",
		Greetings: []ivr.Greeting{{Prompt: "ivr.welcome"}},
		Options: []ivr.Option{
			{Key: "1", Action: ivr.ActionDestination, Destination: toBob(), Prompt: "ivr.option_sales"},
			{Key: "2", Action: ivr.ActionRepeat},
			{Key: "3", Action: ivr.ActionEndCall},
			{Key: "9", Action: ivr.ActionBack},
		},
		DirectDial: true, TimeoutSeconds: 3, Repeats: 1, MaxInvalid: 2}
}

// outcome is what a caller lived through: the prompts in order, who rang
// and whether the call ended.
type outcome struct {
	plays string
	rang  string
	ended bool
}

func (o outcome) String() string {
	return fmt.Sprintf("heard %s, rang %q, ended %v", o.plays, o.rang, o.ended)
}

// runParity calls the menu, or the flow made from it, presses keys after
// the greeting (one group, then the next after a pause) and says what
// happened.
func runParity(t *testing.T, m ivr.Menu, asFlow bool, keys []string) outcome {
	return runAtHours(t, m, asFlow, keys, engine.HoursOpen)
}

func TestConvertedMenuInheritsTheClosedDestination(t *testing.T) {
	menu := parityMenu()
	menu.OfficeHours = calling.OfficeHours{ScheduleID: "9", ClosedDestination: &calling.Destination{Kind: calling.KindExtension, ID: "alice"}}
	for _, state := range []engine.HoursState{engine.HoursBreak, engine.HoursHoliday} {
		original := runAtHours(t, menu, false, nil, state)
		converted := runAtHours(t, menu, true, nil, state)
		if original.rang != "alice" || original != converted {
			t.Errorf("%s: menu %v, flow %v", state, original, converted)
		}
	}
	menu.BreakDestination = toBob()
	if got := runAtHours(t, menu, true, nil, engine.HoursBreak); got.rang != "bob" {
		t.Errorf("explicit break: %v", got)
	}
}

func runAtHours(t *testing.T, m ivr.Menu, asFlow bool, keys []string, state engine.HoursState) outcome {
	t.Helper()
	var h *harness
	if asFlow {
		doc, _ := FromMenu(m)
		h = newHarness(t, doc)
	} else {
		h = newHarness(t)
		h.menus[m.ID] = m
		did := h.routing.DIDs["+493023125100"]
		did.Destination = engine.Ref{Kind: ivr.Kind, ID: "1"}
		h.routing.DIDs["+493023125100"] = did
	}
	names := map[string]string{}
	for p, hz := range tones {
		names[fmt.Sprint(int(hz))] = p
	}
	rang := ""
	look := func() {
		switch {
		case rang != "":
		case h.bob.Ringing():
			rang = "bob"
		case h.alice.Ringing():
			rang = "alice"
		}
	}
	h.hours[m.ScheduleID] = state
	h.callIn()
	h.advance(3 * time.Second)
	for _, k := range keys {
		h.trunk.SendDTMF(k)
		h.advance(5 * time.Second)
		look()
	}
	// Long enough for a caller whom the flow answered to hear why the
	// call ends after nobody took it (#1484)
	for range 8 {
		h.advance(5 * time.Second)
		look()
	}
	var heard []string
	for _, p := range h.plays() {
		var parts []string
		for _, m := range strings.Split(p, "+") {
			parts = append(parts, names[m])
		}
		heard = append(heard, strings.Join(parts, "+"))
	}
	o := outcome{plays: strings.Join(heard, " "), rang: rang, ended: h.trunk.Calls() == 0}
	if h.bob.Ringing() {
		h.bob.Answer()
		h.settle()
	}
	if h.alice.Ringing() {
		h.alice.Answer()
		h.settle()
	}
	if h.trunk.Calls() > 0 {
		h.trunk.HangUp()
	}
	h.advance(5 * time.Second)
	h.clean()
	return o
}

// A flow made from a voice menu does what the menu does for every key,
// the time-out, wrong keys and the keys after a repeat (#1387). The test
// runs the menu and its flow against the same inputs and names each
// difference; every difference is one FromMenu reports as left out.
func TestAFlowMadeFromAMenuDoesWhatTheMenuDoes(t *testing.T) {
	m := parityMenu()
	_, left := FromMenu(m)
	slices.Sort(left)
	if want := []string{LeftBack, LeftDirectDial}; !slices.Equal(left, want) {
		t.Fatalf("left %v, want %v", left, want)
	}
	cases := map[string][]string{
		"the sales key":              {"1"},
		"repeat, then sales":         {"2", "1"},
		"the end key":                {"3"},
		"the back key":               {"9"},
		"a wrong key, then sales":    {"7", "1"},
		"wrong keys until the limit": {"7", "8"},
		"nothing":                    nil,
		"an extension's number":      {"202"},
		"star and hash":              {"*", "#"},
	}
	// The differences the conversion reports, by case
	reported := map[string]string{"the back key": LeftBack, "an extension's number": LeftDirectDial}
	found := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(cases)) {
		menu := runParity(t, m, false, cases[name])
		flow := runParity(t, m, true, cases[name])
		if menu != flow {
			found[name] = fmt.Sprintf("menu: %s; flow: %s", menu, flow)
		}
	}
	for name, diff := range found {
		if _, ok := reported[name]; !ok {
			t.Errorf("%s differs and FromMenu does not say so: %s", name, diff)
		}
	}
	for name, what := range reported {
		if _, ok := found[name]; !ok {
			t.Errorf("%s: FromMenu reports %q left out, but menu and flow do the same", name, what)
		} else {
			t.Logf("%s (%s): %s", name, what, found[name])
		}
	}
}
