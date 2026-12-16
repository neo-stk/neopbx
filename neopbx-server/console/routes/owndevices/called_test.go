package owndevices

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A call that rings for the person says which line, queue or ring group
// was called (#931); a call to their own extension, one to a colleague
// that came on to them, one they placed and a help line say nothing.
func TestAnOwnCallNamesTheLineOrQueueItWasCalledOn(t *testing.T) {
	caller := engine.Party{Number: "+493023125111", Name: "Nora Wagner"}
	for _, tc := range []struct {
		name string
		call engine.CallSnapshot
		want string
	}{
		{"a line", engine.CallSnapshot{From: caller, To: engine.Party{Number: "+493023125200", Name: "Support line"}}, "Support line"},
		{"a queue", engine.CallSnapshot{From: caller, To: engine.Party{Number: "710", Name: "Sales"}}, "Sales"},
		{"a number without a name", engine.CallSnapshot{From: caller, To: engine.Party{Number: "+493023125200"}}, "+493023125200"},
		{"their own extension", engine.CallSnapshot{From: caller, To: engine.Party{ExtensionID: "5", Extension: "201", Name: "Uma"}}, ""},
		{"a colleague's extension", engine.CallSnapshot{From: caller, To: engine.Party{ExtensionID: "6", Extension: "202", Name: "Bob"}}, ""},
		{"a call they placed", engine.CallSnapshot{From: engine.Party{ExtensionID: "5", Extension: "201"}, To: engine.Party{Number: "710", Name: "Sales"}}, ""},
		{"a help line", engine.CallSnapshot{From: caller, HelpLine: true, To: engine.Party{Name: "Help"}}, ""},
	} {
		got := calledOf(tc.call, "5")
		text := ""
		if got != nil {
			text = got.Name
			if text == "" {
				text = got.Number
			}
		}
		if text != tc.want {
			t.Errorf("%s: called %q, want %q", tc.name, text, tc.want)
		}
	}
}
