package engine

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// waitThenAnnounce puts the caller into a holding bridge with music, as a
// queue does, and after a second lets them go to an announcement.
type waitThenAnnounce struct{}

func (waitThenAnnounce) Name() string                               { return "wait" }
func (waitThenAnnounce) Event(c *Call, leg *Leg, ev asterisk.Event) {}
func (waitThenAnnounce) Leave(c *Call)                              {}
func (waitThenAnnounce) Enter(c *Call) {
	if err := c.WaitWithMusic(""); err != nil {
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
		return
	}
	c.After("go", time.Second)
}
func (waitThenAnnounce) Timer(c *Call, name string) {
	c.ReleaseHold()
	c.Enter(&announce{media: "sound:bye"})
}

func waitingCall(t *testing.T, leave time.Duration) (*harness, *fake.Phone) {
	t.Helper()
	dests := NewDestinations(30 * time.Second)
	dests.Register("wait", ResolverFunc(func(c *Call, ref Ref) (Application, error) { return waitThenAnnounce{}, nil }))
	r := &Routing{
		Plan:   germany(t),
		Trunks: map[string]Trunk{"1": {ID: "1", Enabled: true, Inbound: true, InboundFormat: numbering.FormatE164, InboundSource: "request_uri"}},
		DIDs: map[string]DID{"+493023125005": {Number: "+493023125005", TrunkID: "1", DepartmentID: "d1",
			Destination: Ref{Kind: "wait", ID: "1"}}},
	}
	h := newHarnessWith(t, fake.Options{HoldLeaveDelay: leave}, func(c *Config) { c.Routing, c.Destinations = StaticRouting{R: r}, dests })
	carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
	carrier.CallIn("+493023125005", asterisk.Party{Number: "+493023125100"}, nil)
	h.settle()
	return h, carrier
}

func played(h *harness) []string {
	var out []string
	for _, a := range h.ast.Actions() {
		if strings.HasPrefix(a, "play ") {
			out = append(out, a)
		}
	}
	return out
}

// The next application starts once the caller is out of the destroyed
// holding bridge (#1643); when Asterisk never says so, it starts after
// holdLeaveWait all the same, and a caller who hangs up in between ends
// the call.
func TestTheNextApplicationWaitsForTheCallerToLeaveTheHoldingBridge(t *testing.T) {
	t.Run("the leave comes", func(t *testing.T) {
		h, _ := waitingCall(t, 300*time.Millisecond)
		h.advance(time.Second + 200*time.Millisecond)
		if p := played(h); len(p) != 0 {
			t.Fatalf("played while the caller was still in the holding bridge: %v", p)
		}
		h.advance(200 * time.Millisecond)
		if p := played(h); len(p) != 1 || strings.HasSuffix(p[0], " lost") {
			t.Fatalf("the announcement did not start once the caller left: %v", p)
		}
		h.advance(5 * time.Second)
		h.assertClean()
	})
	t.Run("the leave never comes", func(t *testing.T) {
		h, _ := waitingCall(t, time.Hour)
		h.advance(time.Second + holdLeaveWait - 100*time.Millisecond)
		if p := played(h); len(p) != 0 {
			t.Fatalf("played before the wait was over: %v", p)
		}
		h.advance(200 * time.Millisecond)
		if p := played(h); len(p) != 1 {
			t.Fatalf("the announcement did not start after the longest wait: %v", p)
		}
	})
	t.Run("the caller hangs up", func(t *testing.T) {
		h, carrier := waitingCall(t, time.Hour)
		h.advance(time.Second + 500*time.Millisecond)
		carrier.HangUp()
		h.advance(5 * time.Second)
		if p := played(h); len(p) != 0 {
			t.Fatalf("played to a caller who hung up: %v", p)
		}
		rec, _ := h.journal.Get("c1")
		if rec.EndedAt.IsZero() || !slices.Contains([]EndedBy{EndedByCaller}, rec.EndedBy) {
			t.Fatalf("the call did not end by the caller: %+v", rec)
		}
	})
}
