package engine

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// standingJournal answers nothing until it is let go.
type standingJournal struct {
	*MemoryJournal
	free chan struct{}
}

func (j standingJournal) EmergencyCallsSince(ctx context.Context, _ time.Time) ([]CallRecord, error) {
	select {
	case <-j.free:
	case <-ctx.Done():
	}
	return nil, ctx.Err()
}

func (j standingJournal) OpenHistories(ctx context.Context) (map[string]CallHistory, error) {
	select {
	case <-j.free:
	case <-ctx.Done():
	}
	return map[string]CallHistory{"c1": {}}, ctx.Err()
}

// The journal answers nothing as the engine starts. The engine goes on without
// it after a moment, for all calls together, and takes what it says later. Until
// then every outside call that comes in may be the emergency service calling
// back (#2922).
func TestTheEngineStartsWhileTheJournalStandsStill(t *testing.T) {
	j := standingJournal{NewMemoryJournal(), make(chan struct{})}
	h := newHarness(t, func(cfg *Config) { cfg.Journal = j })
	ask := func() (unread, callBack, known bool) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 2*journalWait)
		defer cancel()
		if err := h.eng.Exec(ctx, func() {
			_, known = h.eng.histories["c1"]
			unread, callBack = h.eng.emergenciesUnread, h.eng.mayCallBack("1")
		}); err != nil {
			t.Fatal("the engine waits for the journal: ", err)
		}
		return unread, callBack, known
	}
	if unread, callBack, known := ask(); !unread || !callBack || known {
		t.Errorf("without the journal: unread %v, may call back %v, histories %v", unread, callBack, known)
	}
	close(j.free)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		unread, callBack, known := ask()
		if !unread && !callBack && known {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("after the journal answered: unread %v, may call back %v, histories %v", unread, callBack, known)
		}
	}
}

// refusingJournal answers the question for the emergency calls with an error
// until it is free, and says how often it was asked.
type refusingJournal struct {
	*MemoryJournal
	free  atomic.Bool
	asked atomic.Int32
}

func (j *refusingJournal) EmergencyCallsSince(ctx context.Context, since time.Time) ([]CallRecord, error) {
	j.asked.Add(1)
	if !j.free.Load() {
		return nil, errors.New("the database does not answer")
	}
	return j.MemoryJournal.EmergencyCallsSince(ctx, since)
}

// The journal fails as the engine starts, more than once. The engine asks until
// it answers. Until then every outside call that comes in may be the emergency
// service calling back; from then on only one that can be, also of those that
// came in before (#2941).
func TestTheEngineAsksForTheEmergencyCallsUntilTheJournalAnswers(t *testing.T) {
	for did, back := range map[string]bool{"03023125002": true, "03023125003": false} {
		h := callBackHarness(t)
		emergencyCall(t, h)
		h.advance(10 * time.Minute)
		j := &refusingJournal{MemoryJournal: h.journal}
		h.cfg.Journal = j
		h.restart(nil)
		h.carrierA.CallIn(did, asterisk.Party{Number: "04066969123"}, nil)
		h.settle()
		h.b1.Answer()
		h.advance(3 * time.Minute)
		if h.b1.Calls() != 1 {
			t.Fatalf("%s: before the journal answered the call ended at the limit", did)
		}
		for deadline := time.Now().Add(10 * time.Second); j.asked.Load() < 3; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: asked %d times", did, j.asked.Load())
			}
		}
		j.free.Store(true)
		for unread := true; unread; time.Sleep(time.Millisecond) {
			if err := h.eng.Exec(t.Context(), func() { unread = h.eng.emergenciesUnread }); err != nil {
				t.Fatal(err)
			}
		}
		h.advance(3 * time.Minute)
		if up := h.b1.Calls() == 1; up != back {
			t.Errorf("%s: the call that came in before the journal answered is up %v, want %v", did, up, back)
		} else if up {
			h.b1.HangUp()
			h.settle()
		}
		if up := callIn(t, h, did); up != back {
			t.Errorf("%s: a call after the journal answered is up after its limit %v, want %v", did, up, back)
		}
		asked := j.asked.Load()
		time.Sleep(2 * journalPause)
		if j.asked.Load() != asked {
			t.Errorf("%s: the journal is asked on after it answered", did)
		}
	}
}
