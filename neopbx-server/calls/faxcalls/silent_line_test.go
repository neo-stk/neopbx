//go:build calls

package faxcalls_test

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The server of a fax's first line sends nothing back. The fax's channel is not in the
// engine's application, and Asterisk tells about it and hangs it up all the same: the fax
// goes out over the next line after seconds, and arrives (#3390).
func TestAFaxGoesOnFromALineThatSaysNothing(t *testing.T) {
	t.Parallel()
	results := make(chan engine.FaxResult, 1)
	setup := faxSetup(false, results, func(r *engine.Routing) {
		r.Outbound = []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{calls.TrunkAddress, calls.TrunkRegistration}}}
	})
	pbx := calls.Start(t, setup)
	rctx := pbx.WaitRegistered()
	silent, err := pbx.Sandbox.NewIP(rctx)
	must(t, err)
	_, err = pbx.Reconfigure(rctx, func(cfg *astconf.Config) {
		for i := range cfg.Trunks {
			if tr := &cfg.Trunks[i]; tr.ID == calls.TrunkAddress {
				tr.Host, tr.QualifySeconds = silent, -1
			}
		}
	})
	must(t, err)
	must(t, calls.CheckTrunkHosts(pbx.Config, []string{silent, pbx.Carrier.IP()}))
	ctx := faxContext(t)
	page, tiff := testPage(t)
	must(t, pbx.Asterisk.Put(ctx, sandbox.Upload{Dir: "/var/lib", Files: map[string][]byte{"neopbx-fax/out.tif": tiff}}))
	to := carriersim.AudioFaxNumber(1)
	began := time.Now()
	id, err := pbx.Engine().SendFax(ctx, engine.FaxSendRequest{
		ExtensionID: "alice", Number: carriersim.National(to), File: "/var/lib/neopbx-fax/out.tif",
		Settings: engine.FaxSettings{ECM: true, StationID: "+49 30 23125101", Header: "NeoPBX call test", MaxDuration: 5 * time.Minute},
		Done:     func(r engine.FaxResult) { results <- r },
	})
	must(t, err)
	r := waitResult(t, ctx, results)
	if !r.Success || r.Pages != 1 || r.CallID != id || r.TrunkID != calls.TrunkRegistration {
		t.Fatalf("result %+v", r)
	}
	got, err := pbx.Carrier.WaitRecord(faxContext(t), func(rec carriersim.Record) bool { return rec.Fax != nil })
	must(t, err)
	data, err := pbx.Carrier.ReadFile(ctx, got.Fax.File)
	must(t, err)
	samePage(t, page, data)
	rec, err := pbx.WaitEnded(ctx, id)
	must(t, err)
	if len(rec.Legs) != 2 || rec.Legs[0].Result != engine.LegUnavailable {
		t.Fatalf("legs %+v", rec.Legs)
	}
	if took := rec.Legs[1].StartedAt.Sub(rec.Legs[0].StartedAt); took < 4*time.Second || took > 10*time.Second {
		t.Errorf("the next line was dialled after %s, want about 4 s", took)
	}
	t.Logf("the fax was through after %s", time.Since(began))
	pbx.AssertIdle(ctx)
}
