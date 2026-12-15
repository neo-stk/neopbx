package recording

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// A recorded conversation that a person takes as a fax keeps its
// recording up to the take (decision P106): the span stops when the call
// turns into a fax, before the fax helper gets the call, the file holds
// the conversation and nothing of the 30 seconds of fax after it, and
// recording cannot start again (docs/fax.md).
// recordedFaxCall is a call from the carrier that Alice answered and that
// is recorded (stereo) for 3 seconds; change adjusts the engine.
func recordedFaxCall(t *testing.T, change func(*engine.Config)) (*harness, asterisk.ChannelID) {
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, func(c *engine.Config) {
		c.Routing = engine.StaticRouting{R: &engine.Routing{Plan: plan,
			Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Inbound: true,
				Numbers: []string{"+493023125001"}, InboundFormat: numbering.FormatNational, InboundSource: "request_uri"}},
			DIDs: map[string]engine.DID{"+493023125001": {Number: "+493023125001", TrunkID: "1", DepartmentID: "10",
				Destination: engine.Ref{Kind: engine.DestinationExtension, ID: "1"}}},
		}}
		c.Destinations = engine.NewDestinations(30 * time.Second)
		c.Destinations.Register(engine.DestinationFax, engine.ResolverFunc(func(c *engine.Call, ref engine.Ref) (engine.Application, error) {
			return engine.NewFaxReceive(engine.FaxReceiveSpec{File: "/var/spool/asterisk/fax/in-1.tif", Done: func(engine.FaxResult) {}}), nil
		}))
		if change != nil {
			change(c)
		}
	})
	a := h.ext("1", "201", "10")
	a1 := h.phone(a, "a1", fake.Behaviour{})
	carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
	ch := carrier.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	a1.Answer()
	h.advance(3 * time.Second)
	if n := h.ast.Count("record npr-"); n == 0 || len(h.recordings()) != 1 {
		t.Fatalf("the call is not recorded: %v", h.ast.Actions())
	}
	return h, ch
}

func TestARecordedCallTakenAsAFaxKeepsTheConversationBeforeTheTake(t *testing.T) {
	h, ch := recordedFaxCall(t, nil)
	ctx := context.Background()
	if err := h.eng.TakeAsFax(ctx, "c1", "1", engine.Ref{Kind: engine.DestinationFax, ID: "box"}); err != nil {
		t.Fatal(err)
	}
	if to, ok := h.ast.InDialplan(ch); !ok || to.Context != astconf.FaxReceiveContext {
		t.Fatalf("the fax did not start: %+v", to)
	}
	// The recording ended before the call went to the fax helper: the
	// snoop channels the tracks record are gone (the stop request itself
	// goes out without holding up the call), and the file is cut there.
	acts := strings.Join(h.ast.Actions(), "\n")
	if end, cont := strings.LastIndex(acts, "hangup npr-"), strings.Index(acts, "continue "+string(ch)); end < 0 || cont < 0 || end > cont {
		t.Fatalf("the recording did not end before the fax started: %v", h.ast.Actions())
	}
	h.advance(time.Second)
	if _, err := h.svc.Control(ctx, h.eng.WithCall, "c1", ActionStart, "", 7); !errors.Is(err, engine.ErrFaxCall) {
		t.Fatalf("recording started on a fax: %v", err)
	}
	// The fax runs for half a minute.
	h.advance(30 * time.Second)
	if err := h.ast.ReturnToApp(ch, []string{astconf.FaxDoneArg}, map[string]string{astconf.FaxVarStatus: "SUCCESS", astconf.FaxVarPages: "1"}); err != nil {
		t.Fatal(err)
	}
	h.advance(35 * time.Second)
	rows := h.recordings()
	if len(rows) != 1 || rows[0].State != StateReady || rows[0].CallID != "c1" {
		t.Fatalf("recordings %+v", rows)
	}
	if d := rows[0].DurationMS; d < 2500 || d > 3500 {
		t.Errorf("the recording lasts %d ms, want the 3 s before the take", d)
	}
	info, pcm := h.file(rows[0])
	if n := len(pcm) / int(info.Channels); n > 4*8000 {
		t.Errorf("the file holds %d samples, more than the 3 s before the take", n)
	}
	segs := h.segments("c1", "recording")
	if len(segs) != 1 || segs[0].Result != ResultFax || segs[0].RecordingID != rows[0].ID {
		t.Errorf("journal segments: %+v", segs)
	}
	if len(h.ast.Stored()) != 0 {
		t.Errorf("Asterisk keeps the tracks: %v", h.ast.Stored())
	}
	h.assertClean()
}

// A fax the server sends is never recorded or transcribed, also when
// every call is: its call is a fax call before it dials (#1452).
func TestASentFaxIsNeverRecorded(t *testing.T) {
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, func(c *engine.Config) {
		c.Routing = engine.StaticRouting{R: &engine.Routing{Plan: plan,
			Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Inbound: true, Outbound: true,
				MainNumber: "+493023125001", Numbers: []string{"+493023125001"}, DialFormat: numbering.FormatE164,
				CallerIDFormat: numbering.FormatE164, InboundFormat: numbering.FormatNational, InboundSource: "request_uri"}},
			Outbound: []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}},
		}}
	})
	h.ext("1", "201", "10")
	trunk := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	var results []engine.FaxResult
	id, err := h.eng.SendFax(context.Background(), engine.FaxSendRequest{ExtensionID: "1", Number: "03023125950",
		File: "/var/lib/neopbx/media/fax/out-1.tif", BoxID: "4", Pages: 1,
		Done: func(r engine.FaxResult) { results = append(results, r) }})
	if err != nil {
		t.Fatal(err)
	}
	h.advance(3 * time.Second)
	if n := h.ast.Count("record npr-"); n != 0 || len(h.recordings()) != 0 {
		t.Fatalf("the fax call is recorded: %v", h.ast.Actions())
	}
	if _, err := h.svc.Control(context.Background(), h.eng.WithCall, id, ActionStart, "", 7); !errors.Is(err, engine.ErrFaxCall) {
		t.Fatalf("recording started on a fax: %v", err)
	}
	if err := h.ast.ReturnToApp(asterisk.ChannelID(id+"-1"), []string{astconf.FaxDoneArg}, map[string]string{astconf.FaxVarStatus: "SUCCESS", astconf.FaxVarPages: "1"}); err != nil {
		t.Fatal(err)
	}
	h.advance(35 * time.Second)
	if len(results) != 1 || !results[0].Success {
		t.Fatalf("results %+v", results)
	}
	if rows := h.recordings(); len(rows) != 0 || len(h.ast.Stored()) != 0 {
		t.Fatalf("the fax call kept recordings: %+v %v", rows, h.ast.Stored())
	}
	if segs := h.segments(id, "recording"); len(segs) != 0 {
		t.Errorf("recording segments: %+v", segs)
	}
	_ = trunk
	h.assertClean()
}

// When Asterisk does not stop the tracks in time (the stop commands are
// lost), the fax machine's track records on through the fax; the file of
// the kept recording still ends where the conversation did.
func TestARecordingWhoseStopIsLostKeepsNoFax(t *testing.T) {
	h, ch := recordedFaxCall(t, func(c *engine.Config) { c.CommandTimeout = 50 * time.Millisecond })
	h.ast.Stall("stop recording", 2)
	h.ast.Stall("hang up channel", 2)
	ctx := context.Background()
	if err := h.eng.TakeAsFax(ctx, "c1", "1", engine.Ref{Kind: engine.DestinationFax, ID: "box"}); err != nil {
		t.Fatal(err)
	}
	h.advance(30 * time.Second)
	if err := h.ast.ReturnToApp(ch, []string{astconf.FaxDoneArg}, map[string]string{astconf.FaxVarStatus: "SUCCESS", astconf.FaxVarPages: "1"}); err != nil {
		t.Fatal(err)
	}
	h.advance(35 * time.Second)
	rows := h.recordings()
	if len(rows) != 1 || rows[0].State != StateReady {
		t.Fatalf("recordings %+v", rows)
	}
	info, pcm := h.file(rows[0])
	if n := len(pcm) / int(info.Channels); n > 4*8000 {
		t.Errorf("the file holds %d samples, more than the 3 s before the take", n)
	}
	if d := rows[0].DurationMS; d > 4000 {
		t.Errorf("the recording lasts %d ms, want the 3 s before the take", d)
	}
}
