//go:build calls

package calls_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

// A queue login key through the real Asterisk (#308): Bob's phone
// subscribes to the key's hint *64801*202, as the server's queue part
// writes it, and sees his login to queue 801. Pressing the key dials the
// hint and toggles the login; the lamp goes out and comes back on with a
// second press, and follows a login changed from the console (a reload of
// the queues).
func TestAQueueLoginKeyShowsAndTogglesTheLogin(t *testing.T) {
	t.Parallel()
	q := support(nil)
	lamp := queues.Lamp{QueueID: q.ID, ExtensionID: "bob"}
	m := queues.New(queues.Options{RetryPause: time.Second})
	load := func(ctx context.Context, q queues.Queue) {
		t.Helper()
		if err := m.Load(ctx, queues.Snapshot{Queues: []queues.Queue{q}, Lamps: []queues.Lamp{lamp}}); err != nil {
			t.Fatal(err)
		}
	}
	users := queueUsers()
	for i := range users {
		users[i].DepartmentID = "d1"
	}
	pbx := calls.Start(t, calls.Setup{Extensions: users, Presence: true,
		Configure: func(_ *calls.PBX, cfg *astconf.Config) error {
			cfg.Hints = append(cfg.Hints, astconf.Hint{Extension: queues.CodeToggle + "801*202", State: lamp.Name(), Department: "d1"})
			return nil
		},
		RunInEngine: func(cfg *engine.Config) func(*engine.Engine) {
			dests := engine.NewDestinations(20 * time.Second)
			m.Register(dests)
			cfg.Destinations = dests
			cfg.Directory = m.Directory(cfg.Directory)
			return func(eng *engine.Engine) {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				if err := m.Attach(ctx, eng); err != nil {
					t.Fatal(err)
				}
				load(ctx, q)
			}
		}})
	ctx := pbx.Context()
	b1 := pbx.Phone("b1")
	key := subscribe(t, func() (*phonefarm.Subscription, error) { return b1.SubscribeDialog(ctx, "*64801*202") })
	lit, dark := dialogIs("confirmed", "", false), dialogIs("terminated", "", false)
	key.dialog(ctx, "logged in at the start", lit)

	press := func() {
		t.Helper()
		code, err := b1.Dial(ctx, "*64801*202")
		must(t, err)
		must(t, code.WaitEnded(ctx))
	}
	press()
	key.dialog(ctx, "logged out by the key", dark)
	press()
	key.dialog(ctx, "logged in again by the key", lit)

	// The store writes what the key did, then the console logs Bob out
	// and the queues are read again
	load(ctx, q)
	q.Agents[0].LoggedIn = false
	load(ctx, q)
	key.dialog(ctx, "logged out from the console", dark)
	pbx.AssertIdle(ctx)
}
