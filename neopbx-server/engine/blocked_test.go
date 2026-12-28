package engine

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// TestFromABlockedAddressAPhoneMakesItsOwnEmergencyCallsAlone: the server has
// a site in Austria, so Asterisk lets the numbers of both countries through
// from a blocked address. A phone in Germany reaches 112 and not extension
// 133, one at the site reaches 133. The call stays where it went: nobody
// transfers or moves it, and it is noted with its address.
func TestFromABlockedAddressAPhoneMakesItsOwnEmergencyCallsAlone(t *testing.T) {
	const blocked = "192.0.2.66"
	r := &Routing{
		Plan:              germany(t),
		Trunks:            map[string]Trunk{"1": {ID: "1", Name: "Carrier A", Enabled: true, Outbound: true, MainNumber: "+493023125000"}},
		Emergency:         EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"},
		DepartmentCountry: map[string]string{"d1": "AT"},
	}
	var noted []BlockedCall
	h := newHarness(t, func(c *Config) {
		c.Routing = StaticRouting{R: r}
		c.Pickup.Code = "*20*"
		c.FromBlocked = func(dev Device, source string) (string, bool) {
			switch {
			case dev.Web:
				return "", true
			case source == blocked+":5060":
				return blocked, true
			}
			return "", false
		}
		c.BlockedCall = func(b BlockedCall) { noted = append(noted, b) }
	})
	alice := h.user("alice", "201", "Alice")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	v1 := h.device(h.user("vienna", "202", "Vienna"), "v1", fake.Behaviour{AnswerAfter: time.Second})
	h.dir.AddDevice(Device{ID: "v1", ExtensionID: "vienna", Name: "v1", Country: "AT", EmergencyDepartment: "d1", AtSite: true})
	h.device(h.user("desk", "133", "Front desk"), "d1", fake.Behaviour{AnswerAfter: time.Second})
	carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	from := func(p *fake.Phone, number string) { p.DialFrom("neopbx-devices", number, "device", blocked+":5060") }
	step := TraceStep{Kind: TraceBlockedAddress, Target: Ref{Kind: TargetAddress, ID: blocked}}
	traced := func(rec CallRecord) bool {
		return slices.ContainsFunc(rec.Trace, func(s TraceStep) bool { return s.Kind == step.Kind && s.Target == step.Target })
	}

	for i, number := range []string{"133", "202", "*20*202", "#31#202"} {
		from(a1, number)
		h.advance(2 * time.Second)
		h.settle()
		if rec := h.call("c" + string(rune('1'+i))); rec.Outcome != OutcomeBarred || rec.Emergency || !rec.AnsweredAt.IsZero() || !traced(rec) {
			t.Errorf("%s: %+v", number, rec)
		}
	}
	if len(noted) != 0 || len(carrier.Dials()) != 0 {
		t.Fatalf("noted %v, the carrier got %v", noted, carrier.Dials())
	}

	from(v1, "133")
	h.advance(2 * time.Second)
	if rec := h.call("c5"); !rec.Emergency || !traced(rec) || !v1.TalksTo(carrier) {
		t.Fatalf("133 at the site: %+v", rec)
	}
	v1.HangUp()
	h.settle()

	from(a1, "112")
	h.advance(2 * time.Second)
	if rec := h.call("c6"); !rec.Emergency || !a1.TalksTo(carrier) {
		t.Fatalf("112: %+v", rec)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.eng.Transfer(ctx, "c6", alice.ID, "202"); !errors.Is(err, ErrFromBlocked) {
		t.Errorf("a transfer: %v", err)
	}
	if _, err := h.eng.MoveCall(ctx, MoveRequest{CallID: "c6", ExtensionID: alice.ID}); !errors.Is(err, ErrNotMovable) {
		t.Errorf("a move: %v", err)
	}
	if !a1.TalksTo(carrier) {
		t.Error("the call did not stay")
	}
	a1.HangUp()
	h.settle()
	want := []BlockedCall{{CallID: "c5", Address: blocked, Extension: "202", Number: "133"}, {CallID: "c6", Address: blocked, Extension: "201", Number: "112"}}
	if !slices.Equal(noted, want) {
		t.Errorf("noted %+v, want %+v", noted, want)
	}

	// Nobody knows where the web caller called from: 112 goes out all the same,
	// an ordinary call does not
	w1 := h.device(alice, "w1", fake.Behaviour{})
	h.dir.AddDevice(Device{ID: "w1", ExtensionID: alice.ID, Name: "w1", Web: true})
	w1.DialFrom("neopbx-devices", "202", "device", "127.0.0.1:40000")
	h.advance(2 * time.Second)
	if rec := h.call("c7"); rec.Outcome != OutcomeBarred || rec.Emergency || traced(rec) {
		t.Errorf("202 from nobody knows where: %+v", rec)
	}
	w1.DialFrom("neopbx-devices", "112", "device", "127.0.0.1:40000")
	h.advance(2 * time.Second)
	if rec := h.call("c8"); !rec.Emergency || !w1.TalksTo(carrier) || len(noted) != 2 {
		t.Errorf("112 from nobody knows where: %+v, noted %+v", rec, noted)
	}
	w1.HangUp()
	h.settle()

	// From anywhere else it is an ordinary call
	a1.DialFrom("neopbx-devices", "133", "device", "198.51.100.7:5060")
	h.advance(2 * time.Second)
	if rec := h.call("c9"); rec.AnsweredAt.IsZero() || traced(rec) {
		t.Errorf("133 from another address: %+v", rec)
	}
	a1.HangUp()
	h.settle()
	h.assertClean()
}
