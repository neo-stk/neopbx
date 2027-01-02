package live

import (
	"strconv"

	"github.com/neo-stk/neopbx/neopbx-server/console/httpx"
	"github.com/neo-stk/neopbx/neopbx-server/events"
)

// MissedCalls is the updated unseen missed-call state for one account
// after one of its devices marks missed calls seen.
type MissedCalls struct {
	Unseen int         `json:"unseen"`
	SeenAt *httpx.Time `json:"seen_at"`
}

// PublishMissedCallsSeen notifies only the signed-in account's open
// sockets that missed calls were marked seen.
func PublishMissedCallsSeen(bus *events.Bus, accountID int64, mc MissedCalls) {
	if accountID <= 0 {
		return
	}
	publish(bus, &Message{
		Type:        TypeCallsMissedSeen,
		MissedCalls: &mc,
		Audience:    Audience{Accounts: []int64{accountID}},
	})
}

func missedCallsKey(m *Message) string {
	if len(m.Audience.Accounts) == 1 {
		return TypeCallsMissedSeen + ":" + strconv.FormatInt(m.Audience.Accounts[0], 10)
	}
	return TypeCallsMissedSeen
}
