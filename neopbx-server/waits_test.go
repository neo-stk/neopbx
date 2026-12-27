package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/conferences"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/discordcalls"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/hotdesk"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/parking"
)

// Something was saved and the database stands still since. What the engine asks
// for a call, an emergency call too, is answered from memory (#2927).
func TestWhatTheEngineAsksNeverWaitsForTheDatabase(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	db := storetest.Migrated(t)
	const secret = "test-only-server-secret-of-some-length"
	calls, err := calling.New(db, secret)
	if err != nil {
		t.Fatal(err)
	}
	statuses := forwarding.New(db, nil)
	calls.OnChange(statuses.Changed)
	flows, err := callflows.New(db, secret)
	if err != nil {
		t.Fatal(err)
	}
	calls.OnChange(flows.Invalidate)
	discord, err := discordcalls.New(discordcalls.Options{DB: db, Secret: secret})
	if err != nil {
		t.Fatal(err)
	}
	calls.OnChange(discord.Invalidate)
	f := &callFeatures{parking: parking.For(calls), rooms: conferences.For(calls), desks: hotdesk.For(calls)}
	dept, err := access.DefaultDepartment(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	var ext, desk int64
	if err := db.InTx(ctx, func(tx *store.Tx) (err error) {
		if ext, err = calls.CreateExtension(ctx, tx, calling.Extension{Number: "201", DepartmentID: dept, Name: "Alice Example", Enabled: true}); err != nil {
			return err
		}
		desk, _, err = calls.CreateDevice(ctx, tx, calling.Device{ExtensionID: ext, Name: "Desk", Kind: calling.DeviceDeskPhone, Enabled: true})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	running := make(chan struct{}, 10)
	started := 0
	run := func(keep func(context.Context)) {
		started++
		go func() { keep(ctx); running <- struct{}{} }()
	}
	run(calls.Directory().Run)
	run(statuses.KeepCurrent)
	run(flows.KeepCurrent)
	run(f.parking.KeepCurrent)
	run(f.rooms.KeepCurrent)
	run(f.desks.KeepCurrent)
	run(discord.KeepCurrent)

	dir := discord.Directory(f.directory(calls.Directory()))
	extension, device := strconv.FormatInt(ext, 10), "dev-"+strconv.FormatInt(desk, 10)
	questions := map[string]func(context.Context) error{
		"the device":     func(ctx context.Context) error { _, err := dir.DeviceByResource(ctx, device); return err },
		"its extension":  func(ctx context.Context) error { _, err := dir.Extension(ctx, extension); return err },
		"its devices":    func(ctx context.Context) error { _, err := dir.Devices(ctx, extension); return err },
		"a number":       func(ctx context.Context) error { _, err := dir.ResolveNumber(ctx, "201"); return err },
		"the routes":     func(ctx context.Context) error { _, err := calls.Directory().Routing(ctx); return err },
		"the dial codes": func(ctx context.Context) error { _, err := statuses.FeatureCodes(ctx); return err },
		"a status":       func(ctx context.Context) error { _, err := statuses.State(ctx, extension); return err },
		"the park slots": func(ctx context.Context) error { _, err := f.parking.ParkSlots(ctx); return err },
		"a room":         func(ctx context.Context) error { _, _, err := f.rooms.ConferenceRoom(ctx, "1"); return err },
		"a published flow": func(ctx context.Context) error {
			if _, err := flows.Running(ctx, 1); !errors.Is(err, callflows.ErrNotFound) {
				return fmt.Errorf("a flow that does not exist answers %w", err)
			}
			return nil
		},
	}
	// Until its job runs, a store reads the database for whoever asks
	type asker struct{}
	var itself atomic.Bool
	unhook := db.SetQueryHook(func(ctx context.Context, _ string) {
		if ctx.Value(asker{}) != nil {
			itself.Store(true)
		}
	})
	for name, ask := range questions {
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			calls.Changed()
			itself.Store(false)
			if err := ask(context.WithValue(ctx, asker{}, true)); err == nil && !itself.Load() {
				break
			} else if time.Now().After(deadline) {
				t.Fatalf("%s before the database stands still: %v, read for the one who asks: %v", name, err, itself.Load())
			}
		}
	}
	unhook()

	release := make(chan struct{})
	restore := db.SetQueryHook(func(ctx context.Context, _ string) {
		select {
		case <-release:
		case <-ctx.Done():
		}
	})
	t.Cleanup(func() {
		close(release)
		stop()
		for range started {
			<-running
		}
		restore()
	})
	for name, ask := range questions {
		calls.Changed()
		actx, cancel := context.WithTimeout(ctx, 2*time.Second)
		began := time.Now()
		err := ask(actx)
		cancel()
		if waited := time.Since(began); err != nil || waited > time.Second {
			t.Errorf("%s: the engine waited %v for the database (%v)", name, waited, err)
		}
	}
}

// The engine begins before the jobs that keep its stores current do. Each store
// was read once by then, so its first questions wait for no database either.
func TestTheEnginesStoresAreReadBeforeItBegins(t *testing.T) {
	ctx := t.Context()
	db := storetest.Migrated(t)
	const secret = "test-only-server-secret-of-some-length"
	calls, err := calling.New(db, secret)
	if err != nil {
		t.Fatal(err)
	}
	flows, err := callflows.New(db, secret)
	if err != nil {
		t.Fatal(err)
	}
	discord, err := discordcalls.New(discordcalls.Options{DB: db, Secret: secret})
	if err != nil {
		t.Fatal(err)
	}
	feats := &callFeatures{parking: parking.For(calls), rooms: conferences.For(calls), desks: hotdesk.For(calls)}
	reads := engineReads(calls, forwarding.New(db, nil), feats, ivr.New(db), &callflows.Runtime{Flows: flows}, discord)
	for _, read := range reads {
		read(ctx)
	}
	var asked atomic.Int64
	restore := db.SetQueryHook(func(_ context.Context, query string) {
		t.Logf("asked: %s", query)
		asked.Add(1)
	})
	defer restore()
	// The directory with the Discord channels as the engine asks them, and the
	// others as they were read
	_, _ = discord.Directory(feats.directory(calls.Directory())).ResolveNumber(ctx, "201")
	for _, read := range reads[1 : len(reads)-1] {
		read(ctx)
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("the first questions of the engine read the database %d times", n)
	}
}
