//go:build calls

package calls_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
)

// lampServer is what a server runs beside its engine for the lamps of a
// bridge: the presence service on a store of its own, and the sharing.
type lampServer struct {
	bridge atomic.Pointer[bridges.Bridge]
	pres   *presence.Service
	share  *bridges.Presence
	pbx    atomic.Pointer[calls.PBX]

	mu     sync.Mutex
	online map[string]bool
}

func newLampServer(t *testing.T, b bridges.Bridge, exts []calls.Extension) *lampServer {
	t.Helper()
	ctx := context.Background()
	db := storetest.SQLite(t)
	if _, err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	insert := func(q string, args ...any) {
		t.Helper()
		now := store.TimeValue(time.Now())
		_, err := db.Exec(ctx, q, append(args, now, now)...)
		must(t, err)
	}
	insert(`INSERT INTO departments (id, name, created_at, updated_at) VALUES (2, 'Sales', ?, ?)`)
	for _, x := range exts {
		insert(`INSERT INTO extensions (id, number, department_id, name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`, x.ID, x.Number, x.DepartmentID, x.Name)
		for _, d := range x.Devices {
			insert(`INSERT INTO devices (id, extension_id, name, kind, sip_password, created_at, updated_at) VALUES (?, ?, 'Desk', 'softphone', 'x', ?, ?)`, d.ID, x.ID)
		}
	}
	l := &lampServer{online: map[string]bool{}, pres: presence.New(presence.Options{DB: db})}
	l.bridge.Store(&b)
	l.share = bridges.NewPresence(func(context.Context) (bridges.Sharing, error) {
		b := *l.bridge.Load()
		return bridges.Sharing{Bridges: []bridges.Bridge{b}, ServerID: string(b.Mode),
			Passwords: map[string]string{b.TrunkID(): bridgePassword}}, nil
	}, l.Port, bridges.MemoryInStore(db))
	l.pres.OnEntries(l.share.SetEntries)
	return l
}

func (l *lampServer) Port() asterisk.Port {
	if p := l.pbx.Load(); p != nil {
		return p.ARI()
	}
	return nil
}

func (l *lampServer) OnlineDevices() map[string]bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return maps.Clone(l.online)
}

func (l *lampServer) Changed() {}

func (l *lampServer) DevicesKnown() bool { return true }

// both hands a call event to the harness and to the presence service.
type both struct{ a, b engine.Sink }

func (s both) Publish(ev engine.LiveEvent) { s.a.Publish(ev); s.b.Publish(ev) }

func (l *lampServer) setup(exts []calls.Extension) func(*calls.Setup) {
	return func(s *calls.Setup) {
		s.Presence, s.Extensions = true, exts
		configure := s.Configure
		s.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
			h, _ := bridges.Hint(*l.bridge.Load(), false)
			cfg.BridgeHints = append(cfg.BridgeHints, h)
			return configure(p, cfg)
		}
		s.Observe = func(ev asterisk.Event) {
			if e, ok := ev.(asterisk.EndpointStateChange); ok {
				l.mu.Lock()
				l.online[e.Endpoint.Resource] = e.Endpoint.State == asterisk.EndpointOnline
				l.mu.Unlock()
			}
			l.pres.Observe(ev)
			l.share.Observe(ev)
		}
		s.Engine = func(_ *calls.PBX, cfg *engine.Config) { cfg.Sink = both{cfg.Sink, l.pres} }
	}
}

func (l *lampServer) run(ctx context.Context, p *calls.PBX) {
	l.pbx.Store(p)
	l.pres.Attach(l)
	go func() { _ = l.pres.Run(ctx) }()
	go l.share.Run(ctx)
}

// shares turns the switch of the server's bridge.
func (l *lampServer) shares(on bool) {
	b := *l.bridge.Load()
	b.SharePresence = on
	l.bridge.Store(&b)
	l.share.Reload()
}

// A key on Bernd's phone in Berlin shows whether Hanna in Hamburg is free,
// ringing or on a call: two servers, each with its engine, presence
// service and Asterisk (#445). Berlin shares nothing until its own switch
// is on, a number Hamburg does not expose never goes across, and nobody
// reaches another department's phone through a bridge's hint.
func TestAKeyShowsTheOtherServersExtension(t *testing.T) {
	t.Parallel()
	inHamburg := []calls.Extension{
		{ID: "1", Number: "201", Name: "Hanna Hamburg", DepartmentID: "1", Devices: []calls.Device{{ID: "1"}}},
		{ID: "2", Number: "202", Name: "Otto Hamburg", DepartmentID: "1", Devices: []calls.Device{{ID: "2"}}},
	}
	inBerlin := []calls.Extension{
		{ID: "1", Number: "301", Name: "Bernd Berlin", DepartmentID: "1", Devices: []calls.Device{{ID: "1"}}},
		{ID: "2", Number: "302", Name: "Sven Sales", DepartmentID: "2", Devices: []calls.Device{{ID: "2"}}},
	}
	toBerlin := newLampServer(t, bridges.Bridge{ID: 1, Mode: bridges.ModeAccept, Prefix: "8", Enabled: true, Inbound: true, Outbound: true,
		SharePresence: true, Exposed: "201"}, inHamburg)
	toHamburg := newLampServer(t, bridges.Bridge{ID: 1, Mode: bridges.ModeRegister, Username: "trk-b1", Prefix: "9", Enabled: true,
		Inbound: true, Outbound: true}, inBerlin)
	hamburg, berlin := startBridgedAs(t, nil, toBerlin.setup(inHamburg), toHamburg.setup(inBerlin))
	run, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	toBerlin.run(run, hamburg)
	toHamburg.run(run, berlin)
	ctx, cancel := context.WithTimeout(run, 45*time.Second)
	defer cancel()

	bernd, hanna := berlin.Phone("1"), hamburg.Phone("1")
	is := func(basic string) func(phonefarm.Presence) bool {
		return func(p phonefarm.Presence) bool { return p.Basic == basic }
	}
	there := subscribe(t, func() (*phonefarm.Subscription, error) { return bernd.SubscribePresence(ctx, "9201") })
	there.presence(ctx, "Hanna is free, not unknown", is("open"))
	key := subscribe(t, func() (*phonefarm.Subscription, error) { return bernd.SubscribeDialog(ctx, "9201") })
	key.dialog(ctx, "Hanna is free", dialogIs("terminated", "", false))

	out, err := bernd.Dial(ctx, "9201")
	must(t, err)
	in, err := hanna.WaitCall(ctx)
	must(t, err)
	must(t, in.Ring(ctx))
	shows := func(what, want string) {
		t.Helper()
		key.next(ctx, what, func(n phonefarm.Notification) bool { return n.DialogState() == want })
	}
	shows("Hanna's phone rings", "early")
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	shows("Hanna is on the call", "confirmed")
	must(t, out.Hangup(ctx))
	shows("the call ended", "terminated")

	// What nobody shares is never known on the other side.
	unknown := func(p *calls.PBX, number string) {
		t.Helper()
		states, err := p.ARI().DeviceStates(ctx)
		must(t, err)
		for _, s := range states {
			if s == astconf.BridgeStateName("b1", number) {
				t.Errorf("%s came across", number)
			}
		}
	}
	unknown(berlin, "202")
	unknown(hamburg, "301")

	// Berlin's switch: Hanna's key follows it on and off.
	back := subscribe(t, func() (*phonefarm.Subscription, error) { return hanna.SubscribePresence(ctx, "8301") })
	back.presence(ctx, "Berlin shares nothing", is("closed"))
	toHamburg.shares(true)
	back.presence(ctx, "Berlin shares Bernd", is("open"))
	toHamburg.shares(false)
	back.presence(ctx, "Berlin took it back", is("closed"))

	// The number a phone subscribes to is part of the hint, so only digits
	// reach it: Sven's phone is another department's.
	for _, target := range []string{"302", "9000&PJSIP/dev-2", "9000%26PJSIP/dev-2", "9000,CustomPresence:302"} {
		var se *phonefarm.StatusError
		if _, err := bernd.SubscribeDialog(ctx, target); !errors.As(err, &se) || se.Code != 404 {
			t.Errorf("a phone of department 1 subscribed to %s: %v", target, err)
		}
	}
	hamburg.AssertIdle(ctx)
	berlin.AssertIdle(ctx)
}

// Asterisk hands the server only so many texts of an endpoint, and none
// that is too long, whoever sends them (#2715): a flood of Hamburg's over
// the bridge does not reach Berlin's event path.
func TestAsteriskLimitsTheTextsOfABridge(t *testing.T) {
	t.Parallel()
	var texts, long, whole atomic.Int64
	hamburg, berlin := startBridgedAs(t, nil, nil, func(s *calls.Setup) {
		s.Observe = func(ev asterisk.Event) {
			if m, ok := ev.(asterisk.TextMessage); ok && m.Endpoint == "trk-b1" {
				texts.Add(1)
				switch {
				case m.Body == strings.Repeat("a", 1000):
					whole.Add(1)
				case m.Body != "one more" && !strings.HasPrefix(m.Body, "text "):
					long.Add(1)
				}
			}
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	// One of 1,000 bytes arrives as it is; one of more than 4,096 with its
	// headers, which are some hundred bytes, does not arrive at all
	for _, size := range []int{3900, 1000} {
		must(t, hamburg.ARI().SendMessage(ctx, "trk-b1", "sip:neopbx@neopbx.invalid", strings.Repeat("a", size)))
	}
	for whole.Load() == 0 {
		if ctx.Err() != nil {
			t.Fatal("a text of 1,000 bytes does not arrive")
		}
		time.Sleep(20 * time.Millisecond)
	}
	const sent = 600
	begin := time.Now()
	var wg sync.WaitGroup
	for w := range 10 {
		wg.Go(func() {
			for n := range sent / 10 {
				must(t, hamburg.ARI().SendMessage(ctx, "trk-b1", "sip:neopbx@neopbx.invalid", fmt.Sprintf("text %d of %d", n, w)))
			}
		})
	}
	wg.Wait()
	time.Sleep(time.Second)
	if n := long.Load(); n != 0 {
		t.Errorf("%d texts longer than Asterisk takes reached the server", n)
	}
	// 100 at once and 20 a second, and what may still be on its way
	most := int64(100 + 20*time.Since(begin).Seconds() + 1)
	if got := texts.Load(); got < 90 || got > most || most >= sent {
		t.Errorf("%d of %d texts reached the server, want at most %d", got, sent, most)
	}
	// The endpoint is not shut: a moment later it may send again
	time.Sleep(time.Second)
	before := texts.Load()
	must(t, hamburg.ARI().SendMessage(ctx, "trk-b1", "sip:neopbx@neopbx.invalid", "one more"))
	for texts.Load() == before {
		if ctx.Err() != nil {
			t.Fatal("no text arrives after the flood")
		}
		time.Sleep(20 * time.Millisecond)
	}
	berlin.AssertIdle(ctx)
}

// A text inside a call has the same limits (#2727): it goes on to the
// call's other side, over a bridge too. The call stays up.
func TestAsteriskLimitsTheTextsInACall(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: []calls.Extension{
		{ID: "alice", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1", SRTP: true}}},
		{ID: "bob", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1"}}},
	}})
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, "202")
	must(t, err)
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	if code, err := out.SendText(ctx, strings.Repeat("a", 4100)); err != nil || code != 413 {
		t.Errorf("a text that is too long: %d, %v; want 413", code, err)
	}
	const sent = 300
	begin, taken := time.Now(), 0
	for n := range sent {
		switch code, err := out.SendText(ctx, fmt.Sprintf("text %d", n)); {
		case err != nil:
			t.Fatal(err)
		case code == 202:
			taken++
		case code != 503:
			t.Fatalf("text %d was answered with %d", n, code)
		}
	}
	if most := int(100 + 20*time.Since(begin).Seconds() + 1); taken < 90 || taken > most || most >= sent {
		t.Errorf("%d of %d texts were taken, want at most %d", taken, sent, most)
	}
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, in.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	must(t, out.Hangup(ctx))
	if _, err := pbx.WaitEnded(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	pbx.AssertIdle(ctx)
}

// Texts inside a call and the lamps' texts, which are outside of calls, do not
// use up each other's allowance on a bridge (#2762): while a phone floods a
// call with texts every lamp state arrives at once, and while lamp states
// flood the bridge a text inside the call still arrives.
func TestTextsInACallLeaveTheLampsOfABridgeAlone(t *testing.T) {
	t.Parallel()
	var lamps atomic.Int64
	hamburg, berlin := startBridgedAs(t, nil, nil, func(s *calls.Setup) {
		s.Observe = func(ev asterisk.Event) {
			if m, ok := ev.(asterisk.TextMessage); ok && m.Endpoint == "trk-b1" && strings.HasPrefix(m.Body, "lamp ") {
				lamps.Add(1)
			}
		}
	})
	ctx := berlin.Context()
	out, err := hamburg.Phone("h1").Dial(ctx, "8301")
	must(t, err)
	in, err := berlin.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	reaches := func(what string, want int, count func() int) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for count() < want {
			if time.Now().After(deadline) {
				t.Errorf("%d of %d %s arrived", count(), want, what)
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	lamp := func(n int) {
		var wg sync.WaitGroup
		for w := range 10 {
			wg.Go(func() {
				for i := range n / 10 {
					must(t, hamburg.ARI().SendMessage(ctx, "trk-b1", "sip:neopbx@neopbx.invalid", fmt.Sprintf("lamp %d of %d", i, w)))
				}
			})
		}
		wg.Wait()
	}
	inCall := func(word string) func() int {
		return func() int { return strings.Count(berlin.Phone("b1").Log(), word) }
	}

	refused := 0
	for n := range 300 {
		code, err := out.SendText(ctx, fmt.Sprintf("flood %d", n))
		must(t, err)
		if code == 503 {
			refused++
		}
	}
	if refused == 0 {
		t.Error("the flood inside the call was no flood")
	}
	reaches("texts of the flood", 80, inCall("flood "))
	lamp(90)
	reaches("lamp states", 90, func() int { return int(lamps.Load()) })

	// The other way round, once the call may send again
	time.Sleep(2 * time.Second)
	lamp(400)
	for n := range 20 {
		if code, err := out.SendText(ctx, fmt.Sprintf("again %d", n)); err != nil || code != 202 {
			t.Fatalf("a text inside the call: %d, %v", code, err)
		}
	}
	reaches("texts inside the call", 20, inCall("again "))
	if n := lamps.Load(); n >= 490 {
		t.Errorf("all %d lamp states arrived, so they were no flood", n)
	}
	must(t, out.HearsOnly(ctx, berlin.Phone("b1").Tone()))
	must(t, out.Hangup(ctx))
	if _, err := berlin.WaitEnded(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	hamburg.AssertIdle(ctx)
	berlin.AssertIdle(ctx)
}
