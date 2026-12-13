package livepush

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

func TestPersonalAudiencesRequireActingForSelf(t *testing.T) {
	for _, pair := range [][2]int64{{7, 8}, {8, 7}} {
		account, neighbour := pair[0], pair[1]
		full := access.TestGrants(map[int64][]string{account: {"trunk.view", "chat.view"}})
		full.AccountID = account
		scoped := *full
		scoped.Restrict([]string{"trunk.view"}, false)
		other := access.TestGrants(map[int64][]string{neighbour: {"chat.view"}})
		other.AccountID = neighbour
		missed := published(t, func(bus *events.Bus) {
			live.PublishMissedCallsSeen(bus, account, live.MissedCalls{})
		})
		if len(missed) != 1 || missed[0].Type != live.TypeCallsMissedSeen {
			t.Fatalf("missing missed-call event: %v", missed)
		}
		chat := &live.Message{Type: live.TypeChatMessage, Chat: &live.Chat{ConversationID: "1"}, Audience: live.Audience{Accounts: []int64{account}}}
		for _, message := range append(missed, chat) {
			if !Sees(message.Audience, full, "") || Sees(message.Audience, other, "") || Sees(message.Audience, &scoped, "") {
				t.Errorf("%s should reach only the addressed account acting for itself", message.Type)
			}
		}
	}
}
