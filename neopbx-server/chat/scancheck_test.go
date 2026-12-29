package chat

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// While the clamd of the settings does not check, the state says since when
// and why. It goes once one checks again, and with the address it is about.
func TestTheStateSaysThatTheMalwareCheckFails(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		state := func(address string) *ScanFailure {
			t.Helper()
			if err := db.SetConfig(w.ctx, keyClamd, address); err != nil {
				t.Fatal(err)
			}
			if err := w.s.CheckScanner(w.ctx); err != nil {
				t.Fatal(err)
			}
			return must(ReadScanFailure(w.ctx, db))
		}
		if f := state(""); f != nil {
			t.Errorf("without a scanner: %+v", f)
		}
		began := w.clock.now()
		first := state("127.0.0.1:1")
		if first == nil || !first.Since.Equal(began) || first.Error == "" {
			t.Fatalf("nothing answers there: %+v", first)
		}
		w.clock.add(time.Hour)
		if f := state("127.0.0.1:1"); f == nil || !f.Since.Equal(began) {
			t.Errorf("an hour later: %+v, want since %s", f, began)
		}
		// Another address counts from its own first failure
		if err := db.SetConfig(w.ctx, keyClamd, "127.0.0.1:2"); err != nil {
			t.Fatal(err)
		}
		if f := must(ReadScanFailure(w.ctx, db)); f != nil {
			t.Errorf("a new address that was not tried yet: %+v", f)
		}
		if f := state("127.0.0.1:2"); f == nil || !f.Since.Equal(began.Add(time.Hour)) {
			t.Errorf("a new address that fails: %+v", f)
		}
		if f := state(fakeClamd(t)); f != nil {
			t.Errorf("a clamd that works: %+v", f)
		}
	})
}

// An upload that could not be checked has the check tried again at once.
func TestAnUploadThatCannotBeCheckedTriesTheCheckAtOnce(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		ben := w.account("ben", w.main, "user")
		ctx, stop := context.WithCancel(w.ctx)
		done := make(chan struct{})
		go func() { defer close(done); w.s.RunScanCheck(ctx) }()
		defer func() { stop(); <-done }()
		if err := db.SetConfig(w.ctx, keyClamd, "127.0.0.1:1"); err != nil {
			t.Fatal(err)
		}
		_, err := w.s.Upload(w.ctx, w.viewer(ben), act, "notes.txt", []byte("Order 4711"))
		wantErr(t, "the upload", err, ErrScanFailed)
		eventually(t, "the state says that the check fails", func() bool { return must(ReadScanFailure(w.ctx, db)) != nil })
	})
}

// eventually waits for something a job does on its own.
func eventually(t *testing.T, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !is(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("not within 20 seconds: %s", what)
		}
	}
}
