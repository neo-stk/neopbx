package sipws

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/session"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The person signed out during their emergency call and the browser is killed
// or loses power: the server ends the session by itself, two minutes after
// its socket went or as soon as the call is over, also after a start (#2598).
func TestTheServerEndsASessionWhosePageWasKilled(t *testing.T) {
	onCall := map[string]engine.EmergencyDevice{"web1": {OnCall: true, SIPCalls: []string{"k"}}}
	for _, c := range []struct {
		name string
		// up is how long the server runs already, over when the call ends
		up, over time.Duration
		// end is when the session has to be gone, counted from the kill
		end time.Duration
	}{
		{"the call goes on", time.Hour, time.Hour, endingGone},
		{"the call ends", time.Hour, 30 * time.Second, 30 * time.Second},
		{"the server started since and the call goes on", 0, time.Hour, endingGone},
		{"the server started since and has no such call", 0, 0, endingStart},
	} {
		t.Run(c.name, func(t *testing.T) {
			var clock atomic.Int64
			begin := time.Date(2026, 12, 25, 20, 0, 0, 0, time.UTC)
			clock.Store(begin.UnixNano())
			r := newRigWith(t, func() time.Time { return time.Unix(0, clock.Load()) })
			calls := &hangUps{}
			r.proxy.EndCallsThrough(calls)
			r.sessions.signOut("web1")
			gone := map[int64]time.Time{}
			for after := time.Duration(0); ; after += endingEvery {
				clock.Store(begin.Add(c.up + after).UnixNano())
				if calls.setEmergency(onCall); after >= c.over {
					calls.setEmergency(nil)
				}
				r.proxy.endSessions(context.Background(), gone)
				if r.sessions.endedForGood() {
					if after != c.end {
						t.Fatalf("ended after %v, want %v", after, c.end)
					}
					return
				}
				if after > c.end {
					t.Fatalf("still there after %v", after)
				}
			}
		})
	}
}

// While the call is up its page may open the socket of its device again, and
// of no other one; the socket starts nothing new from its first message on.
// The session ends with the call.
func TestASessionThatIsEndingCarriesItsEmergencyCallAlone(t *testing.T) {
	r := newRig(t)
	r.devices.AddClient(1, "desktop", "web9", "201", "Ada Lang", "pw-9")
	calls := &hangUps{}
	calls.setEmergency(map[string]engine.EmergencyDevice{"web1": {OnCall: true, SIPCalls: []string{"k"}}})
	r.proxy.EndCallsThrough(calls)
	c, _ := r.dial("account-1", "web1")
	waitFor(t, func() bool { return r.proxy.Open() == 1 })
	r.sessions.signOut("web1")
	staysOpen(t, r, c)

	// From Wi-Fi to mobile data
	_ = c.CloseNow()
	waitFor(t, func() bool { return r.proxy.Open() == 0 })
	if _, status := r.dial("account-1", "web9"); status != 401 {
		t.Errorf("another device of the person: status %d", status)
	}
	c, status := r.dial("account-1", "web1")
	if status != 101 {
		t.Fatalf("the device of the call: status %d", status)
	}
	send(t, c, request("INVITE", "<sip:202@pbx.example>"))
	if got := next(t, c); !strings.HasPrefix(got, "SIP/2.0 403 ") {
		t.Fatalf("a new call was answered %q", got)
	}
	staysOpen(t, r, c)
	if r.sessions.endedForGood() {
		t.Fatal("the session ended during the call")
	}
	calls.setEmergency(nil)
	if code := closeCode(t, c); code != CloseSignedOut {
		t.Errorf("close %d, want %d", code, CloseSignedOut)
	}
	waitFor(t, r.sessions.endedForGood)
	if _, status := r.dial("account-1", "web1"); status != 401 {
		t.Errorf("after the call: status %d", status)
	}
}

// takingOver is an engine that does something right after an answer.
type takingOver struct {
	hangUps
	then atomic.Pointer[func()]
}

func (e *takingOver) EmergencyDevices(ctx context.Context) (map[string]engine.EmergencyDevice, error) {
	got, err := e.hangUps.EmergencyDevices(ctx)
	if f := e.then.Swap(nil); f != nil {
		(*f)()
	}
	return got, err
}

// The server starts during the call: the page's socket may be back before the
// engine has the call, and stays until then.
func TestTheSocketOfAnEndingSessionWaitsForTheEngineAfterAStart(t *testing.T) {
	var ahead atomic.Int64
	r := newRigWith(t, func() time.Time { return time.Now().Add(time.Duration(ahead.Load())) })
	calls := &takingOver{}
	r.proxy.EndCallsThrough(calls)
	r.sessions.signOut("web1")
	c, status := r.dial("account-1", "web1")
	if status != 101 {
		t.Fatalf("status %d", status)
	}
	staysOpen(t, r, c)
	if r.sessions.endedForGood() {
		t.Fatal("the session ended before the engine could say anything")
	}
	// The engine takes the call over just after it answered that it has none, and
	// that is when its time after the start ends
	took := make(chan struct{})
	then := func() {
		calls.setEmergency(map[string]engine.EmergencyDevice{"web1": {OnCall: true, SIPCalls: []string{"k"}}})
		ahead.Store(int64(endingStart))
		close(took)
	}
	calls.then.Store(&then)
	<-took
	staysOpen(t, r, c)
	calls.setEmergency(nil)
	if code := closeCode(t, c); code != CloseSignedOut {
		t.Errorf("close %d, want %d", code, CloseSignedOut)
	}
	waitFor(t, r.sessions.endedForGood)
}

// Somebody signs out as they dial: the engine does not have the call yet, and
// the session still has to carry it.
func TestASignOutWhileDialingCountsAsOneDuringTheCall(t *testing.T) {
	r := newRig(t)
	r.proxy.EndCallsThrough(&hangUps{})
	person := &authn.Principal{Account: authn.Account{ID: 1}, Session: &session.Session{ID: 11}}
	c, _ := r.dial("account-1", "web1")
	waitFor(t, func() bool { return r.proxy.Open() == 1 })
	if device, ok := r.proxy.onEmergency(t.Context(), person); ok {
		t.Fatalf("without a call: %q", device)
	}
	invite := request("INVITE", "<sip:112@pbx.example>")
	send(t, c, invite)
	r.waitArrived(invite)
	if device, ok := r.proxy.onEmergency(t.Context(), person); !ok || device != "web1" {
		t.Fatalf("as they dial: %q %v", device, ok)
	}
	toBrowser(t, r, "SIP/2.0 486 Busy Here\r\nCall-ID: k\r\nCSeq: 1 INVITE\r\n\r\n")
	next(t, c)
	if device, ok := r.proxy.onEmergency(t.Context(), person); ok {
		t.Fatalf("after its end: %q", device)
	}
}
