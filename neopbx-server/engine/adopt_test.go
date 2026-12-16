package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// An emergency call marks its channels, so no orphan clean-up ends them,
// and a restarted engine adopts it with its emergency flag (rule of
// #2016).
func TestAnEmergencyCallIsMarkedAndAdoptedAcrossARestart(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("112")
	h.settle()
	h.advance(2 * time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatalf("the emergency call does not talk: %v", h.ast.Leftovers())
	}
	app, err := h.ast.Application(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(app.Channels) != 2 {
		t.Fatalf("channels %v", app.Channels)
	}
	for _, id := range app.Channels {
		if v, _ := h.ast.Variable(context.Background(), id, EmergencyVar); v != "1" {
			t.Errorf("channel %s of the emergency call carries %s=%q", id, EmergencyVar, v)
		}
	}

	h.stopEngine()
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
	h.advance(5 * time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatalf("the emergency call did not survive the restart: %v", h.ast.Leftovers())
	}
	live := h.liveCalls()
	if len(live) != 1 || !live[0].Emergency || live[0].State != CallTalking {
		t.Fatalf("live calls %+v", live)
	}
	h.a1.HangUp()
	h.settle()
	rec, ok := h.journal.Get(live[0].ID)
	if !ok || !rec.Emergency || rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedByCaller {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}
