package voicemail

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// An outside caller reaches Alice, Alice joins them with her call to
// Bob, and Bob transfers them to Carol, who does not answer. The message
// in Carol's box names the caller as one who dialled the box directly: in
// E.164 with the carrier's name, or with neither when they hid their
// number, however they reached the box.
func TestAMessageOfACallerJoinedInNamesThemAsTheyCame(t *testing.T) {
	for _, tc := range []struct {
		name, number, shown, wantNumber, wantName string
	}{
		{"withheld", "anonymous", "Withheld Name Example", "", ""},
		{"known", "03023125017", "Caller Example", "+493023125017", "Caller Example"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := numbering.Get("DE")
			if err != nil {
				t.Fatal(err)
			}
			const did = "+493023125002"
			routing := &engine.Routing{Plan: plan, Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Inbound: true,
				Numbers: []string{did}, InboundFormat: numbering.FormatNational, InboundSource: "request_uri"}}, DIDs: map[string]engine.DID{}}
			h := newHarnessWith(t, func(config *engine.Config) { config.Routing = engine.StaticRouting{R: routing} })
			alice, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{AnswerAfter: time.Second})
			bob, b1 := h.extension("202", "Bob Example", "b1", fake.Behaviour{AnswerAfter: time.Second})
			carol, _ := h.extension("203", "Carol Example", "c1", fake.Behaviour{})
			routing.DIDs[did] = engine.DID{Number: did, TrunkID: "1", DepartmentID: "1", Destination: engine.Ref{Kind: engine.DestinationExtension, ID: idText(alice.id)}}
			carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
			carrier.CallIn("03023125002", asterisk.Party{Number: tc.number, Name: tc.shown}, nil)
			h.advance(2 * time.Second)
			if !a1.TalksTo(carrier) {
				t.Fatalf("Alice does not talk to the caller: %v", h.ast.Actions())
			}
			a1.Hold()
			a1.Dial("202")
			h.advance(2 * time.Second)
			if err := h.eng.JoinCalls(t.Context(), "c2", "c1", idText(alice.id)); err != nil {
				t.Fatal(err)
			}
			h.advance(time.Second)
			if !b1.TalksTo(carrier) {
				t.Fatal("Bob does not talk to the caller")
			}
			if err := h.eng.Transfer(t.Context(), "c2", idText(bob.id), "203"); err != nil {
				t.Fatal(err)
			}
			h.advance(40 * time.Second)
			if !h.recordingStarted("c2") {
				t.Fatalf("no recording in Carol's box: %v", h.ast.Actions())
			}
			h.advance(4 * time.Second)
			carrier.HangUp()
			h.until("the message", func() bool { return len(h.messages(h.box(carol))) == 1 })
			m := h.messages(h.box(carol))[0]
			if m.CallerNumber != tc.wantNumber || m.CallerName != tc.wantName || m.CallerExtensionID != nil {
				t.Fatalf("the message names %q %q %v, want %q %q", m.CallerNumber, m.CallerName, m.CallerExtensionID, tc.wantNumber, tc.wantName)
			}
		})
	}
}

// Bob takes Alice's call on his own mobile, and Alice transfers him to
// Carol, who does not answer: the message names Bob by his extension,
// never by his private mobile number.
func TestAMessageOfAColleagueOnTheirMobileNamesTheirExtension(t *testing.T) {
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	routing := &engine.Routing{Plan: plan, Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Outbound: true,
		MainNumber: "+493023125000", Numbers: []string{"+493023125000"}, CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatNational}},
		Outbound: []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}}}
	src := forwarding.NewMemorySource()
	h := newHarnessWith(t, func(config *engine.Config) { config.Routing = engine.StaticRouting{R: routing} }, src)
	alice, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	carol, _ := h.extension("203", "Carol Example", "c1", fake.Behaviour{})
	st := forwarding.DefaultState(idText(bob.id))
	st.MobileNumber = "+493023125091"
	p := st.Profile(forwarding.Available)
	p.RingMobile, p.RingDevices = true, false
	st.Profiles = map[forwarding.Status]forwarding.Profile{forwarding.Available: p}
	src.Set(st)
	cst := forwarding.DefaultState(idText(carol.id))
	cp := cst.Profile(forwarding.Available)
	box := &forwarding.Target{Kind: KindVoicemail, ID: idText(h.box(carol).ID)}
	cp.Forward.NoAnswer.Internal, cp.Forward.NoAnswer.External = box, box
	cst.Profiles = map[forwarding.Status]forwarding.Profile{forwarding.Available: cp}
	src.Set(cst)
	carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
	carrier.SetNumber("03023125091", fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("202")
	h.advance(2 * time.Second)
	if !a1.TalksTo(carrier) {
		t.Fatalf("Bob's mobile did not take the call: %v", h.ast.Actions())
	}
	if err := h.eng.Transfer(t.Context(), "c1", idText(alice.id), "203"); err != nil {
		t.Fatal(err)
	}
	h.advance(30 * time.Second)
	if !h.recordingStarted("c1") {
		t.Fatalf("no recording in Carol's box: %v", h.ast.Actions())
	}
	h.advance(4 * time.Second)
	carrier.HangUp()
	h.until("the message", func() bool { return len(h.messages(h.box(carol))) == 1 })
	m := h.messages(h.box(carol))[0]
	if m.CallerNumber != "202" || m.CallerName != "Bob Example" || m.CallerExtensionID == nil || *m.CallerExtensionID != bob.id {
		t.Fatalf("the message names %q %q %v, not Bob's extension", m.CallerNumber, m.CallerName, m.CallerExtensionID)
	}
}
