package forwarding_test

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
)

// A forward is placed by the phone system, not by the person, so the
// setting for the number does not apply (P161 (1)): Alice hides her number
// (Never), Bob calls her, and her forward to an outside number and to "My
// mobile" both reach the line with the number shown.
func TestAForwardOfAHidingExtensionShowsTheNumber(t *testing.T) {
	for _, kind := range []string{forwarding.KindExternal, forwarding.KindMyMobile} {
		t.Run(kind, func(t *testing.T) {
			h := newHarness(t)
			h.dir.AddExtension(engine.Extension{ID: "alice", Number: "201", Name: "Alice", DepartmentID: "d1", OutboundCalls: engine.OutboundAll, HideNumber: true})
			h.a1.SetOnline(false)
			h.state("alice", func(st *forwarding.State) {
				st.MobileNumber = outsideNum
				profile(st, forwarding.Available, func(p *forwarding.Profile) {
					if kind == forwarding.KindExternal {
						p.Forward.Unregistered.Internal = to(forwarding.KindExternal, outsideNum)
					} else {
						p.Forward.Unregistered.Internal = to(forwarding.KindMyMobile, "alice")
					}
				})
			})
			h.carrier.SetNumber(outsideNum, fake.Behaviour{AnswerAfter: 2 * time.Second})
			h.b1.Dial("201")
			h.advance(3 * time.Second)
			d := h.carrier.Dials()
			if len(d) != 1 {
				t.Fatalf("dials %+v", d)
			}
			if p := d[0].Variables["CALLERID(pres)"]; p != "allowed" {
				t.Errorf("%s: presentation %q, want allowed", kind, p)
			}
			h.b1.HangUp()
			h.settle()
			if rec := h.call("c1"); rec.CallerIDPresented == "anonymous" {
				t.Errorf("%s: the record says the number was hidden", kind)
			}
		})
	}
}
