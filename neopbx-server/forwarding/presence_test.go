package forwarding_test

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
)

// Presence reads the statuses people set from the statuses' store: a
// status with its message, do not disturb, and nothing for an extension
// that is available or whose temporary status ended.
func TestPresenceReadsTheStatusesPeopleSet(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		svc := presence.New(presence.Options{DB: db, Statuses: forwarding.PresenceStatuses{S: f.s}, Now: func() time.Time { return f.now }})
		status := func(id int64) string {
			t.Helper()
			entries, err := svc.Entries(f.ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				if e.ExtensionID == id {
					return e.Status + "/" + e.StatusMessage
				}
			}
			t.Fatalf("no entry for %d", id)
			return ""
		}
		if got := status(f.alice); got != "available/" {
			t.Fatalf("before any status: %s", got)
		}
		f.tx(func(tx *store.Tx) error {
			if _, err := f.s.SetStatus(f.ctx, tx, f.alice, forwarding.StatusChange{Status: forwarding.Custom1, Message: "Back at 12", Until: f.now.Add(time.Hour)}); err != nil {
				return err
			}
			_, err := f.s.SetStatus(f.ctx, tx, f.bob, forwarding.StatusChange{Status: forwarding.DND})
			return err
		})
		f.s.Changed()
		svc.StatusChanged()
		if got := status(f.alice); got != "custom_1/Back at 12" {
			t.Errorf("alice: %s", got)
		}
		if got := status(f.bob); got != "dnd/" {
			t.Errorf("bob: %s", got)
		}
		f.now = f.now.Add(time.Hour)
		if got := status(f.alice); got != "available/" {
			t.Errorf("alice after her temporary status ended: %s", got)
		}
	})
}
