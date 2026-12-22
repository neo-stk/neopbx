package bridges

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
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
	// texts is how many the other servers sent.
	texts int64
}

func newSide(t *testing.T, list ...Bridge) *side {
	t.Helper()
	s := &side{now: time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)}
	s.ast = fake.New(clock.NewManual(s.now), fake.Options{})
	secrets := map[string]string{}
	for _, b := range list {
		secrets[b.TrunkID()] = "password of " + b.TrunkID()
	}
	s.p = NewPresence(func(context.Context) (Sharing, error) {
		return Sharing{Bridges: list, Passwords: secrets, ServerID: "here"}, nil
	}, func() asterisk.Port { return s.ast }, nil)
	s.p.now = func() time.Time { return s.now }
	return s
}

// proof is a text's first line, which differs each time.
var proof = regexp.MustCompile(`neopbx-presence 2 here \d+ [\w-]{43}`)

// messages are the texts this side sent since the last call.
func (s *side) messages(t *testing.T) (out []string) {
	t.Helper()
	log := s.ast.Actions()
	defer func() { s.read = len(log) }()
	for _, l := range log[s.read:] {
		if rest, ok := strings.CutPrefix(l, "message "); ok {
			out = append(out, proof.ReplaceAllString(rest, "neopbx-presence"))
		}
	}
	return out
}

// from is a text with lines as the server at the other end of an endpoint
// makes it.
func (s *side) from(endpoint, lines string) string {
	s.texts++
	return sign("password of "+trunkOf(endpoint), "there", s.now.UnixMilli()+s.texts, lines)
}

// hear hands a text to the side as Asterisk does.
func (s *side) hear(endpoint, body string) {
	s.p.Observe(asterisk.TextMessage{Endpoint: endpoint, Body: body})
	for {
		select {
		case m := <-s.p.inbox:
			s.p.takeAll(context.Background(), m)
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
	want := `trk-b1 sip:trk-b7@neopbx.invalid "neopbx-presence\n201 free\n202 free\n203 ringing\n204 busy\n205 busy"`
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
	if got := s.messages(t); len(got) != 1 || !strings.HasSuffix(got[0], `presence\n201 -\n202 busy"`) {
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
		{"trk-b2", s.from("trk-b2", "201 busy")}, {"trk-1", s.from("trk-1", "201 busy")}, {"dev-7", s.from("trk-b1", "201 busy")},
		{"trk-b9", s.from("trk-b9", "201 busy")}, {"trk-b1", "201 busy"}, {"trk-b1", s.from("trk-b1", "201 lunch\n2x1 busy\nfoo\n 201")},
	} {
		s.hear(m[0], m[1])
	}
	if got := s.states(t); len(got) != 1 || got[0] != "bridge-none" {
		t.Fatalf("states %v from texts that count for nothing", got)
	}
	s.hear("trk-b1", s.from("trk-b1", "201 busy\n202 free"))
	if d := s.ast.DeviceState("bridge-b1-201"); d != asterisk.DeviceInUse {
		t.Errorf("201 is %s", d)
	}
	s.hear("trk-b1", s.from("trk-b1", "201 ringing\n202 -"))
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
	s.hear("trk-b1", s.from("trk-b1", "201 free"))
	s.hear("trk-b2", s.from("trk-b2", "201 free"))
	s.p.Observe(asterisk.EndpointStateChange{Endpoint: asterisk.Endpoint{Tech: "PJSIP", Resource: "trk-b1", State: asterisk.EndpointOffline}})
	s.p.round(ctx)
	if s.ast.DeviceState("bridge-b2-201") != asterisk.DeviceNotInUse || len(s.states(t)) != 2 {
		t.Errorf("states %v after bridge 1 went", s.states(t))
	}
	// It is back and says so itself
	s.hear("trk-b1", s.from("trk-b1", "201 busy"))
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
		lines := make([]string, 50)
		for n := range lines {
			lines[n] = fmt.Sprintf("%d busy", 10000+50*i+n)
		}
		before := len(s.p.inbox)
		s.p.Observe(asterisk.TextMessage{Endpoint: "trk-b1", Body: s.from("trk-b1", strings.Join(lines, "\n"))})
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
	if _, ok := s.p.admit(asterisk.TextMessage{Endpoint: "trk-b1", Body: s.from("trk-b1", "10000 free")}); !ok {
		t.Error("the bridge stays shut after the flood")
	}
}

// A state counts only when the server the bridge was paired with made it,
// in every bridge mode (#2716): Asterisk knows two of the three by their
// address alone.
func TestAStateNeedsTheBridgesPassword(t *testing.T) {
	const password = "password of b1"
	for _, mode := range []string{ModeAccept, ModeRegister, ModeAddress} {
		b := Bridge{ID: 1, Mode: mode, Enabled: true}
		if mode != ModeAccept {
			b.PeerServerID = "there"
		}
		s := newSide(t, b, Bridge{ID: 2, Mode: mode, Enabled: true})
		s.p.round(context.Background())
		at := s.now.UnixMilli()
		busy := func() bool { return s.ast.DeviceState("bridge-b1-201") == asterisk.DeviceInUse }
		good := sign(password, "there", at, "201 free")
		refused := map[string]string{
			"no proof":                  "neopbx-presence 1\n201 busy",
			"an empty proof":            presenceHeader + "there 1 \n201 busy",
			"another password":          sign("password of b2", "there", at, "201 busy"),
			"no password":               sign("", "there", at, "201 busy"),
			"changed on the way":        strings.Replace(good, "free", "busy", 1),
			"its own text sent back":    sign(password, "here", at, "201 busy"),
			"made too long ago":         sign(password, "there", at-presenceSkew.Milliseconds()-1000, "201 busy"),
			"made in the future":        sign(password, "there", at+presenceSkew.Milliseconds()+1000, "201 busy"),
			"a time that does not read": presenceHeader + "there now x\n201 busy",
		}
		if mode != ModeAccept {
			refused["a third server"] = sign(password, "elsewhere", at, "201 busy")
		}
		for name, body := range refused {
			if s.hear("trk-b1", body); busy() {
				t.Errorf("%s: %s counts", mode, name)
			}
		}
		text := sign(password, "there", at, "201 busy")
		if s.hear("trk-b1", text); !busy() {
			t.Errorf("%s: the other server's own text does not count", mode)
		}
		s.hear("trk-b1", sign(password, "there", at+1, "201 free"))
		if s.hear("trk-b1", text); busy() {
			t.Errorf("%s: a copy of an old text counts", mode)
		}
	}
	// The network brings a text late: it counts once, for the numbers no
	// later text named, and not when it is much older
	s := newSide(t, Bridge{ID: 1, Enabled: true})
	s.p.round(context.Background())
	at := s.now.UnixMilli()
	late := sign(password, "there", at+1, "201 busy\n202 busy")
	s.hear("trk-b1", sign(password, "there", at+2, "202 free"))
	s.hear("trk-b1", late)
	if s.ast.DeviceState("bridge-b1-201") != asterisk.DeviceInUse || s.ast.DeviceState("bridge-b1-202") != asterisk.DeviceNotInUse {
		t.Errorf("after a late text: 201 %s, 202 %s", s.ast.DeviceState("bridge-b1-201"), s.ast.DeviceState("bridge-b1-202"))
	}
	s.hear("trk-b1", sign(password, "there", at+3, "201 -"))
	s.hear("trk-b1", late)
	s.hear("trk-b1", sign(password, "there", at+2-presenceLate.Milliseconds(), "201 busy"))
	if got := s.states(t); len(got) != 2 {
		t.Errorf("a copy or a much older text counts: %v", got)
	}
	// A bridge without a password takes and sends nothing
	s = newSide(t, Bridge{ID: 1, Mode: ModeAddress, Enabled: true, Inbound: true, SharePresence: true})
	source := s.p.source
	s.p.source = func(ctx context.Context) (Sharing, error) {
		out, err := source(ctx)
		out.Passwords = nil
		return out, err
	}
	s.p.SetEntries(people())
	s.p.round(context.Background())
	s.hear("trk-b1", sign("", "there", s.now.UnixMilli(), "201 busy"))
	if got := s.messages(t); len(got) != 0 || len(s.states(t)) != 1 {
		t.Errorf("without a password: sent %q, states %v", got, s.states(t))
	}
}

// brokenMemory saves nothing.
type brokenMemory struct{ PresenceMemory }

func (brokenMemory) Save(context.Context, map[string]int64) error { return errors.New("disk full") }

// A text counts once across a restart of the server too (#2726): the one
// that came before does not count again, a new one does, also when the
// other server's clock is behind.
func TestACopyOfAStateDoesNotCountAfterARestart(t *testing.T) {
	ctx := context.Background()
	db := storetest.SQLite(t)
	if _, err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	const password = "password of b1"
	busy := func(s *side) bool { return s.ast.DeviceState("bridge-b1-201") == asterisk.DeviceInUse }
	start := func(memory PresenceMemory) *side {
		s := newSide(t, Bridge{ID: 1, Enabled: true})
		s.p.memory = memory
		s.p.round(ctx)
		return s
	}
	s := start(MemoryInStore(db))
	at := s.now.Add(-4 * time.Minute).UnixMilli()
	text := sign(password, "there", at, "201 busy")
	if s.hear("trk-b1", text); !busy(s) {
		t.Fatal("the text does not count at all")
	}
	s.hear("trk-b1", sign(password, "there", at+1, "201 free"))

	s = start(MemoryInStore(db))
	if s.hear("trk-b1", text); busy(s) {
		t.Error("the old text counts again after the restart")
	}
	next := sign(password, "there", at+2, "201 busy")
	s.p.memory = brokenMemory{s.p.memory}
	if s.hear("trk-b1", next); busy(s) {
		t.Error("a text counts whose time was not saved")
	}
	s = start(MemoryInStore(db))
	if s.hear("trk-b1", next); !busy(s) {
		t.Error("a new text does not count after the restart")
	}
}

// Two servers that ran with a clock far ahead share states again once their
// clocks are right, although the time saved is still ahead.
func TestStatesCountAgainAfterTheClocksWereSetBack(t *testing.T) {
	ctx := context.Background()
	db := storetest.SQLite(t)
	if _, err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	const password = "password of b1"
	busy := func(s *side) bool { return s.ast.DeviceState("bridge-b1-201") == asterisk.DeviceInUse }
	start := func() *side {
		s := newSide(t, Bridge{ID: 1, Enabled: true})
		s.p.memory = MemoryInStore(db)
		s.p.round(ctx)
		return s
	}
	s := start()
	text := sign(password, "there", s.now.UnixMilli(), "201 busy")
	if err := MemoryInStore(db).Save(ctx, map[string]int64{"b1": s.now.Add(24 * time.Hour).UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	s = start()
	if s.hear("trk-b1", text); !busy(s) {
		t.Error("no text counts until the clocks are where they were")
	}
	// The time saved is the right one now: a copy does not count
	s = start()
	if s.hear("trk-b1", text); busy(s) {
		t.Error("the text counts again after the restart")
	}
}

// A text that comes before the bridges were read, at the start or after a
// change, counts once they are: the other server thinks it arrived and says
// the same only a minute later.
func TestATextThatComesBeforeTheBridgesAreReadCounts(t *testing.T) {
	ctx := context.Background()
	state := func(s *side, id string) asterisk.DeviceState { return s.ast.DeviceState("bridge-" + id + "-201") }
	s := newSide(t, Bridge{ID: 1, Enabled: true})
	s.hear("trk-b1", s.from("trk-b1", "201 free"))
	s.hear("trk-b1", s.from("trk-b1", "201 ringing"))
	s.p.round(ctx)
	if got := state(s, "b1"); got != asterisk.DeviceRinging {
		t.Errorf("after the start the lamp says %q, want ringing", got)
	}

	// A bridge added since the last reading; the old one goes on meanwhile
	source := s.p.source
	s.p.source = func(ctx context.Context) (Sharing, error) {
		out, err := source(ctx)
		b := Bridge{ID: 2, Enabled: true}
		out.Bridges, out.Passwords["b2"] = append(out.Bridges, b), "password of b2"
		return out, err
	}
	s.p.Reload()
	text := s.from("trk-b2", "201 busy")
	s.hear("trk-b2", text)
	s.p.round(ctx)
	if got := state(s, "b2"); got != asterisk.DeviceInUse {
		t.Errorf("the lamp of a new bridge says %q, want busy", got)
	}
	s.hear("trk-b1", s.from("trk-b1", "201 busy"))
	if got := state(s, "b1"); got != asterisk.DeviceInUse {
		t.Errorf("a text after the reading: %q", got)
	}

	// What waits is bounded, and one of no bridge does not count
	s.p.Reload()
	for range 3 * maxHeld {
		s.hear("trk-b9", s.from("trk-b9", "201 busy"))
	}
	if len(s.p.held) != maxHeld || s.p.warned["b9"].IsZero() {
		t.Errorf("%d texts wait, want %d; the log said so at %v", len(s.p.held), maxHeld, s.p.warned["b9"])
	}
	s.p.round(ctx)
	if got := state(s, "b9"); len(s.p.held) != 0 || got == asterisk.DeviceInUse {
		t.Errorf("%d texts wait after the reading, the unknown bridge says %q", len(s.p.held), got)
	}
}

// Two states of one extension that follow at once both arrive, in their
// order: each text has a time of its own, also within a millisecond.
func TestTwoStatesInOneMomentBothCount(t *testing.T) {
	ctx := context.Background()
	b := Bridge{ID: 1, Enabled: true, Inbound: true, SharePresence: true}
	sender, taker := newSide(t, b), newSide(t, b)
	sharing := taker.p.source
	taker.p.source = func(ctx context.Context) (Sharing, error) {
		out, err := sharing(ctx)
		out.ServerID = "there"
		return out, err
	}
	taker.p.round(ctx)
	entry := presence.Entry{Number: "201", DepartmentID: 1, Status: presence.StatusAvailable, Line: presence.LineIdle}
	for _, step := range []struct {
		line string
		want asterisk.DeviceState
	}{{presence.LineIdle, asterisk.DeviceNotInUse}, {presence.LineRinging, asterisk.DeviceRinging}, {presence.LineInCall, asterisk.DeviceInUse}} {
		entry.Line = step.line
		sender.p.SetEntries([]presence.Entry{entry})
		sender.p.round(ctx)
		log := sender.ast.Actions()
		_, quoted, _ := strings.Cut(log[len(log)-1], `.invalid `)
		sent, err := strconv.Unquote(quoted)
		if err != nil {
			t.Fatalf("no text went out: %v", log)
		}
		taker.hear("trk-b1", sent)
		if got := taker.ast.DeviceState("bridge-b1-201"); got != step.want {
			t.Errorf("the lamp says %q, want %q", got, step.want)
		}
	}
}

// What waits for the bridges keeps its order behind what came before, and
// only a bridge's texts wait: no other line or phone, and no other bridge,
// takes their places.
func TestTheTextsThatWaitKeepTheirOrderAndTheirPlaces(t *testing.T) {
	ctx := context.Background()
	state := func(s *side, id string) asterisk.DeviceState { return s.ast.DeviceState("bridge-" + id + "-201") }
	text := func(id, lines string, s *side) asterisk.TextMessage {
		return asterisk.TextMessage{Endpoint: "trk-" + id, Body: s.from("trk-"+id, lines)}
	}
	s := newSide(t, Bridge{ID: 1, Enabled: true}, Bridge{ID: 2, Enabled: true})
	s.p.round(ctx)
	s.hear("trk-b1", s.from("trk-b1", "201 free"))

	// One text is taken but not read yet when a bridge changes
	s.p.Observe(text("b1", "201 busy", s))
	s.p.Reload()
	s.p.Observe(text("b1", "201 -", s))
	s.p.round(ctx)
	s.hear("trk-b2", s.from("trk-b2", "202 free")) // empties the inbox
	if got := state(s, "b1"); got == asterisk.DeviceInUse {
		t.Error("the older text counts after the later one that took the number back")
	}

	// The bridges are read before the connection to Asterisk is there: what
	// comes then waits behind what waits already
	port := s.p.port
	s.p.port = func() asterisk.Port { return nil }
	s.p.Reload()
	s.p.Observe(text("b1", "201 busy", s))
	s.p.round(ctx)
	s.hear("trk-b1", s.from("trk-b1", "201 -"))
	s.p.port = port
	s.p.round(ctx)
	if got := state(s, "b1"); got == asterisk.DeviceInUse {
		t.Error("the text that waited counts after the later one")
	}

	s.p.Reload()
	for range 2 * maxHeld {
		s.p.Observe(asterisk.TextMessage{Endpoint: "dev-1", Body: presenceHeader + "x"})
		s.p.Observe(asterisk.TextMessage{Endpoint: "trk-1", Body: presenceHeader + "x"})
		s.p.Observe(asterisk.TextMessage{Endpoint: "trk-b1", Body: presenceHeader + "x"})
	}
	s.p.Observe(text("b2", "201 ringing", s))
	if len(s.p.held) != maxHeld+1 {
		t.Errorf("%d texts wait, want those of the two bridges only", len(s.p.held))
	}
	s.p.round(ctx)
	if got := state(s, "b2"); got != asterisk.DeviceRinging {
		t.Errorf("the text of a bridge found no place: %q", got)
	}
}
