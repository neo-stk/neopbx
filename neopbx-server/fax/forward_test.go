package fax

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// The forwards of a person are counted in the database (decision P109):
// a second server process and a restart see the same count, forwards at
// the same moment all count, the hour starts again when it is over, and
// the counts of past hours go.
func TestForwardsAreCountedInTheDatabase(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		tina := f.account("tina", "tina@fernhill.example", f.main)
		ben := f.account("ben", "ben@fernhill.example", f.main)
		count := func(id int64, limit int, at time.Time) (bool, time.Duration) {
			t.Helper()
			ok, wait, err := countForward(f.ctx, db, id, limit, at)
			if err != nil {
				t.Fatal(err)
			}
			return ok, wait
		}

		// Two forwards within the limit of 2, the third refused with the
		// rest of the hour to wait
		if ok, _ := count(tina, 2, f.now); !ok {
			t.Fatal("first forward refused")
		}
		if ok, _ := count(tina, 2, f.now.Add(10*time.Minute)); !ok {
			t.Fatal("second forward refused")
		}
		ok, wait := count(tina, 2, f.now.Add(20*time.Minute))
		if ok || wait != 40*time.Minute {
			t.Fatalf("third forward: %v, wait %v, want refused with 40m", ok, wait)
		}
		// Another person has a count of their own
		if ok, _ := count(ben, 2, f.now.Add(20*time.Minute)); !ok {
			t.Fatal("ben's first forward refused")
		}

		// A second service on the same database, as after a restart or in
		// a second process, sees the count
		other := New(Options{DB: db, MediaDir: t.TempDir(), SpoolDir: t.TempDir(), Now: func() time.Time { return f.now }})
		if ok, _, err := countForward(f.ctx, other.o.DB, tina, 2, f.now.Add(30*time.Minute)); err != nil || ok {
			t.Fatalf("after a restart: %v %v, want refused", ok, err)
		}

		// The hour is over: the count starts again
		if ok, _ := count(tina, 2, f.now.Add(61*time.Minute)); !ok {
			t.Fatal("a forward after the hour refused")
		}

		// Forwards at the same moment all count: of 12 at once, 5 go
		var allowed atomic.Int32
		var wg sync.WaitGroup
		at := f.now.Add(3 * time.Hour)
		for range 12 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ok, _, err := countForward(f.ctx, db, ben, 5, at)
				if err != nil {
					t.Error(err)
				}
				if ok {
					allowed.Add(1)
				}
			}()
		}
		wg.Wait()
		if n := allowed.Load(); n != 5 {
			t.Errorf("%d of 12 forwards at once went, want 5", n)
		}

		// The counts of hours that are over go
		if err := forgetForwards(f.ctx, db, f.now.Add(5*time.Hour)); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := db.QueryRow(f.ctx, `SELECT COUNT(*) FROM fax_forward_counts`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Errorf("%d counts left after their hour", n)
		}
	})
}

// A forward through the service counts in the database: a second
// service on the same database, as after a restart or in a second server
// process, refuses the forward that goes over the setting
// forwards_per_hour.
func TestTheForwardCountOutlivesARestart(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana, b := f.sender()
		set := DefaultSettings()
		set.ForwardsPerHour = 1
		if err := SaveSettings(f.ctx, db, set, f.now); err != nil {
			t.Fatal(err)
		}
		if err := f.s.Reload(f.ctx); err != nil {
			t.Fatal(err)
		}
		x, err := f.submit(jana, b, "03023125950", pngUpload(t), false)
		if err != nil {
			t.Fatal(err)
		}
		in := ForwardInput{Fax: x, AccountID: jana, By: "Jana Becker", To: []string{"orders@supplies.example"}, Language: "en"}
		if _, _, err := f.s.Forward(f.ctx, in); err != nil {
			t.Fatalf("first forward: %v", err)
		}
		again := New(Options{DB: db, MediaDir: f.s.o.MediaDir, SpoolDir: f.s.o.SpoolDir, Mail: f.mail, Now: func() time.Time { return f.now.Add(time.Minute) }})
		if err := again.Reload(f.ctx); err != nil {
			t.Fatal(err)
		}
		if _, wait, err := again.Forward(f.ctx, in); !errors.Is(err, ErrForwardLimited) || wait != 59*time.Minute {
			t.Fatalf("a forward after the restart: %v, wait %v, want refused with 59m", err, wait)
		}
	})
}

// Where a fax may be forwarded follows the setting: any address, only the
// listed domains (exactly, in any case), or none.
func TestForwardingFollowsTheSetting(t *testing.T) {
	set := DefaultSettings()
	if set.Forward != ForwardAny || set.ForwardAddresses != 5 || set.ForwardsPerHour != 20 {
		t.Fatalf("defaults %+v", set)
	}
	if !set.ForwardAllowed("anna@example.com") {
		t.Error("any address refused by default")
	}
	set.Forward = ForwardDomains
	if set.Check() == nil {
		t.Error("domains without a domain were taken")
	}
	set.ForwardDomainList = ForwardDomainsOf([]string{" Fernhill.Example ", "@supplies.example", ""})
	if err := set.Check(); err != nil {
		t.Fatalf("domains %v: %v", set.ForwardDomainList, err)
	}
	for addr, want := range map[string]bool{
		"anna@fernhill.example":        true,
		"ORDERS@Supplies.Example":      true,
		"anna@mail.fernhill.example":   false,
		"anna@fernhill.example.evil":   false,
		"anna@example.com":             false,
		"fernhill.example@example.com": false,
	} {
		if got := set.ForwardAllowed(addr); got != want {
			t.Errorf("%s: %v, want %v", addr, got, want)
		}
	}
	set.Forward = ForwardOff
	if set.ForwardAllowed("anna@fernhill.example") {
		t.Error("off forwards")
	}
	for _, bad := range [][]string{{"no-dot"}, {"bad_domain.example"}, {"-x.example"}, {"a.example", "a.example"}} {
		s := DefaultSettings()
		s.ForwardDomainList = bad
		if s.Check() == nil {
			t.Errorf("domains %v were taken", bad)
		}
	}
	for _, n := range []int{0, 21} {
		s := DefaultSettings()
		s.ForwardAddresses = n
		if s.Check() == nil {
			t.Errorf("%d addresses per forward taken", n)
		}
	}
}
