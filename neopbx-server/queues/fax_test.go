package queues

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// A number that listens for fax machines puts its callers into the queue
// at once; a fax machine's tone gives up the place in the queue, stops the
// agents' phones as answered elsewhere and receives the fax (docs/fax.md).
func TestAQueueBehindAListeningNumberGivesUpThePlaceForAFax(t *testing.T) {
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	var results []engine.FaxResult
	h := newHarness(t, func(c *engine.Config) {
		c.Routing = engine.StaticRouting{R: &engine.Routing{Plan: plan,
			Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Inbound: true,
				Numbers: []string{"+493023125001"}, InboundFormat: numbering.FormatNational, InboundSource: "request_uri"}},
			DIDs: map[string]engine.DID{"+493023125001": {Number: "+493023125001", TrunkID: "1",
				Destination: engine.Ref{Kind: Kind, ID: "q1"}, FaxDetect: engine.Ref{Kind: engine.DestinationFax, ID: "box"}}},
		}}
		c.Destinations.Register(engine.DestinationFax, engine.ResolverFunc(func(*engine.Call, engine.Ref) (engine.Application, error) {
			return engine.NewFaxReceive(engine.FaxReceiveSpec{File: "/var/spool/asterisk/fax/in-1.tif",
				Done: func(r engine.FaxResult) { results = append(results, r) }}), nil
		}))
	})
	h.agents(2, fake.Behaviour{})
	h.load(h.queue("q1", "801", RingAll, 2))
	carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
	ch := carrier.CallIn("03023125001", asterisk.Party{Number: "03023125999"}, nil)
	h.settle()
	if got := h.ringing(); !eq(got, []string{"a1", "a2"}) {
		t.Fatalf("ringing %v, want both agents at once", got)
	}
	if h.live("q1").Waiting != 1 {
		t.Fatal("the caller does not wait in the queue")
	}
	h.advance(2 * time.Second)
	if !h.ast.FaxTone(ch) {
		t.Fatal("the number does not listen")
	}
	h.settle()
	if got := h.ringing(); len(got) != 0 {
		t.Fatalf("agents still ring for a fax: %v", got)
	}
	if h.live("q1").Waiting != 0 {
		t.Fatal("the fax machine still holds a place in the queue")
	}
	if c := h.live("q1").Counters; c.Calls != 0 || c.Abandoned != 0 {
		t.Fatalf("the fax counts as a caller of the queue: %+v", c)
	}
	if seg := h.rec("c1").Segments; !hasResult(seg, "fax") {
		t.Fatalf("the queue's segment does not say fax: %+v", seg)
	}
	if to, ok := h.ast.InDialplan(ch); !ok || to.Context != astconf.FaxReceiveContext {
		t.Fatalf("the fax went to %+v", to)
	}
	if err := h.ast.ReturnToApp(ch, []string{astconf.FaxDoneArg}, map[string]string{astconf.FaxVarStatus: "SUCCESS", astconf.FaxVarPages: "1"}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if len(results) != 1 || !results[0].Success {
		t.Fatalf("results %+v", results)
	}
	for _, l := range h.rec("c1").Legs {
		if l.ExtensionID != "" && l.Result != engine.LegAnsweredElsewhere {
			t.Errorf("agent %s's phone ended %q, want answered elsewhere", l.ExtensionID, l.Result)
		}
	}
	h.assertClean()
}

func hasResult(segs []engine.Segment, result string) bool {
	for _, s := range segs {
		if s.Result == result && (s.Kind == SegmentWait || s.Kind == SegmentOffer) {
			return true
		}
	}
	return false
}
