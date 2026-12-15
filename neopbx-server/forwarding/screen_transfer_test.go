package forwarding_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A forward to an outside number is screened against the person on the
// line, who would talk to it: Carol may call internal numbers only. Bob
// calls Carol and transfers her to Alice, whose calls go to an outside
// number. The forward does not take Carol out.
func TestAForwardOutsideScreensThePersonTransferredIn(t *testing.T) {
	h := newHarness(t)
	forwardOutside(h, outsideNum)
	h.carrier.SetNumber(outsideNum, fake.Behaviour{AnswerAfter: time.Second})
	carol := h.carol
	carol.OutboundCalls = engine.OutboundInternal
	h.dir.AddExtension(carol)
	h.b1.Dial("203")
	h.settle()
	if !h.c1.Answer() {
		t.Fatal("Carol's phone did not ring")
	}
	h.settle()
	if err := h.eng.Transfer(context.Background(), "c1", "bob", "201"); err != nil {
		t.Fatalf("transfer: %v", err)
	}
	h.advance(25 * time.Second)
	if d := h.carrier.Dials(); len(d) != 0 {
		t.Fatalf("Carol, who may call internal numbers only, went out through Alice's forward: %+v", d)
	}
	if h.c1.Calls() != 0 {
		h.c1.HangUp()
	}
	h.settle()
	h.assertClean()
}
