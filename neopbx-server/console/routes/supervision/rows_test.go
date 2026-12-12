package supervision

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A person's row on the live board and the switchboard shows their calls,
// but no fax: a sent fax is a call of the sender's extension and a
// received one went to a box, and no phone of the person is in it (#1523).
// The people list marks a call to a help line as the switchboard does.
func TestPeopleRowsLeaveFaxCallsOut(t *testing.T) {
	ben := engine.Party{ExtensionID: "5", Extension: "200", Name: "Ben"}
	outside := engine.Party{Number: "+493023125950"}
	voice := engine.CallSnapshot{ID: "1", State: engine.CallRouting, Direction: engine.DirectionOutbound, From: ben, To: outside}
	if rows := rowsOf(voice); len(rows) != 1 || rows[0].ext != "5" || rows[0].call.State != string(engine.CallRouting) {
		t.Fatalf("a voice call of Ben: %+v", rows)
	}
	help := voice
	help.HelpLine = true
	if rows := rowsOf(help); len(rows) != 1 || !rows[0].call.HelpLine {
		t.Errorf("a call to a help line is not marked: %+v", rows)
	}

	sent := voice
	sent.Fax = &engine.FaxCall{BoxID: "3", Direction: engine.FaxOut}
	for _, state := range []engine.CallState{engine.CallRouting, engine.CallRinging, engine.CallTalking} {
		sent.State = state
		sent.Parties = []engine.Party{ben, outside}
		if rows := rowsOf(sent); len(rows) != 0 {
			t.Errorf("a fax Ben sends, %s, puts rows on: %+v", state, rows)
		}
	}
	received := engine.CallSnapshot{ID: "2", State: engine.CallTalking, Direction: engine.DirectionInbound, From: outside, To: ben,
		Fax: &engine.FaxCall{BoxID: "4", Direction: engine.FaxIn}}
	if rows := rowsOf(received); len(rows) != 0 {
		t.Errorf("a fax that came in on Ben's number puts rows on: %+v", rows)
	}
}
