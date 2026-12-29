package livepush

import (
	"slices"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// A phone app without push stays connected to ring, and each message wakes a
// sleeping phone (ws.Conn.Rest). While it rests it gets only what reaches the
// person at once. The rest is left out, and once the app no longer rests one
// frame says so: it then loads its lists again (#3425).

// reachesAtRest reports whether a message matters to the person of a resting app
// before they open it: their own calls, their messages, voicemail and faxes, the
// missed calls they saw elsewhere, and the emergency numbers.
func reachesAtRest(m *live.Message, g *access.Grants, extension string) bool {
	own := g != nil && slices.Contains(m.Audience.Accounts, g.AccountID)
	switch m.Type {
	case live.TypeChatMessage, live.TypeChatConversation, live.TypeCallsMissedSeen, live.TypeEmergencyChanged:
		return true
	case live.TypeChatRead:
		// Read on another device: its notification goes. Others' only show in an open chat
		return g != nil && m.Chat != nil && m.Chat.AccountID == strconv.FormatInt(g.AccountID, 10)
	case live.TypeVoicemailMessageCreated, live.TypeVoicemailMessageUpdated, live.TypeVoicemailMessageDeleted, live.TypeVoicemailBoxUpdated:
		// An account's own box names the account, a shared one the extensions that read it
		return own || extension != "" && slices.Contains(m.Audience.Extensions, extension)
	case live.TypeFax:
		// How far a running one got comes up to once a second: a sent one's shows in a
		// notification, a received one's nowhere
		return m.Fax != nil && (own || g != nil && m.Fax.SentBy != 0 && m.Fax.SentBy == g.AccountID) && (m.Fax.Event != "progress" || m.Fax.Direction == "out")
	case live.TypeCallFax:
		return false
	}
	return own && (m.Call != nil || m.Move != nil)
}

// heldFrame tells the app that messages were left out while it rested, together
// with those that wait: a chat message among them still shows its notification.
func heldFrame(order []string, pending map[string]*live.Message) any {
	type held struct {
		Type string `json:"type"`
		Held bool   `json:"held"`
	}
	said := held{TypeResync, true}
	if len(order) == 0 {
		return said
	}
	list := []any{said}
	for _, k := range order {
		list = append(list, pending[k])
	}
	return map[string]any{"type": TypeBatch, "events": list}
}
