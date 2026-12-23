package console

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
)

// Admin home counts the messages call flows lost in the last 7 days and
// leads to them in the event log (#2828).
func TestAdminHomeCountsLostMessages(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		item := func() map[string]any {
			return homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["call_flow_messages_lost"]
		}
		lost := func(code string, ago time.Duration) {
			if err := eventlog.Write(t.Context(), db, code, map[string]string{"flow": "After hours", "call_id": "c1"}, s.clock.Now().Add(-ago)); err != nil {
				t.Fatal(err)
			}
		}
		lost(eventlog.CodeMessageLost, 8*24*time.Hour)
		if got := item(); got != nil {
			t.Fatalf("an old one: %v", got)
		}
		lost(eventlog.CodeMessageLost, 6*24*time.Hour)
		lost(eventlog.CodeMessageNoNotice, time.Hour)
		got := item()
		if got == nil || got["count"] != 2.0 {
			t.Fatalf("home says %v", got)
		}
		log := owner.do("GET", "/api/event-log?search=recording.message", nil).want(t, 200, "the item's link").data()
		if log["total"] != 3.0 {
			t.Errorf("the link shows %v", log["total"])
		}
	})
}
