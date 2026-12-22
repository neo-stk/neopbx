package bridges

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
)

func people() []presence.Entry {
	return []presence.Entry{
		{Number: "201", Name: "Hanna Hamburg", DepartmentID: 1, Status: presence.StatusAvailable, Line: presence.LineIdle},
		{Number: "202", Name: "Otto Offline", DepartmentID: 1, Status: "lunch", StatusMessage: "Back at one", Line: presence.LineOffline},
		{Number: "203", Name: "Rita Ringing", DepartmentID: 1, Status: presence.StatusAvailable, Line: presence.LineRinging, Ringing: true},
		{Number: "204", Name: "Berta Busy", DepartmentID: 1, Status: presence.StatusAvailable, Line: presence.LineInCall, Ringing: true},
		{Number: "205", Name: "Dora Disturb", DepartmentID: 1, Status: presence.StatusDND, Line: presence.LineIdle},
		{Number: "206", Name: "Hugo Hidden", DepartmentID: 1, Status: presence.StatusAvailable, Line: presence.LineInCall, Hidden: true},
		{Number: "301", Name: "Sven Sales", DepartmentID: 2, Status: presence.StatusAvailable, Line: presence.LineInCall},
	}
}

// A bridge shares nothing until it is turned on, then one of three states
// for each extension it reaches: those exposed, of its department, and in
// multi-company mode nothing without a department (#445). One hidden in the
// phonebook is shared only when its own number is in the list.
func TestABridgeSharesOnlyTheStatesOfWhatItReaches(t *testing.T) {
	two := int64(2)
	on := Bridge{ID: 1, Enabled: true, Inbound: true, SharePresence: true}
	with := func(fn func(*Bridge)) Bridge { b := on; fn(&b); return b }
	everyone := map[string]string{"201": "free", "202": "free", "203": "ringing", "204": "busy", "205": "busy", "301": "busy"}
	for name, tc := range map[string]struct {
		b     Bridge
		multi bool
		want  map[string]string
	}{
		"off by default":                {with(func(b *Bridge) { b.SharePresence = false }), false, nil},
		"a bridge that is off":          {with(func(b *Bridge) { b.Enabled = false }), false, nil},
		"one that takes no calls":       {with(func(b *Bridge) { b.Inbound = false }), false, nil},
		"every extension":               {on, false, everyone},
		"the exposed numbers":           {with(func(b *Bridge) { b.Exposed = "203-204" }), false, map[string]string{"203": "ringing", "204": "busy"}},
		"a hidden one in a range":       {with(func(b *Bridge) { b.Exposed = "205-206" }), false, map[string]string{"205": "busy"}},
		"a hidden one by its number":    {with(func(b *Bridge) { b.Exposed = "205-206,206" }), false, map[string]string{"205": "busy", "206": "busy"}},
		"its department":                {with(func(b *Bridge) { b.DepartmentID = &two }), true, map[string]string{"301": "busy"}},
		"no department, many companies": {on, true, nil},
	} {
		if got := shared(tc.b, tc.multi, people()); !maps.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
	var many []presence.Entry
	for i := range MaxSharedNumbers + 50 {
		many = append(many, presence.Entry{Number: fmt.Sprint(10000 + i), DepartmentID: 1})
	}
	if got := shared(on, false, many); len(got) != MaxSharedNumbers {
		t.Errorf("%d numbers shared, want at most %d", len(got), MaxSharedNumbers)
	}
}

type side struct {
	p    *Presence
	ast  *fake.Fake
	read int
	now  time.Time
}

func newSide(t *testing.T, list ...Bridge) *side {
	t.Helper()
	s := &side{now: time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)}
	s.ast = fake.New(clock.NewManual(s.now), fake.Options{})
	s.p = NewPresence(func(context.Context) ([]Bridge, bool, error) { return list, false, nil }, func() asterisk.Port { return s.ast })
	s.p.now = func() time.Time { return s.now }
	return s
}

// messages are the texts this side sent since the last call.
func (s *side) messages(t *testing.T) (out []string) {
	t.Helper()
	log := s.ast.Actions()
	defer func() { s.read = len(log) }()
	for _, l := range log[s.read:] {
		if rest, ok := strings.CutPrefix(l, "message "); ok {
			out = append(out, rest)
		}
	}
	return out
}

// hear hands a text to the side as Asterisk does.
func (s *side) hear(endpoint, body string) {
	s.p.Observe(asterisk.TextMessage{Endpoint: endpoint, Body: body})
	for {
		select {
		case m := <-s.p.inbox:
			s.p.take(context.Background(), m)
		default:
			return
		}
	}
}

func (s *side) states(t *testing.T) []string {
	t.Helper()
	names, err := s.ast.DeviceStates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return names
}

// The sharing side sends what changed and nothing that names a person or
// a status; everything goes out again every minute.
func TestSharedStatesNameNobody(t *testing.T) {
	ctx := context.Background()
	s := newSide(t, Bridge{ID: 1, Mode: ModeRegister, Username: "trk-b7", Enabled: true, Inbound: true, SharePresence: true, Exposed: "201-205"})
	s.p.SetEntries(people())
	s.p.round(ctx)
	first := s.messages(t)
	want := `trk-b1 sip:trk-b7@neopbx.invalid "neopbx-presence 1\n201 free\n202 free\n203 ringing\n204 busy\n205 busy"`
	if len(first) != 1 || first[0] != want {
		t.Fatalf("sent %q, want %q", first, want)
	}
	s.p.round(ctx)
	if again := s.messages(t); len(again) != 0 {
		t.Errorf("nothing changed and %q went out", again)
	}
	now := people()[1:]
	now[0].Line = presence.LineInCall
	s.p.SetEntries(now)
	s.p.round(ctx)
	if got := s.messages(t); len(got) != 1 || !strings.HasSuffix(got[0], `1\n201 -\n202 busy"`) {
		t.Errorf("after a call and an extension that is gone: %q", got)
	}
	s.now = s.now.Add(presenceEvery)
	s.p.round(ctx)
	if got := s.messages(t); len(got) != 1 || strings.Count(got[0], `\n`) != 4 {
		t.Errorf("a minute later: %q", got)
	}
}

// The other side sets one state per number, only from a bridge that is on
// and in the known form, and drops what is taken back or not sent again.
func TestTheOtherSideShowsWhatIsShared(t *testing.T) {
	ctx := context.Background()
	s := newSide(t, Bridge{ID: 1, Enabled: true}, Bridge{ID: 2})
	s.p.round(ctx)
	for _, m := range [][2]string{
		{"trk-b2", presenceHeader + "201 busy"}, {"trk-1", presenceHeader + "201 busy"}, {"dev-7", presenceHeader + "201 busy"},
		{"trk-b9", presenceHeader + "201 busy"}, {"trk-b1", "201 busy"}, {"trk-b1", presenceHeader + "201 lunch\n2x1 busy\nfoo\n 201"},
	} {
		s.hear(m[0], m[1])
	}
	if got := s.states(t); len(got) != 1 || got[0] != "bridge-none" {
		t.Fatalf("states %v from texts that count for nothing", got)
	}
	s.hear("trk-b1", presenceHeader+"201 busy\n202 free")
	if d := s.ast.DeviceState("bridge-b1-201"); d != asterisk.DeviceInUse {
		t.Errorf("201 is %s", d)
	}
	s.hear("trk-b1", presenceHeader+"201 ringing\n202 -")
	if got := s.states(t); len(got) != 2 || s.ast.DeviceState("bridge-b1-201") != asterisk.DeviceRinging {
		t.Errorf("states %v", got)
	}
	s.now = s.now.Add(presenceExpiry + time.Second)
	s.p.round(ctx)
	if got := s.states(t); len(got) != 1 {
		t.Errorf("states %v outlive the other side", got)
	}
}

// A bridge whose line goes takes its lamps along, and only its own; the
// lamps Asterisk kept from before go too, also when the first try to list
// them fails.
func TestNoLampOutlivesTheLine(t *testing.T) {
	ctx := context.Background()
	s := newSide(t, Bridge{ID: 1, Enabled: true}, Bridge{ID: 2, Enabled: true})
	if err := s.ast.SetDeviceState(ctx, "bridge-b1-209", asterisk.DeviceInUse); err != nil {
		t.Fatal(err)
	}
	refuse := true
	s.p.port = func() asterisk.Port { return brokenList{s.ast, &refuse} }
	s.p.round(ctx)
	refuse = false
	s.p.round(ctx)
	if got := s.states(t); len(got) != 1 {
		t.Errorf("states %v are from before", got)
	}
	s.hear("trk-b1", presenceHeader+"201 free")
	s.hear("trk-b2", presenceHeader+"201 free")
	s.p.Observe(asterisk.EndpointStateChange{Endpoint: asterisk.Endpoint{Tech: "PJSIP", Resource: "trk-b1", State: asterisk.EndpointOffline}})
	s.p.round(ctx)
	if s.ast.DeviceState("bridge-b2-201") != asterisk.DeviceNotInUse || len(s.states(t)) != 2 {
		t.Errorf("states %v after bridge 1 went", s.states(t))
	}
	// It is back and says so itself
	s.hear("trk-b1", presenceHeader+"201 busy")
	s.p.round(ctx)
	if s.ast.DeviceState("bridge-b1-201") != asterisk.DeviceInUse {
		t.Error("the bridge that is back has no lamp")
	}
}

// brokenList is an Asterisk that does not list its states while refuse.
type brokenList struct {
	*fake.Fake
	refuse *bool
}

func (b brokenList) DeviceStates(ctx context.Context) ([]string, error) {
	if *b.refuse {
		return nil, asterisk.ErrUnavailable
	}
	return b.Fake.DeviceStates(ctx)
}

// A flood from the other side is dropped before it is read, and a bridge
// keeps no more numbers than it may.
func TestAFloodOverABridgeIsDropped(t *testing.T) {
	s := newSide(t, Bridge{ID: 1, Enabled: true})
	s.p.round(context.Background())
	taken := 0
	for i := range 2000 {
		var b strings.Builder
		b.WriteString(strings.TrimSuffix(presenceHeader, "\n"))
		for n := range 50 {
			fmt.Fprintf(&b, "\n%d busy", 10000+50*i+n)
		}
		before := len(s.p.inbox)
		s.p.Observe(asterisk.TextMessage{Endpoint: "trk-b1", Body: b.String()})
		taken += len(s.p.inbox) - before
		s.hear("trk-b1", "")
	}
	if limit := presenceBurst/50 + 1; taken == 0 || taken > limit {
		t.Errorf("%d texts of a flood were read, want at most %d", taken, limit)
	}
	if got := len(s.states(t)) - 1; got != MaxSharedNumbers {
		t.Errorf("%d numbers kept, want %d", got, MaxSharedNumbers)
	}
	// A second later the bridge has a little of its budget again
	s.now = s.now.Add(time.Second)
	if !s.p.admit(asterisk.TextMessage{Endpoint: "trk-b1", Body: presenceHeader + "10000 free"}) {
		t.Error("the bridge stays shut after the flood")
	}
}
