package hotdesk

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Somebody logs in at a shared phone while the store is read in the
// background: their calls go out as theirs from that moment on, also while the
// login is written and while an older reading still answers.
func TestALoginByPhoneHoldsUntilAReadingHasIt(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	yes, pin := true, "8264"
	f.tx(func(tx *store.Tx) error {
		if _, err := f.s.Enable(f.ctx, tx, f.desk, "", ""); err != nil {
			return err
		}
		return f.s.SaveUser(f.ctx, tx, f.alice, &yes, &pin)
	})
	ctx, stop := context.WithCancel(f.ctx)
	done := make(chan struct{})
	go func() { f.s.KeepCurrent(ctx); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	f.calls.Changed()
	if _, err := f.s.fresh(ctx); err != nil {
		t.Fatal(err)
	}
	at := func() string {
		snap, err := f.s.load(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return snap.devices[f.deskID].loggedIn
	}
	f.s.phoneLogin(f.deskID, idText(f.alice), idText(f.main))
	for until := time.Now().Add(300 * time.Millisecond); time.Now().Before(until); {
		if got := at(); got != idText(f.alice) {
			t.Fatalf("the phone is logged in as %q right after the login", got)
		}
	}
	Wait()
	f.s.phoneLogout(f.deskID, idText(f.alice), idText(f.main), "phone")
	if got := at(); got != "" {
		t.Fatalf("logged in as %q after the logout", got)
	}
	Wait()
	if _, err := f.s.fresh(ctx); err != nil {
		t.Fatal(err)
	}
	if got := at(); got != "" || len(f.s.pending) != 0 {
		t.Errorf("logged in as %q once the logout is in the store, held %v", got, f.s.pending)
	}
}
