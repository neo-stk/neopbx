//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/discord"
	"github.com/neodeskapp/neopbx/neopbx-server/discord/discordfake"
	"github.com/neodeskapp/neopbx/neopbx-server/discordcalls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// Calls into a Discord voice channel through the real Asterisk, the
// phone farm, the carrier simulator and the fake Discord (docs/discord.md):
// the audio is checked by frequency both ways, and the access rules are
// those of the real service on a store.

// The fake speakers' tones: whole periods in 20 ms, apart from the phones'.
const (
	aliceSpeakerTone = 700
	bobSpeakerTone   = 1100
	discordDID       = 3
)

type discordWorld struct {
	pbx     *calls.PBX
	fake    *discordfake.Fake
	svc     *discordcalls.Service
	devOf   map[string]string
	channel string
	outside *phonefarm.Phone
	other   *phonefarm.Phone
}

// newDiscordWorld has alice (201) and bob (202), people who may use the
// channel, carol (203), an extension of nobody, the channel "Support" on
// 850 and on a number from outside with a PIN, and the outside phone on
// its list.
func newDiscordWorld(t *testing.T) *discordWorld { return newDiscordWorldWith(t, nil, nil) }

// newDiscordWorldWith is newDiscordWorld with a last change to the channel
// (the extensions' ids by number) and to the setup.
func newDiscordWorldWith(t *testing.T, channel func(x *discordcalls.Channel, exts map[string]string), change func(*store.DB, *calls.Setup)) *discordWorld {
	t.Helper()
	ctx := context.Background()
	db := storetest.Migrated(t)
	const secret = "test-only-server-secret-of-some-length"
	cs, err := calling.New(db, secret)
	must(t, err)
	main, err := access.DefaultDepartment(ctx, db)
	must(t, err)
	// The bridge's log: shown as it comes with -v, else kept and shown
	// when the test fails. This cleanup runs after the manager's (they run
	// last first), so the log ends with the frame counts the bridge
	// writes when it leaves the channel.
	var out io.Writer = testWriter{t}
	if !testing.Verbose() {
		kept := &lockedBuffer{}
		out = kept
		t.Cleanup(func() {
			if t.Failed() {
				t.Logf("the Discord bridge's and the fake Discord's log:\n%s", kept.String())
			}
		})
	}
	// The fake's account of the DAVE group goes into the same log, so a
	// failure shows both sides in order.
	log := slog.New(slog.NewTextHandler(out, nil))
	f, err := discordfake.New(discordfake.Options{Log: log})
	must(t, err)
	t.Cleanup(f.Close)
	m := discord.NewManager(discord.Options{API: f.API(), Gateway: f.Gateway(), Log: log})
	t.Cleanup(m.Close)
	w := &discordWorld{fake: f, devOf: map[string]string{}}
	var exts []calls.Extension
	must(t, db.InTx(ctx, func(tx *store.Tx) error {
		for _, x := range []struct{ user, number, name, dev string }{{"alice", "201", "Alice Example", "a"}, {"bob", "202", "Bob Example", "b"}, {"", "203", "Carol Door", "c"}} {
			ext := calling.Extension{Number: x.number, DepartmentID: main, Name: x.name, Enabled: true}
			if x.user != "" {
				acc, err := authn.CreateAccount(ctx, tx, signinproof.ForTest(), authn.NewAccount{Username: x.user}, time.Now())
				if err != nil {
					return err
				}
				if err := access.SetMembership(ctx, tx, signinproof.ForTest(), acc, main, "user"); err != nil {
					return err
				}
				ext.AccountID = &acc
			}
			id, err := cs.CreateExtension(ctx, tx, ext)
			if err != nil {
				return err
			}
			dev, password, err := cs.CreateDevice(ctx, tx, calling.Device{ExtensionID: id, Name: "Desk", Kind: calling.DeviceDeskPhone, Enabled: true})
			if err != nil {
				return err
			}
			w.devOf[x.dev] = strconv.FormatInt(dev, 10)
			exts = append(exts, calls.Extension{ID: strconv.FormatInt(id, 10), Number: x.number, Name: x.name, DepartmentID: "d1",
				Devices: []calls.Device{{ID: w.devOf[x.dev], Password: password}}})
		}
		return nil
	}))
	cs.Changed()
	// The channel is set up before the phone system starts; the service
	// that runs the bot starts with the engine, which names the address
	// Asterisk reaches the bridge on.
	prep, err := discordcalls.New(discordcalls.Options{DB: db, Secret: secret, API: f.API()})
	must(t, err)
	w.channel = setUpChannel(t, db, prep, main, carriersim.PhoneNumber(1), func(x *discordcalls.Channel) {
		if channel != nil {
			ids := map[string]string{}
			for _, e := range exts {
				ids[e.Number] = e.ID
			}
			channel(x, ids)
		}
	})
	f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000001", aliceSpeakerTone)

	setup := calls.Setup{
		PhoneTimeout: 30 * time.Second,
		Extensions:   exts,
		Carrier:      &carriersim.Options{Phones: []carriersim.Phone{{User: "outside"}, {User: "stranger"}}},
		Resolve: func(n string) (engine.Destination, bool) {
			return engine.Destination{Kind: engine.DestinationDiscordChannel, ID: w.channel, Number: n}, n == "850"
		},
		Routing: func(p *calls.PBX) *engine.Routing {
			r := calls.SimRouting(p, nil)
			did := carriersim.RegistrationDID(discordDID)
			r.DIDs[did] = engine.DID{Number: did, TrunkID: calls.TrunkRegistration, DepartmentID: "d1",
				Destination: engine.Ref{Kind: engine.DestinationDiscordChannel, ID: w.channel}}
			return r
		},
		Engine: func(p *calls.PBX, c *engine.Config) {
			if w.svc == nil {
				svc, err := discordcalls.New(discordcalls.Options{DB: db, Secret: secret, Manager: m, API: f.API(), MediaHost: p.Sandbox.IP})
				must(t, err)
				w.svc = svc
				must(t, svc.Start(context.Background()))
			}
			c.Discord = w.svc.Engine(nil)
		},
	}
	if change != nil {
		change(db, &setup)
	}
	w.pbx = calls.Start(t, setup)
	rctx := w.pbx.WaitRegistered()
	w.outside, err = w.pbx.Carrier.RegisterPhone(rctx, w.pbx.Farm, "outside")
	must(t, err)
	w.other, err = w.pbx.Carrier.RegisterPhone(rctx, w.pbx.Farm, "stranger")
	must(t, err)
	return w
}

// setUpChannel connects the fake's bot and sets up "Support" with the PIN
// 582946 for callers from outside, who must be on the list.
func setUpChannel(t *testing.T, db *store.DB, svc *discordcalls.Service, dept int64, listed string, change func(*discordcalls.Channel)) string {
	t.Helper()
	ctx := context.Background()
	checked, err := svc.CheckToken(ctx, discordfake.Token)
	must(t, err)
	var id int64
	must(t, db.InTx(ctx, func(tx *store.Tx) error {
		bot, err := discordcalls.CreateBot(ctx, tx, discordcalls.Bot{Name: "Fernhill bot", UserID: checked.UserID, ApplicationID: checked.ApplicationID}, checked.Sealed, time.Now())
		if err != nil {
			return err
		}
		x := discordcalls.NewChannel()
		pin := "582946"
		if _, err := discordcalls.Apply(ctx, tx, &x, discordcalls.ChannelInput{}); err != nil {
			return err
		}
		x.DepartmentID, x.BotID, x.GuildID, x.ChannelID = strconv.FormatInt(dept, 10), strconv.FormatInt(bot, 10), discordfake.GuildID, discordfake.ChannelSupport
		x.Number, x.Name, x.OutsidePeople, x.Callers = "850", "Support", false, []string{listed}
		change(&x)
		if id, err = discordcalls.CreateChannel(ctx, tx, x, nil, time.Now()); err != nil {
			return err
		}
		x.ID = strconv.FormatInt(id, 10)
		return discordcalls.UpdateChannel(ctx, tx, x, svc.HashPIN(id, &pin), time.Now())
	}))
	svc.Invalidate()
	return strconv.FormatInt(id, 10)
}

// speakerHears waits until a fake speaker hears hz from the bot.
func speakerHears(ctx context.Context, s *discordfake.Speaker, hz float64) error {
	for {
		if discordfake.Level(s.Heard(400*time.Millisecond), discordfake.SampleRate, hz) > 0.15 {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("speaker %s does not hear %v Hz (level %.3f, %d frames)", s.UserID, hz,
				discordfake.Level(s.Heard(400*time.Millisecond), discordfake.SampleRate, hz), s.Frames())
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// speakerStopsHearing waits until a fake speaker no longer hears hz.
func speakerStopsHearing(ctx context.Context, s *discordfake.Speaker, hz float64) error {
	for {
		if discordfake.Level(s.Heard(400*time.Millisecond), discordfake.SampleRate, hz) < 0.02 {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("speaker %s still hears %v Hz", s.UserID, hz)
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// Two phones inside and one from outside talk with two people in a
// Discord channel: each phone hears both people, each person hears the
// phones, the bot joins once and leaves after the last caller, and a
// muted caller is no longer heard in the channel. An extension of nobody,
// a number not on the list and a wrong PIN do not get in.
func TestCallersTalkWithADiscordChannel(t *testing.T) {
	t.Parallel()
	w := newDiscordWorld(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	alice, bob, carol := w.pbx.Phone(w.devOf["a"]), w.pbx.Phone(w.devOf["b"]), w.pbx.Phone(w.devOf["c"])
	speakers := w.fakeSpeakers()

	// Inside: alice hears the person in the channel and is heard there.
	inA, err := alice.Dial(ctx, "850")
	must(t, err)
	must(t, inA.WaitAnswered(ctx))
	must(t, inA.Hears(ctx, aliceSpeakerTone))
	must(t, speakerHears(ctx, speakers[0], alice.Tone()))
	if got := w.fake.BotNick(discordfake.GuildID); got == "" {
		t.Error("the bot shows no nickname while a phone is connected")
	}

	// A second person joins the channel: both reach the phone.
	second := w.fake.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000002", bobSpeakerTone)
	defer second.Leave()
	must(t, inA.Hears(ctx, bobSpeakerTone))
	must(t, inA.Hears(ctx, aliceSpeakerTone))
	must(t, speakerHears(ctx, second, alice.Tone()))

	// Bob shares the channel with alice through the same bot.
	inB, err := bob.Dial(ctx, "850")
	must(t, err)
	must(t, inB.WaitAnswered(ctx))
	must(t, inB.Hears(ctx, aliceSpeakerTone))
	must(t, inB.Hears(ctx, bobSpeakerTone))
	must(t, inB.Hears(ctx, alice.Tone()))
	must(t, speakerHears(ctx, speakers[0], bob.Tone()))

	// Alice mutes herself: the channel stops hearing her, not bob.
	must(t, inA.SendDTMF(ctx, engine.DiscordMuteKey))
	must(t, speakerStopsHearing(ctx, speakers[0], alice.Tone()))
	must(t, speakerHears(ctx, speakers[0], bob.Tone()))
	must(t, inA.SendDTMF(ctx, engine.DiscordMuteKey))
	must(t, speakerHears(ctx, speakers[0], alice.Tone()))

	// Carol's extension belongs to nobody: refused before the channel.
	inC, err := carol.Dial(ctx, "850")
	must(t, err)
	must(t, inC.WaitEnded(ctx))

	// From outside: a number not on the list does not get in with the
	// right PIN; a listed number does not with a wrong one, and does with
	// the right one.
	did := carriersim.RegistrationDID(discordDID)
	stranger, err := w.other.Dial(ctx, did)
	must(t, err)
	must(t, stranger.WaitEnded(ctx))
	wrong, err := w.outside.Dial(ctx, did)
	must(t, err)
	must(t, wrong.WaitAnswered(ctx))
	for i := 0; i < 3; i++ {
		must(t, wrong.SendDTMF(ctx, "111111#"))
		time.Sleep(500 * time.Millisecond)
	}
	must(t, wrong.WaitEnded(ctx))
	out, err := w.outside.Dial(ctx, did)
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	time.Sleep(time.Second)
	must(t, out.SendDTMF(ctx, "582946#"))
	// Alice and bob mute, so the channel's two people are most of what
	// the outside caller hears.
	must(t, inA.SendDTMF(ctx, engine.DiscordMuteKey))
	must(t, inB.SendDTMF(ctx, engine.DiscordMuteKey))
	must(t, out.Hears(ctx, aliceSpeakerTone))
	must(t, out.Hears(ctx, bobSpeakerTone))
	must(t, speakerHears(ctx, second, w.outside.Tone()))

	st, err := w.pbx.Engine().DiscordChannels(ctx)
	must(t, err)
	if len(st) != 1 || len(st[0].Members) != 3 {
		t.Fatalf("the channel's callers: %+v", st)
	}
	if got := w.fake.BotChannel(discordfake.GuildID); got != discordfake.ChannelSupport {
		t.Fatalf("the bot is in %q", got)
	}
	if n := w.fake.BotJoins(); n != 1 {
		t.Fatalf("the bot joined %d times for three callers", n)
	}

	for _, c := range []*phonefarm.Call{inA, inB, out} {
		must(t, c.Hangup(ctx))
	}
	deadline := time.Now().Add(15 * time.Second)
	for w.fake.BotChannel(discordfake.GuildID) != "" || w.fake.BotNick(discordfake.GuildID) != "" {
		if time.Now().After(deadline) {
			t.Fatalf("the bot stays in %q as %q after the last caller", w.fake.BotChannel(discordfake.GuildID), w.fake.BotNick(discordfake.GuildID))
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, id := range []string{"c1", "c2"} {
		rec, err := w.pbx.WaitEnded(ctx, id)
		must(t, err)
		if rec.Outcome != engine.OutcomeAnswered || rec.To.Name != "Support" {
			t.Errorf("call %s: %s to %q", id, rec.Outcome, rec.To.Name)
		}
	}
	for _, id := range []string{"c3", "c4", "c5"} {
		rec, err := w.pbx.WaitEnded(ctx, id)
		must(t, err)
		if rec.Outcome != engine.OutcomeDiscordRefused {
			t.Errorf("call %s (refused) ended %s", id, rec.Outcome)
		}
	}
	w.pbx.AssertIdle(ctx)
}

// A caller alone in the channel goes on to its fallback after the time set:
// the phone rings, the two hear each other though the caller had muted
// themselves in the channel, and the rule that records every call records
// the talk and nothing of the time in the channel.
func TestACallerAloneInADiscordChannelGoesOnToAPerson(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var svc *recording.Service
	w := newDiscordWorldWith(t, func(x *discordcalls.Channel, exts map[string]string) {
		x.AloneSeconds, x.Fallback = 6, &calling.Destination{Kind: calling.KindExtension, ID: exts["202"]}
	}, func(db *store.DB, setup *calls.Setup) {
		svc = recordsEverything(t, db)
		setup.Companions, setup.Observe = svc.Companions, svc.Observe
	})
	svc.SetPort(w.pbx.ARI())
	for _, s := range w.fakeSpeakers() {
		s.Leave()
	}
	alice, bob := w.pbx.Phone(w.devOf["a"]), w.pbx.Phone(w.devOf["b"])
	out, err := alice.Dial(ctx, "850")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	for w.fake.BotChannel(discordfake.GuildID) == "" {
		must(t, ctx.Err())
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(time.Second)
	must(t, out.SendDTMF(ctx, engine.DiscordMuteKey))
	in, err := bob.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, in.Hears(ctx, alice.Tone()))
	must(t, out.Hears(ctx, bob.Tone()))
	if got := w.fake.BotChannel(discordfake.GuildID); got != "" {
		t.Errorf("the bot is still in %q", got)
	}
	time.Sleep(2 * time.Second)
	must(t, out.Hangup(ctx))
	rec, err := w.pbx.WaitEnded(ctx, "c1")
	must(t, err)
	var talk, recorded engine.Segment
	for _, s := range rec.Segments {
		switch s.Kind {
		case "talk":
			talk = s
		case "recording":
			if !recorded.StartedAt.IsZero() {
				t.Errorf("a second recording: %+v", s)
			}
			recorded = s
		}
	}
	if recorded.RecordingID == "" || recorded.StartedAt.Before(talk.StartedAt) {
		t.Errorf("the recording %+v, the talk %+v; segments %+v", recorded, talk, rec.Segments)
	}
	w.pbx.AssertIdle(ctx)
}

// ringStep is a call flow's step that lets a call ring in the channel first.
type ringStep struct {
	channel string
	next    engine.Ref
}

func (ringStep) Name() string { return "ring_step" }
func (s ringStep) Enter(c *engine.Call) {
	app, err := c.DiscordFlow(s.channel, engine.DiscordStep{Ways: []engine.DiscordEnd{engine.DiscordSentOn},
		Change: func(ch *engine.DiscordChannel) {
			ch.Ring, ch.Message, ch.Hears.Waiting = time.Minute, true, engine.DiscordRinging
		},
		Next: func(c *engine.Call, _ engine.DiscordEnd, _ string) { c.SendTo(s.next) }})
	if err != nil {
		c.Logger().Error("no way into the channel", "err", err)
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	c.Enter(app)
}
func (ringStep) Event(*engine.Call, *engine.Leg, asterisk.Event) {}
func (ringStep) Timer(*engine.Call, string)                      {}
func (ringStep) Leave(*engine.Call)                              {}

// A call rings in Discord first: nobody hears anybody until somebody presses
// Answer. The buttons mute the caller, and send them on to a person who then
// talks with them; the message ends and the bot is gone.
func TestACallRingsInDiscordAndIsSentOn(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var bob string
	var w *discordWorld
	w = newDiscordWorldWith(t, func(x *discordcalls.Channel, exts map[string]string) {
		x.ControlRole, bob = discordfake.RoleSupport, exts["202"]
	}, func(_ *store.DB, setup *calls.Setup) {
		resolve, inner := setup.Resolve, setup.Engine
		setup.Resolve = func(n string) (engine.Destination, bool) {
			if n == "851" {
				return engine.Destination{Kind: "ring_step", ID: "1", Number: n}, true
			}
			return resolve(n)
		}
		setup.Engine = func(p *calls.PBX, c *engine.Config) {
			inner(p, c)
			if c.Destinations == nil {
				c.Destinations = engine.NewDestinations(c.RingTimeout)
			}
			c.Destinations.Register("ring_step", engine.ResolverFunc(func(*engine.Call, engine.Ref) (engine.Application, error) {
				return ringStep{channel: "1", next: engine.Ref{Kind: engine.DestinationExtension, ID: bob}}, nil
			}))
		}
	})
	w.svc.Connect(w.pbx.Engine())
	alice, bobPhone := w.pbx.Phone(w.devOf["a"]), w.pbx.Phone(w.devOf["b"])
	speaker := w.fakeSpeakers()[0]
	out, err := alice.Dial(ctx, "851")
	must(t, err)
	press := func(action string) {
		t.Helper()
		for {
			if all := w.fake.Messages(); len(all) == 1 {
				for _, b := range all[0].Buttons {
					if strings.HasPrefix(b.ID, action+":") {
						a, err := w.fake.Press(all[0].ID, b.ID, "1600000000000000001", discordfake.RoleSupport)
						must(t, err)
						if a.Text != "" {
							t.Fatalf("%s: %s", action, a.Text)
						}
						return
					}
				}
			}
			if ctx.Err() != nil {
				t.Fatalf("no button to %s: %+v", action, w.fake.Messages())
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	must(t, out.WaitAnswered(ctx))
	time.Sleep(2 * time.Second)
	if got := w.fake.BotChannel(discordfake.GuildID); got != "" {
		t.Fatalf("the bot is in %q before anybody answered", got)
	}
	press("accept")
	must(t, out.Hears(ctx, aliceSpeakerTone))
	must(t, speakerHears(ctx, speaker, alice.Tone()))
	press("mute")
	must(t, speakerStopsHearing(ctx, speaker, alice.Tone()))
	press("send_on")
	in, err := bobPhone.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, in.Hears(ctx, alice.Tone()))
	must(t, out.Hears(ctx, bobPhone.Tone()))
	for {
		all := w.fake.Messages()
		if len(all) == 1 && len(all[0].Buttons) == 0 && w.fake.BotChannel(discordfake.GuildID) == "" {
			break
		}
		if ctx.Err() != nil {
			t.Fatalf("the channel is not left clean: %+v", all)
		}
		time.Sleep(50 * time.Millisecond)
	}
	must(t, out.Hangup(ctx))
	_, err = w.pbx.WaitEnded(ctx, "c1")
	must(t, err)
	w.pbx.AssertIdle(ctx)
}

// recordsEverything is a recording service whose one rule records every call.
func recordsEverything(t *testing.T, db *store.DB) *recording.Service {
	t.Helper()
	ctx := context.Background()
	set := recording.DefaultSettings()
	set.MinFreeBytes, set.Stereo = 0, false
	must(t, recording.SaveSettings(ctx, db, set, time.Now()))
	rule := recording.RuleRow{Name: "Everything", AppliesTo: recording.AppliesServer, Enabled: true, Mode: recording.ModeAlways, Direction: recording.DirectionAll, Announcement: recording.AnnounceNone}
	must(t, recording.CheckRule(ctx, db, &rule))
	_, err := recording.CreateRule(ctx, db, rule, time.Now())
	must(t, err)
	svc, err := recording.New(recording.Options{Store: db, MediaDir: t.TempDir(), Secret: "test-only-secret-0123456789",
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	must(t, err)
	must(t, svc.Reload(ctx))
	svc.CheckStorage(ctx)
	runCtx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { svc.Run(runCtx); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	return svc
}

// A call recorded before the channel and after it has two recordings, and
// neither holds anything of the people in Discord.
func TestACallIsRecordedAroundADiscordChannelNotInIt(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var svc *recordingSvc
	w := newDiscordWorldWith(t, func(x *discordcalls.Channel, exts map[string]string) {
		x.Fallback = &calling.Destination{Kind: calling.KindExtension, ID: exts["203"]}
	}, func(db *store.DB, setup *calls.Setup) {
		svc = &recordingSvc{Service: recordsEverything(t, db), db: db}
		setup.Companions, setup.Observe = svc.Companions, svc.Observe
	})
	svc.SetPort(w.pbx.ARI())
	svc.SetFileTime(keepsTime(w.pbx.ARI()))
	alice, bob, carol := w.pbx.Phone(w.devOf["a"]), w.pbx.Phone(w.devOf["b"]), w.pbx.Phone(w.devOf["c"])
	speaker := w.fakeSpeakers()[0]

	out, err := alice.Dial(ctx, "202")
	must(t, err)
	in, err := bob.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.Hears(ctx, bob.Tone()))
	time.Sleep(time.Second)
	// Bob sends her into the channel, where she talks with a person
	must(t, in.Transfer(ctx, "850"))
	must(t, out.Hears(ctx, aliceSpeakerTone))
	must(t, speakerHears(ctx, speaker, alice.Tone()))
	time.Sleep(2 * time.Second)
	// The bot is taken out: the call goes on to carol
	w.fake.KickBot(discordfake.GuildID)
	on, err := carol.WaitCall(ctx)
	must(t, err)
	must(t, on.Answer(ctx))
	must(t, out.Hears(ctx, carol.Tone()))
	time.Sleep(2 * time.Second)
	must(t, out.Hangup(ctx))
	_, err = w.pbx.WaitEnded(ctx, "c1")
	must(t, err)

	var rows []recording.Row
	for {
		rows, _, err = recording.List(ctx, svc.db, recording.Filter{Scope: "1=1", CallID: "c1", Limit: 10})
		must(t, err)
		if len(rows) == 2 && rows[0].State == recording.StateReady && rows[1].State == recording.StateReady {
			break
		}
		svc.Changed()
		time.Sleep(100 * time.Millisecond)
	}
	heardBob, heardCarol := false, false
	for _, r := range rows {
		file := channels(t, svc, r)[0]
		if anyHeard(file, aliceSpeakerTone) {
			t.Errorf("the recording %s holds a person in Discord", r.ID)
		}
		heardBob = heardBob || anyHeard(file, bob.Tone())
		heardCarol = heardCarol || anyHeard(file, carol.Tone())
	}
	if !heardBob || !heardCarol {
		t.Errorf("the talks before (%v) and after (%v) the channel are not both recorded", heardBob, heardCarol)
	}
	w.pbx.AssertIdle(ctx)
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(string(p))
	return len(p), nil
}

// fakeSpeakers are the people the world put into the channel.
func (w *discordWorld) fakeSpeakers() []*discordfake.Speaker {
	return w.fake.Speakers(discordfake.GuildID)
}

// roomWindow is the audio one check of a room looks at, and roomStuck how
// long both sides may take to get that much of it.
const (
	roomWindow = 300 * time.Millisecond
	roomStuck  = 10 * time.Second
)

// roomCarriesAudio watches a caller's room for its life: in window after
// window the phone hears the person in the channel and the person hears
// the phone. A window is roomWindow of audio on both sides, not of the
// clock: an Asterisk that gets no processor for a moment passes nothing
// on, and that says how busy the machine is, not whether the bridge
// carries the audio (#2618, as #1136 in the bridge's own tests). What the
// bridge loses is silence in the audio that does arrive, or nothing at all
// until roomStuck.
func roomCarriesAudio(c *phonefarm.Call, phoneHz float64, s *discordfake.Speaker, life time.Duration) error {
	began := time.Now()
	for time.Since(began) < life {
		s.Clear()
		start := time.Now()
		var phone, person []int16
		rate := 0
		for {
			phone, rate = receivedSince(c, start)
			person = s.Heard(time.Second)
			whole := rate > 0 && len(phone) >= int(roomWindow.Seconds()*float64(rate)) &&
				len(person) >= int(roomWindow.Seconds()*discordfake.SampleRate)
			if whole || time.Since(start) > roomStuck {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		toPhone, toPerson := 0.0, discordfake.Level(person, discordfake.SampleRate, phoneHz)
		if rate > 0 {
			toPhone = discordfake.Level(phone, rate, aliceSpeakerTone)
		}
		if time.Since(start) > roomStuck || toPhone <= 0.1 || toPerson <= 0.15 {
			return fmt.Errorf("%v into the room, in a window of %v: the phone got %d samples with the channel's tone at %.3f, the channel got %d with the phone's at %.3f",
				start.Sub(began).Round(10*time.Millisecond), time.Since(start).Round(10*time.Millisecond), len(phone), toPhone, len(person), toPerson)
		}
	}
	return nil
}

// receivedSince is the audio the phone received from start on.
func receivedSince(c *phonefarm.Call, start time.Time) ([]int16, int) {
	blocks, rate := c.Received()
	var pcm []int16
	for _, b := range blocks {
		if !b.At.Before(start) {
			pcm = append(pcm, b.Samples...)
		}
	}
	return pcm, rate
}

// The next caller dials the moment the last one hung up, so the bot leaves
// and joins again within moments, room after room: every room carries
// audio both ways for its whole life (#1047). NEOPBX_DISCORD_REJOIN_MINUTES
// runs the loop for that many minutes instead of three rooms.
func TestQuickRedialsKeepTheAudio(t *testing.T) {
	t.Parallel()
	w := newDiscordWorld(t)
	rooms, until := 3, time.Time{}
	if v := os.Getenv("NEOPBX_DISCORD_REJOIN_MINUTES"); v != "" {
		m, err := strconv.Atoi(v)
		must(t, err)
		rooms, until = 1<<30, time.Now().Add(time.Duration(m)*time.Minute)
	}
	phones := []*phonefarm.Phone{w.pbx.Phone(w.devOf["a"]), w.pbx.Phone(w.devOf["b"])}
	speaker := w.fakeSpeakers()[0]
	n := 0
	for ; n < rooms && (until.IsZero() || time.Now().Before(until)); n++ {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		ph := phones[n%2]
		c, err := ph.Dial(ctx, "850")
		must(t, err)
		must(t, c.WaitAnswered(ctx))
		if err := c.Hears(ctx, aliceSpeakerTone); err != nil {
			cancel()
			t.Fatalf("room %d: %v", n, err)
		}
		must(t, speakerHears(ctx, speaker, ph.Tone()))
		life := time.Duration(2000+n%4*700) * time.Millisecond
		if err := roomCarriesAudio(c, ph.Tone(), speaker, life); err != nil {
			cancel()
			t.Fatalf("room %d: %v; %s", n, err, w.fake.Debug())
		}
		must(t, c.Hangup(ctx))
		cancel()
	}
	t.Logf("%d rooms carried audio both ways for their whole life", n)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for w.fake.BotChannel(discordfake.GuildID) != "" && ctx.Err() == nil {
		time.Sleep(50 * time.Millisecond)
	}
	w.pbx.AssertIdle(ctx)
}
