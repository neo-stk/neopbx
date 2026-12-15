package voicemail

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// menuNumber gives "880" as a number of the own voicemail menu, as an IVR
// key, a flow's transfer or a DID can point at it.
type menuNumber struct{ engine.Directory }

func (d menuNumber) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	if number == "880" {
		return engine.Destination{Kind: KindMenu, ID: ownBoxRef, Number: number}, nil
	}
	dest, err := d.Directory.ResolveNumber(ctx, number)
	if err != nil && !errors.Is(err, engine.ErrUnknown) {
		return dest, err
	}
	return dest, err
}

// The own box without a PIN is only for the extension whose own phone
// dialled the menu (P147a): Bob calls Alice and transfers her blind to a
// number of the own menu. Alice gets neither Bob's box nor her own without
// a PIN: the menu asks for the box.
func TestTheOwnMenuReachedByATransferAsksForTheBox(t *testing.T) {
	h := newHarnessWith(t, func(c *engine.Config) { c.Directory = menuNumber{c.Directory} })
	bob, b1 := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	alice, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	h.putMessage(h.box(bob), "+493023125017", start.Add(-time.Hour), false)
	h.putMessage(h.box(alice), "+493023125018", start.Add(-time.Hour), false)
	h.putMessage(h.box(alice), "+493023125019", start.Add(-time.Hour), false)
	b1.Dial("201")
	h.sync()
	if !a1.Answer() {
		t.Fatal("Alice's phone did not ring")
	}
	h.sync()
	calls, err := h.eng.Calls(context.Background())
	if err != nil || len(calls) != 1 {
		t.Fatalf("calls %v %v", calls, err)
	}
	if err := h.eng.Transfer(context.Background(), calls[0].ID, idText(bob.id), "880"); err != nil {
		t.Fatalf("transfer: %v", err)
	}
	h.sync()
	if h.played("voicemail/new_messages") || h.played("say/number") {
		t.Error("a box's summary played without a PIN after a transfer into the own menu")
	}
	if !h.played("voicemail/enter_mailbox") {
		t.Errorf("the menu did not ask for the box: %v", h.ast.Actions())
	}
	a1.HangUp()
	h.sync()
}
