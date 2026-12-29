package voicemail

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// TestThePINLimitHoldsForCallsAtTheSameMoment: of more calls at once than
// there are tries, none opens the box with a wrong PIN and the box is
// locked. The right PIN is refused then, also by a server started anew, and
// opens the box once the lockout is over. Each lockout without the right PIN
// in between lasts twice as long as the one before; the right PIN starts
// over.
func TestThePINLimitHoldsForCallsAtTheSameMoment(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		stamp := store.TimeValue(start)
		ext, err := db.Insert(ctx, `INSERT INTO extensions (number, department_id, name, created_at, updated_at) VALUES ('200', 1, 'Clara', ?, ?)`, stamp, stamp)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := EnsureBoxes(ctx, db, "notify", start); err != nil {
			t.Fatal(err)
		}
		b, err := BoxOfExtension(ctx, db, ext)
		if err != nil {
			t.Fatal(err)
		}
		now := start
		service := func() *Service {
			s, err := New(Options{DB: db, Secret: testSecret, MediaDir: t.TempDir(), Now: func() time.Time { return now }})
			if err != nil {
				t.Fatal(err)
			}
			return s
		}
		s := service()
		hash, err := s.pins.Hash("482615")
		if err != nil {
			t.Fatal(err)
		}
		if err := setPIN(ctx, db, b.ID, hash, now); err != nil {
			t.Fatal(err)
		}
		wrong := func(calls int) (wrongs int32) {
			var n atomic.Int32
			var wg sync.WaitGroup
			for i := range calls {
				wg.Add(1)
				go func() {
					defer wg.Done()
					switch res, err := s.checkPIN(ctx, b.ID, fmt.Sprintf("1937%02d", i)); {
					case err != nil:
						t.Error(err)
					case res == pinOK:
						t.Error("a wrong PIN opened the box")
					case res == pinWrong:
						n.Add(1)
					}
				}()
			}
			wg.Wait()
			return n.Load()
		}
		check := func(want pinResult, what string) {
			t.Helper()
			if res, err := s.checkPIN(ctx, b.ID, "482615"); err != nil || res != want {
				t.Fatalf("%s: the right PIN gives %d, want %d (%v)", what, res, want, err)
			}
		}
		// A disabled account's PIN opens nothing, and does again once it is on
		person, err := db.Insert(ctx, `INSERT INTO accounts (username, status, created_at, updated_at) VALUES ('clara', 'disabled', ?, ?)`, stamp, stamp)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `UPDATE extensions SET account_id = ? WHERE id = ?`, person, ext); err != nil {
			t.Fatal(err)
		}
		check(pinWrong, "a disabled account")
		if _, err := db.Exec(ctx, `UPDATE accounts SET status = 'active' WHERE id = ?`, person); err != nil {
			t.Fatal(err)
		}
		check(pinOK, "an enabled account")

		const limit = 5 // the default
		// The tries are used up and the server stopped before it locked
		// the box: they stay used up
		if _, err := db.Exec(ctx, `UPDATE voicemail_boxes SET pin_failures = ? WHERE id = ?`, limit, b.ID); err != nil {
			t.Fatal(err)
		}
		check(pinLocked, "with no try left")
		if err := Unlock(ctx, db, b.ID, now); err != nil {
			t.Fatal(err)
		}
		if n := wrong(40); n > limit {
			t.Errorf("%d calls heard that their PIN is wrong, the limit is %d", n, limit)
		}
		check(pinLocked, "after the limit")
		s = service()
		check(pinLocked, "after a restart")
		for i, lasts := range []time.Duration{15 * time.Minute, 30 * time.Minute, time.Hour} {
			if i > 0 {
				wrong(limit)
			}
			now = now.Add(lasts - time.Second)
			check(pinLocked, fmt.Sprintf("shortly before lockout %d ends", i+1))
			now = now.Add(2 * time.Second)
		}
		check(pinOK, "after the lockouts")
		wrong(limit)
		now = now.Add(15*time.Minute + time.Second)
		check(pinOK, "after a first lockout that follows the right PIN")
	})
}

func TestALockoutLastsADayAtMost(t *testing.T) {
	for _, x := range []struct {
		first  time.Duration
		before int
		want   time.Duration
	}{
		{15 * time.Minute, 0, 15 * time.Minute}, {15 * time.Minute, 6, 16 * time.Hour}, {15 * time.Minute, 7, 24 * time.Hour},
		{15 * time.Minute, 5000, 24 * time.Hour}, {24 * time.Hour, 3, 24 * time.Hour},
	} {
		if got := lockoutAfter(x.first, x.before); got != x.want {
			t.Errorf("a lockout of %s after %d others lasts %s, want %s", x.first, x.before, got, x.want)
		}
	}
}

// TestACallerRunsOutOfTriesAcrossBoxes: wrong PINs at one box after the
// other count for the caller too, so one caller locks few boxes, and
// another caller still opens theirs.
func TestACallerRunsOutOfTriesAcrossBoxes(t *testing.T) {
	h := newHarness(t)
	_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	_, b1 := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	clara, _ := h.extension("203", "Clara Example", "c1", fake.Behaviour{})
	h.setPIN(h.box(clara), "482615")
	off := false
	for _, n := range []string{"201", "202"} {
		b, _ := h.svc.current().boxByNumber(n)
		h.patch(b, Patch{Enabled: &off})
	}
	for range 4 {
		a1.Dial("*97")
		h.sync()
		for range 3 {
			if !a1.SendDTMF("9") { // the call ended after the last try
				break
			}
			h.dtmf(a1, "99#1937#")
			h.advance(2 * time.Second)
		}
		a1.HangUp()
		h.sync()
	}
	a1.Dial("*97")
	h.sync()
	h.dtmf(a1, "203#482615#")
	if h.played("voicemail/main_menu") {
		t.Error("a caller without tries left opened a box")
	}
	b1.Dial("*97")
	h.sync()
	h.dtmf(b1, "203#482615#")
	if !h.played("voicemail/main_menu") {
		t.Errorf("another caller cannot open the box: %v", h.ast.Actions())
	}
	h.advance(callerWindow)
	if !h.svc.tries.take("extension 1", h.clk.Now()) {
		t.Error("the tries do not come back")
	}
}
