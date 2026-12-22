//go:build calls

package faxcalls_test

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// noLamps is a voicemail service's message lamps that light nothing.
type noLamps struct{}

func (noLamps) SetMessages(context.Context, int64, int, int) error { return nil }

// The carrier simulator's fax peer calls a number that listens for fax
// machines and sends its calls to Bob's voicemail box (#1491). Here the
// prompts have no sound pack, so the box records at once and the fax
// machine's calling tone is in the message when Asterisk hears it: the fax
// lands in the fax box, and Bob's box stays empty, with no file left in
// Asterisk's recording folder.
func TestAFaxToAListeningNumberWithVoicemailLeavesNoMessage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := storetest.Migrated(t)
	now := store.TimeValue(time.Now())
	if _, err := db.Exec(ctx, `INSERT INTO extensions (id, number, department_id, name, created_at, updated_at) VALUES (2, '202', 1, 'Bob Example', ?, ?)`, now, now); err != nil {
		t.Fatal(err)
	}
	set := voicemail.DefaultSettings()
	set.MinMessageSeconds = 0
	must(t, db.InTx(ctx, func(tx *store.Tx) error { return voicemail.SaveSettings(ctx, tx, set, time.Now()) }))
	svc, err := voicemail.New(voicemail.Options{DB: db, Secret: "a-call-test-secret-of-some-length", MediaDir: t.TempDir(),
		FetchTimeout: 20 * time.Second, Refresh: time.Second})
	must(t, err)
	must(t, svc.Refresh(ctx))
	box, err := voicemail.BoxOfExtension(ctx, db, 2)
	must(t, err)
	number := carriersim.AddressDID(12)
	results := make(chan engine.FaxResult, 1)
	pbx := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{{ID: "2", Number: "202", Name: "Bob Example", DepartmentID: "1", Devices: []calls.Device{{ID: "b1"}}}},
		Carrier:    &carriersim.Options{},
		Routing: func(p *calls.PBX) *engine.Routing {
			r := calls.SimRouting(p, nil)
			r.DIDs[number] = engine.DID{Number: number, TrunkID: calls.TrunkAddress, DepartmentID: "1",
				Destination: engine.Ref{Kind: voicemail.KindVoicemail, ID: strconv.FormatInt(box.ID, 10)},
				FaxDetect:   engine.Ref{Kind: engine.DestinationFax, ID: "box1"}, FaxDetectSeconds: 5}
			return r
		},
		Destinations: func(*calls.PBX) *engine.Destinations {
			d := engine.NewDestinations(20 * time.Second)
			svc.Register(d)
			d.Register(engine.DestinationFax, engine.ResolverFunc(func(c *engine.Call, _ engine.Ref) (engine.Application, error) {
				return engine.NewFaxReceive(engine.FaxReceiveSpec{File: "/var/spool/asterisk/fax-in-" + c.ID + ".tif",
					Settings: engine.FaxSettings{ECM: true, StationID: "+49 30 23125112", MaxDuration: 5 * time.Minute},
					Done:     func(r engine.FaxResult) { results <- r }}), nil
			}))
			return d
		},
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			cfg.Fax.Enabled = true
			return nil
		},
	})
	mk, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if out, code, err := pbx.Asterisk.Exec(mk, "mkdir", "-p", "/var/spool/asterisk/recording"); err != nil || code != 0 {
		t.Fatalf("make the recording folder: %d %s %v", code, out, err)
	}
	svc.Attach(pbx.ARI(), noLamps{}, nil)
	runCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { _ = svc.Run(runCtx); close(done) }()
	t.Cleanup(func() { stop(); <-done; svc.Wait() })

	fctx, fcancel := context.WithTimeout(ctx, 4*time.Minute)
	defer fcancel()
	page := document.NewPage(document.FaxWidth, document.A4Rows(document.FineYRes), document.FaxXRes, document.FineYRes)
	for x := 200; x < document.FaxWidth-200; x++ {
		page.Set(x, 300)
	}
	tiff, err := document.WriteTIFF([]*document.Page{page})
	must(t, err)
	_, err = pbx.Carrier.SendFax(fctx, carriersim.FaxRequest{Trunk: carriersim.Address, To: number, From: "+493023125712", Pages: tiff, AudioOnly: true})
	must(t, err)
	var r engine.FaxResult
	select {
	case r = <-results:
	case <-fctx.Done():
		t.Fatal("no fax result")
	}
	if !r.Success || r.Pages != 1 {
		t.Fatalf("result %+v", r)
	}
	rec, err := pbx.WaitEnded(fctx, r.CallID)
	must(t, err)
	svc.Wait()
	list, _, err := voicemail.ListMessages(ctx, db, box.ID, voicemail.MessageFilter{}, 10, 0)
	must(t, err)
	if len(list) != 0 {
		t.Fatalf("the fax left %d voicemail messages in Bob's box", len(list))
	}
	var recorded bool
	for _, s := range rec.Segments {
		recorded = recorded || s.Kind == voicemail.SegmentKind
	}
	if !recorded {
		t.Fatalf("the call never reached the box, so the test proves nothing: %+v", rec.Segments)
	}
	// The second removal runs two seconds after the first.
	time.Sleep(3 * time.Second)
	out, _, err := pbx.Asterisk.Exec(fctx, "sh", "-c", "ls /var/spool/asterisk/recording")
	must(t, err)
	if strings.Contains(out, "neopbx-vm-") {
		t.Fatalf("a recording of the fax stays in Asterisk: %s", out)
	}
	pbx.AssertIdle(fctx)
}
