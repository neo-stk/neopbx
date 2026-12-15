package webhooks

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
)

// #498: the fax service's events reach the webhooks of the fax's
// department that subscribed to them, and no other.
func TestFaxEventsReachTheWebhooksOfTheirDepartment(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r := newRig(t, db)
		sales := newReceiver(t)
		other := newReceiver(t)
		pages := newReceiver(t)
		var second int64
		if err := db.InTx(context.Background(), func(tx *store.Tx) error {
			var err error
			second, err = access.CreateDepartment(context.Background(), tx, access.Department{Name: "Sales"})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		r.create("Main", sales.URL, []string{TypeFaxSent, TypeFaxProgress}, 1)
		r.create("Sales", other.URL, []string{TypeFaxSent}, second)
		r.create("Pages", pages.URL, []string{TypeFaxPage}, 0)
		bus := events.NewBus()
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); r.s.Bridge(ctx, bus, BridgeOptions{AuditEvery: time.Hour}) }()
		t.Cleanup(func() { cancel(); <-done })
		time.Sleep(50 * time.Millisecond)
		inMain := func(f fax.Fax) fax.Fax { f.DepartmentID = 1; return f }
		sent := inMain(exampleFax(fax.DirectionOut, fax.StatusSent, fax.StageDone, 0))
		for _, e := range []fax.Event{
			{Type: TypeFaxProgress, Fax: inMain(exampleFax(fax.DirectionOut, fax.StatusQueued, fax.StageRetryWait, 0))},
			{Type: TypeFaxPage, Fax: inMain(exampleFax(fax.DirectionOut, fax.StatusSending, fax.StageSending, 2))},
			{Type: TypeFaxSent, Fax: sent},
		} {
			bus.Publish(events.Event{Type: fax.BusType, Payload: e})
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			r.step()
			if len(sales.requests()) == 2 && len(pages.requests()) == 1 {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if n := len(sales.requests()); n != 2 {
			t.Fatalf("the webhook of the fax's department got %d events, want 2", n)
		}
		if n := len(other.requests()); n != 0 {
			t.Fatalf("a webhook of another department got %d", n)
		}
		if n := len(pages.requests()); n != 1 {
			t.Fatalf("the page webhook got %d", n)
		}
		var p Payload
		for _, req := range sales.requests() {
			if err := json.Unmarshal(req.body, &p); err != nil {
				t.Fatal(err)
			}
			if p.Event.Type != TypeFaxSent {
				continue
			}
			var got fax.Fax
			if err := json.Unmarshal(p.Event.Data, &got); err != nil || got.Stage != fax.StageDone || got.ID != sent.ID || p.Event.DepartmentID != "1" {
				t.Fatalf("delivery %+v %+v %v", p.Event, got, err)
			}
		}
	})
}
