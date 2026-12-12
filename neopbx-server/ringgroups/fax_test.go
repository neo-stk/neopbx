package ringgroups

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A number that listens for fax machines sends its calls to a ring group
// at once; a fax machine's tone stops every member's phone as answered
// elsewhere and the fax lands in the box (docs/fax.md).
func TestARingGroupBehindAListeningNumberRingsAtOnceAndStopsForAFax(t *testing.T) {
	var results []engine.FaxResult
	h := newHarness(t, func(o *options) {
		o.routing = true
		o.tune = func(c *engine.Config) {
			c.Destinations.Register(engine.DestinationFax, engine.ResolverFunc(func(*engine.Call, engine.Ref) (engine.Application, error) {
				return engine.NewFaxReceive(engine.FaxReceiveSpec{File: "/var/spool/asterisk/fax/in-1.tif",
					Done: func(r engine.FaxResult) { results = append(results, r) }}), nil
			}))
		}
	})
	_, m2, m3, _ := fourPeople(h)
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Support", Strategy: StrategyRingAll, Members: members(2, 3)})
	h.routing.DIDs["+493023125001"] = engine.DID{Number: "+493023125001", TrunkID: "1", DepartmentID: "d1",
		Destination: engine.Ref{Kind: KindRingGroup, ID: "7"}, FaxDetect: engine.Ref{Kind: engine.DestinationFax, ID: "box"}}
	ch := h.ast.Phone("trk-1").CallIn("03023125001", asterisk.Party{Number: "03023125999"}, nil)
	h.settle()
	if !m2.Ringing() || !m3.Ringing() {
		t.Fatal("the group does not ring at once")
	}
	h.advance(time.Second)
	if !h.ast.FaxTone(ch) {
		t.Fatal("the number does not listen")
	}
	h.settle()
	if m2.Ringing() || m3.Ringing() {
		t.Fatal("the members still ring for a fax")
	}
	if to, ok := h.ast.InDialplan(ch); !ok || to.Context != astconf.FaxReceiveContext {
		t.Fatalf("the fax went to %+v", to)
	}
	if err := h.ast.ReturnToApp(ch, []string{astconf.FaxDoneArg}, map[string]string{astconf.FaxVarStatus: "SUCCESS", astconf.FaxVarPages: "2"}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if len(results) != 1 || !results[0].Success {
		t.Fatalf("results %+v", results)
	}
	rec := h.call("c1")
	for _, l := range rec.Legs {
		if l.ExtensionID != "" && l.Result != engine.LegAnsweredElsewhere {
			t.Errorf("leg of %s ended %q, want answered elsewhere", l.ExtensionID, l.Result)
		}
	}
	if rec.Segments[0].Kind != engine.SegmentFaxDetect || rec.Segments[0].Result != engine.FaxHeard {
		t.Fatalf("segments %+v", rec.Segments)
	}
	h.assertClean()
}
