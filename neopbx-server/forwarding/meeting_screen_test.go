package forwarding_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
)

// A forward to an outside number is screened against the extension a
// meeting's dial-out is for: Carol may call internal numbers only. A
// meeting dials Alice as Carol (CallFromEndpoint), and Alice forwards to an
// outside number. The forward does not take Carol's call out.
func TestAMeetingDialOutMeetsTheCallersBarringAtAForward(t *testing.T) {
	h := newHarness(t)
	h.state("alice", func(st *forwarding.State) {
		profile(st, forwarding.Available, func(p *forwarding.Profile) {
			p.RingDevices = false
			p.Forward.NoAnswer.Internal = to(forwarding.KindExternal, outsideNum)
		})
	})
	h.dir.AddExtension(engine.Extension{ID: "carol", Number: "203", Name: "Carol", DepartmentID: "d1", OutboundCalls: engine.OutboundInternal})
	h.ast.AddPhone("meet", asterisk.Party{Name: "Meeting"}, fake.Behaviour{AnswerAfter: 1})
	if _, err := h.eng.CallFromEndpoint(context.Background(), engine.EndpointCall{ExtensionID: "carol", Number: "201", Endpoint: "PJSIP/meet", Name: "meeting"}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.advance(25 * time.Second)
	if d := h.carrier.Dials(); len(d) != 0 {
		t.Errorf("a meeting's dial-out as Carol, who may call internal numbers only, went out through Alice's forward: %+v", d)
	}
}
