package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// discordSource is a DiscordSource in memory: who may enter is a set of
// extensions and outside numbers, the PIN is plain.
type discordSource struct {
	mu       sync.Mutex
	channels map[string]DiscordChannel
	allowExt map[string]bool
	allowNum map[string]bool
	pin      string
	wrong    map[string]int
	admits   int
	// admitting runs while a caller is let in.
	admitting func()
}

func (s *discordSource) DiscordChannel(_ context.Context, id string) (DiscordChannel, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch, ok := s.channels[id]
	return ch, ok, nil
}

func (s *discordSource) Admit(_ context.Context, ch DiscordChannel, c DiscordCaller) (bool, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.admits++
	if s.admitting != nil {
		s.admitting()
	}
	if c.Internal {
		return s.allowExt[c.ExtensionID], "person " + c.ExtensionID, nil
	}
	return c.Number != "" && s.allowNum[c.Number], "", nil
}

func (s *discordSource) CheckPIN(_ context.Context, ch DiscordChannel, c DiscordCaller, pin string) (bool, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if pin == s.pin {
		return true, false, nil
	}
	s.wrong[c.Number]++
	return false, s.wrong[c.Number] >= 5, nil
}

func (s *discordSource) PINLocked(ch DiscordChannel, c DiscordCaller) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.wrong[c.Number] >= 5
}

// discordLink is the bot in a channel, in memory.
type discordLink struct {
	done    chan struct{}
	once    sync.Once
	mu      sync.Mutex
	callers [][]string
	closed  bool
	prompt  string
	humans  int
	// leave, when set, holds Close until it is closed: the bot takes a
	// moment to leave Discord.
	leave chan struct{}
	// rejoining is what Rejoining says.
	rejoining chan bool
	// people is what PeopleChanged says.
	people chan struct{}
	chat   *chat
	// yields is what GiveWay said.
	yields atomic.Bool
}

func (l *discordLink) Rejoining() <-chan bool { return l.rejoining }

func (l *discordLink) Address() string       { return "127.0.0.1:40000" }
func (l *discordLink) Session() string       { return "0f6c3b5e-1d2a-4b7c-9e8f-102030405060" }
func (l *discordLink) Done() <-chan struct{} { return l.done }
func (l *discordLink) EndPrompt() string     { return l.prompt }
func (l *discordLink) Humans() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.humans
}
func (l *discordLink) Callers(names []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.callers = append(l.callers, names)
}
func (l *discordLink) Close() {
	if l.leave != nil {
		<-l.leave
	}
	l.mu.Lock()
	l.closed = true
	l.mu.Unlock()
	l.once.Do(func() { close(l.done) })
}

// remove is the bot taken out of the channel on Discord's side.
func (l *discordLink) remove(prompt string) {
	l.prompt = prompt
	l.once.Do(func() { close(l.done) })
}

func (l *discordLink) isClosed() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.closed
}

// discordPeer opens links when the test lets it.
type discordPeer struct {
	mu    sync.Mutex
	opens int
	links []*discordLink
	fail  error
	// empty opens links to a channel with nobody in it.
	empty bool
	gate  chan struct{}
	// leave is given to every link the peer opens from now on.
	leave chan struct{}
	// joining counts the joins under way.
	joining int
	// chat is given to every link.
	chat *chat
	// onlySound is what the last Open was told.
	onlySound atomic.Bool
}

func (p *discordPeer) Open(ctx context.Context, ch DiscordChannel) (DiscordLink, error) {
	p.onlySound.Store(ch.OnlySound)
	p.mu.Lock()
	p.opens++
	gate, fail, leave := p.gate, p.fail, p.leave
	// Like the bridge, the bot is in one channel at a time: while an
	// earlier link is still joining or has not left, the channel is busy.
	busy := p.joining > 0
	for _, l := range p.links {
		if !l.isClosed() {
			busy = true
		}
	}
	if busy {
		p.mu.Unlock()
		return nil, errBusyHere
	}
	p.joining++
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.joining--
		p.mu.Unlock()
	}()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if fail != nil {
		return nil, fail
	}
	l := &discordLink{done: make(chan struct{}), humans: 2, leave: leave, rejoining: make(chan bool, 4), people: make(chan struct{}, 4), chat: p.chat}
	if p.empty {
		l.humans = 0
	}
	p.mu.Lock()
	p.links = append(p.links, l)
	p.mu.Unlock()
	return l, nil
}

var errBusyHere = errors.New("busy")

func (p *discordPeer) RefusalPrompt(err error) string {
	if errors.Is(err, errBusyHere) {
		return "discord.busy"
	}
	return "discord.unavailable"
}

func (p *discordPeer) link(i int) *discordLink {
	p.mu.Lock()
	defer p.mu.Unlock()
	if i >= len(p.links) {
		return nil
	}
	return p.links[i]
}

type discordWorld struct {
	*routingHarness
	src        *discordSource
	peer       *discordPeer
	mu         sync.Mutex
	spoken     []string
	joins      []string
	companions int
	// ring is how long the flow's step lets a call ring (ringingWorld).
	ring time.Duration
	// silent is a prompt the speaker has no sound for.
	silent string
}

// newDiscordWorld has a channel "Support" with the internal number 850,
// reached from outside on +493023125002.
func newDiscordWorld(t *testing.T, ch DiscordChannel) *discordWorld {
	t.Helper()
	w := &discordWorld{
		src: &discordSource{channels: map[string]DiscordChannel{ch.ID: ch}, allowExt: map[string]bool{"alice": true, "bob": true},
			allowNum: map[string]bool{"+494066969123": true}, pin: "582946", wrong: map[string]int{}},
		peer: &discordPeer{},
	}
	d := &Discord{Source: w.src, Peer: w.peer,
		Speak: func(c *Call, items ...Say) ([]string, error) {
			var media []string
			w.mu.Lock()
			defer w.mu.Unlock()
			for _, it := range items {
				if it.Key == w.silent && w.silent != "" {
					return nil, errors.New("no such sound")
				}
				w.spoken = append(w.spoken, it.Key)
				media = append(media, "sound:"+it.Key)
			}
			return media, nil
		},
		OnJoin: func(ch DiscordChannel, callID string, from Party) {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.joins = append(w.joins, callID)
		},
	}
	w.routingHarness = newRoutingHarness(t, func(r *Routing) {
		r.DIDs["+493023125002"] = DID{Number: "+493023125002", TrunkID: "1", DepartmentID: "d1", Destination: Ref{Kind: DestinationDiscordChannel, ID: ch.ID}}
		// Numbers of carrier A without a DID go to the channel too.
		t := r.Trunks["1"]
		t.Default = Ref{Kind: DestinationDiscordChannel, ID: ch.ID}
		r.Trunks["1"] = t
	})
	// The routing harness started its engine already: start it again
	// with Discord channels, the number 850 and a recorder that would
	// record every answered call.
	w.stopEngine()
	w.cfg.Discord = d
	w.cfg.Features = StaticFeatures{F: DefaultFeatures()}
	inner := w.cfg.Directory
	w.cfg.Directory = extraNumbers{Directory: inner, resolve: func(n string) (Ref, bool) {
		switch n {
		case ch.Number:
			return Ref{Kind: DestinationDiscordChannel, ID: ch.ID}, true
		case "859":
			// A flow's step (TestAFlowsStepGetsTheEnd)
			return Ref{Kind: "test_step", ID: "1"}, true
		}
		return Ref{}, false
	}}
	w.cfg.Companions = func(c *Call) []Companion {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.companions++
		return nil
	}
	w.startEngine()
	// Admission and the link's end run outside the engine's loop, so
	// Asterisk events can come in right after a sync.
	w.lenient = true
	return w
}

func supportChannel() DiscordChannel {
	return DiscordChannel{ID: "dc1", Number: "850", Name: "Support", DepartmentID: "d1"}
}

func (w *discordWorld) companionCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.companions
}

func (w *discordWorld) said() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.Join(w.spoken, " ")
}

// connected waits until the bot is in the channel.
func (w *discordWorld) connected() {
	w.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		w.settle()
		st, _ := w.eng.DiscordChannels(context.Background())
		if len(st) == 1 && st[0].Connected {
			return
		}
		if time.Now().After(deadline) {
			w.t.Fatalf("the bot did not connect: %+v", st)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (w *discordWorld) channels() []DiscordState {
	w.t.Helper()
	st, err := w.eng.DiscordChannels(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	return st
}

func (w *discordWorld) media() asterisk.ChannelID {
	for id := range w.ast.ExternalChannels() {
		return id
	}
	return ""
}

// Two callers share the channel: the bot joins once, both hear the channel
// and each other, the channel hears both until one mutes, the bot leaves
// with the last caller, and nothing is recorded.
func TestCallersShareADiscordChannelAndTheBotLeavesWithTheLast(t *testing.T) {
	w := newDiscordWorld(t, supportChannel())
	w.peer.gate = make(chan struct{})
	w.a1.Dial("850")
	w.until("alice to hear music while the bot connects", func() bool { return w.a1.Hears() == "moh" })
	if !strings.Contains(w.said(), "discord.connecting") {
		t.Fatalf("alice was not told the bot connects: %s", w.said())
	}
	close(w.peer.gate)
	w.connected()
	if got := w.a1.Audible(); !slices.Equal(got, []string{"external:127.0.0.1:40000"}) {
		t.Fatalf("alice hears %v, want the channel", got)
	}
	if got := w.ast.ExternalChannels()[w.media()]; got[1] != "slin16" {
		t.Fatalf("the channel's media is %v", got)
	}
	w.b1.Dial("850")
	w.until("bob to join", func() bool { st := w.channels(); return len(st) == 1 && len(st[0].Members) == 2 })
	if w.peer.opens != 1 {
		t.Fatalf("the bot joined %d times for two callers", w.peer.opens)
	}
	if !w.a1.TalksTo(w.b1) {
		t.Fatal("the two callers do not hear each other")
	}
	if got := w.ast.ExternalHears(w.media()); !slices.Equal(got, []string{"PJSIP/dev-a1", "PJSIP/dev-b1"}) {
		t.Fatalf("the channel hears %v", got)
	}
	st := w.channels()
	if len(st) != 1 || len(st[0].Members) != 2 {
		t.Fatalf("channels %+v", st)
	}
	w.a1.SendDTMF(DiscordMuteKey)
	w.settle()
	if got := w.ast.ExternalHears(w.media()); !slices.Equal(got, []string{"PJSIP/dev-b1"}) {
		t.Fatalf("the channel hears %v after alice muted", got)
	}
	if !strings.Contains(w.said(), "tone.mute") {
		t.Fatalf("no mute tone: %s", w.said())
	}
	w.a1.SendDTMF(DiscordMuteKey)
	w.settle()
	if got := w.ast.ExternalHears(w.media()); len(got) != 2 {
		t.Fatalf("the channel hears %v after alice unmuted", got)
	}
	link := w.peer.link(0)
	w.a1.HangUp()
	w.settle()
	if link.isClosed() {
		t.Fatal("the bot left while bob was still there")
	}
	w.b1.HangUp()
	w.settle()
	waitTrue(t, "the bot to leave", link.isClosed)
	rec := w.call("c1")
	if rec.Outcome != OutcomeAnswered || rec.To.Name != "Support" || rec.AnsweredBy == nil || rec.AnsweredBy.Number != "850" {
		t.Fatalf("record %+v", rec)
	}
	wantSegments(t, rec, "discord_channel:alice:left")
	w.mu.Lock()
	comps, joins := w.companions, len(w.joins)
	w.mu.Unlock()
	if comps != 0 {
		t.Fatalf("a call into a Discord channel got companions (it could be recorded) %d times", comps)
	}
	if joins != 2 {
		t.Fatalf("%d joins reported", joins)
	}
	// The bot learns only the names the source gave, never a number.
	link.mu.Lock()
	callers := link.callers
	link.mu.Unlock()
	if !slices.ContainsFunc(callers, func(names []string) bool { return slices.Equal(names, []string{"person alice", "person bob"}) }) {
		t.Fatalf("the bot was told %v", callers)
	}
	w.assertClean()
}

// until waits for ok, moving the clock half a second at a time: the
// admission and the PIN check run outside the engine's loop, and each
// prompt plays two seconds in the fake.
func (w *discordWorld) until(what string, ok func() bool) {
	w.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		w.settle()
		if ok() {
			return
		}
		if time.Now().After(deadline) {
			w.t.Fatalf("waited for %s; heard %s", what, w.said())
		}
		time.Sleep(2 * time.Millisecond)
		w.advance(500 * time.Millisecond)
	}
}

// untilNow is until with the clock standing still.
func (w *discordWorld) untilNow(what string, ok func() bool) {
	w.t.Helper()
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(2 * time.Millisecond) {
		w.settle()
		if ok() {
			return
		}
		if time.Now().After(deadline) {
			w.t.Fatalf("waited for %s; heard %s", what, w.said())
		}
	}
}

func (w *discordWorld) ended(id string) func() bool {
	return func() bool {
		r, ok := w.journal.Get(id)
		return ok && !r.EndedAt.IsZero()
	}
}

func (w *discordWorld) heard(key string) func() bool {
	return func() bool { return strings.Contains(w.said(), key) }
}

func waitTrue(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("waited for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// A caller the source does not admit hears why, and the bot never joins.
func TestACallerWhoMayNotEnterHearsWhy(t *testing.T) {
	w := newDiscordWorld(t, supportChannel())
	carol := w.user("carol", "203", "Carol")
	c1 := w.device(carol, "c1", fake.Behaviour{})
	c1.Dial("850")
	w.until("carol's call to end", w.ended("c1"))
	if !strings.Contains(w.said(), "discord.not_allowed") {
		t.Fatalf("carol heard %s", w.said())
	}
	rec := w.call("c1")
	if rec.Outcome != OutcomeDiscordRefused {
		t.Fatalf("outcome %s", rec.Outcome)
	}
	if w.peer.opens != 0 {
		t.Fatal("the bot joined for a caller who may not enter")
	}
	w.assertClean()
}

// From outside: a caller on the list gets in with the PIN; a withheld
// number never does; three wrong PINs end the call; an inside caller is
// not asked.
func TestOutsideCallersNeedTheListAndThePIN(t *testing.T) {
	ch := supportChannel()
	ch.AskPIN = true
	w := newDiscordWorld(t, ch)

	// Withheld: refused before any PIN.
	w.carrierA.CallIn("03023125002", asterisk.Party{}, nil)
	w.until("the withheld call to end", w.ended("c1"))
	if got := w.call("c1").Outcome; got != OutcomeDiscordRefused {
		t.Fatalf("a withheld number ended with %s", got)
	}

	// Not on the list.
	w.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969555"}, nil)
	w.until("the call not on the list to end", w.ended("c2"))
	if got := w.call("c2").Outcome; got != OutcomeDiscordRefused || strings.Contains(w.said(), "discord.enter_pin") {
		t.Fatalf("a number not on the list ended with %s and heard %s", got, w.said())
	}

	// On the list, three wrong PINs.
	w.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
	w.until("the PIN prompt", w.heard("discord.enter_pin"))
	for i := 0; i < 3; i++ {
		n := strings.Count(w.said(), "discord.enter_pin")
		w.carrierA.SendDTMF("111111#")
		if i < 2 {
			w.until("the PIN prompt again", func() bool { return strings.Count(w.said(), "discord.enter_pin") > n })
		}
	}
	w.until("three wrong PINs to end the call", w.ended("c3"))
	if got := w.call("c3").Outcome; got != OutcomeDiscordRefused {
		t.Fatalf("three wrong PINs ended with %s", got)
	}
	if w.peer.opens != 0 {
		t.Fatal("the bot joined for a caller without the PIN")
	}

	// On the list with the PIN.
	n := strings.Count(w.said(), "discord.enter_pin")
	w.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
	w.until("the PIN prompt", func() bool { return strings.Count(w.said(), "discord.enter_pin") > n })
	w.carrierA.SendDTMF("582946#")
	w.connected()
	if got := w.carrierA.Audible(); !slices.Equal(got, []string{"external:127.0.0.1:40000"}) {
		t.Fatalf("the caller hears %v", got)
	}

	// Inside: no PIN.
	w.a1.Dial("850")
	w.until("alice to join without a PIN", func() bool { st := w.channels(); return len(st) == 1 && len(st[0].Members) == 2 })
	w.carrierA.HangUp()
	w.a1.HangUp()
	w.settle()
	waitTrue(t, "the bot to leave", w.peer.link(0).isClosed)
	w.assertClean()
}

// A call that reaches the channel by the trunk's default, on a number
// without a DID, belongs to the channel's department, so the people who
// see it on the live board may also end it.
func TestACallByTheTrunkDefaultTakesTheChannelsDepartment(t *testing.T) {
	w := newDiscordWorld(t, supportChannel())
	w.carrierA.CallIn("03023125000", asterisk.Party{Number: "04066969123"}, nil)
	w.connected()
	calls, err := w.eng.Calls(context.Background())
	if err != nil || len(calls) != 1 {
		t.Fatalf("calls %v, %v", calls, err)
	}
	if calls[0].DepartmentID != "d1" {
		t.Fatalf("the call is in department %q", calls[0].DepartmentID)
	}
	if err := w.eng.HangUp(context.Background(), calls[0].ID); err != nil {
		t.Fatal(err)
	}
	w.until("the call to end", w.ended("c1"))
	if got := w.call("c1").DepartmentID; got != "d1" {
		t.Fatalf("the call log keeps department %q", got)
	}
	waitTrue(t, "the bot to leave", w.peer.link(0).isClosed)
	w.assertClean()
}

// When the bot cannot join, the caller hears why instead of silence.
func TestABotThatCannotJoinIsExplained(t *testing.T) {
	w := newDiscordWorld(t, supportChannel())
	w.peer.fail = errBusyHere
	w.a1.Dial("850")
	w.until("the call to end", w.ended("c1"))
	if !strings.Contains(w.said(), "discord.busy") {
		t.Fatalf("alice heard %s", w.said())
	}
	if got := w.call("c1").Outcome; got != OutcomeDiscordRefused {
		t.Fatalf("outcome %s", got)
	}
	w.assertClean()
}

// A bot removed from the channel ends the calls with a reason; the time
// limit ends a call; an admin ends every call of a channel.
func TestDiscordCallsEnd(t *testing.T) {
	t.Run("removed", func(t *testing.T) {
		w := newDiscordWorld(t, supportChannel())
		w.a1.Dial("850")
		w.connected()
		w.peer.link(0).remove("discord.removed")
		w.until("the call to end", w.ended("c1"))
		if !strings.Contains(w.said(), "discord.removed") {
			t.Fatalf("alice heard %s", w.said())
		}
		w.assertClean()
	})
	t.Run("time limit", func(t *testing.T) {
		ch := supportChannel()
		ch.MaxDuration = 2 * time.Hour
		w := newDiscordWorld(t, ch)
		w.a1.Dial("850")
		w.connected()
		w.advance(time.Hour)
		if len(w.channels()) != 1 {
			t.Fatal("the call ended before its limit")
		}
		w.advance(time.Hour + 2*time.Second)
		if !strings.Contains(w.said(), "discord.time_up") {
			t.Fatalf("alice heard %s", w.said())
		}
		waitTrue(t, "the bot to leave", w.peer.link(0).isClosed)
		w.assertClean()
	})
	t.Run("admin", func(t *testing.T) {
		w := newDiscordWorld(t, supportChannel())
		w.a1.Dial("850")
		w.connected()
		w.b1.Dial("850")
		w.until("bob to join", func() bool { st := w.channels(); return len(st) == 1 && len(st[0].Members) == 2 })
		if err := w.eng.DiscordEnd(context.Background(), "dc1"); err != nil {
			t.Fatal(err)
		}
		w.until("both calls to end", func() bool { return w.ended("c1")() && w.ended("c2")() })
		if !strings.Contains(w.said(), "discord.ended") || len(w.channels()) != 0 {
			t.Fatalf("heard %s, channels %+v", w.said(), w.channels())
		}
		if err := w.eng.DiscordEnd(context.Background(), "dc1"); !errors.Is(err, ErrDiscordNotFound) {
			t.Fatalf("ending an empty channel gives %v", err)
		}
		waitTrue(t, "the bot to leave", w.peer.link(0).isClosed)
		w.assertClean()
	})
}

// Asterisk answers the request for the room's audio channel before that
// channel is in the application (#959). The engine waits for it instead of
// giving up at once: the caller gets into the channel and the bot stays.
func TestTheChannelsAudioJoinsOnceAsteriskHasIt(t *testing.T) {
	w := newDiscordWorld(t, supportChannel())
	w.ast.SetExternalEnterDelay(300 * time.Millisecond)
	w.a1.Dial("850")
	w.until("alice to be in the channel", func() bool {
		st := w.channels()
		return len(st) == 1 && st[0].Connected && len(st[0].Members) == 1
	})
	if got := w.a1.Audible(); !slices.Equal(got, []string{"external:127.0.0.1:40000"}) {
		t.Fatalf("alice hears %v, want the channel", got)
	}
	if w.peer.link(0).isClosed() || strings.Contains(w.said(), "discord.unavailable") {
		t.Fatalf("the bot left; alice heard %s", w.said())
	}
	w.a1.HangUp()
	w.settle()
	waitTrue(t, "the bot to leave", w.peer.link(0).isClosed)
	wantSegments(t, w.call("c1"), "discord_channel:alice:left")
	w.assertClean()
}

// When Asterisk never connects the room's audio, the waiting caller hears
// that the channel is not reachable, the call log says so, and the bot
// leaves; nobody waits in silence.
func TestAChannelWhoseAudioNeverConnectsIsExplained(t *testing.T) {
	w := newDiscordWorld(t, supportChannel())
	w.ast.SetExternalEnterDelay(time.Hour)
	w.a1.Dial("850")
	w.until("the call to end", w.ended("c1"))
	if !strings.Contains(w.said(), "discord.unavailable") {
		t.Fatalf("alice heard %s", w.said())
	}
	rec := w.call("c1")
	if rec.Outcome != OutcomeDiscordRefused {
		t.Fatalf("outcome %s", rec.Outcome)
	}
	wantSegments(t, rec, "discord_channel:alice:unavailable")
	waitTrue(t, "the bot to leave", w.peer.link(0).isClosed)
	w.assertClean()
}

// A caller who dials right after the last one hung up, while the bot is
// still leaving, waits for that and gets a new join: not "busy", and the
// old leave does not take the new link with it.
func TestACallerRightAfterTheLastWaitsForTheBotToLeave(t *testing.T) {
	w := newDiscordWorld(t, supportChannel())
	w.a1.Dial("850")
	w.connected()
	first := w.peer.link(0)
	leave := make(chan struct{})
	first.leave = leave
	w.a1.HangUp()
	w.settle()
	w.b1.Dial("850")
	w.until("bob to wait for the bot", func() bool { return w.b1.Hears() == "moh" })
	w.peer.mu.Lock()
	opens := w.peer.opens
	w.peer.mu.Unlock()
	if opens != 1 || strings.Contains(w.said(), "discord.busy") {
		t.Fatalf("the bot joined again (%d joins) before it had left; heard %s", opens, w.said())
	}
	close(leave)
	w.until("bob to be in the channel", func() bool {
		st := w.channels()
		return len(st) == 1 && st[0].Connected && len(st[0].Members) == 1
	})
	second := w.peer.link(1)
	if second == nil || second.isClosed() {
		t.Fatal("bob's room has no bot")
	}
	if got := w.b1.Audible(); !slices.Equal(got, []string{"external:127.0.0.1:40000"}) {
		t.Fatalf("bob hears %v, want the channel", got)
	}
	w.b1.HangUp()
	w.settle()
	waitTrue(t, "the bot to leave", second.isClosed)
	w.assertClean()
}

// The bot leaves on Discord's side while Asterisk still connects the
// room's audio: the waiting caller is refused with the reason instead of
// being let into a room without a bot.
func TestABotThatLeavesBeforeTheAudioIsUpIsExplained(t *testing.T) {
	w := newDiscordWorld(t, supportChannel())
	w.ast.SetExternalEnterDelay(time.Hour)
	w.a1.Dial("850")
	w.until("the bot to join", func() bool { return w.peer.link(0) != nil && w.media() != "" })
	w.peer.link(0).remove("discord.removed")
	w.until("the call to end", w.ended("c1"))
	if !strings.Contains(w.said(), "discord.removed") {
		t.Fatalf("alice heard %s", w.said())
	}
	rec := w.call("c1")
	if rec.Outcome != OutcomeDiscordRefused {
		t.Fatalf("outcome %s", rec.Outcome)
	}
	wantSegments(t, rec, "discord_channel:alice:removed")
	w.assertClean()
}

// A caller who hangs up while the bot is still joining leaves that join
// running; a caller who dials the channel right then waits for it to end
// and gets a join of their own, not "busy".
func TestACallerRightAfterOneWhoGaveUpWaitsForTheBot(t *testing.T) {
	w := newDiscordWorld(t, supportChannel())
	gate := make(chan struct{})
	w.peer.gate = gate
	w.a1.Dial("850")
	w.until("alice to wait for the bot", func() bool { return w.a1.Hears() == "moh" })
	w.a1.HangUp()
	w.settle()
	w.peer.mu.Lock()
	w.peer.gate = nil
	w.peer.mu.Unlock()
	w.b1.Dial("850")
	w.until("bob to wait for the bot", func() bool { return w.b1.Hears() == "moh" })
	close(gate)
	w.until("bob to be in the channel", func() bool {
		st := w.channels()
		return len(st) == 1 && st[0].Connected && len(st[0].Members) == 1
	})
	if strings.Contains(w.said(), "discord.busy") {
		t.Fatalf("bob heard %s", w.said())
	}
	waitTrue(t, "alice's bot to leave", w.peer.link(0).isClosed)
	if l := w.peer.link(1); l == nil || l.isClosed() {
		t.Fatal("bob's room has no bot")
	}
	w.b1.HangUp()
	w.settle()
	waitTrue(t, "the bot to leave", w.peer.link(1).isClosed)
	w.assertClean()
}

// A caller who hangs up while the room's audio connects closes the room:
// the bot leaves and Asterisk's audio channel goes, nothing waits for
// nobody.
func TestACallerWhoHangsUpWhileTheAudioConnectsClosesTheRoom(t *testing.T) {
	w := newDiscordWorld(t, supportChannel())
	w.ast.SetExternalEnterDelay(time.Hour)
	w.a1.Dial("850")
	w.until("the bot to join", func() bool { return w.peer.link(0) != nil && w.media() != "" })
	w.a1.HangUp()
	w.settle()
	waitTrue(t, "the bot to leave", w.peer.link(0).isClosed)
	w.until("the audio channel to go", func() bool { return w.media() == "" && len(w.channels()) == 0 })
	wantSegments(t, w.call("c1"), "discord_channel:alice:left")
	w.assertClean()
}

// A caller who hangs up while waiting for the last caller's bot to leave
// does not make the bot join again for nobody.
func TestACallerWhoHangsUpWhileTheLastBotLeavesStartsNoJoin(t *testing.T) {
	w := newDiscordWorld(t, supportChannel())
	w.a1.Dial("850")
	w.connected()
	leave := make(chan struct{})
	w.peer.link(0).leave = leave
	w.a1.HangUp()
	w.settle()
	w.b1.Dial("850")
	w.until("bob to wait for the bot", func() bool { return w.b1.Hears() == "moh" })
	w.b1.HangUp()
	w.settle()
	close(leave)
	waitTrue(t, "the bot to leave", w.peer.link(0).isClosed)
	time.Sleep(50 * time.Millisecond)
	w.settle()
	w.peer.mu.Lock()
	opens := w.peer.opens
	w.peer.mu.Unlock()
	if opens != 1 {
		t.Fatalf("the bot joined %d times for one caller", opens)
	}
	w.assertClean()
}

// laggingPort is the fake Asterisk with an event stream that can hold
// back every event but those of the rooms' media channels, as a busy
// event stream delivers them late.
type laggingPort struct {
	*fake.Fake
	out  chan asterisk.Event
	done chan struct{}
	mu   sync.Mutex
	hold bool
	held []asterisk.Event
}

func newLaggingPort(t *testing.T, f *fake.Fake) *laggingPort {
	p := &laggingPort{Fake: f, out: make(chan asterisk.Event), done: make(chan struct{})}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		in := f.Events()
		for {
			var ev asterisk.Event
			select {
			case ev = <-in:
			case <-p.done:
				return
			}
			ch, ok := asterisk.ChannelOf(ev)
			p.mu.Lock()
			if p.hold && !(ok && strings.HasPrefix(string(ch.ID), "discord-media-")) {
				p.held = append(p.held, ev)
				p.mu.Unlock()
				continue
			}
			p.mu.Unlock()
			select {
			case p.out <- ev:
			case <-p.done:
				return
			}
		}
	}()
	t.Cleanup(func() {
		close(p.done)
		<-stopped
	})
	return p
}

func (p *laggingPort) Events() <-chan asterisk.Event { return p.out }

func (p *laggingPort) setHold(on bool) {
	p.mu.Lock()
	p.hold = on
	held := p.held
	p.held = nil
	p.mu.Unlock()
	for _, ev := range held {
		p.out <- ev
	}
}

// A caller who hangs up while waiting, whose hang-up reaches the engine
// only after the room's audio channel entered the application, ends as a
// caller who gave up, not as a call the channel refused.
func TestACallerWhoHangsUpAsTheRoomOpensIsNotRefused(t *testing.T) {
	w := newDiscordWorld(t, supportChannel())
	w.stopEngine()
	lp := newLaggingPort(t, w.ast)
	w.cfg.Asterisk = lp
	w.startEngine()
	// The audio channel enters the application within discordMediaTimeout.
	w.ast.SetExternalEnterDelay(8 * time.Second)
	w.a1.Dial("850")
	w.until("alice to wait for the audio", func() bool { return w.a1.Hears() == "moh" && w.media() != "" })
	lp.setHold(true)
	w.a1.HangUp()
	// Past the audio channel's entry, short of discordMediaTimeout; the
	// room tries to take alice in and closes without her.
	w.clk.Set(start.Add(8*time.Second + 500*time.Millisecond))
	waitTrue(t, "the room to close", func() bool { return len(w.channels()) == 0 })
	lp.setHold(false)
	w.until("the call to end", w.ended("c1"))
	rec := w.call("c1")
	if rec.Outcome != OutcomeCancelled || rec.EndedBy != EndedByCaller {
		t.Fatalf("the call ended %s by %s; heard %s", rec.Outcome, rec.EndedBy, w.said())
	}
	wantSegments(t, rec, "discord_channel:alice:left")
	waitTrue(t, "the bot to leave", w.peer.link(0).isClosed)
	w.assertClean()
}

// An audio request that fails on NeoPBX's side although Asterisk made the
// channel (its answer did not come in time): the caller hears that the
// channel is not reachable, and the channel Asterisk made is hung up
// instead of becoming a call of its own (#1048).
func TestAFailedAudioRequestLeavesNoChannelBehind(t *testing.T) {
	for _, delay := range []time.Duration{0, 2 * time.Second} {
		t.Run(delay.String(), func(t *testing.T) {
			w := newDiscordWorld(t, supportChannel())
			w.stopEngine()
			w.cfg.CommandTimeout = 200 * time.Millisecond
			w.startEngine()
			w.ast.SetExternalEnterDelay(delay)
			w.ast.LoseAnswers("external media", 1)
			w.a1.Dial("850")
			w.until("the call to end", w.ended("c1"))
			if !strings.Contains(w.said(), "discord.unavailable") {
				t.Fatalf("alice heard %s", w.said())
			}
			w.advance(3 * time.Second)
			w.settle()
			if _, ok := w.journal.Get("c2"); ok {
				t.Fatalf("the room's audio channel became a call: %+v", w.call("c2"))
			}
			waitTrue(t, "the bot to leave", w.peer.link(0).isClosed)
			w.assertClean()
		})
	}
}

// The room's audio channel enters the application while the connection
// to Asterisk is down, so its StasisStart is lost: after the reconnect
// the room opens at once instead of refusing the caller when the time for
// the audio is up (#1048).
func TestAudioThatConnectsDuringAnAsteriskReconnectOpensTheRoom(t *testing.T) {
	w := newDiscordWorld(t, supportChannel())
	w.ast.SetExternalEnterDelay(2 * time.Second)
	w.a1.Dial("850")
	w.until("the audio channel", func() bool { return w.media() != "" })
	w.ast.Disconnect()
	w.advance(3 * time.Second)
	w.ast.Reconnect()
	w.settle()
	st := w.channels()
	if len(st) != 1 || !st[0].Connected || len(st[0].Members) != 1 {
		t.Fatalf("after the reconnect the room is %+v; alice heard %s", st, w.said())
	}
	w.advance(15 * time.Second)
	w.settle()
	if strings.Contains(w.said(), "discord.unavailable") {
		t.Fatalf("alice was refused: %s", w.said())
	}
	if got := w.a1.Audible(); !slices.Equal(got, []string{"external:127.0.0.1:40000"}) {
		t.Fatalf("alice hears %v, want the channel", got)
	}
	w.a1.HangUp()
	w.settle()
	waitTrue(t, "the bot to leave", w.peer.link(0).isClosed)
	w.assertClean()
}

// The room's audio channel ends while the connection to Asterisk is down:
// after the reconnect the waiting caller hears why at once.
func TestAudioThatEndsDuringAnAsteriskReconnectIsExplained(t *testing.T) {
	w := newDiscordWorld(t, supportChannel())
	w.ast.SetExternalEnterDelay(time.Hour)
	w.a1.Dial("850")
	w.until("the audio channel", func() bool { return w.media() != "" })
	w.ast.Disconnect()
	w.ast.RequestHangup(w.media(), asterisk.CauseNormal)
	w.ast.Reconnect()
	w.settle()
	w.until("the call to end", w.ended("c1"))
	if !strings.Contains(w.said(), "discord.unavailable") {
		t.Fatalf("alice heard %s", w.said())
	}
	waitTrue(t, "the bot to leave", w.peer.link(0).isClosed)
	w.assertClean()
}

// The bot is removed on Discord's side while the connection to Asterisk
// is down, so the room cannot hang up its audio channel: after the
// reconnect the orphan check removes it like any channel no call knows
// (#1048).
func TestARoomThatClosesWhileAsteriskIsAwayLeavesNoChannelBehind(t *testing.T) {
	w := newDiscordWorld(t, supportChannel())
	w.a1.Dial("850")
	w.connected()
	media := w.media()
	w.ast.Disconnect()
	w.settle()
	w.peer.link(0).remove("discord.removed")
	w.until("the room to close", func() bool { return len(w.channels()) == 0 })
	w.ast.Reconnect()
	w.settle()
	w.advance(3 * time.Second)
	w.settle()
	if _, ok := w.ast.ExternalChannels()[media]; ok {
		t.Fatalf("the closed room's audio channel %s is still in Asterisk", media)
	}
	w.until("the call to end", w.ended("c1"))
	w.assertClean()
}

// Asterisk gets to the audio request only after the engine gave up on it,
// so closing the room finds no channel to hang up; the channel that comes
// later is hung up when it enters the application, soon after or long
// after, and never becomes a call of its own (#1126).
func TestAnAudioChannelAsteriskMakesLateIsHungUp(t *testing.T) {
	for _, late := range []time.Duration{4 * time.Second, 15 * time.Second} {
		t.Run(late.String(), func(t *testing.T) {
			w := newDiscordWorld(t, supportChannel())
			w.stopEngine()
			w.cfg.CommandTimeout = 200 * time.Millisecond
			w.startEngine()
			w.ast.MakeExternalLate(late)
			w.a1.Dial("850")
			w.until("the call to end", w.ended("c1"))
			if !strings.Contains(w.said(), "discord.unavailable") {
				t.Fatalf("alice heard %s", w.said())
			}
			w.advance(max(late, discordMediaTimeout) + 2*time.Second)
			w.settle()
			if _, ok := w.journal.Get("c2"); ok {
				t.Fatalf("the late audio channel became a call: %+v", w.call("c2"))
			}
			waitTrue(t, "the bot to leave", w.peer.link(0).isClosed)
			w.assertClean()
		})
	}
}

// While the bot leaves and joins the channel again to repair its
// connection, the callers in the room hear nothing from it; after a few
// seconds each hears why, in their language. A short rejoin says nothing
// (#1126).
func TestCallersHearWhileTheBotRejoins(t *testing.T) {
	w := newDiscordWorld(t, supportChannel())
	w.a1.Dial("850")
	w.b1.Dial("850")
	w.until("both in the channel", func() bool {
		st := w.channels()
		return len(st) == 1 && st[0].Connected && len(st[0].Members) == 2
	})
	w.advance(10 * time.Second)
	w.settle()
	count := func() int { return strings.Count(w.said(), "discord.reconnecting") }
	link := w.peer.link(0)
	// tell hands the engine a rejoin notice and waits until it took it.
	tell := func(on bool) {
		link.rejoining <- on
		for len(link.rejoining) > 0 {
			time.Sleep(time.Millisecond)
		}
		// The watcher took it; its post reaches the loop right after.
		time.Sleep(20 * time.Millisecond)
		w.settle()
	}

	// A rejoin that is back within a second says nothing.
	tell(true)
	w.advance(time.Second)
	tell(false)
	w.advance(5 * time.Second)
	w.settle()
	if n := count(); n != 0 {
		t.Fatalf("a short rejoin was announced %d times", n)
	}

	// A longer one is announced to both callers after a few seconds.
	tell(true)
	w.advance(2 * time.Second)
	w.settle()
	if n := count(); n != 0 {
		t.Fatalf("the rejoin was announced after two seconds (%d times)", n)
	}
	w.advance(2 * time.Second)
	w.settle()
	if n := count(); n != 2 {
		t.Fatalf("%d callers were told, want both; heard %s", n, w.said())
	}
	// The bot is back while the notice still plays: it stops, so the
	// callers hear the channel again at once.
	stops := w.ast.Count("stop-playback")
	tell(false)
	if n := w.ast.Count("stop-playback") - stops; n != 2 {
		t.Fatalf("%d notices were stopped when the bot was back, want both", n)
	}
	st := w.channels()
	if len(st) != 1 || len(st[0].Members) != 2 {
		t.Fatalf("after the rejoin the room is %+v", st)
	}
	w.a1.HangUp()
	w.b1.HangUp()
	w.settle()
	waitTrue(t, "the bot to leave", link.isClosed)
	w.assertClean()
}
