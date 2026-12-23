package engine

import (
	"context"
	"testing"
	"time"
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
