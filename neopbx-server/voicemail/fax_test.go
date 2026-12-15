package voicemail

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// A number that listens for fax machines and sends its calls to Bob's
// voicemail box (#1491): a fax machine heard while the message is being
// recorded leaves no message, no file and nothing to mail, and the fax
// goes to the fax box. The caller was calling for Bob, so a "fax" that
// brings no page is a missed call for him (docs/fax.md).
func TestAFaxHeardDuringAVoicemailMessageLeavesNoMessage(t *testing.T) {
	for _, tc := range []struct {
		name   string
		pages  string
		missed bool
		// during says when the tone comes: while the message is recorded
		// or while the greeting plays.
		during string
		// busy sends the number to Bob, whose phone is busy, so the box
		// takes the call through his extension.
		busy bool
		// shared sends the number to a shared box Bob is a member of.
		shared bool
		// group sends the number to a ring group, which names the call
		// and leads to Bob's box (#1555).
		group bool
	}{
		{"recording, a fax with pages", "3", false, "recording", false, false, false},
		{"recording, no page", "0", true, "recording", false, false, false},
		{"greeting, no page", "0", true, "greeting", false, false, false},
		{"greeting after a busy phone, no page", "0", true, "greeting", true, false, false},
		{"a shared box, no page", "0", true, "greeting", false, true, false},
		{"a ring group into his box, no page", "0", true, "greeting", false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := numbering.Get("DE")
			if err != nil {
				t.Fatal(err)
			}
			routing := &engine.Routing{Plan: plan,
				Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Inbound: true,
					Numbers: []string{"+493023125002"}, InboundFormat: numbering.FormatNational, InboundSource: "request_uri"}},
				DIDs: map[string]engine.DID{},
			}
			var results []engine.FaxResult
			var box Box
			h := newHarnessWith(t, func(c *engine.Config) {
				c.Routing = engine.StaticRouting{R: routing}
				c.Destinations.Register(testGroup, engine.ResolverFunc(func(*engine.Call, engine.Ref) (engine.Application, error) {
					return &namingGroup{name: "Sales team", to: engine.Ref{Kind: KindVoicemail, ID: idText(box.ID)}}, nil
				}))
				c.Destinations.Register(engine.DestinationFax, engine.ResolverFunc(func(*engine.Call, engine.Ref) (engine.Application, error) {
					return engine.NewFaxReceive(engine.FaxReceiveSpec{File: "/var/spool/asterisk/fax/in-1.tif",
						Done: func(r engine.FaxResult) { results = append(results, r) }}), nil
				}))
			})
			h.setSettings(func(s *Settings) { s.MinMessageSeconds = 0 })
			bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{Busy: tc.busy})
			box = h.box(bob)
			if tc.shared {
				var id int64
				tx(t, h, func(tx txT) error {
					var err error
					id, err = CreateShared(h.ctx, tx, SharedInput{Number: "600", Name: "Support", DepartmentID: 1, Delivery: DeliveryNone}, start)
					return err
				})
				shared, err := GetBox(h.ctx, h.db, id)
				if err != nil {
					t.Fatal(err)
				}
				members := []int64{bob.id}
				h.patch(shared, Patch{Members: &members})
				box = shared
			}
			dest := engine.Ref{Kind: KindVoicemail, ID: idText(box.ID)}
			if tc.busy {
				dest = engine.Ref{Kind: engine.DestinationExtension, ID: idText(bob.id)}
			}
			if tc.group {
				dest = engine.Ref{Kind: testGroup, ID: "1"}
			}
			routing.DIDs["+493023125002"] = engine.DID{Number: "+493023125002", TrunkID: "1", DepartmentID: "1",
				Destination: dest,
				FaxDetect:   engine.Ref{Kind: engine.DestinationFax, ID: "box"}, FaxDetectSeconds: 15}
			carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
			ch := carrier.CallIn("03023125002", asterisk.Party{Number: "03023125950"}, nil)
			h.sync()
			if tc.during == "recording" {
				// The greeting is six sounds of a second each here.
				h.advance(7 * time.Second)
				if !h.recordingStarted("c1") {
					t.Fatalf("the message is not recorded yet: %v", h.ast.Actions())
				}
				h.advance(2 * time.Second)
			} else {
				h.advance(500 * time.Millisecond)
				if h.recordingStarted("c1") {
					t.Fatal("the recording started during the greeting")
				}
			}
			if !h.ast.FaxTone(ch) {
				t.Fatal("the number does not listen")
			}
			h.sync()
			if to, ok := h.ast.InDialplan(ch); !ok || to.Context != astconf.FaxReceiveContext {
				t.Fatalf("the fax went to %+v", to)
			}
			h.advance(3 * time.Second)
			if err := h.ast.ReturnToApp(ch, []string{astconf.FaxDoneArg},
				map[string]string{astconf.FaxVarStatus: map[bool]string{true: "SUCCESS", false: "FAILED"}[tc.pages != "0"], astconf.FaxVarPages: tc.pages}); err != nil {
				t.Fatal(err)
			}
			h.sync()
			h.svc.Wait()
			if n := len(h.messages(box)); n != 0 {
				t.Fatalf("the fax left %d voicemail messages", n)
			}
			h.rec.mu.Lock()
			fetched := slices.Clone(h.rec.fetched)
			h.rec.mu.Unlock()
			if len(fetched) != 0 {
				t.Fatalf("a recording of the fax was read for a message: %v", fetched)
			}
			for _, name := range h.ast.Stored() {
				if strings.HasPrefix(name, "neopbx-vm-c1") {
					t.Fatalf("the recording of the fax stays in Asterisk: %v", h.ast.Stored())
				}
			}
			if len(results) != 1 {
				t.Fatalf("fax results %+v", results)
			}
			rec, ok := h.journal.Get("c1")
			if !ok {
				t.Fatal("no record")
			}
			if s := rec.Segments[0]; s.Kind != engine.SegmentFaxDetect || s.Result != engine.FaxHeard || (s.Detail == engine.FaxMissed) != tc.missed {
				t.Fatalf("missed %v: segments %+v", tc.missed, rec.Segments)
			}
			// The missed call lists count it for the extension the call
			// was for (calling.missedCallWhere): Bob's, also when the number
			// leads straight to his box (#1522). A fax with pages is no
			// missed call and gets no person; a shared box names nobody.
			wantFor := idText(bob.id)
			if !tc.missed && !tc.busy || tc.shared {
				wantFor = ""
			}
			if rec.To.ExtensionID != wantFor {
				t.Fatalf("the call is for %q, want %q", rec.To.ExtensionID, wantFor)
			}
			// The person becomes the whole target, name too, also after a
			// ring group named the call (#1555)
			if wantFor != "" && (rec.To.Name != "Bob Example" || rec.To.Extension != "202") {
				t.Fatalf("the missed call names %q (%s), want Bob Example (202)", rec.To.Name, rec.To.Extension)
			}
			for _, s := range rec.Segments {
				if s.Kind == SegmentKind && s.Result == "message" {
					t.Fatalf("the journal says a message was left: %+v", rec.Segments)
				}
			}
			// The second removal of the fax's recording runs after a while.
			h.advance(5 * time.Second)
		})
	}
}

// testGroup is a destination that does what a ring group does to the
// call's target: it names the call, then leads it to a box.
const testGroup = "test_group"

type namingGroup struct {
	name string
	to   engine.Ref
}

func (g *namingGroup) Name() string { return "test_group" }

func (g *namingGroup) Enter(c *engine.Call) {
	c.NameCallee(g.name)
	c.SendTo(g.to)
}

func (g *namingGroup) Event(*engine.Call, *engine.Leg, asterisk.Event) {}

func (g *namingGroup) Timer(*engine.Call, string) {}

func (g *namingGroup) Leave(*engine.Call) {}
