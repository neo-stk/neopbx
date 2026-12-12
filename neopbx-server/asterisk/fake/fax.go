package fake

import (
	"fmt"
	"sort"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
)

// The fake has no dialplan. For fax, a test plays the dialplan helpers
// itself: Continue leaves the channel outside the application (where it
// went is InDialplan), SetDialplanVars sets what the helper sets, and
// ReturnToApp brings the channel back as the helper's Stasis() does.
// FaxTone plays a fax machine's calling tone for fax detection.

// InDialplan returns where a channel the engine sent out of the
// application went, and false while it is in the application or gone.
func (f *Fake) InDialplan(id asterisk.ChannelID) (asterisk.DialplanTarget, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.channels[id]
	if !ok || c.destroyed || c.inApp {
		return asterisk.DialplanTarget{}, false
	}
	return c.dialplan, true
}

// SetDialplanVars sets channel variables as the dialplan does, with a
// ChannelVarset for each while the application watches the channel.
func (f *Fake) SetDialplanVars(id asterisk.ChannelID, vars map[string]string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.channels[id]
	if !ok || c.destroyed {
		return fmt.Errorf("fake: no channel %s", id)
	}
	names := make([]string, 0, len(vars))
	for n := range vars {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		c.vars[n] = vars[n]
		ch := c.Channel
		f.emitLocked(asterisk.ChannelVarset{At: f.at(), Channel: &ch, Variable: n, Value: vars[n]})
	}
	return nil
}

// ReturnToApp sets vars on a channel outside the application and brings
// it back into the application with args.
func (f *Fake) ReturnToApp(id asterisk.ChannelID, args []string, vars map[string]string) error {
	if err := f.SetDialplanVars(id, vars); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.channels[id]
	if c.inApp {
		return fmt.Errorf("fake: channel %s is in the application", id)
	}
	f.enterAppLocked(c, args)
	return nil
}

func (f *Fake) enterAppLocked(c *channel, args []string) {
	c.dialplan = asterisk.DialplanTarget{}
	c.inApp = true
	c.subs++
	delete(f.quiet, c.ID)
	f.emitLocked(asterisk.StasisStart{At: f.at(), Channel: c.Channel, Args: append([]string(nil), args...)})
}

// FaxTone plays a fax machine's calling tone on a channel. With fax
// detection on (FAXOPT(faxdetect) set and not "no"), the channel leaves
// the application and comes back with astconf.FaxDetectedArg, as the
// "fax" extension of the trunks' context makes it, in the order Asterisk
// 24 sends it: a ChannelVarset of FAXEXTEN (the number it was called
// on), ChannelLeftBridge when it was in a bridge, PlaybackFinished for a
// playback on it, RecordingFinished for a recording of it (the file is
// kept), StasisEnd, then StasisStart. It works in every state
// of the call: ringing, in a bridge, during a playback. It reports
// whether detection was on.
func (f *Fake) FaxTone(id asterisk.ChannelID) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.channels[id]
	if !ok || c.destroyed || !c.inApp {
		return false
	}
	if v := c.vars["FAXOPT(faxdetect)"]; v == "" || v == "no" {
		return false
	}
	f.recordLocked("fax detected %s", id)
	delete(c.vars, "FAXOPT(faxdetect)")
	c.vars["FAXEXTEN"] = c.Dialplan.Extension
	ch := c.Channel
	f.emitLocked(asterisk.ChannelVarset{At: f.at(), Channel: &ch, Variable: "FAXEXTEN", Value: c.Dialplan.Extension})
	if c.bridge != "" {
		f.leaveBridgeLocked(c)
	}
	for pid, p := range f.playbacks {
		if p.channel == c.ID {
			f.finishPlaybackLocked(pid, asterisk.PlaybackDone)
		}
	}
	// A recording of the channel ends with the jump and keeps its file,
	// as Asterisk's does when the channel leaves Stasis.
	for name, r := range f.recordings {
		if r.channel == c.ID {
			f.finishRecordingLocked(name, asterisk.RecordingStateDone)
		}
	}
	f.leaveAppLocked(c)
	f.enterAppLocked(c, []string{astconf.FaxDetectedArg})
	return true
}

// HangUpRunningHandler hangs up a channel outside the application as its
// far end does, while a hangup handler sets vars: ChannelHangupRequest,
// a ChannelVarset per variable, then ChannelDestroyed, the order Asterisk
// sends them in.
func (f *Fake) HangUpRunningHandler(id asterisk.ChannelID, vars map[string]string) error {
	f.mu.Lock()
	c, ok := f.channels[id]
	if !ok || c.destroyed {
		f.mu.Unlock()
		return fmt.Errorf("fake: no channel %s", id)
	}
	f.emitLocked(asterisk.ChannelHangupRequest{At: f.at(), Channel: c.Channel, Cause: asterisk.CauseNormal})
	f.mu.Unlock()
	if err := f.SetDialplanVars(id, vars); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hangupLocked(c, asterisk.CauseNormal, false)
	return nil
}

// FaxScript says how the fake plays a fax that enters one of the fax
// helpers, as res_fax and a fax machine at the far end would: the machines
// negotiate, the pages go over one after the other, and the channel comes
// back into the application with the result, as the helper's Stasis()
// brings it. A hangup during the fax sets the result as the helper's
// hangup handler does. FaxSession answers what Asterisk's FAXSession
// action would while it runs. The simulated Asterisk plays every fax so;
// tests turn it on with PlayFaxes.
type FaxScript struct {
	// Negotiate is how long the machines take to agree; default 2 s.
	Negotiate time.Duration
	// PageTime is how long each page takes; default 4 s.
	PageTime time.Duration
	// Pages is how many pages a received fax brings, and a sent fax has
	// when PagesOf says 0; default 3.
	Pages int
	// PagesOf counts the pages of the file a sent fax goes out from;
	// optional.
	PagesOf func(file string) int
	// RateBPS is the speed; default 14400.
	RateBPS int
	// T38 switches the fax to T.38 a second after it started.
	T38 bool
	// Fail, when set, is the res_fax error the fax ends with once
	// FailAfter pages went over.
	Fail      string
	FailAfter int
	// RemoteStationID is the far end's number in the fax protocol.
	RemoteStationID string
}

// faxGoodbye is how long the machines take after the last page.
const faxGoodbye = 2 * time.Second

// FaxSessionInfo is a running fax as the fake's FaxSession tells it.
type FaxSessionInfo struct {
	// Operation is "send" or "receive".
	Operation  string
	Page       int
	PagesDone  int
	RateBPS    int
	Negotiated bool
}

type faxPlay struct {
	script     FaxScript
	send       bool
	pages      int
	done       int
	negotiated bool
	t38        bool
	ended      bool
}

// PlayFaxes plays every fax from now on as s says; a zero FaxScript takes
// the defaults.
func (f *Fake) PlayFaxes(s FaxScript) {
	if s.Negotiate <= 0 {
		s.Negotiate = 2 * time.Second
	}
	if s.PageTime <= 0 {
		s.PageTime = 4 * time.Second
	}
	if s.Pages <= 0 {
		s.Pages = 3
	}
	if s.RateBPS <= 0 {
		s.RateBPS = 14400
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.faxScript = &s
}

// FaxSession returns the fax running on the channel with the given name,
// and false when none runs.
func (f *Fake) FaxSession(name string) (FaxSessionInfo, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.channels {
		if c.Name != name || c.fax == nil || c.fax.ended || c.destroyed {
			continue
		}
		p := c.fax
		op := "receive"
		if p.send {
			op = "send"
		}
		return FaxSessionInfo{Operation: op, Page: p.done + 1, PagesDone: p.done, RateBPS: p.script.RateBPS, Negotiated: p.negotiated}, true
	}
	return FaxSessionInfo{}, false
}

// maybePlayFaxLocked starts the script on a channel that entered a fax
// helper.
func (f *Fake) maybePlayFaxLocked(c *channel) {
	if f.faxScript == nil || c.fax != nil || c.destroyed {
		return
	}
	send := c.dialplan.Context == astconf.FaxSendContext
	if !send && c.dialplan.Context != astconf.FaxReceiveContext {
		return
	}
	s := *f.faxScript
	p := &faxPlay{script: s, send: send, pages: s.Pages}
	if send && s.PagesOf != nil {
		if n := s.PagesOf(c.vars[astconf.FaxVarFile]); n > 0 {
			p.pages = n
		}
	}
	c.fax = p
	f.setVarLocked(c, "FAXMODE", "audio")
	if s.T38 {
		f.afterLocked(c, time.Second, func() {
			p.t38 = true
			f.setVarLocked(c, "FAXMODE", "T38")
		})
	}
	f.afterLocked(c, s.Negotiate, func() {
		p.negotiated = true
		f.faxPageLocked(c)
	})
}

// faxPageLocked plays the next page, or ends the fax.
func (f *Fake) faxPageLocked(c *channel) {
	p := c.fax
	if p.script.Fail != "" && p.done >= p.script.FailAfter {
		f.endFaxLocked(c, false, p.script.Fail)
		return
	}
	if p.done >= p.pages {
		// The machines say goodbye: Asterisk names the page after the
		// last for about two seconds before the fax ends.
		f.afterLocked(c, faxGoodbye, func() { f.endFaxLocked(c, true, "") })
		return
	}
	f.afterLocked(c, p.script.PageTime, func() {
		p.done++
		f.faxPageLocked(c)
	})
}

// faxResultLocked is what the helper copies into the result variables.
func faxResultLocked(p *faxPlay, ok bool, errText string) map[string]string {
	status, mode, ecm := "SUCCESS", "audio", "yes"
	if !ok {
		status = "FAILED"
	}
	if p.t38 {
		mode = "T38"
	}
	rate := ""
	if p.negotiated {
		rate = fmt.Sprint(p.script.RateBPS)
	}
	return map[string]string{
		astconf.FaxVarStatus: status, astconf.FaxVarError: errText, astconf.FaxVarPages: fmt.Sprint(p.done),
		astconf.FaxVarRate: rate, astconf.FaxVarRemoteID: p.script.RemoteStationID, astconf.FaxVarECMUsed: ecm, astconf.FaxVarMode: mode,
	}
}

// endFaxLocked ends the fax and brings the channel back with the result.
func (f *Fake) endFaxLocked(c *channel, ok bool, errText string) {
	p := c.fax
	p.ended = true
	vars := faxResultLocked(p, ok, errText)
	names := make([]string, 0, len(vars))
	for n := range vars {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		f.setVarLocked(c, n, vars[n])
	}
	f.recordLocked("fax ended %s pages %d %s", c.ID, p.done, errText)
	f.enterAppLocked(c, []string{astconf.FaxDoneArg})
}

// faxHangupLocked sets the result of a fax whose channel hangs up while it
// runs, as the helper's hangup handler does: before the channel is gone.
func (f *Fake) faxHangupLocked(c *channel) {
	p := c.fax
	if p == nil || p.ended {
		return
	}
	p.ended = true
	vars := faxResultLocked(p, false, "The call dropped prematurely")
	names := make([]string, 0, len(vars))
	for n := range vars {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		f.setVarLocked(c, n, vars[n])
	}
	f.recordLocked("fax hung up %s pages %d", c.ID, p.done)
}

// setVarLocked sets a variable as the dialplan does, with its
// ChannelVarset.
func (f *Fake) setVarLocked(c *channel, name, value string) {
	c.vars[name] = value
	ch := c.Channel
	f.emitLocked(asterisk.ChannelVarset{At: f.at(), Channel: &ch, Variable: name, Value: value})
}
