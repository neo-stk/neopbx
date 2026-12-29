package discordcalls_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/static"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/discord"
	"github.com/neodeskapp/neopbx/neopbx-server/discord/discordfake"
	"github.com/neodeskapp/neopbx/neopbx-server/discordcalls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

const messageSecret = "test-only-server-secret-of-some-length"

// pressed is the engine as the buttons see it.
type pressed struct {
	mu        sync.Mutex
	got       []string
	err       error
	unwritten chan string
	written   atomic.Int64
}

func (p *pressed) DiscordPress(_ context.Context, call string, _ int64, a engine.DiscordAction, by string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.got = append(p.got, call+" "+string(a)+" "+by)
	return p.err
}

func (p *pressed) DiscordWritten(_ context.Context, call string, _ int64) error {
	p.written.Add(1)
	return nil
}

func (p *pressed) DiscordUnwritten(_ context.Context, call string, _ int64) error {
	select {
	case p.unwritten <- call:
	default:
	}
	return nil
}

func (p *pressed) calls() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.got)
}

// messageWorld is a service whose bot is in the fake Discord's server, with a
// channel people of the support team answer.
type messageWorld struct {
	t     *testing.T
	db    *store.DB
	fake  *discordfake.Fake
	svc   *discordcalls.Service
	calls *pressed
	on    func(engine.DiscordCall)
	call  engine.DiscordCall
}

func newMessageWorld(t *testing.T, change func(*discordcalls.Channel)) *messageWorld {
	t.Helper()
	ctx := context.Background()
	f, err := discordfake.New(discordfake.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	w := &messageWorld{t: t, db: storetest.Migrated(t), fake: f}
	w.start()
	checked, err := w.svc.CheckToken(ctx, discordfake.Token)
	if err != nil {
		t.Fatal(err)
	}
	dept, err := access.DefaultDepartment(ctx, w.db)
	if err != nil {
		t.Fatal(err)
	}
	x := discordcalls.NewChannel()
	if err := w.db.InTx(ctx, func(tx *store.Tx) error {
		bot, err := discordcalls.CreateBot(ctx, tx, discordcalls.Bot{Name: "Fernhill bot", UserID: checked.UserID, ApplicationID: checked.ApplicationID}, checked.Sealed, time.Now())
		if err != nil {
			return err
		}
		x.DepartmentID, x.BotID, x.GuildID, x.ChannelID = strconv.FormatInt(dept, 10), strconv.FormatInt(bot, 10), discordfake.GuildID, discordfake.ChannelSupport
		x.Number, x.Name, x.ControlRole, x.PingRole = "850", "Support", discordfake.RoleSupport, discordfake.RoleSupport
		if change != nil {
			change(&x)
		}
		id, err := discordcalls.CreateChannel(ctx, tx, x, nil, time.Now())
		x.ID = strconv.FormatInt(id, 10)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	w.reload()
	ch, ok, err := w.svc.DiscordChannel(ctx, x.ID)
	if err != nil || !ok {
		t.Fatalf("the channel: %v %v", ok, err)
	}
	now := time.Now()
	w.call = engine.DiscordCall{Channel: ch, CallID: "c1", Visit: 1, Person: "Mira Vogt", Number: "+493023125001", State: engine.DiscordRingingState, Started: now, Since: now}
	return w
}

// start is a server's start: a service of its own over the same database.
func (w *messageWorld) start() {
	w.t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	files, err := static.Embedded()
	if err != nil {
		w.t.Fatal(err)
	}
	bundle := i18n.New(static.Sub(files, "lang"))
	if err := bundle.Load(); err != nil {
		w.t.Fatal(err)
	}
	m := discord.NewManager(discord.Options{API: w.fake.API(), Gateway: w.fake.Gateway(), Log: log})
	w.t.Cleanup(m.Close)
	svc, err := discordcalls.New(discordcalls.Options{DB: w.db, Secret: messageSecret, Manager: m, API: w.fake.API(), I18n: bundle, Log: log})
	if err != nil {
		w.t.Fatal(err)
	}
	w.svc, w.calls = svc, &pressed{unwritten: make(chan string, 1)}
	svc.Connect(w.calls)
	w.on = svc.Engine(nil).OnCall
}

func (w *messageWorld) reload() {
	w.t.Helper()
	if err := w.svc.Start(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
	w.until("the bot to connect", func() bool {
		bots, err := discordcalls.ListBots(context.Background(), w.db)
		return err == nil && len(bots) == 1 && w.svc.Status(bots[0].ID).State == discord.StateConnected && len(w.svc.Status(bots[0].ID).Guilds) == 1
	})
}

func (w *messageWorld) until(what string, ok func() bool) {
	w.t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			w.t.Fatalf("waited for %s; messages %+v", what, w.fake.Messages())
		}
	}
}

// says waits until the only message says text and shows the buttons.
func (w *messageWorld) says(text string, buttons ...string) discordfake.Message {
	w.t.Helper()
	var m discordfake.Message
	w.until("the message to say "+text+" with "+strings.Join(buttons, ", "), func() bool {
		all := w.fake.Messages()
		if len(all) != 1 {
			return false
		}
		m = all[0]
		var have []string
		for _, b := range m.Buttons {
			have = append(have, b.Label)
		}
		return strings.Contains(m.Content, text) && slices.Equal(have, buttons)
	})
	return m
}

func (w *messageWorld) state(s engine.DiscordCallState, change func(*engine.DiscordCall)) {
	w.call.State, w.call.Since = s, time.Now()
	if change != nil {
		change(&w.call)
	}
	w.on(w.call)
}

// answeredBy gives the channel another answering role.
func (w *messageWorld) answeredBy(role string) {
	w.t.Helper()
	if _, err := w.db.Exec(context.Background(), `UPDATE discord_channels SET control_role = ?`, role); err != nil {
		w.t.Fatal(err)
	}
	w.svc.Invalidate()
}

func button(t *testing.T, m discordfake.Message, label string) string {
	t.Helper()
	for _, b := range m.Buttons {
		if b.Label == label {
			return b.ID
		}
	}
	t.Fatalf("no button %s: %+v", label, m.Buttons)
	return ""
}

// A channel whose answering role was deleted in Discord lets no call ring: the
// engine sends it on at once instead of ringing where nobody can answer.
func TestACallCannotRingAfterItsAnsweringRoleWasRemoved(t *testing.T) {
	var botID string
	w := newMessageWorld(t, func(ch *discordcalls.Channel) { botID = ch.BotID })
	if !w.call.Channel.Answerable {
		t.Fatal("the support role cannot answer")
	}
	w.fake.RemoveRole(discordfake.GuildID, discordfake.RoleSupport)
	w.until("the role to disappear", func() bool {
		roles, err := w.svc.Roles(botID, discordfake.GuildID)
		return err == nil && !slices.ContainsFunc(roles, func(r discord.RoleInfo) bool { return r.ID == discordfake.RoleSupport })
	})
	ch, ok, err := w.svc.DiscordChannel(t.Context(), w.call.Channel.ID)
	if err != nil || !ok || ch.Answerable {
		t.Fatalf("channel available %v, answerable %v: %v", ok, ch.Answerable, err)
	}
}

// One message follows a call from ringing to its end, notifies the role once
// and names nobody unless the channel lets it.
func TestOneMessageFollowsACall(t *testing.T) {
	w := newMessageWorld(t, nil)
	w.state(engine.DiscordRingingState, nil)
	m := w.says("A caller is calling", "Answer", "Decline")
	w.until("the engine to hear that the message is there", func() bool { return w.calls.written.Load() == 1 })
	if m.Channel != discordfake.ChannelSupport || !slices.Equal(m.Pings, []string{discordfake.RoleSupport}) {
		t.Fatalf("message %+v", m)
	}
	w.state(engine.DiscordTalking, func(d *engine.DiscordCall) { d.AcceptedBy, d.SendOn = "1600000000000000001", true })
	w.says("Answered by <@1600000000000000001>", "Mute", "Send on", "Hang up")
	w.state(engine.DiscordTalking, func(d *engine.DiscordCall) { d.Muted = true })
	w.says("The caller is muted.", "Unmute", "Send on", "Hang up")
	w.state(engine.DiscordWaiting, func(d *engine.DiscordCall) { d.Muted = false })
	w.says("has been waiting in the channel since", "Send on", "Hang up")
	w.state(engine.DiscordOver, func(d *engine.DiscordCall) { d.Reason = "left" })
	m = w.says("ended at <t:")
	for _, c := range m.Contents {
		if strings.Contains(c, "Mira") || strings.Contains(c, "4930") {
			t.Fatalf("Discord learned who called: %s", c)
		}
	}
	w.until("nothing to be left to close", func() bool { return w.open() == 0 })
}

func (w *messageWorld) open() int {
	w.t.Helper()
	var n int
	if err := w.db.QueryRow(context.Background(), `SELECT COUNT(*) FROM discord_messages`).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

// A name from outside is plain text in the message; the number is there only
// when the channel shows it.
func TestAMessageNamesTheCallerWhenTheChannelLetsIt(t *testing.T) {
	w := newMessageWorld(t, func(x *discordcalls.Channel) { x.ShowCallerName, x.ShowNumber = true, true })
	w.call.Person = "@everyone [x](https://example.org)"
	w.state(engine.DiscordWaiting, nil)
	m := w.says(`\+493023125001`, "Hang up")
	if strings.Contains(m.Content, "@everyone") || strings.Contains(m.Content, "[x](") {
		t.Fatalf("the name is not plain: %s", m.Content)
	}
}

// A press counts only from somebody with the role, for this call's message;
// everybody else is told so alone.
func TestOnlyTheRolePressesTheButtons(t *testing.T) {
	w := newMessageWorld(t, nil)
	w.state(engine.DiscordRingingState, nil)
	m := w.says("A caller is calling", "Answer", "Decline")
	answer := button(t, m, "Answer")
	refused := func(what string, a discordfake.Answer, err error) {
		t.Helper()
		if err != nil || !a.Private || a.Text == "" {
			t.Errorf("%s: answer %+v, %v", what, a, err)
		}
		if got := w.calls.calls(); len(got) != 0 {
			t.Fatalf("%s reached the call: %v", what, got)
		}
	}
	const user = "1600000000000000001"
	a, err := w.fake.Press(m.ID, answer, user, discordfake.RoleSilent)
	refused("another role", a, err)
	a, err = w.fake.Press(m.ID, answer, user)
	refused("no role", a, err)
	for _, field := range []string{"application_id", "guild_id", "channel_id", "message"} {
		a, err = w.fake.PressWith(m.ID, answer, user, []string{discordfake.RoleSupport}, func(i map[string]any) {
			if i[field] = "1700000000000000099"; field == "message" {
				i[field] = map[string]any{"id": "1700000000000000099"}
			}
		})
		refused("another "+field, a, err)
	}
	if a, err = w.fake.Press(m.ID, answer, user, discordfake.RoleSupport); err != nil || a.Text != "" {
		t.Fatalf("the answer to a press that counts: %+v, %v", a, err)
	}
	if got := w.calls.calls(); !slices.Equal(got, []string{"c1 accept " + user}) {
		t.Fatalf("the call got %v", got)
	}
	// The next one finds the call gone on
	w.calls.mu.Lock()
	w.calls.err = engine.ErrDiscordTooLate
	w.calls.mu.Unlock()
	if a, err = w.fake.Press(m.ID, answer, user, discordfake.RoleSupport); err != nil || !a.Private || !strings.Contains(a.Text, "changed") {
		t.Fatalf("the answer to a press that came too late: %+v, %v", a, err)
	}
}

// A call that rings goes on at once when what somebody could answer it with is
// gone from Discord; a server that is only unavailable, or another role, changes
// nothing.
func TestARingingCallGoesOnWhenItsPlaceInDiscordIsGone(t *testing.T) {
	for name, tc := range map[string]struct {
		lose func(*messageWorld)
		on   bool
	}{
		"the bot is removed from the server":       {func(w *messageWorld) { w.fake.RemoveBotFromServer(discordfake.GuildID) }, true},
		"the voice channel is deleted":             {func(w *messageWorld) { w.fake.DeleteChannel(discordfake.GuildID, discordfake.ChannelSupport) }, true},
		"the answering role is deleted":            {func(w *messageWorld) { w.fake.RemoveRole(discordfake.GuildID, discordfake.RoleSupport) }, true},
		"the bot is removed from the phone system": {func(w *messageWorld) { w.svc.Manager().SetBots(nil) }, true},
		"Discord refuses the bot":                  {func(w *messageWorld) { w.fake.RefuseToken(true); w.fake.DropGateway() }, true},
		"the role the channel has by now is deleted": {func(w *messageWorld) {
			w.answeredBy(discordfake.RoleSilent)
			w.fake.RemoveRole(discordfake.GuildID, discordfake.RoleSilent)
		}, true},
		"the role the channel had before is deleted": {func(w *messageWorld) {
			w.answeredBy(discordfake.RoleSilent)
			w.fake.RemoveRole(discordfake.GuildID, discordfake.RoleSupport)
		}, false},
		"another voice channel is deleted": {func(w *messageWorld) { w.fake.DeleteChannel(discordfake.GuildID, discordfake.ChannelLounge) }, false},
		"another role is deleted":          {func(w *messageWorld) { w.fake.RemoveRole(discordfake.GuildID, discordfake.RoleSilent) }, false},
		"the server is unavailable":        {func(w *messageWorld) { w.fake.ServerUnavailable(discordfake.GuildID) }, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newMessageWorld(t, nil)
			w.state(engine.DiscordRingingState, nil)
			w.says("A caller is calling", "Answer", "Decline")
			tc.lose(w)
			wait := 5 * time.Second
			if !tc.on {
				wait = 300 * time.Millisecond
			}
			select {
			case call := <-w.calls.unwritten:
				if !tc.on || call != w.call.CallID {
					t.Fatalf("the engine heard about %s", call)
				}
			case <-time.After(wait):
				if tc.on {
					t.Fatal("the call rings on though nobody can answer it")
				}
			}
			w.state(engine.DiscordOver, func(d *engine.DiscordCall) { d.Reason = "no_message" })
		})
	}
}

// A slow Discord holds nothing up, and a call whose message cannot be written
// hears of it.
func TestAMessageThatCannotBeWritten(t *testing.T) {
	w := newMessageWorld(t, nil)
	release := w.fake.HoldWrites()
	began := time.Now()
	w.state(engine.DiscordRingingState, nil)
	time.Sleep(200 * time.Millisecond)
	if w.calls.written.Load() != 0 {
		t.Fatal("the engine heard of a message that is not there yet")
	}
	began = time.Now()
	w.state(engine.DiscordTalking, nil)
	if took := time.Since(began); took > time.Second {
		t.Fatalf("the engine waited %s for Discord", took)
	}
	release()
	w.says("has been talking", "Mute", "Hang up")
	w.state(engine.DiscordOver, func(d *engine.DiscordCall) { d.Reason = "left" })
	w.says("ended at")

	// The bot may not write any more
	w.fake.DenyInChannel(discordfake.GuildID, discordfake.ChannelSupport, discordfake.PermSendMessages)
	w.call.CallID, w.call.Visit = "c2", 2
	w.state(engine.DiscordRingingState, nil)
	select {
	case call := <-w.calls.unwritten:
		if call != "c2" {
			t.Fatalf("the engine heard about %s", call)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the engine never heard that nobody can answer")
	}
}

// A server that stopped in a call ends its message when it is back, and an
// old button does nothing but go.
func TestAServersStartClosesOldMessages(t *testing.T) {
	w := newMessageWorld(t, nil)
	w.state(engine.DiscordRingingState, nil)
	m := w.says("A caller is calling", "Answer", "Decline")
	w.until("the message to be remembered", func() bool { return w.open() == 1 })
	answer := button(t, m, "Answer")
	w.svc.Manager().Close()
	w.start()
	w.reload()
	w.says("is over.")
	w.until("nothing to be left to close", func() bool { return w.open() == 0 })
	if _, err := w.fake.Press(m.ID, answer, "1600000000000000001", discordfake.RoleSupport); err != nil {
		t.Fatal(err)
	}
	if got := w.calls.calls(); len(got) != 0 {
		t.Fatalf("an old button reached a call: %v", got)
	}
}

// Two callers in one channel have a message each, and a press goes to the
// call its message is about. A press on a message whose call is over is too
// late, also in the moment the caller hangs up.
func TestTwoCallersHaveAMessageEach(t *testing.T) {
	w := newMessageWorld(t, func(x *discordcalls.Channel) { x.ShowCallerName = true })
	first, second := w.call, w.call
	first.State, second.State = engine.DiscordTalking, engine.DiscordTalking
	second.CallID, second.Visit, second.Person = "c2", 2, "Jonas Weber"
	w.on(first)
	w.on(second)
	var of map[string]discordfake.Message
	w.until("two messages", func() bool {
		of = map[string]discordfake.Message{}
		for _, m := range w.fake.Messages() {
			of[strings.Split(m.Content, "**")[1]] = m
		}
		return len(of) == 2
	})
	const user = "1600000000000000001"
	jonas := of["Jonas Weber"]
	hangUp := button(t, jonas, "Hang up")
	if a, err := w.fake.Press(jonas.ID, hangUp, user, discordfake.RoleSupport); err != nil || a.Text != "" {
		t.Fatalf("answer %+v, %v", a, err)
	}
	if a, err := w.fake.Press(of["Mira Vogt"].ID, hangUp, user, discordfake.RoleSupport); err != nil || !a.Private {
		t.Fatalf("a button under the other call's message: %+v, %v", a, err)
	}
	if got := w.calls.calls(); !slices.Equal(got, []string{"c2 hang_up " + user}) {
		t.Fatalf("the calls got %v", got)
	}
	// The caller hangs up while somebody presses: the engine has moved on, the
	// message has not
	w.calls.mu.Lock()
	w.calls.err = engine.ErrDiscordTooLate
	w.calls.mu.Unlock()
	mira := of["Mira Vogt"]
	pressed := make(chan discordfake.Answer, 1)
	go func() {
		a, _ := w.fake.Press(mira.ID, button(t, mira, "Mute"), user, discordfake.RoleSupport)
		pressed <- a
	}()
	first.State, first.Since, first.Reason = engine.DiscordOver, time.Now(), "left"
	w.on(first)
	if a := <-pressed; !a.Private || !strings.Contains(a.Text, "changed") {
		t.Fatalf("a press as the caller hangs up: %+v", a)
	}
	w.until("the message to end", func() bool {
		return slices.ContainsFunc(w.fake.Messages(), func(m discordfake.Message) bool { return m.ID == mira.ID && len(m.Buttons) == 0 })
	})
	if a, err := w.fake.Press(mira.ID, button(t, mira, "Mute"), user, discordfake.RoleSupport); err != nil || !a.Private || !strings.Contains(a.Text, "changed") {
		t.Fatalf("a press after the end: %+v, %v", a, err)
	}
}

// States that follow each other quickly become few edits, and the last one is
// always written.
func TestAMessageIsNotEditedForEveryState(t *testing.T) {
	w := newMessageWorld(t, nil)
	w.state(engine.DiscordTalking, nil)
	w.says("has been talking", "Mute", "Hang up")
	began := time.Now()
	for i := range 20 {
		w.state(engine.DiscordTalking, func(d *engine.DiscordCall) { d.Muted = i%2 == 0 })
		time.Sleep(20 * time.Millisecond)
	}
	w.state(engine.DiscordOver, func(d *engine.DiscordCall) { d.Reason = "left" })
	m := w.says("ended at")
	if most := 2 + int(time.Since(began)/time.Second); len(m.Contents) > most {
		t.Fatalf("%d versions in %s", len(m.Contents), time.Since(began))
	}
}
