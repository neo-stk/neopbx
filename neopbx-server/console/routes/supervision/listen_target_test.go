package supervision

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The board offers listening to whoever answered, among the people who talk
// in the call, and to nobody in a conference room.
func TestTheBoardListensOnlyToPeopleWhoTalkInTheCall(t *testing.T) {
	alice, bob := engine.Party{ExtensionID: "1"}, engine.Party{ExtensionID: "2"}
	for name, c := range map[string]struct {
		call engine.CallSnapshot
		own  string
		want string
	}{
		"who answered":     {engine.CallSnapshot{Parties: []engine.Party{alice, bob}, AnsweredBy: &bob}, "9", "2"},
		"not oneself":      {engine.CallSnapshot{Parties: []engine.Party{alice, bob}, AnsweredBy: &bob}, "2", "1"},
		"handed on since":  {engine.CallSnapshot{Parties: []engine.Party{alice}, AnsweredBy: &bob}, "9", "1"},
		"called to a room": {engine.CallSnapshot{AnsweredBy: &bob}, "9", ""},
	} {
		if got := listenTargetExtension(c.call, c.own); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
