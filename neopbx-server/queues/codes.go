package queues

import (
	"context"
	"errors"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The agents' feature codes. *62 logs the agent into every queue they
// belong to, *63 out of every one; followed by a queue's number they log
// into or out of that queue alone (*62801). *64 toggles: out of every queue
// when the agent is logged in to any, else into every one; *64801 toggles
// queue 801. A queue login key dials it with "*" and the agent's own
// number after it (*64801*201, *64*201), the name of its lamp's hint
// (#308); a number that is not the caller's own changes nothing.
const (
	CodeLogin  = "*62"
	CodeLogout = "*63"
	CodeToggle = "*64"
)

// Directory wraps the engine's directory so a dialled queue number and the
// agents' feature codes lead to the queue's destinations. Numbers the
// wrapped directory knows win. It may be called from any goroutine.
func (m *Manager) Directory(inner engine.Directory) engine.Directory {
	return &directory{Directory: inner, m: m}
}

type directory struct {
	engine.Directory
	m *Manager
}

func (d *directory) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	dest, err := d.Directory.ResolveNumber(ctx, number)
	if err == nil || !errors.Is(err, engine.ErrUnknown) {
		return dest, err
	}
	d.m.mu.Lock()
	id, ok := d.m.numbers[number]
	d.m.mu.Unlock()
	if ok {
		return engine.Destination{Kind: Kind, ID: id, Number: number}, nil
	}
	for _, code := range []string{CodeLogin, CodeLogout, CodeToggle} {
		if rest, ok := strings.CutPrefix(number, code); ok {
			return engine.Destination{Kind: KindAgentCode, ID: code + ":" + rest, Number: number}, nil
		}
	}
	return dest, err
}

// resolveCode makes the application of a feature code.
func (m *Manager) resolveCode(c *engine.Call, ref engine.Ref) (engine.Application, error) {
	code, queue, _ := strings.Cut(ref.ID, ":")
	app := &codeApp{m: m, login: code == CodeLogin, toggle: code == CodeToggle, queue: queue}
	if app.toggle {
		app.queue, app.own, app.named = strings.Cut(queue, "*")
	}
	return app, nil
}

// codeApp logs the extension whose own phone dialled the code in or out,
// says so and hangs up. A call that someone else put here (a transfer, a
// forward, a pick-up, a park) changes nobody's log-in and hears that this
// is not possible from this call (P147a).
type codeApp struct {
	m      *Manager
	login  bool
	toggle bool
	queue  string
	// own is the number after a toggle's "*" (named): it must be the
	// caller's own.
	own      string
	named    bool
	playback asterisk.PlaybackID
}

func (a *codeApp) Name() string { return "queue_agent_code" }

func (a *codeApp) Enter(c *engine.Call) {
	if c.HandedOn() {
		c.RefuseNotFromThisCall()
		return
	}
	ext := c.DialledBy()
	if a.named && (ext == "" || a.own != c.From().Number) {
		// A key with another extension's number toggles nobody
		c.RefuseNotFromThisCall()
		return
	}
	if a.toggle && ext != "" {
		a.login = !a.m.loggedInWhere(ext, a.queue)
	}
	found, closed := false, false
	if ext != "" {
		found, closed = a.m.loginAll(ext, a.queue, a.login, c.ID)
	}
	if !found {
		c.End(engine.OutcomeUnknownNumber, engine.EndedBySystem, asterisk.CauseUnallocated)
		return
	}
	if err := c.Answer(); err != nil {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	prompt := PromptAgentLoggedOut
	switch {
	case closed:
		// The queue is closed by its office hours: the login does not take
		prompt = PromptHoursClosed
	case a.login:
		prompt = PromptAgentLoggedIn
	}
	id, err := a.m.opts.Announcer.Play(c, c.Caller(), "", Prompt{ID: prompt})
	if err != nil {
		c.End(engine.OutcomeAnswered, engine.EndedBySystem, asterisk.CauseNormal)
		return
	}
	a.playback = id
	if b, ok := a.m.opts.Announcer.(Bounded); ok {
		c.After(timerPrompt, b.Length(Prompt{ID: prompt}))
	}
}

func (a *codeApp) Event(c *engine.Call, _ *engine.Leg, ev asterisk.Event) {
	if f, ok := ev.(asterisk.PlaybackFinished); ok && f.Playback.ID == a.playback {
		c.End(engine.OutcomeAnswered, engine.EndedBySystem, asterisk.CauseNormal)
	}
}

func (a *codeApp) Timer(c *engine.Call, name string) {
	if name == timerPrompt {
		stopPrompt(c, a.playback)
	}
}
func (a *codeApp) Leave(*engine.Call) {}
