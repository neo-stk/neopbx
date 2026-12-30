package conferences

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

const testSecret = "test-only-server-secret-of-some-length"

type fixture struct {
	t     *testing.T
	db    *store.DB
	calls *calling.Store
	s     *Store
	ctx   context.Context
	main  int64
}

func newFixture(t *testing.T, db *store.DB) *fixture {
	t.Helper()
	ctx := context.Background()
	calls, err := calling.New(db, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, db: db, calls: calls, s: For(calls), ctx: ctx}
	if err := f.s.UseSecret(testSecret); err != nil {
		t.Fatal(err)
	}
	if f.main, err = access.DefaultDepartment(ctx, db); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) try(fn func(tx *store.Tx) error) error {
	err := f.db.InTx(f.ctx, fn)
	f.s.Changed()
	return err
}

func (f *fixture) create(in Input) (int64, error) {
	x := NewRoom()
	x.DepartmentID = idText(f.main)
	pc, err := Apply(&x, in)
	if err != nil {
		return 0, err
	}
	var id int64
	err = f.try(func(tx *store.Tx) error {
		var err error
		id, err = f.s.Create(f.ctx, tx, x, pc)
		return err
	})
	return id, err
}

func (f *fixture) update(id int64, in Input) error {
	x, err := Get(f.ctx, f.db, id)
	if err != nil {
		return err
	}
	pc, err := Apply(&x, in)
	if err != nil {
		return err
	}
	return f.try(func(tx *store.Tx) error { return f.s.Update(f.ctx, tx, x, pc) })
}

func str(s string) *string { return &s }

func TestPINsAreKeptAsKeyedHashesAndGiveTheirRoles(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		id, err := f.create(Input{Number: str("800"), Name: str("Weekly call"), ParticipantPIN: str("4711"), ModeratorPIN: str("8264")})
		if err != nil {
			t.Fatal(err)
		}
		var part, mod string
		if err := db.QueryRow(f.ctx, `SELECT participant_pin, moderator_pin FROM conference_rooms WHERE id = ?`, id).Scan(&part, &mod); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(part, "4711") || !strings.HasPrefix(part, "h1:") || part == mod {
			t.Fatalf("stored PINs %q and %q", part, mod)
		}
		room := idText(id)
		if got := f.s.CheckPIN(room, "4711"); got != engine.ConferenceParticipant {
			t.Errorf("the participants' PIN gives %q", got)
		}
		if got := f.s.CheckPIN(room, "8264"); got != engine.ConferenceModerator {
			t.Errorf("the moderator's PIN gives %q", got)
		}
		if got := f.s.CheckPIN(room, "0000"); got != "" {
			t.Errorf("a wrong PIN gives %q", got)
		}
		if got := f.s.CheckPIN(room, ""); got != "" {
			t.Errorf("no PIN gives %q", got)
		}
		x, _ := Get(f.ctx, db, id)
		if !x.HasParticipantPIN || !x.HasModeratorPIN {
			t.Errorf("room %+v", x)
		}
		// An update without PINs keeps them; an empty PIN removes it.
		if err := f.update(id, Input{Name: str("Monday call")}); err != nil {
			t.Fatal(err)
		}
		if got := f.s.CheckPIN(room, "4711"); got != engine.ConferenceParticipant {
			t.Errorf("after a rename the PIN gives %q", got)
		}
		if err := f.update(id, Input{ParticipantPIN: str("")}); err != nil {
			t.Fatal(err)
		}
		if got := f.s.CheckPIN(room, ""); got != engine.ConferenceParticipant {
			t.Errorf("without a participants' PIN, # alone gives %q", got)
		}
		er, ok, _ := f.s.ConferenceRoom(f.ctx, room)
		if !ok || !er.AskPIN || er.Name != "Monday call" {
			t.Errorf("engine room %+v", er)
		}
	})
}

func TestARoomIsChecked(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	ext := func() string {
		var id int64
		_ = f.try(func(tx *store.Tx) error {
			var err error
			id, err = f.calls.CreateExtension(f.ctx, tx, calling.Extension{Number: "201", DepartmentID: f.main, Name: "Alice", Enabled: true})
			return err
		})
		return idText(id)
	}()
	cases := map[string]struct {
		in   Input
		want error
	}{
		"simple pin":      {Input{ParticipantPIN: str("1234")}, ErrPINSimple},
		"short pin":       {Input{ParticipantPIN: str("12")}, ErrPINInvalid},
		"letters":         {Input{ModeratorPIN: str("12ab")}, ErrPINInvalid},
		"equal pins":      {Input{ParticipantPIN: str("4711"), ModeratorPIN: str("4711")}, ErrPINsEqual},
		"size":            {Input{MaxParticipants: intp(1)}, ErrSizeInvalid},
		"announce":        {Input{Announce: str("music")}, ErrAnnounceInvalid},
		"bad time":        {Input{OpensAt: str("tomorrow")}, ErrScheduleInvalid},
		"closes first":    {Input{OpensAt: str("2026-12-08T10:00:00Z"), ClosesAt: str("2026-12-08T09:00:00Z")}, ErrScheduleInvalid},
		"moderator":       {Input{ModeratorExtensionIDs: &[]string{"999"}}, ErrModeratorInvalid},
		"moderator twice": {Input{ModeratorExtensionIDs: &[]string{ext, ext}}, ErrModeratorInvalid},
	}
	for name, c := range cases {
		c.in.Number, c.in.Name = str("801"), str("Room")
		if _, err := f.create(c.in); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	id, err := f.create(Input{Number: str("802"), Name: str("Board"), ModeratorExtensionIDs: &[]string{ext},
		OpensAt: str("2026-12-08T10:00:00Z"), ClosesAt: str("2026-12-08T11:00:00Z")})
	if err != nil {
		t.Fatal(err)
	}
	x, _ := Get(f.ctx, f.db, id)
	if len(x.ModeratorExtensionIDs) != 1 || x.ModeratorExtensionIDs[0] != ext || x.OpensAt == nil {
		t.Errorf("room %+v", x)
	}
	er, _, _ := f.s.ConferenceRoom(f.ctx, idText(id))
	if !er.Opens.Equal(time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)) || er.AskPIN || er.Moderators[0] != ext {
		t.Errorf("engine room %+v", er)
	}
}

func intp(n int) *int { return &n }

func TestARoomIsADestinationWithANumberUntilItGoes(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	id, err := f.create(Input{Number: str("800"), Name: str("Weekly call")})
	if err != nil {
		t.Fatal(err)
	}
	dir := f.s.Directory(engine.NewMemoryDirectory())
	d, err := dir.ResolveNumber(f.ctx, "800")
	if err != nil || d.Kind != engine.DestinationConferenceRoom || d.ID != idText(id) {
		t.Fatalf("800 resolves to %+v %v", d, err)
	}
	if dept, err := calling.DestinationDepartment(f.ctx, f.db, calling.Destination{Kind: calling.KindConferenceRoom, ID: idText(id)}); err != nil || dept != f.main {
		t.Fatalf("the room as a destination: %d %v", dept, err)
	}
	// The destination pickers name the room, and a search finds it by its
	// name (#485).
	dests, _, err := calling.ListDestinations(f.ctx, f.db, access.Scope{All: true}, calling.DestinationQuery{Kinds: []string{calling.KindConferenceRoom}}, 10, 0)
	if err != nil || len(dests) != 1 || dests[0].Name != "Weekly call" || dests[0].Number != "800" {
		t.Errorf("the destinations of kind conference_room: %+v %v", dests, err)
	}
	if found, _, err := calling.ListDestinations(f.ctx, f.db, access.Scope{All: true}, calling.DestinationQuery{Search: "weekly"}, 10, 0); err != nil || len(found) != 1 {
		t.Errorf("a search of the destinations for the room's name: %+v %v", found, err)
	}
	if _, err := f.create(Input{Number: str("800"), Name: str("Clash")}); !errors.Is(err, calling.ErrNumberTaken) {
		t.Errorf("a second room on 800: %v", err)
	}
	if err := f.try(func(tx *store.Tx) error { _, err := f.s.Delete(f.ctx, tx, id); return err }); err != nil {
		t.Fatal(err)
	}
	if _, err := dir.ResolveNumber(f.ctx, "800"); !errors.Is(err, engine.ErrUnknown) {
		t.Errorf("800 after the delete: %v", err)
	}
	if _, taken, _ := calling.Lookup(f.ctx, f.db, "800"); taken {
		t.Error("800 is still taken")
	}
}
