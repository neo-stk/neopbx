package callflows

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/discord"
	"github.com/neodeskapp/neopbx/neopbx-server/discord/discordfake"
	"github.com/neodeskapp/neopbx/neopbx-server/discordcalls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// discordOff is a Discord channel whose bot never joins: every caller who
// may enter finds it unreachable.
type discordOff struct {
	mu     sync.Mutex
	admits int
	refuse bool
	// answerable lets a call ring there.
	answerable bool
}

func (d *discordOff) DiscordChannel(_ context.Context, id string) (engine.DiscordChannel, bool, error) {
	return engine.DiscordChannel{ID: id, Number: "850", Name: "Support", DepartmentID: "1",
		Fallback: engine.Ref{Kind: engine.DestinationExtension, ID: "alice"}, Answerable: d.answerable,
		Sounds: engine.DiscordSounds{Join: engine.DiscordSoundJoin, Leave: engine.DiscordSoundLeave}}, id == "5", nil
}

func (d *discordOff) Admit(context.Context, engine.DiscordChannel, engine.DiscordCaller) (bool, string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.admits++
	return !d.refuse, "", nil
}

func (*discordOff) CheckPIN(context.Context, engine.DiscordChannel, engine.DiscordCaller, string) (bool, bool, error) {
	return true, false, nil
}
func (*discordOff) PINLocked(engine.DiscordChannel, engine.DiscordCaller) bool { return false }
func (*discordOff) Open(context.Context, engine.DiscordChannel) (engine.DiscordLink, error) {
	return nil, context.DeadlineExceeded
}
func (*discordOff) RefusalPrompt(error) string { return "discord.unavailable" }

const discordFlow = `{"format":"neopbx.call_flow","version":1,
	"variables":[{"name":"kept","type":"string","default":""}],
	"nodes":[{"id":"start","type":"start"},
		{"id":"note","type":"set","config":{"assignments":[{"variable":"kept","value":"'yes'"}]}},
		{"id":"talk","type":"discord","config":{"channel_id":"5","alone_seconds":30}},
		{"id":"still","type":"condition","config":{"branches":[{"id":"kept","label":"","when":"kept == 'yes'"}]}},
		{"id":"bob","type":"transfer","config":{"target":"number","number":"202"}},
		{"id":"bye","type":"disconnect","config":{"prompts":[{"prompt":"general.goodbye"}]}}],
	"edges":[{"from":"start","port":"next","to":"note"},{"from":"note","port":"next","to":"talk"},
		{"from":"talk","port":"unavailable","to":"still"},{"from":"talk","port":"no_answer","to":"bye"},
		{"from":"still","port":"kept","to":"bob"},{"from":"still","port":"else","to":"bye"}]}`

// A Discord channel that cannot be reached sends the call on at the step's
// way, with the flow's variables, past the channel's own fallback; who may
// enter is the channel's to say on this way too.
func TestTheDiscordStepGoesOnAtItsWay(t *testing.T) {
	for _, refused := range []bool{false, true} {
		doc, err := ParseDocument([]byte(discordFlow))
		if err != nil {
			t.Fatal(err)
		}
		h := newHarness(t, doc)
		h.rt.Wait()
		h.stop()
		<-h.done
		src := &discordOff{refuse: refused}
		h.cfg.Discord = &engine.Discord{Source: src, Peer: src, Speak: func(*engine.Call, ...engine.Say) ([]string, error) { return nil, nil }}
		h.run()
		h.callIn()
		for i := 0; i < 200 && !h.bob.Ringing(); i++ {
			time.Sleep(5 * time.Millisecond)
			h.advance(100 * time.Millisecond)
		}
		if !h.bob.Ringing() || h.alice.Calls() != 0 {
			t.Fatalf("refused %v: bob rings %v, the channel's fallback has %d calls; ways %s", refused, h.bob.Ringing(), h.alice.Calls(), h.ports())
		}
		if src.admits != 1 {
			t.Fatalf("the channel was asked %d times who may enter", src.admits)
		}
		// The trace and the record name the true reason
		why := map[bool]string{false: "unavailable", true: "not_allowed"}[refused]
		if !slices.ContainsFunc(h.traces, func(ev TraceEvent) bool { return ev.Event == "port" && ev.NodeID == "talk" && ev.Detail == why }) {
			t.Errorf("the trace does not say %s: %+v", why, h.traces)
		}
		h.trunk.HangUp()
		h.settle()
		rec := h.record("c1")
		if !slices.ContainsFunc(rec.Segments, func(s engine.Segment) bool {
			return s.Kind == string(engine.DestinationDiscordChannel) && s.Result == why
		}) {
			t.Errorf("the record does not say %s: %+v", why, rec.Segments)
		}
		var step []string
		for _, s := range rec.Segments {
			if s.Kind == SegmentNode && strings.HasPrefix(s.Detail, TypeDiscord+":") {
				if s.EndedAt.IsZero() {
					t.Error("the step's segment never ended")
				}
				step = append(step, s.Result)
			}
		}
		if len(step) != 1 || step[0] != "unavailable" {
			t.Fatalf("the step's segments ended as %v", step)
		}
		h.clean()
	}
}

// A caller who is not let in takes the way of its own where there is one, and
// a flow that sends calls round through a channel ends at its limit with every
// step closed in the record.
func TestADiscordStepsWaysThatNeedCare(t *testing.T) {
	start := func(doc string, refuse bool) *harness {
		d, err := ParseDocument([]byte(doc))
		if err != nil {
			t.Fatal(err)
		}
		h := newHarness(t, d)
		h.rt.Wait()
		h.stop()
		<-h.done
		src := &discordOff{refuse: refuse}
		h.cfg.Discord = &engine.Discord{Source: src, Peer: src, Speak: func(*engine.Call, ...engine.Say) ([]string, error) { return nil, nil }}
		h.run()
		h.callIn()
		for i := 0; i < 400 && h.trunk.Calls() > 0 && !h.bob.Ringing(); i++ {
			time.Sleep(5 * time.Millisecond)
			h.advance(100 * time.Millisecond)
		}
		return h
	}
	own := strings.Replace(discordFlow, `{"from":"talk","port":"no_answer","to":"bye"}`,
		`{"from":"talk","port":"no_answer","to":"bye"},{"from":"talk","port":"not_allowed","to":"bye"}`, 1)
	if h := start(own, true); h.bob.Calls() != 0 || !strings.Contains(h.ports(), "talk.not_allowed") {
		t.Errorf("a stranger took %s, bob has %d calls", h.ports(), h.bob.Calls())
	}
	// The steps before the channel count: the fourth one is past a limit of three
	limited := strings.Replace(discordFlow, `"version":1`, `"version":1,"limits":{"max_steps":3}`, 1)
	if h := start(limited, false); h.bob.Calls() != 0 || !slices.ContainsFunc(h.traces, func(ev TraceEvent) bool {
		return ev.Event == "end" && ev.Detail == ResultLimit+": max_steps"
	}) {
		t.Errorf("the steps after the channel do not count: %s, bob has %d calls", h.ports(), h.bob.Calls())
	}
	round := strings.Replace(discordFlow, `{"from":"talk","port":"unavailable","to":"still"}`, `{"from":"talk","port":"unavailable","to":"note"}`, 1)
	round = strings.Replace(round, `{"from":"still","port":"kept","to":"bob"},{"from":"still","port":"else","to":"bye"}`, ``, 1)
	round = strings.Replace(round, `,
		{"from":"talk","port":"unavailable"`, `,{"from":"talk","port":"unavailable"`, 1)
	round = strings.Replace(round, `{"id":"still","type":"condition","config":{"branches":[{"id":"kept","label":"","when":"kept == 'yes'"}]}},
		{"id":"bob","type":"transfer","config":{"target":"number","number":"202"}},
		`, ``, 1)
	round = strings.Replace(round, `"to":"bye"},
		]`, `"to":"bye"}]`, 1)
	h := start(round, false)
	if h.trunk.Calls() != 0 {
		t.Fatal("the call goes round without end")
	}
	open := 0
	for _, s := range h.record("c1").Segments {
		if s.EndedAt.IsZero() {
			open++
		}
	}
	if open != 0 {
		t.Errorf("%d segments of the call never ended: %+v", open, h.record("c1").Segments)
	}
	h.clean()
}

// A try takes the ways the script names, and an end without a way ends the
// call.
func TestATryAnswersTheDiscordStep(t *testing.T) {
	doc, err := ParseDocument([]byte(discordFlow))
	if err != nil {
		t.Fatal(err)
	}
	prog, fs := Check(doc, Env{})
	if HasErrors(fs) {
		t.Fatal(show(fs))
	}
	for end, last := range map[string]string{"no_answer": "bye", "unavailable": "bob", "not_allowed": "bob", "ended": "talk"} {
		run, err := (&Debugger{}).Test(context.Background(), Flow{ID: 1, DepartmentID: 1, Number: "700"}, prog, SecretSet{},
			Script{Discord: []ScriptDiscord{{NodeID: "talk", End: end}}})
		if err != nil {
			t.Fatal(err)
		}
		if got := run.Path[len(run.Path)-1]; got != last {
			t.Errorf("%s ends at %s, want %s (%v)", end, got, last, run.Path)
		}
	}
}

// The step's own settings go over the channel's; what it leaves open is the
// channel's.
func TestTheDiscordStepsAnnouncements(t *testing.T) {
	channel := engine.DiscordHears{Welcome: "announcement.1", Waiting: engine.DiscordRinging, MusicClass: "jazz", NoMuteHint: true}
	if got := discordHears(&DiscordConfig{}, channel); got != channel {
		t.Errorf("a step that says nothing changes the channel's to %+v", got)
	}
	own := &DiscordConfig{Welcome: "standard", Waiting: "music", MusicClass: "calm", MuteHint: "on"}
	if got := discordHears(own, channel); got != (engine.DiscordHears{MusicClass: "calm"}) {
		t.Errorf("a step's own settings give %+v", got)
	}
	doc, err := ParseDocument([]byte(strings.Replace(discordFlow, `"alone_seconds":30`, `"alone_seconds":30,"welcome":"announcement.9","music_class":"calm"`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range References(doc) {
		names = append(names, r.Announcement+r.Music)
	}
	if !slices.Contains(names, "announcement.9") || !slices.Contains(names, "calm") {
		t.Errorf("the flow does not count as playing them: %v", names)
	}
}

// A step that lets a call ring in Discord first writes its message whatever
// the channel says, with the step's sounds; a declined call takes the way for
// nobody there while it has none of its own.
func TestADiscordStepRingsFirst(t *testing.T) {
	doc, err := ParseDocument([]byte(strings.Replace(discordFlow, `"alone_seconds":30`, `"alone_seconds":30,"enter":"ring","ring_seconds":20,"sound_join":"none","sound_ring":"standard"`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, doc)
	h.rt.Wait()
	h.stop()
	<-h.done
	src := &discordOff{answerable: true}
	told := make(chan engine.DiscordCall, 8)
	h.cfg.Discord = &engine.Discord{Source: src, Peer: src, Speak: func(*engine.Call, ...engine.Say) ([]string, error) { return nil, nil },
		OnCall: func(d engine.DiscordCall) { told <- d }}
	h.run()
	h.callIn()
	var d engine.DiscordCall
	for i := 0; i < 200 && d.State == ""; i++ {
		time.Sleep(5 * time.Millisecond)
		h.advance(100 * time.Millisecond)
		select {
		case d = <-told:
		default:
		}
	}
	ch := d.Channel
	if d.State != engine.DiscordRingingState || ch.Ring != 20*time.Second || ch.Hears.Waiting != engine.DiscordRinging {
		t.Fatalf("the call came as %+v", d)
	}
	if ch.Sounds != (engine.DiscordSounds{Leave: engine.DiscordSoundLeave, Ring: engine.DiscordSoundRing}) {
		t.Errorf("the channel hears %+v", ch.Sounds)
	}
	if err := h.eng.DiscordPress(context.Background(), "c1", 1, engine.DiscordDecline, "1600000000000000001"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !slices.ContainsFunc(h.traces, func(ev TraceEvent) bool {
		return ev.Event == "port" && ev.NodeID == "talk" && ev.Port == "no_answer" && ev.Detail == "declined"
	}) {
		t.Errorf("the declined call went %+v", h.traces)
	}
	h.trunk.HangUp()
	h.settle()
	h.clean()
}

// A voice channel deleted while a call rings there sends the call on at the
// step's way for a channel out of reach: from Discord's gateway through the
// phone system's Discord service, the engine and the flow.
func TestACallRingingInADeletedDiscordChannelGoesOnAtItsWay(t *testing.T) {
	ctx := t.Context()
	f, err := discordfake.New(discordfake.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := discord.NewManager(discord.Options{API: f.API(), Gateway: f.Gateway(), Log: log})
	t.Cleanup(m.Close)
	db := storetest.Migrated(t)
	svc, err := discordcalls.New(discordcalls.Options{DB: db, Secret: "test-only-server-secret-of-some-length", Manager: m, API: f.API(), Log: log})
	if err != nil {
		t.Fatal(err)
	}
	token, err := svc.CheckToken(ctx, discordfake.Token)
	if err != nil {
		t.Fatal(err)
	}
	dept, err := access.DefaultDepartment(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	var channel, bot int64
	if err := db.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if bot, err = discordcalls.CreateBot(ctx, tx, discordcalls.Bot{Name: "Fernhill bot", UserID: token.UserID, ApplicationID: token.ApplicationID}, token.Sealed, time.Now()); err != nil {
			return err
		}
		x := discordcalls.NewChannel()
		x.DepartmentID, x.BotID, x.GuildID, x.ChannelID = fmt.Sprint(dept), fmt.Sprint(bot), discordfake.GuildID, discordfake.ChannelSupport
		x.Number, x.Name, x.ControlRole, x.OutsideAnyone = "850", "Support", discordfake.RoleSupport, true
		channel, err = discordcalls.CreateChannel(ctx, tx, x, nil, time.Now())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("waited for %s", what)
			}
		}
	}
	until("the bot to connect", func() bool { return len(svc.Status(fmt.Sprint(bot)).Guilds) == 1 })

	doc, err := ParseDocument([]byte(strings.Replace(discordFlow, `"channel_id":"5","alone_seconds":30`,
		fmt.Sprintf(`"channel_id":"%d","alone_seconds":30,"enter":"ring","ring_seconds":60`, channel), 1)))
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, doc)
	h.rt.Wait()
	h.stop()
	<-h.done
	h.cfg.Discord = svc.Engine(func(*engine.Call, ...engine.Say) ([]string, error) { return nil, nil })
	h.run()
	svc.Connect(h.eng)
	h.callIn()
	until("the message about the call", func() bool { h.settle(); return len(f.Messages()) == 1 })
	h.settle()
	if h.bob.Ringing() {
		t.Fatal("the call did not wait for an answer in Discord")
	}
	f.DeleteChannel(discordfake.GuildID, discordfake.ChannelSupport)
	until("bob's phone to ring", func() bool { h.settle(); return h.bob.Ringing() })
	if got := h.ports(); !strings.Contains(got, "talk.unavailable") {
		t.Errorf("the call went %s", got)
	}
	h.trunk.HangUp()
	h.settle()
	h.clean()
}

// A call that rings where nobody may answer it is warned about.
func TestADiscordStepWarnsWhenNobodyMayAnswer(t *testing.T) {
	env := testEnv
	env.DiscordRings = func(string) string { return FindDiscordAnswers }
	for enter, want := range map[string]bool{DiscordRing: true, DiscordJoin: false} {
		doc, err := ParseDocument([]byte(strings.Replace(discordFlow, `"alone_seconds":30`, `"alone_seconds":30,"enter":"`+enter+`"`, 1)))
		if err != nil {
			t.Fatal(err)
		}
		_, fs := Check(doc, env)
		if got := slices.ContainsFunc(fs, func(f Finding) bool {
			return f.Code == FindDiscordAnswers && f.Severity == SeverityWarning && f.Field == "enter"
		}); got != want {
			t.Errorf("%s: warned %v; %+v", enter, got, fs)
		}
	}
}
