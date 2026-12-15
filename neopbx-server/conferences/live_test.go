package conferences

import (
	"database/sql"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

func TestAChangeOfARoomReachesItsModeratorsSockets(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	var ext int64
	if err := f.try(func(tx *store.Tx) error {
		var err error
		ext, err = f.calls.CreateExtension(f.ctx, tx, calling.Extension{Number: "201", DepartmentID: f.main, Name: "Alice", Enabled: true})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	id, err := f.create(Input{Number: str("800"), Name: str("Weekly call"), ModeratorExtensionIDs: &[]string{idText(ext)}})
	if err != nil {
		t.Fatal(err)
	}
	room := idText(id)
	// The engine reads the room before anyone joins it.
	if _, ok, err := f.s.ConferenceRoom(f.ctx, room); !ok || err != nil {
		t.Fatalf("room %v %v", ok, err)
	}
	bus := events.NewBus()
	sub := bus.SubscribeBuffered(live.BusType, 4)
	f.s.Engine(bus, nil).OnChange(engine.ConferenceState{RoomID: room, DepartmentID: idText(f.main), Locked: true,
		Members: []engine.ConferenceMember{{CallID: "c1", Talking: true}, {CallID: "c2"}}})
	select {
	case ev := <-sub.Ch:
		m := ev.Payload.(*live.Message)
		if m.Type != live.TypeConference || m.Conference == nil || m.Conference.Participants != 2 || !m.Conference.Locked ||
			!slices.Equal(m.Conference.Talking, []string{"c1"}) {
			t.Fatalf("message %+v %+v", m, m.Conference)
		}
		if m.Audience.Permission != "conference.view" || m.Audience.Department != f.main || !slices.Equal(m.Audience.Extensions, []string{idText(ext)}) {
			t.Errorf("audience %+v", m.Audience)
		}
	default:
		t.Fatal("no live message")
	}
}

// The room's PIN lockout (all callers' wrong PINs together) goes into the
// audit log with the room's department (#483).
func TestARoomsPINLockoutIsAudited(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	id, err := f.create(Input{Number: str("800"), Name: str("Weekly call"), ParticipantPIN: str("4826")})
	if err != nil {
		t.Fatal(err)
	}
	cf := f.s.Engine(nil, nil)
	if cf.OnPINLockout == nil {
		t.Fatal("the engine is not told where to report a room's lockout")
	}
	cf.OnPINLockout(engine.ConferenceRoom{ID: idText(id), DepartmentID: idText(f.main)}, 20)
	deadline := time.Now().Add(10 * time.Second)
	for {
		var n int
		var dept sql.NullInt64
		err := f.db.QueryRow(f.ctx, `SELECT COUNT(*), MAX(department_id) FROM audit_log WHERE action = 'conference.pin_locked'
			AND target_type = 'conference_room' AND target_id = ?`, idText(id)).Scan(&n, &dept)
		if err != nil {
			t.Fatal(err)
		}
		if n == 1 {
			if dept.Int64 != f.main {
				t.Errorf("department %v, want %d", dept, f.main)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("no audit entry for the room's PIN lockout")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
