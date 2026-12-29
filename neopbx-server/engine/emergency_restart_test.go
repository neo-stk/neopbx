package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// refusesOnce has Asterisk refuse to put the first channel into a bridge: it has left
// the application, as its old hang-up is carried out.
type refusesOnce struct {
	*heldReads
	refused bool
}

func (p *refusesOnce) AddToBridge(ctx context.Context, bridge asterisk.BridgeID, id asterisk.ChannelID, opts asterisk.BridgeOptions) error {
	if !p.refused {
		p.refused = true
		return &asterisk.Error{Op: "add channel to bridge", Kind: asterisk.ErrNotInApplication, Status: 422}
	}
	return p.heldReads.AddToBridge(ctx, bridge, id, opts)
}

// Two lines answer an emergency call while they are left, and Asterisk hangs the first
// up as the caller is connected to it. The other one takes the caller, and keeps them.
func TestTheLineThatTakesOverFromOneHungUpIsKept(t *testing.T) {
	for name, answersToo := range map[string]bool{"it answered too": true, "it answers later": false} {
		t.Run(name, func(t *testing.T) {
			h, _, port := ringsUntilTheEnd(t, 50*time.Millisecond, 3, true)
			h.stopEngine()
			h.cfg.Asterisk = &refusesOnce{heldReads: port}
			h.startEngine()
			h.ast.Disconnect()
			h.ast.Reconnect()
			h.settle()
			port.holdHangups(2, false)
			h.clk.Advance(time.Second)
			port.waitHangups(t, 2)
			first, other := h.carrierA, h.carrierB
			first.Answer()
			if answersToo {
				other.Answer()
			}
			h.settle()
			if !answersToo {
				if other.Calls() != 1 {
					t.Fatalf("the line that still rings was hung up: %v", h.ast.Leftovers())
				}
				other.Answer()
				h.settle()
			}
			h.advance(time.Second)
			if !h.a1.TalksTo(other) {
				t.Fatalf("the caller does not talk to the other line: %+v %v", h.call("c1"), h.ast.Leftovers())
			}
			h.overAndClean()
		})
	}
}

// Asterisk tells neither the state of an emergency call nor the mark of its line as the
// server starts, and the mark ten seconds later. The line answers: the caller talks to
// it, although the state still cannot be read.
func TestALineWhoseMarkIsToldLateIsConnectedToAWaitingCaller(t *testing.T) {
	for name, before := range map[string]bool{"it answers after that": false, "it had answered": true} {
		t.Run(name, func(t *testing.T) {
			h := silentHarness(t, time.Hour, onlyLine1)
			line := lineChannel(h, "1")
			h.restart(func() {
				h.ast.Stall("get global variable", forGood)
				h.ast.FailVariableReads(line, forGood)
			})
			if before {
				h.carrierA.Answer()
			}
			h.advance(emergencyPairWait - time.Second)
			h.ast.FailVariableReads(line, 0)
			h.advance(2 * time.Second)
			if !before {
				h.carrierA.Answer()
			}
			h.advance(time.Second)
			if !h.a1.TalksTo(h.carrierA) {
				t.Fatalf("the caller waits in silence: %v", h.ast.Leftovers())
			}
			h.ast.Stall("get global variable", -forGood)
			endsWithTheCaller(t, h)
		})
	}
}
