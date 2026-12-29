package livepush

import (
	"encoding/json"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// A resting phone app gets what reaches its person at once, and nothing else. Once it
// no longer rests, it hears that something was left out (#3425).
func TestARestingAppGetsOnlyWhatReachesItsPersonAtOnce(t *testing.T) {
	const me, colleague = 42, 43
	mine, everyone := live.Audience{Accounts: []int64{me}}, live.Audience{}
	sees := live.Audience{Permission: "call.view", Department: 7, Accounts: []int64{colleague}}
	own := live.Audience{Extensions: []string{"5"}}
	call := func(id string) *live.Call { c := &live.Call{}; c.ID = id; return c }
	reaches := []*live.Message{
		{Type: live.TypeCallRinging, Call: call("1"), Audience: mine},
		{Type: live.TypeCallEnded, Call: call("2"), Audience: mine},
		{Type: live.TypeCallMove, Move: &live.Move{CallID: "1"}, Audience: mine},
		{Type: live.TypeChatMessage, Chat: &live.Chat{ConversationID: "1", MessageID: "9"}, Audience: mine},
		{Type: live.TypeChatConversation, Chat: &live.Chat{ConversationID: "1"}, Audience: mine},
		{Type: live.TypeChatRead, Chat: &live.Chat{ConversationID: "1", AccountID: "42"}, Audience: mine},
		// A person's own box is addressed to the account, a shared one to its extensions
		{Type: live.TypeVoicemailMessageCreated, Voicemail: &live.Voicemail{BoxID: "1"}, Audience: mine},
		{Type: live.TypeVoicemailMessageCreated, Voicemail: &live.Voicemail{BoxID: "2"}, Audience: own},
		{Type: live.TypeFax, Fax: &live.Fax{ID: "1", Event: "received"}, Audience: mine},
		{Type: live.TypeFax, Fax: &live.Fax{ID: "3", Event: "progress", Direction: "out"}, Audience: mine},
		// Sent from a box of the department that the person doesn't read themselves
		{Type: live.TypeFax, Fax: &live.Fax{ID: "4", Event: "sent", Direction: "out", SentBy: me}, Audience: sees},
		{Type: live.TypeCallsMissedSeen, Audience: mine},
		{Type: live.TypeEmergencyChanged, Audience: everyone},
	}
	held := []*live.Message{
		{Type: live.TypeCallRinging, Call: call("3"), Audience: sees},
		{Type: live.TypeCallFax, Call: call("4"), Audience: mine},
		{Type: live.TypeFax, Fax: &live.Fax{ID: "2", Event: "progress", Direction: "in"}, Audience: mine},
		{Type: live.TypeFax, Fax: &live.Fax{ID: "5", Event: "sent", Direction: "out", SentBy: colleague}, Audience: sees},
		{Type: live.TypePresence, Extension: &live.Presence{ID: "5"}, Audience: own},
		{Type: live.TypeChatRead, Chat: &live.Chat{ConversationID: "1", AccountID: "43"}, Audience: mine},
		{Type: live.TypeChatTyping, Chat: &live.Chat{ConversationID: "1", AccountID: "43"}, Audience: mine},
		{Type: live.TypeVoicemailMessageCreated, Voicemail: &live.Voicemail{}, Audience: live.Audience{Extensions: []string{"6"}, Permission: "call.view", Department: 7}},
		{Type: live.TypeLink, Link: &live.LinkState{Connected: true}, Audience: everyone},
	}
	g := access.TestGrants(map[int64][]string{7: {"call.view"}})
	g.AccountID = me
	rests := true
	c := &client{grants: g, extension: "5", rests: func() bool { return rests }}
	for _, m := range reaches {
		c.queue(m)
		if b := c.frame(MaxBatch); b == nil {
			t.Errorf("%s of one's own did not reach the resting app", m.Type)
		}
	}
	for _, m := range held {
		c.queue(m)
		if b := c.frame(MaxBatch); b != nil {
			t.Errorf("woken for %s: %s", m.Type, b)
		}
	}

	// A chat message that comes just as the rest ends is still said
	c.queue(reaches[3])
	rests = false
	var frame struct {
		Type   string
		Events []struct {
			Type string
			Held bool
		}
	}
	if err := json.Unmarshal(c.frame(MaxBatch), &frame); err != nil {
		t.Fatal(err)
	}
	if frame.Type != TypeBatch || len(frame.Events) != 2 || frame.Events[0].Type != TypeResync || !frame.Events[0].Held ||
		frame.Events[1].Type != live.TypeChatMessage {
		t.Errorf("after the rest: %+v", frame)
	}
	if b := c.frame(MaxBatch); b != nil {
		t.Errorf("said twice: %s", b)
	}
	c.queue(held[0])
	if b := c.frame(MaxBatch); b == nil {
		t.Error("no longer at rest, it still misses others' calls")
	}
	rests = true
	c.queue(held[0])
	rests = false
	if got := string(c.frame(MaxBatch)); got != `{"type":"resync","held":true}` {
		t.Errorf("after a rest that only missed something: %s", got)
	}
}
