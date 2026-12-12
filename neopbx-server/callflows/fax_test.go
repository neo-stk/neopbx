package callflows

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A flow's number that listens for fax machines: a fax machine heard while
// the flow records the caller's message leaves nothing of it (#1491). The
// recording's file goes, the flow takes no "recorded" and mails nothing,
// and the fax goes to the fax box (docs/fax.md).
func TestAFaxHeardDuringAFlowRecordingKeepsNothing(t *testing.T) {
	d := newFlow().variable("message", "string", "").node("start", TypeStart, StartConfig{}).
		node("rec", TypeRecord, RecordConfig{Prompts: prompt("flow.record_after_tone"), Variable: "message", MaxSeconds: 60,
			SilenceSeconds: 5, Beep: true, StopKey: "#"}).
		node("mail", TypeEmail, EmailConfig{To: "office@fernhill.example", Subject: "Message", Body: "Recording {{message}}"}).
		node("bye", TypeDisconnect, bye()).node("empty", TypeDisconnect, DisconnectConfig{}).
		edge("start", "next", "rec").edge("rec", "recorded", "mail").edge("rec", "empty", "empty").
		edge("mail", "sent", "bye").edge("mail", "failed", "bye").Document
	h := newHarness(t, d)
	var results []engine.FaxResult
	h.dests.Register(engine.DestinationFax, engine.ResolverFunc(func(*engine.Call, engine.Ref) (engine.Application, error) {
		return engine.NewFaxReceive(engine.FaxReceiveSpec{File: "/var/spool/asterisk/fax/in-1.tif",
			Done: func(r engine.FaxResult) { results = append(results, r) }}), nil
	}))
	did := h.routing.DIDs["+493023125100"]
	did.FaxDetect, did.FaxDetectSeconds = engine.Ref{Kind: engine.DestinationFax, ID: "box"}, 15
	h.routing.DIDs["+493023125100"] = did
	ch := h.trunk.CallIn("+493023125100", asterisk.Party{Number: "+493023125017", Name: "Ben Schulz"}, nil)
	h.settle()
	h.advance(4 * time.Second)
	if !h.ast.Did("record callflows/1-c1-1") {
		t.Fatalf("the flow does not record: %v", h.ast.Actions())
	}
	h.advance(3 * time.Second)
	if !h.ast.FaxTone(ch) {
		t.Fatal("the number does not listen")
	}
	h.settle()
	if to, ok := h.ast.InDialplan(ch); !ok || to.Context != astconf.FaxReceiveContext {
		t.Fatalf("the fax went to %+v", to)
	}
	if err := h.ast.ReturnToApp(ch, []string{astconf.FaxDoneArg}, map[string]string{astconf.FaxVarStatus: "SUCCESS", astconf.FaxVarPages: "1"}); err != nil {
		t.Fatal(err)
	}
	h.advance(5 * time.Second)
	h.rt.Wait()
	for _, name := range h.ast.Stored() {
		if strings.HasPrefix(name, "callflows/1-c1") {
			t.Fatalf("the flow's recording of the fax stays in Asterisk: %v", h.ast.Stored())
		}
	}
	h.mailer.mu.Lock()
	mails := slices.Clone(h.mailer.sent)
	h.mailer.mu.Unlock()
	if len(mails) != 0 {
		t.Fatalf("the flow mailed the fax's sound: %q", mails)
	}
	if len(results) != 1 || !results[0].Success {
		t.Fatalf("fax results %+v", results)
	}
	if seg := h.flowSegment(h.record("c1")); seg.Result != "left" || seg.Detail != "start,rec" {
		t.Errorf("segment %s %q", seg.Result, seg.Detail)
	}
	h.clean()
}
