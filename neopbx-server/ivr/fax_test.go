package ivr

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A number that listens for fax machines sends its calls to the voice menu
// at once; a fax machine's tone during the greeting stops the menu and the
// fax lands in the box (docs/fax.md).
func TestAVoiceMenuBehindAListeningNumberStopsForAFax(t *testing.T) {
	h := newHarness(t, mainMenu())
	var results []engine.FaxResult
	h.dests.Register(engine.DestinationFax, engine.ResolverFunc(func(*engine.Call, engine.Ref) (engine.Application, error) {
		return engine.NewFaxReceive(engine.FaxReceiveSpec{File: "/var/spool/asterisk/fax/in-1.tif",
			Done: func(r engine.FaxResult) { results = append(results, r) }}), nil
	}))
	d := h.routing.DIDs["+493023125100"]
	d.FaxDetect = engine.Ref{Kind: engine.DestinationFax, ID: "box"}
	h.routing.DIDs["+493023125100"] = d
	ch := h.trunk.CallIn("+493023125100", asterisk.Party{Number: "+493023125999"}, nil)
	h.settle()
	if got := h.plays(); len(got) != 1 {
		t.Fatalf("the greeting does not play at once: %v", got)
	}
	h.advance(time.Second)
	if !h.ast.FaxTone(ch) {
		t.Fatal("the number does not listen")
	}
	h.advance(10 * time.Second)
	if got := h.plays(); len(got) != 1 {
		t.Fatalf("the menu went on after the fax tone: %v", got)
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
	rec := h.record("c1")
	if segs := ivrSegments(rec); len(segs) != 1 || segs[0].EndedAt.IsZero() {
		t.Fatalf("menu segments %+v", segs)
	}
	if rec.Segments[0].Kind != engine.SegmentFaxDetect || rec.Segments[0].Result != engine.FaxHeard {
		t.Fatalf("segments %+v", rec.Segments)
	}
	h.clean()
}
