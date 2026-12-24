//go:build calls

package faxcalls_test

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A fax machine behind an analogue adapter in T.38 gateway mode (#441): the
// machine speaks audio only, the adapter turns it into T.38 towards
// NeoPBX, and each page is compared with the one that was sent.

// adapterSetup is faxSetup with the adapter as Bob's device, reached from
// outside on AddressDID(7), and the fax box on the internal number 299.
// Its endpoint has T.38, as with the setting adapter_t38 on.
func adapterSetup(results chan engine.FaxResult) calls.Setup {
	s := faxSetup(true, results, func(r *engine.Routing) {
		r.DIDs[carriersim.AddressDID(7)] = engine.DID{Number: carriersim.AddressDID(7), TrunkID: calls.TrunkAddress, DepartmentID: "d1",
			Destination: engine.Ref{Kind: engine.DestinationExtension, ID: "bob"}}
	})
	s.Extensions = append(s.Extensions, calls.Extension{ID: "bob", Number: "202", Name: "Fax machine", DepartmentID: "d1",
		OutboundCallerID: carriersim.AddressDID(1), Devices: []calls.Device{{ID: "fax1", Offline: true}}})
	s.Resolve = func(number string) (engine.Destination, bool) {
		return engine.Destination{Kind: engine.DestinationFax, ID: "box1", Number: "299"}, number == "299"
	}
	configure := s.Configure
	s.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
		for i := range cfg.Devices {
			if cfg.Devices[i].ID == "fax1" {
				cfg.Devices[i].T38 = true
			}
		}
		return configure(p, cfg)
	}
	return s
}

// startAdapter starts the phone system and the adapter, in gateway mode or
// without T.38, registered.
func startAdapter(t *testing.T, gateway bool, results chan engine.FaxResult) (*calls.PBX, *carriersim.Adapter) {
	t.Helper()
	pbx := calls.Start(t, adapterSetup(results))
	a := carriersim.StartAdapter(t, carriersim.AdapterOptions{PBX: pbx.Asterisk.IP, User: astconf.DeviceEndpoint("fax1"),
		Password: pbx.DevicePassword("fax1"), StationID: "+49 30 23125102", AudioOnly: !gateway})
	must(t, pbx.WaitOnline(faxContext(t), "fax1"))
	return pbx, a
}

// The machine dials the fax box's internal number. An adapter without T.38
// refuses it when NeoPBX asks, and the page arrives as audio.
func machineToBox(t *testing.T, gateway bool) {
	t.Parallel()
	results := make(chan engine.FaxResult, 1)
	pbx, a := startAdapter(t, gateway, results)
	ctx := faxContext(t)
	page, tiff := testPage(t)
	key, err := a.SendFax(ctx, "299", tiff)
	must(t, err)
	r := waitResult(t, ctx, results)
	if !r.Success || r.Pages != 1 || r.T38 != gateway || r.Error != "" {
		t.Fatalf("result %+v", r)
	}
	sent, err := a.WaitFax(ctx, key)
	must(t, err)
	if sent.Status != "SUCCESS" || sent.Mode != "audio" {
		t.Fatalf("the machine says %+v", sent)
	}
	got, err := sandbox.ReadBinary(ctx, pbx.Asterisk, "/var/spool/asterisk/fax-in-"+r.CallID+".tif")
	must(t, err)
	samePage(t, page, got)
	pbx.AssertIdle(ctx)
}

func TestAFaxFromAnAdaptersMachineArrivesInABoxOverT38(t *testing.T) { machineToBox(t, true) }
func TestAFaxFromAnAdapterWithoutT38ArrivesInABoxAsAudio(t *testing.T) {
	machineToBox(t, false)
}

// The machine faxes a number outside: the adapter's T.38 goes through the
// call to the provider, who receives over T.38.
func TestAFaxFromAnAdaptersMachineReachesAnOutsideMachineOverT38(t *testing.T) {
	t.Parallel()
	pbx, a := startAdapter(t, true, make(chan engine.FaxResult, 1))
	ctx := faxContext(t)
	page, tiff := testPage(t)
	to := carriersim.National(carriersim.FaxNumber(2))
	key, err := a.SendFax(ctx, to, tiff)
	must(t, err)
	got, err := pbx.Carrier.WaitRecord(faxContext(t), func(rec carriersim.Record) bool { return rec.Number == to && rec.Fax != nil })
	must(t, err)
	if got.Fax.Status != "SUCCESS" || got.Fax.Pages != 1 || got.Fax.Mode != "T38" || got.CallerNumber != carriersim.AddressDID(1) {
		t.Fatalf("the simulator received %+v (%+v)", got, got.Fax)
	}
	sent, err := a.WaitFax(ctx, key)
	must(t, err)
	if sent.Status != "SUCCESS" || sent.Mode != "audio" {
		t.Fatalf("the machine says %+v", sent)
	}
	data, err := pbx.Carrier.ReadFile(ctx, got.Fax.File)
	must(t, err)
	samePage(t, page, data)
	pbx.AssertIdle(ctx)
}

// A machine outside faxes the number of the adapter's extension over T.38,
// and the machine behind the adapter prints the page.
//
// The machine is a modem in software, which needs its 20 ms steps on time. On
// a busy runner it can lose the page although the call switched to T.38 (its
// containers slowed down on purpose do it every time, #2846), so such a fax is
// sent once more, as people do. A call that did not switch fails at once.
func TestAFaxFromOutsideReachesAnAdaptersMachineOverT38(t *testing.T) {
	t.Parallel()
	pbx, a := startAdapter(t, true, make(chan engine.FaxResult, 1))
	ctx := faxContext(t)
	page, tiff := testPage(t)
	fax := func(n int) (carriersim.FaxResult, carriersim.FaxResult) {
		t.Helper()
		key, err := pbx.Carrier.SendFax(ctx, carriersim.FaxRequest{Trunk: carriersim.Address, To: carriersim.AddressDID(7),
			From: "+493023125703", Pages: tiff})
		must(t, err)
		got, err := a.WaitFaxNumber(ctx, carriersim.Received, n)
		must(t, err)
		sent, err := pbx.Carrier.WaitRecord(faxContext(t), func(rec carriersim.Record) bool { return rec.Key == key && rec.Fax != nil })
		must(t, err)
		if sent.Fax.Mode != "T38" {
			t.Fatalf("the simulator sent %+v, the machine received %+v", sent.Fax, got)
		}
		return got, *sent.Fax
	}
	got, sent := fax(1)
	if got.Status != "SUCCESS" {
		t.Logf("sent once more: the machine received %+v, the simulator sent %+v", got, sent)
		got, sent = fax(2)
	}
	if got.Status != "SUCCESS" || got.Pages != 1 || got.Mode != "audio" {
		t.Fatalf("the machine received %+v", got)
	}
	if sent.Status != "SUCCESS" {
		t.Fatalf("the simulator sent %+v", sent)
	}
	data, err := a.ReadFile(ctx, got.File)
	must(t, err)
	samePage(t, page, data)
	pbx.AssertIdle(ctx)
}
