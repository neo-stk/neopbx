package engine

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// joinRingingOutside has alice call bob, bob hold her and call an outside
// number that rings, and then join the two calls by the phone (REFER with
// Replaces) or through the API: the transfer of a ringing consultation
// call (#1140).
func joinRingingOutside(t *testing.T, h *routingHarness, byPhone bool, before func()) error {
	t.Helper()
	h.carrierA.SetNumber("+493023125099", fake.Behaviour{})
	h.b1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("202")
	h.advance(time.Second)
	if !h.a1.TalksTo(h.b1) {
		t.Fatal("alice and bob do not talk")
	}
	h.b1.Hold()
	h.b1.Dial("03023125099")
	h.settle()
	if dials := h.carrierA.Dials(); len(dials) != 1 {
		t.Fatalf("dials %+v", dials)
	}
	before()
	if !byPhone {
		return h.eng.JoinCalls(context.Background(), "c1", "c2", "bob")
	}
	if !h.b1.ReferReplacing(fake.Replaces{Destination: "03023125099"}) {
		t.Fatal("no calls to transfer")
	}
	h.settle()
	if got := h.b1.TransferStates(); reflect.DeepEqual(got, []asterisk.TransferState{asterisk.TransferDeclined}) {
		return ErrTransferRefused
	}
	// The phone's replaced call ends after replacedLegGrace
	h.advance(replacedLegGrace)
	return nil
}

// Bob may have one outside call at a time. The ringing consultation call
// is that call, and it ends for the transfer, so the transfer is allowed:
// alice rings the outside number. Before, the limit counted the ringing
// call itself and refused the transfer after that call had ended.
func TestATransferToARingingOutsideCallDoesNotCountThatCall(t *testing.T) {
	for _, byPhone := range []bool{true, false} {
		t.Run(map[bool]string{true: "phone", false: "api"}[byPhone], func(t *testing.T) {
			h := newRoutingHarness(t, func(r *Routing) { r.Guard = &testGuard{maxCalls: 1} })
			if err := joinRingingOutside(t, h, byPhone, func() {}); err != nil {
				t.Fatalf("join: %v", err)
			}
			h.settle()
			if h.b1.Calls() != 0 {
				t.Errorf("bob still has %d calls", h.b1.Calls())
			}
			dials := h.carrierA.Dials()
			if len(dials) != 2 || dials[1].Number != "+493023125099" {
				t.Fatalf("dials %+v", dials)
			}
			if rec := h.call("c2"); rec.Outcome != OutcomeCancelled {
				t.Errorf("the consultation call %+v", rec)
			}
			h.a1.HangUp()
			h.settle()
			h.assertClean()
		})
	}
}

// Bob's daily minutes to the number are spent by the time he transfers.
// The transfer is refused before the ringing consultation call ends, so
// bob keeps both calls: alice on hold, the outside number ringing.
func TestATransferToARingingOutsideCallThatALimitRefusesKeepsThatCall(t *testing.T) {
	for _, byPhone := range []bool{true, false} {
		t.Run(map[bool]string{true: "phone", false: "api"}[byPhone], func(t *testing.T) {
			g := &testGuard{spent: map[string]bool{}}
			h := newRoutingHarness(t, func(r *Routing) { r.Guard = g })
			err := joinRingingOutside(t, h, byPhone, func() { g.spent["+493023125099"] = true })
			if err == nil {
				t.Fatal("the transfer was taken")
			}
			if h.b1.Calls() != 2 {
				t.Errorf("bob has %d calls, want both", h.b1.Calls())
			}
			live := h.liveCalls()
			if len(live) != 2 || live[1].ID != "c2" || live[1].State != CallRinging {
				t.Fatalf("live calls %+v", live)
			}
			if dials := h.carrierA.Dials(); len(dials) != 1 {
				t.Errorf("dials %+v", dials)
			}
			h.a1.HangUp()
			h.b1.HangUp()
			h.settle()
			h.assertClean()
		})
	}
}

// After the transfer the call bob sent out is his one outside call: the
// next outside number he dials is refused, so a transfer of a ringing
// consultation call never gives him one call more than the limit.
func TestAfterATransferToARingingOutsideCallTheLimitStillHolds(t *testing.T) {
	for _, byPhone := range []bool{true, false} {
		t.Run(map[bool]string{true: "phone", false: "api"}[byPhone], func(t *testing.T) {
			h := newRoutingHarness(t, func(r *Routing) { r.Guard = &testGuard{maxCalls: 1} })
			if err := joinRingingOutside(t, h, byPhone, func() {}); err != nil {
				t.Fatalf("join: %v", err)
			}
			h.settle()
			h.carrierA.SetNumber("+493023125098", fake.Behaviour{})
			h.b1.Dial("03023125098")
			h.settle()
			if rec := h.call("c3"); rec.Outcome != OutcomeLimited {
				t.Errorf("bob's next outside call %+v", rec)
			}
			if dials := h.carrierA.Dials(); len(dials) != 2 {
				t.Errorf("dials %+v", dials)
			}
			h.a1.HangUp()
			h.settle()
			h.assertClean()
		})
	}
}
