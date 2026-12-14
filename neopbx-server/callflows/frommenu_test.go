package callflows

import (
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
)

func frontDesk() ivr.Menu {
	return ivr.Menu{ID: 3, Number: "800", Name: "Front desk", TimeoutSeconds: 4, Repeats: 1, MaxInvalid: 2,
		Greetings: []ivr.Greeting{{Language: "de", Prompt: "ivr.welcome", HasRecording: true}, {Language: "", Prompt: "ivr.welcome", HasRecording: true}},
		Options: []ivr.Option{
			{Key: "1", Action: ivr.ActionDestination, Destination: toBob(), Prompt: "ivr.option_sales"},
			{Key: "2", Action: ivr.ActionRepeat},
			{Key: "3", Action: ivr.ActionLanguage, Language: "de"},
			{Key: "9", Action: ivr.ActionEndCall},
			{Key: "*", Action: ivr.ActionBack},
		},
		DirectDial: true, LanguageRules: []ivr.LanguageRule{{CallerPattern: "+49", Language: "de"}},
		TimeoutDestination: &calling.Destination{Kind: "extension", ID: "alice"},
	}
}

// A menu's flow checks clean and says what it leaves out.
func TestAMenuBecomesAFlowThatChecksClean(t *testing.T) {
	m := frontDesk()
	m.OfficeHours = calling.OfficeHours{ScheduleID: "1", ClosedDestination: &calling.Destination{Kind: "extension", ID: "alice"}}
	doc, left := FromMenu(m)
	// With the prompt catalogue: an option says its key
	if _, fs := Check(doc, Env{Prompt: testEnv.Prompt}); HasErrors(fs) {
		t.Fatalf("the flow has problems: %s", show(fs))
	}
	if want := []string{LeftGreeting, LeftRecording, LeftDirectDial, LeftLanguageRule, LeftBack}; !slices.Equal(left, want) {
		t.Errorf("left %v, want %v", left, want)
	}
	next := map[string]string{}
	for _, e := range doc.Edges {
		next[e.From+"."+e.Port] = e.To
	}
	for from, to := range map[string]string{"start.next": "hours", "hours.open": "menu", "hours.closed": "to_closed",
		"hours.break": "to_closed", "hours.holiday": "to_closed", "menu.1": "to_key_1", "menu.2": "menu", "menu.3": "lang_3",
		"lang_3.next": "menu", "menu.9": "goodbye", "menu.*": "goodbye", "menu.timeout": "to_timeout", "menu.invalid": "end_invalid"} {
		if next[from] != to {
			t.Errorf("%s leads to %q, want %q", from, next[from], to)
		}
	}
}

// The flow does what the menu did: the greeting with the options' prompts,
// a key that repeats, a key that puts the call through, and the time-out's
// destination.
func TestAMenusFlowAnswersLikeTheMenu(t *testing.T) {
	doc, _ := FromMenu(frontDesk())
	h := newHarness(t, doc)
	h.callIn()
	if got := h.plays(); !slices.Equal(got, []string{"1000+1500"}) {
		t.Fatalf("plays %v", got)
	}
	h.advance(3 * time.Second)
	h.trunk.SendDTMF("2")
	h.settle()
	h.advance(3 * time.Second)
	h.trunk.SendDTMF("1")
	h.settle()
	if !h.bob.Ringing() {
		t.Fatalf("bob does not ring; ports %s", h.ports())
	}
	if h.ports() != "start.next menu.2 menu.1" {
		t.Errorf("ports %s", h.ports())
	}
	h.trunk.HangUp()
	h.settle()
	h.clean()
	// Nobody presses a key: the time-out's destination takes the call
	h2 := newHarness(t, doc)
	h2.callIn()
	h2.advance(30 * time.Second)
	if !h2.alice.Ringing() {
		t.Fatalf("alice does not ring; ports %s", h2.ports())
	}
	h2.trunk.HangUp()
	h2.settle()
	if seg := h2.flowSegment(h2.record("c1")); seg.Result != ResultTransfer {
		t.Errorf("segment %+v", seg)
	}
	h2.clean()
}

// Without a destination for no key or for wrong keys, the flow says what
// the menu says before it hangs up: that no choice came, or too many wrong
// ones.
func TestAMenusFlowEndsTheCallWithTheMenusWords(t *testing.T) {
	m := frontDesk()
	m.TimeoutDestination = nil
	doc, _ := FromMenu(m)
	h := newHarness(t, doc)
	h.callIn()
	h.advance(30 * time.Second)
	if got := h.plays(); len(got) == 0 || got[len(got)-1] != "1900" {
		t.Errorf("no key: plays %v", got)
	}
	h.clean()
	h = newHarness(t, doc)
	h.callIn()
	h.trunk.SendDTMF("7")
	h.settle()
	h.advance(5 * time.Second)
	h.trunk.SendDTMF("7")
	h.settle()
	h.advance(5 * time.Second)
	if got := h.plays(); len(got) == 0 || got[len(got)-1] != "2000" {
		t.Errorf("wrong keys: plays %v", got)
	}
	h.clean()
}
