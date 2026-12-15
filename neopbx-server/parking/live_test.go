package parking

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

func TestAParkedCallTellsTheConsolesSockets(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	bus := events.NewBus()
	sub := bus.SubscribeBuffered(live.BusType, 4)
	p := f.s.Engine(bus, nil)
	p.OnChange(engine.ParkSlot{ID: "3", DepartmentID: idText(f.sales), Number: "700"}, []engine.ParkedCall{{CallID: "c1"}, {CallID: "c2"}})
	select {
	case ev := <-sub.Ch:
		m := ev.Payload.(*live.Message)
		if m.Type != live.TypeParking || m.Parking == nil || m.Parking.Number != "700" || m.Parking.Calls != 2 {
			t.Fatalf("message %+v", m)
		}
		if m.Audience.Permission != "parking.view" || m.Audience.Department != f.sales {
			t.Errorf("audience %+v", m.Audience)
		}
	default:
		t.Fatal("no live message")
	}
}
