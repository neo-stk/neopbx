package recording

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// takesNothing makes the database refuse everything about recordings and their
// audit entries until the returned function is called.
func (h *harness) takesNothing() (accept func()) {
	h.t.Helper()
	for _, q := range []string{
		`CREATE TRIGGER no_insert BEFORE INSERT ON recordings BEGIN SELECT RAISE(ABORT, 'no'); END`,
		`CREATE TRIGGER no_update BEFORE UPDATE ON recordings BEGIN SELECT RAISE(ABORT, 'no'); END`,
		`CREATE TRIGGER no_config BEFORE UPDATE ON server_config BEGIN SELECT RAISE(ABORT, 'no'); END`,
		`CREATE TRIGGER no_first BEFORE INSERT ON server_config BEGIN SELECT RAISE(ABORT, 'no'); END`,
	} {
		if _, err := h.db.Exec(h.t.Context(), q); err != nil {
			h.t.Fatal(err)
		}
	}
	return func() {
		h.t.Helper()
		for _, name := range []string{"no_insert", "no_update", "no_config", "no_first"} {
			if _, err := h.db.Exec(h.t.Context(), `DROP TRIGGER `+name); err != nil {
				h.t.Fatal(err)
			}
		}
	}
}

// The database takes nothing before the server stops, and everybody leaves
// before it is back. The file holds nothing of whoever had not heard the notice:
// up to the moment Asterisk kept, or when it stopped too, up to the last moment
// the database had, and nothing when there is none (#2896).
func TestNobodyWhoMissedTheNoticeIsKeptWhenNothingCouldBeSaved(t *testing.T) {
	for _, c := range []struct {
		name string
		// refused: before the recording begins, else once it runs for ten seconds
		refused bool
		// late: whoever missed the notice came in after it began
		late      bool
		forgotten bool // Asterisk stopped too
		// seconds the file may hold at most, and at least
		most, least int64
	}{
		{name: "the entry was never written, somebody was on hold", refused: true, most: 30_000, least: 25_000},
		{name: "somebody missed it at the door", late: true, most: 30_000, least: 25_000},
		{name: "the entry was never written, somebody missed it at the door", refused: true, late: true, most: 30_000, least: 25_000},
		{name: "somebody missed it at the door, and Asterisk stopped", late: true, forgotten: true, most: 10_000, least: 3_000},
		{name: "the entry was never written, and Asterisk stopped", refused: true, late: true, forgotten: true, most: 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
			accept := func() {}
			if c.refused {
				accept = w.takesNothing()
			}
			w.a.Dial("800")
			w.b.Dial("800")
			w.settle()
			if !c.late {
				w.b.Hold()
			}
			w.advance(4 * time.Second)
			w.wantRecorded(true, "after the notice")
			w.advance(10 * time.Second)
			if !c.refused {
				accept = w.takesNothing()
			}
			if c.late {
				w.c.Dial("800")
				w.settle()
				w.c.Hold()
			}
			w.advance(20 * time.Second) // recorded for thirty
			if c.late {
				w.wantIn(3)
			}
			w.down()
			w.b.Resume()
			w.c.Resume()
			w.clk.Advance(30 * time.Second)
			w.a.HangUp()
			w.b.HangUp()
			w.c.HangUp()
			w.clk.Advance(time.Second)
			accept()
			names, err := w.ast.StoredRecordings(t.Context())
			if err != nil || len(names) > 1 {
				t.Fatal(names, err)
			}
			for _, a := range w.ast.Actions() {
				if name, ok := strings.CutPrefix(a, "record "); ok && len(names) == 0 {
					names = []string{strings.Fields(name)[0]}
				}
			}
			if live, _ := w.ast.LiveRecording(t.Context(), names[0]); live {
				if err := w.ast.StopRecording(t.Context(), names[0]); err != nil {
					t.Fatal(err)
				}
			}
			if c.forgotten {
				if err := w.ast.SetGlobalVariable(t.Context(), spanPrefix+spanOf(names[0]), ""); err != nil {
					t.Fatal(err)
				}
			}
			w.back()
			// Whoever sees it ready sees why it was cut (#3054)
			w.svc.SetReady(func(ctx context.Context, id string) {
				if r, err := Get(ctx, w.db, id); err != nil || r.Cut == nil {
					t.Errorf("ready without why it was cut: %+v, %v", r, err)
				}
			})
			if !w.svc.recover(t.Context()) {
				t.Fatal("not done")
			}
			rows := w.recordings()
			if len(rows) != 1 || rows[0].State != StateReady || rows[0].DurationMS > c.most || rows[0].DurationMS < c.least {
				t.Fatalf("want one file of %d to %d ms: %+v", c.least, c.most, rows)
			}
			if rows[0].Cut == nil || rows[0].Cut.Reason != CutNoticeMissed {
				t.Errorf("the entry does not say that it was cut: %+v", rows[0].Cut)
			}
			w.wantAudited("recording.cut", `"reason":"notice_missed"`)
		})
	}
}

func (w *roomWorld) wantIn(n int) {
	w.t.Helper()
	if s, in := w.state(); in != n || !s.Recording {
		w.t.Fatalf("%d people, want %d; %+v", in, n, s)
	}
}

// A power cut stops the server and Asterisk together while everybody in the
// room heard the notice and the database took all: the file stays, but for the
// last few seconds, and one that ends before them says nothing of a cut.
func TestARoomsRecordingStaysAfterAPowerCut(t *testing.T) {
	for _, short := range []bool{false, true} {
		w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
		w.a.Dial("800")
		w.b.Dial("800")
		w.advance(24 * time.Second) // recorded for twenty
		w.wantRecorded(true, "before the power cut")
		id := w.recordings()[0].ID
		if short {
			// Asterisk wrote its last bytes to the disk long before
			if err := w.ast.StopRecording(t.Context(), NamePrefix+id+roomTrack); err != nil {
				t.Fatal(err)
			}
			w.stop()
			<-w.done
		} else {
			w.down()
			if err := w.ast.StopRecording(t.Context(), NamePrefix+id+roomTrack); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := w.db.Exec(t.Context(), `UPDATE recordings SET state = ?, ended_at = NULL, limit_ms = 0`, StateRecording); err != nil {
			t.Fatal(err)
		}
		if short {
			if err := store.PutConfig(t.Context(), w.db, roomsSeenKey, w.clk.Now().Add(time.Minute).UTC().Format(time.RFC3339Nano), w.clk.Now()); err != nil {
				t.Fatal(err)
			}
		}
		w.asteriskForgets()
		svc := w.newService()
		if !svc.recover(t.Context()) {
			t.Fatal("not done")
		}
		rows := w.recordings()
		if len(rows) != 1 || rows[0].State != StateReady || rows[0].DurationMS < 12_000 || rows[0].DurationMS > 20_000 || (rows[0].Cut == nil) != short {
			t.Errorf("short %v: %+v, cut %+v", short, rows, rows[0].Cut)
		}
	}
}

// After a power cut the next server may record a room before it looked at what
// the former one left. What that one had saved last still counts for its files.
func TestTheMomentOfAFormerServerCountsForItsRecordings(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
	w.a.Dial("800")
	w.b.Dial("800")
	w.advance(14 * time.Second) // recorded for ten
	id := w.recordings()[0].ID
	accept := w.takesNothing()
	w.advance(20 * time.Second)
	w.down()
	if err := w.ast.StopRecording(t.Context(), NamePrefix+id+roomTrack); err != nil {
		t.Fatal(err)
	}
	accept()
	w.asteriskForgets()
	svc := w.newService()
	svc.enqueue(started{ID: newID(), RoomID: "1", Direction: DirectionInternal, Reason: ReasonRule, At: w.clk.Now(), Tracks: []string{"x"}})
	svc.Sync(t.Context())
	w.clk.Advance(roomsSeenEvery + time.Second)
	svc.Sync(t.Context())
	if !svc.recover(t.Context()) {
		t.Fatal("not done")
	}
	for _, r := range w.recordings() {
		if r.ID == id && (r.State != StateReady || r.DurationMS < 3_000 || r.DurationMS > 10_000) {
			t.Errorf("%s with %d ms, want at most the ten seconds the database had", r.State, r.DurationMS)
		}
	}
}

// keepsNothing is an Asterisk that takes no word of a room's recording once
// asked not to, and the moment somebody came into a bridge.
type keepsNothing struct {
	asterisk.Port
	refuses bool
	entered func()
}

func (k *keepsNothing) SetGlobalVariable(ctx context.Context, name, value string) error {
	if k.refuses && strings.HasPrefix(name, spanPrefix) {
		return errors.New("refused")
	}
	return k.Port.SetGlobalVariable(ctx, name, value)
}

func (k *keepsNothing) AddToBridge(ctx context.Context, b asterisk.BridgeID, ch asterisk.ChannelID, o asterisk.BridgeOptions) error {
	if k.entered != nil {
		k.entered()
	}
	return k.Port.AddToBridge(ctx, b, ch, o)
}

// The moment up to which the recording is clean is kept before whoever missed
// the notice at the door is in the room. Where neither Asterisk nor the database
// takes it, the recording ends, and the room hears it.
func TestTheMomentIsKeptBeforeWhoeverMissedTheNoticeComesIn(t *testing.T) {
	for _, refuses := range []bool{false, true} {
		k := &keepsNothing{}
		w := newRoomWorldWith(t, func(c *engine.Config) { k.Port, c.Asterisk = c.Asterisk, k }, roomRule(ModeAlways, AnnounceNotice))
		w.a.Dial("800")
		w.b.Dial("800")
		w.advance(10 * time.Second)
		w.wantRecorded(true, "before carol")
		id := w.recordings()[0].ID
		w.c.Dial("800")
		w.settle()
		w.c.Hold()
		w.settle()
		accept := func() {}
		if refuses {
			accept, k.refuses = w.takesNothing(), true
		}
		var kept []int64
		k.entered = func() {
			if v, _ := k.Port.GlobalVariable(context.Background(), spanPrefix+id); v != "" {
				kept = append(kept, parseSpan(v, id).Start.LimitMS)
			}
		}
		w.advance(10 * time.Second)
		k.entered = nil
		if s, n := w.state(); n != 3 || s.Recording == refuses || refuses && w.said("recording.stopped") != 1 {
			t.Errorf("refused %v: %d people, %+v", refuses, n, s)
		}
		if !refuses && (len(kept) != 1 || kept[0] == 0) {
			t.Errorf("as carol came in Asterisk had %v", kept)
		}
		accept()
	}
	// Nor does one begin while somebody has the notice on hold
	k := &keepsNothing{refuses: true}
	w := newRoomWorldWith(t, func(c *engine.Config) { k.Port, c.Asterisk = c.Asterisk, k }, roomRule(ModeAlways, AnnounceNotice))
	w.a.Dial("800")
	w.b.Dial("800")
	w.settle()
	w.b.Hold()
	w.advance(10 * time.Second)
	if s, _ := w.state(); s.Recording || slices.ContainsFunc(w.ast.Actions(), func(a string) bool { return strings.HasPrefix(a, "record ") }) {
		t.Errorf("recorded although nothing keeps where it is clean: %+v", s)
	}
}

// The row of a room's recording that leaves somebody out says so from its start,
// and goes on saying so once there is another reason; both databases take what the
// recorder writes.
func TestTheRowOfARoomSaysWhoIsNotInIt(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx, now := t.Context(), start
		svc, err := New(Options{Store: db, MediaDir: t.TempDir(), Now: func() time.Time { return now }})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO conference_rooms (id, department_id, number, name, created_at, updated_at)
			VALUES (1, (SELECT MIN(id) FROM departments), '800', 'Weekly call', ?, ?)`, store.TimeValue(start), store.TimeValue(start)); err != nil {
			t.Fatal(err)
		}
		svc.recovered = true
		cut := func(id, when, reason string, from time.Time) {
			t.Helper()
			r, err := Get(ctx, db, id)
			if err != nil || r.Cut == nil || r.Cut.Reason != reason || !r.Cut.LeftOut || !r.Cut.From.Equal(from) {
				t.Errorf("%s: %+v %v, want %s from %v", when, r.Cut, err, reason, from)
			}
		}
		if ms, err := svc.sureUntil(ctx, start); ms != 0 || err != nil {
			t.Errorf("a database of an earlier version: %d %v", ms, err)
		}
		m := started{ID: newID(), RoomID: "1", Direction: DirectionInternal, Reason: ReasonRule, At: start, Tracks: []string{"x"}, LeftOut: true}
		svc.enqueue(m)
		svc.Sync(ctx)
		cut(m.ID, "while it runs", CutLeftOut, start)
		now = start.Add(20 * time.Second)
		svc.Sync(ctx)
		if ms, err := svc.sureUntil(ctx, start); ms != 18_000 || err != nil {
			t.Errorf("sure for %d ms, %v; want all but the last check", ms, err)
		}
		e := ended{ID: m.ID, At: now, Cut: Cut{Reason: CutLeftOut, From: start}, Tracks: []trackInfo{{Name: "x"}}}
		svc.enqueue(e)
		svc.enqueue(roomHalted{ID: m.ID, From: now})
		svc.Sync(ctx)
		cut(m.ID, "ended for good right after", CutHalted, now)
	})
}
