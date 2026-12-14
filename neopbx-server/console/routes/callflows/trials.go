package callflows

import "sync"

// trials keeps one trial of a draft per person at a time (P137): a second
// "call my phone" while the first one rings or runs is refused, so the
// person hangs up first. A trial whose call never came up frees the person
// at once. There is no cooldown beyond that.
type trials struct {
	mu sync.Mutex
	// calls is the trial call of each account; "" while it is being
	// placed.
	calls map[int64]string
}

// reserve takes the account's place for a new trial. alive says whether a
// call still rings or runs; a trial whose call is gone frees the place.
// It answers false while the account's trial still rings, runs or is
// being placed.
func (t *trials) reserve(account int64, alive func(callID string) bool) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.calls == nil {
		t.calls = map[int64]string{}
	}
	if id, busy := t.calls[account]; busy && (id == "" || alive(id)) {
		return false
	}
	t.calls[account] = ""
	return true
}

// placed notes the call of the account's trial.
func (t *trials) placed(account int64, callID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.calls[account] = callID
}

// failed frees the account's place after a trial that never came up.
func (t *trials) failed(account int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.calls, account)
}
