package discordcalls

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/discord"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The messages about calls (docs/discord.md): one per call in the voice
// channel's own chat, edited as the call goes on, with buttons for the people
// of a role. The engine says what happens (engine.Discord.OnCall) and never
// waits: each call has a goroutine that writes the latest state and leaves
// out what was overtaken. A press comes back over the gateway and is checked
// here against the message, the call and the person's role; the engine checks
// that the call is still in the state the button was for.

// Calls is the engine the buttons act on.
type Calls interface {
	DiscordPress(ctx context.Context, callID string, visit int64, action engine.DiscordAction, by string) error
	DiscordWritten(ctx context.Context, callID string, visit int64) error
	DiscordUnwritten(ctx context.Context, callID string, visit int64) error
}

const (
	// messageTry limits one try to write or edit a message.
	messageTry = 10 * time.Second
	// ringingTry is how long the message of a ringing call may take: nobody
	// can answer the call before it is there.
	ringingTry = 8 * time.Second
	// messageGiveUp is how long the end of a call is tried to be written; the
	// next start of the server tries again.
	messageGiveUp = 10 * time.Minute
	// pressTime is what a press may take in all, its answer too: Discord waits
	// three seconds. pressWork is what of it the checks and the call may take.
	pressTime = 2500 * time.Millisecond
	pressWork = 1500 * time.Millisecond
	// editEvery is the least time between two states of a message.
	editEvery = time.Second
	// pressedLate is how long a message that is over still tells who presses
	// its buttons that they are too late.
	pressedLate = time.Minute
	// maxNameInMessage cuts long names.
	maxNameInMessage = 80
)

type messages struct {
	mu    sync.Mutex
	calls Calls
	// open holds the messages of calls that go on by the id their buttons
	// carry, current the same by the call's visit to the channel.
	open    map[string]*callMessage
	current map[int64]*callMessage
}

// callMessage is the message about one call.
type callMessage struct {
	id   string
	wake chan struct{}
	// bot and ch, the channel when the call came, are set before written is
	// closed and never change after.
	bot int64
	ch  Channel

	mu    sync.Mutex
	state engine.DiscordCall
	// talked is set once somebody in Discord was with the caller.
	talked bool
	// message is the message's id in Discord, "" until it is written; written
	// is closed then, or when it never will be.
	message string
	written chan struct{}
}

// Connect gives the messages' buttons the engine they act on.
func (s *Service) Connect(calls Calls) {
	s.msgs.mu.Lock()
	s.msgs.calls = calls
	s.msgs.mu.Unlock()
	if s.o.Manager != nil {
		s.o.Manager.OnPress(s.press)
		s.o.Manager.OnGone(s.onGone)
	}
}

func (s *Service) callsNow() Calls {
	s.msgs.mu.Lock()
	defer s.msgs.mu.Unlock()
	return s.msgs.calls
}

// onCall takes a call's state from the engine's loop.
func (s *Service) onCall(d engine.DiscordCall) {
	if s.o.Manager == nil {
		return
	}
	s.msgs.mu.Lock()
	defer s.msgs.mu.Unlock()
	m := s.msgs.current[d.Visit]
	if m == nil {
		if d.State == engine.DiscordOver {
			return
		}
		b := make([]byte, 10)
		_, _ = rand.Read(b)
		m = &callMessage{id: hex.EncodeToString(b), wake: make(chan struct{}, 1), written: make(chan struct{}), state: d}
		if s.msgs.open == nil {
			s.msgs.open, s.msgs.current = map[string]*callMessage{}, map[int64]*callMessage{}
		}
		s.msgs.open[m.id], s.msgs.current[d.Visit] = m, m
		go s.keepMessage(m)
	}
	m.mu.Lock()
	m.state = d
	m.talked = m.talked || d.State == engine.DiscordTalking
	m.mu.Unlock()
	if d.State == engine.DiscordOver {
		delete(s.msgs.current, d.Visit)
	}
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// onGone sends the ringing calls on whose message or whose answering role went
// with what a bot lost: nobody can answer them any more. Calls in a voice
// channel end with the bot's connection.
func (s *Service) onGone(g discord.Gone) {
	calls := s.callsNow()
	if calls == nil {
		return
	}
	s.msgs.mu.Lock()
	open := slices.Collect(maps.Values(s.msgs.open))
	s.msgs.mu.Unlock()
	for _, m := range open {
		go func() {
			<-m.written // one being written may still make it before it is gone
			ctx, cancel := context.WithTimeout(context.Background(), messageTry)
			defer cancel()
			// The role as the channel has it now, as for a press
			role := m.ch.ControlRole
			if ch, err := s.channel(ctx, m.ch.ID); err == nil {
				role = ch.ControlRole
			}
			if g.BotID != m.bot || g.GuildID != "" && g.GuildID != m.ch.GuildID || g.ChannelID != "" && g.ChannelID != m.ch.ChannelID ||
				g.RoleID != "" && g.RoleID != role {
				return
			}
			if d, _ := m.now(); d.State == engine.DiscordRingingState {
				_ = calls.DiscordUnwritten(ctx, d.CallID, d.Visit)
			}
		}()
	}
}

func (m *callMessage) now() (engine.DiscordCall, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state, m.talked
}

// keepMessage writes a call's message and keeps it current until the call is
// over.
func (s *Service) keepMessage(m *callMessage) {
	defer func() {
		time.AfterFunc(pressedLate, func() {
			s.msgs.mu.Lock()
			delete(s.msgs.open, m.id)
			s.msgs.mu.Unlock()
		})
	}()
	// shown is what Discord shows, as far as that is known
	shown := ""
	d, _ := m.now()
	ctx, cancel := context.WithTimeout(context.Background(), messageTry)
	ch, err := s.channel(ctx, d.Channel.ID)
	cancel()
	if err == nil {
		m.ch = ch
		m.bot, _ = parseID(ch.BotID)
		shown, err = s.create(m)
	}
	close(m.written)
	if err != nil {
		s.o.Log.Warn("the message about a call was not written into the Discord channel's chat", "channel", d.Channel.Number, "err", err)
		if calls := s.callsNow(); calls != nil {
			ctx, cancel := context.WithTimeout(context.Background(), messageTry)
			defer cancel()
			_ = calls.DiscordUnwritten(ctx, d.CallID, d.Visit)
		}
		return
	}
	if m.message == "" {
		return // over before anything was written
	}
	wait, last := time.Second, time.Now()
	var overSince time.Time
	for {
		// What comes in between is left out, the state after the wait is not
		time.Sleep(time.Until(last.Add(editEvery)))
		d, talked := m.now()
		msg := s.render(m, d, talked)
		over := d.State == engine.DiscordOver
		if over && overSince.IsZero() {
			overSince = time.Now()
		}
		if text := shownText(msg); text != shown {
			ctx, cancel := context.WithTimeout(context.Background(), messageTry)
			err := s.o.Manager.Edit(ctx, m.bot, m.ch.ChannelID, m.message, msg)
			cancel()
			last = time.Now()
			switch {
			case err == nil:
				shown, wait = text, time.Second
			case lost(err):
				s.forgetMessage(m.ch.ChannelID, m.message)
				return
			default:
				if over && time.Since(overSince) > messageGiveUp {
					s.o.Log.Warn("the end of a call was not written into the Discord channel's chat", "channel", m.ch.Number, "err", err)
					return // the next start writes it
				}
				select {
				case <-m.wake:
				case <-time.After(wait):
				}
				wait = min(2*wait, 30*time.Second)
				continue
			}
		}
		if over {
			s.forgetMessage(m.ch.ChannelID, m.message)
			return
		}
		<-m.wake
	}
}

// create writes the message. A try that ended without an answer from Discord
// is made again under the same nonce, so no message stays behind unknown. It
// answers what Discord shows, "" when that is not sure.
func (s *Service) create(m *callMessage) (shown string, err error) {
	first := time.Now()
	for try := 0; ; try++ {
		d, talked := m.now()
		if d.State == engine.DiscordOver && try == 0 {
			return "", nil
		}
		msg := s.render(m, d, talked)
		if shown = ""; try == 0 {
			shown = shownText(msg)
		}
		msg.PingRole, msg.Nonce = m.ch.PingRole, m.id
		limit := messageTry
		if d.State == engine.DiscordRingingState {
			limit = ringingTry
		}
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		id, err := s.o.Manager.Write(ctx, m.bot, m.ch.ChannelID, msg)
		cancel()
		if err == nil {
			m.mu.Lock()
			m.message = id
			m.mu.Unlock()
			if calls := s.callsNow(); calls != nil && d.State == engine.DiscordRingingState {
				ctx, cancel := context.WithTimeout(context.Background(), messageTry)
				_ = calls.DiscordWritten(ctx, d.CallID, d.Visit)
				cancel()
			}
			s.rememberMessage(m, s.text("discord.msg_over", i18n.Vars{"caller": s.callerText(m.ch, d)}))
			return shown, nil
		}
		if lost(err) || errors.Is(err, discord.ErrTokenRefused) || errors.Is(err, discord.ErrBotOff) || time.Since(first) > 30*time.Second {
			return "", err
		}
		if d.State == engine.DiscordRingingState {
			if calls := s.callsNow(); calls != nil {
				// Nobody can answer: the call goes on, the message may still turn up
				ctx, cancel := context.WithTimeout(context.Background(), messageTry)
				_ = calls.DiscordUnwritten(ctx, d.CallID, d.Visit)
				cancel()
			}
		}
		time.Sleep(time.Second)
	}
}

func shownText(m discord.Message) string { return fmt.Sprint(m.Content, m.Buttons) }

func (s *Service) text(key string, vars i18n.Vars) string {
	if s.o.I18n == nil {
		return key
	}
	return s.o.I18n.T(s.o.Language(), key, vars)
}

// callerText is who calls, as the channel's settings let Discord know: plain
// text from outside, in bold.
func (s *Service) callerText(ch Channel, d engine.DiscordCall) string {
	name := ""
	if ch.ShowCallerName {
		name = d.Person
	}
	if name = discord.EscapeText(name, maxNameInMessage); name != "" {
		name = "**" + name + "**"
	}
	number := ""
	if ch.ShowNumber {
		number = discord.EscapeText(d.Number, maxNameInMessage)
	}
	switch {
	case name != "" && number != "":
		return name + " (" + number + ")"
	case name != "":
		return name
	case number != "":
		return "**" + number + "**"
	}
	return s.text("discord.msg_caller", nil)
}

func userText(id string) string { return "<@" + id + ">" }

func timeText(t time.Time) string { return fmt.Sprintf("<t:%d:t>", t.Unix()) }

// render is the message for a call's state.
func (s *Service) render(m *callMessage, d engine.DiscordCall, talked bool) discord.Message {
	vars := i18n.Vars{"caller": s.callerText(m.ch, d), "time": timeText(d.Since), "who": userText(d.EndedBy)}
	key := map[engine.DiscordCallState]string{engine.DiscordRingingState: "discord.msg_ringing", engine.DiscordWaiting: "discord.msg_waiting",
		engine.DiscordTalking: "discord.msg_talking", engine.DiscordOver: "discord.msg_ended"}[d.State]
	if d.State == engine.DiscordOver {
		switch {
		case d.EndedBy != "" && d.Reason == string(engine.DiscordDeclined):
			key = "discord.msg_declined"
		case d.EndedBy != "" && d.Reason == string(engine.DiscordSentOn):
			key = "discord.msg_sent_on"
		case d.EndedBy != "" && d.Reason == "hung_up":
			key = "discord.msg_hung_up"
		case !talked:
			key = "discord.msg_missed"
			vars["time"] = timeText(d.Started)
		}
	}
	lines := []string{s.text(key, vars)}
	if m.ch.PingRole != "" && d.State != engine.DiscordOver {
		lines[0] = "<@&" + m.ch.PingRole + "> " + lines[0]
	}
	if d.AcceptedBy != "" {
		lines = append(lines, s.text("discord.msg_answered_by", i18n.Vars{"who": userText(d.AcceptedBy)}))
	}
	switch {
	case d.State == engine.DiscordOver:
	case d.Muted:
		lines = append(lines, s.text("discord.msg_muted", nil))
	case d.SelfMuted:
		lines = append(lines, s.text("discord.msg_muted_self", nil))
	}
	msg := discord.Message{Content: strings.Join(lines, "\n")}
	if d.State == engine.DiscordOver || !d.Channel.Answerable {
		return msg
	}
	add := func(a engine.DiscordAction, label string, style discord.ButtonStyle) {
		msg.Buttons = append(msg.Buttons, discord.Button{ID: string(a) + ":" + m.id, Label: s.text(label, nil), Style: style})
	}
	if d.State == engine.DiscordRingingState {
		add(engine.DiscordAccept, "discord.press_answer", discord.ButtonSuccess)
		add(engine.DiscordDecline, "discord.press_decline", discord.ButtonDanger)
		return msg
	}
	switch {
	case d.Muted:
		add(engine.DiscordUnmute, "discord.press_unmute", discord.ButtonSecondary)
	case d.State == engine.DiscordTalking:
		add(engine.DiscordMute, "discord.press_mute", discord.ButtonSecondary)
	}
	if d.SendOn {
		add(engine.DiscordSendOn, "discord.press_send_on", discord.ButtonSecondary)
	}
	add(engine.DiscordHangUp, "discord.press_hang_up", discord.ButtonDanger)
	return msg
}

// press does what a button says, once every check holds.
func (s *Service) press(p discord.Press) {
	answer, cancel := context.WithTimeout(context.Background(), pressTime)
	defer cancel()
	ctx, stop := context.WithTimeout(answer, pressWork)
	defer stop()
	log := s.o.Log.With("bot", p.BotID)
	tell := func(text string) {
		if err := p.Tell(answer, text); err != nil {
			log.Info("the answer to a button in Discord did not arrive", "err", err)
		}
	}
	action, id, _ := strings.Cut(p.ButtonID, ":")
	s.msgs.mu.Lock()
	m := s.msgs.open[id]
	calls := s.msgs.calls
	s.msgs.mu.Unlock()
	if m == nil {
		// The call is long over, or the server started again since
		if err := p.TakeButtons(answer); err != nil {
			log.Info("the buttons of an old message in Discord did not go", "err", err)
		}
		return
	}
	select {
	case <-m.written: // a press may be faster than the answer to the message
	case <-ctx.Done():
		tell(s.text("discord.action_failed", nil))
		return
	}
	d, _ := m.now()
	m.mu.Lock()
	message := m.message
	m.mu.Unlock()
	bot, err := GetBot(ctx, s.o.DB, m.bot)
	if err != nil || calls == nil {
		tell(s.text("discord.action_failed", nil))
		return
	}
	if message == "" || p.BotID != m.bot || p.ApplicationID != bot.ApplicationID || p.GuildID != m.ch.GuildID || p.ChannelID != m.ch.ChannelID || p.MessageID != message {
		log.Warn("a button in Discord that is not the call's was refused", "channel", m.ch.Number)
		tell(s.text("discord.press_too_late", nil))
		return
	}
	// The role as the channel has it now, not when the call came
	ch, err := s.channel(ctx, m.ch.ID)
	if err != nil {
		tell(s.text("discord.press_too_late", nil))
		return
	}
	if !p.HasRole(ch.ControlRole) {
		tell(s.text("discord.press_no_role", nil))
		return
	}
	switch err := calls.DiscordPress(ctx, d.CallID, d.Visit, engine.DiscordAction(action), p.UserID); {
	case err == nil:
	case errors.Is(err, engine.ErrDiscordTooLate):
		tell(s.text("discord.press_too_late", nil))
		return
	default:
		log.Warn("a button in Discord did not work", "channel", ch.Number, "err", err)
		tell(s.text("discord.action_failed", nil))
		return
	}
	if err := p.Accept(answer); err != nil {
		log.Info("the answer to a button in Discord did not arrive", "err", err)
	}
	dept, _ := parseID(ch.DepartmentID)
	s.audit("discord_channel."+action, ch.ID, dept, "Discord "+p.UserID, map[string]any{"call_id": d.CallID, "name": ch.Name, "number": ch.Number, "discord_user_id": p.UserID})
}

func (s *Service) audit(action, channel string, dept int64, who string, details map[string]any) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		return auditlog.Write(ctx, tx, auditlog.Actor{Name: who, Via: auditlog.ViaSystem}, auditlog.Entry{Action: action,
			TargetType: "discord_channel", TargetID: channel, DepartmentID: dept, Details: details})
	}); err != nil {
		s.o.Log.Warn("an audit entry of a Discord channel was not saved", "err", err)
	}
}

func (s *Service) rememberMessage(m *callMessage, closed string) {
	ctx, cancel := context.WithTimeout(context.Background(), messageTry)
	defer cancel()
	if _, err := s.o.DB.Exec(ctx, `INSERT INTO discord_messages (bot_id, channel_id, message_id, closed, created_at) VALUES (?, ?, ?, ?, ?)`,
		m.bot, m.ch.ChannelID, m.message, closed, store.TimeValue(s.o.Now())); err != nil {
		s.o.Log.Warn("a message in a Discord channel's chat was not remembered; it stays open if the server stops now", "err", err)
	}
}

func (s *Service) forgetMessage(channel, message string) {
	ctx, cancel := context.WithTimeout(context.Background(), messageTry)
	defer cancel()
	if _, err := s.o.DB.Exec(ctx, `DELETE FROM discord_messages WHERE channel_id = ? AND message_id = ?`, channel, message); err != nil {
		s.o.Log.Warn("a closed message in a Discord channel's chat was not forgotten", "err", err)
	}
}

// closeOld ends the messages of calls the server was stopped in, until each
// is written or gone; the server runs it at its start.
func (s *Service) closeOld(ctx context.Context) {
	started, wait := s.o.Now(), 2*time.Second
	for {
		left, err := s.closeRound(ctx, started)
		if err != nil && ctx.Err() == nil {
			s.o.Log.Warn("the messages of old calls in Discord could not be read", "err", err)
		}
		if err == nil && left == 0 {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(2*wait, 5*time.Minute)
	}
}

// closeRound tries every message from before started once and says how many
// are left.
func (s *Service) closeRound(ctx context.Context, started time.Time) (int, error) {
	type old struct {
		bot                      int64
		channel, message, closed string
	}
	rows, err := s.o.DB.Query(ctx, `SELECT bot_id, channel_id, message_id, closed FROM discord_messages WHERE created_at < ? ORDER BY created_at`,
		store.TimeValue(started))
	if err != nil {
		return 0, err
	}
	var list []old
	for rows.Next() {
		var x old
		if err := rows.Scan(&x.bot, &x.channel, &x.message, &x.closed); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	left := 0
	for _, x := range list {
		try, cancel := context.WithTimeout(ctx, messageTry)
		err := s.o.Manager.Edit(try, x.bot, x.channel, x.message, discord.Message{Content: x.closed})
		cancel()
		if err != nil && !lost(err) {
			left++
			continue
		}
		s.forgetMessage(x.channel, x.message)
	}
	return left, nil
}

// lost reports whether Discord will never take the message: it was deleted,
// or the bot may not write there.
func lost(err error) bool {
	var refused *discord.APIError
	return errors.As(err, &refused) && (refused.Status == http.StatusNotFound || refused.Status == http.StatusForbidden || refused.Status == http.StatusBadRequest)
}
