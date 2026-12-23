package callflows

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// What callers say at a record step becomes a recording of the recording
// part (#546, docs/call-flows.md "Messages callers leave").

// segmentRecording is the kind of the recorder's segments; a message that
// is not recorded adds one that says why.
const segmentRecording = "recording"

// messagePending is the result of such a segment for a message that was not
// saved yet when the call went on. It is a recording once it is.
const messagePending = "pending"

// messageKept is what it becomes once the message is saved; one that is lost
// becomes recording.MessageNotKept. A message the recording part is still
// trying to save after save's two minutes stays pending.
const messageKept = "kept"

// recordMessage starts a record step: the rules say whether the message
// may be recorded and which notice the caller hears first.
func (a *app) recordMessage(c *engine.Call, prompts []Item) {
	a.plan = recording.MessagePlan{}
	if c.StringValue(valueRefused) != "" {
		a.notRecorded(c, "objected")
		return
	}
	if a.r.Recorder == nil {
		a.prompt(c, prompts)
		return
	}
	a.plan = a.r.Recorder.PlanMessage(c, strconv.FormatInt(a.run.Flow.DepartmentID, 10))
	if a.plan.Refused != "" {
		if a.plan.Refused != recording.MessageRefused {
			a.lost(c, a.plan.Refused)
		}
		a.notRecorded(c, a.plan.Refused)
		return
	}
	if len(a.plan.Notice) == 0 || c.StringValue(valueNoticed) != "" {
		a.prompt(c, prompts)
		return
	}
	id, err := c.Play(c.Caller(), a.plan.Notice...)
	if err != nil {
		a.lostIfHere(c, recording.MessageNoNotice)
		a.notRecorded(c, recording.MessageNoNotice)
		return
	}
	a.playback, a.st, a.announcing = id, stNotice, true
	a.next = func(c *engine.Call) {
		if a.plan.ConsentKey != "" {
			// Nobody pressed the key: silence is no yes (P100)
			a.objected(c)
			return
		}
		c.SetValue(valueNoticed, "1")
		a.prompt(c, prompts)
	}
	if a.plan.ConsentKey != "" {
		a.agreed = func(c *engine.Call) {
			c.SetValue(valueNoticed, "1")
			a.prompt(c, prompts)
		}
	}
}

// noticeKey takes a key pressed while the notice before a message plays.
func (a *app) noticeKey(c *engine.Call, digit string) {
	if _, ok := a.node.Config.(*RecordConfig); !ok || !a.announcing {
		return
	}
	switch digit {
	case a.plan.ObjectionKey:
		a.stopPlayback(c)
		a.next, a.announcing = nil, false
		a.waited()
		a.objected(c)
	case a.plan.ConsentKey:
		a.stopPlayback(c)
		a.next, a.announcing = nil, false
		a.waited()
		a.agreed(c)
	}
}

// objected: the caller does not want to be recorded, on this call.
func (a *app) objected(c *engine.Call) {
	c.SetValue(valueRefused, "1")
	a.notRecorded(c, "objected")
}

// portNotKept is a record step's output for a message that could not be
// recorded (#2828). A flow that does not connect it goes on as after silence.
const portNotKept = "not_kept"

// keepWait is how long a caller waits at most to hear that their message was
// saved; after that the flow goes on and it is saved beside the call (#2830).
// hearWait bounds the check for silence before it. Variables for the tests.
var (
	keepWait = 2 * time.Second
	hearWait = 5 * time.Second
)

// saving is a message on its way into the recording part; err is there once
// done is closed.
type saving struct {
	done chan struct{}
	err  error
}

// save hands a message over beside the call.
func (a *app) save(keep func(context.Context) error) *saving {
	s := &saving{done: make(chan struct{})}
	a.r.pending.Add(1)
	go func() {
		defer a.r.pending.Done()
		defer close(s.done)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		s.err = keep(ctx)
	}()
	return s
}

// wait waits for it for at most d.
func (s *saving) wait(d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-s.done:
		return s.err
	case <-t.C:
		return recording.ErrMessagePending
	}
}

// tell notes in the call's record that the message of a segment is saved
// after all or lost, also when the call has ended by then.
func (a *app) tell(c *engine.Call, pos int, s *saving) {
	a.r.pending.Add(1)
	go func() {
		defer a.r.pending.Done()
		<-s.done
		result := messageKept
		if errors.Is(s.err, recording.ErrMessagePending) {
			return
		} else if s.err != nil {
			result = recording.MessageNotKept
		}
		_ = c.Engine().Exec(context.Background(), func() {
			if c.Ended() {
				c.AmendEndedSegment(pos, result, "")
				return
			}
			c.UpdateSpan(pos, func(seg *engine.Segment) { seg.Result = result })
		})
	}()
}

// onItsWay reports whether the message is still being saved.
func (s *saving) onItsWay() bool {
	if s == nil {
		return false
	}
	select {
	case <-s.done:
		return false
	default:
		return true
	}
}

// savingOf is the message id while it may still be on its way, else nil.
func savingOf(c *engine.Call, id string) *saving {
	m, _ := c.Value(valueSaving).(map[string]*saving)
	return m[id]
}

func setSaving(c *engine.Call, id string, s *saving) {
	m, _ := c.Value(valueSaving).(map[string]*saving)
	if m == nil {
		m = map[string]*saving{}
		c.SetValue(valueSaving, m)
	}
	m[id] = s
}

// lost tells the administrators of a message that is not there.
func (a *app) lost(c *engine.Call, why string) {
	if a.r.Recorder != nil {
		a.r.Recorder.MessageLost(recording.LostMessage{CallID: c.ID, Flow: a.run.Flow.Name, Why: why, At: c.Now()})
	}
}

// lostIfHere is lost for something Asterisk could not do. That happens too
// when the caller hangs up at that moment, so it counts only when the call
// goes on for a while.
func (a *app) lostIfHere(c *engine.Call, why string) {
	at := c.Now()
	c.OnEnd(func(c *engine.Call) {
		if c.Now().Sub(at) > 2*time.Second {
			a.lost(c, why)
		}
	})
}

// recordingFailed leaves a record step whose recording Asterisk did not
// make.
func (a *app) recordingFailed(c *engine.Call) {
	if _, ok := a.node.Config.(*RecordConfig); ok {
		a.lostIfHere(c, recording.MessageNotKept)
		if _, ok := a.node.Next[portNotKept]; ok {
			a.recording = ""
			a.waited()
			a.notRecorded(c, recording.MessageNotKept)
			return
		}
	}
	a.recordingDone(c, "", 0)
}

// notRecorded leaves a record step that kept no message, and says why in
// the call's record and to the caller, who would believe they left one. A
// flow with an output for it speaks for itself; that the caller's objection
// holds is said either way.
func (a *app) notRecorded(c *engine.Call, why string) {
	now := c.Now()
	c.AppendSegment(engine.Segment{Kind: segmentRecording, Result: why, StartedAt: now, EndedAt: now})
	port := "empty"
	_, own := a.node.Next[portNotKept]
	if own {
		port = portNotKept
	}
	leave := func(c *engine.Call) {
		a.leave(c, port, "not recorded: "+why)
	}
	if why == "objected" {
		a.objection = true
	}
	if a.afterCall != "" || c.Ended() || own && why != "objected" {
		leave(c)
		return
	}
	prompt := "flow.not_available"
	if why == "objected" {
		prompt = "recording.objected"
	}
	a.notice(c, prompt, leave)
}

// withoutThanks leaves out the sentence that a message was recorded when
// the call's last record step kept none, or none yet: a ready flow says it
// either way. A caller who objected heard that they are not recorded, and not
// that the service is not available.
func withoutThanks(c *engine.Call, items []SayItem) []SayItem {
	why := c.StringValue(valueNoMessage)
	if why == "" {
		return items
	}
	return slices.DeleteFunc(slices.Clone(items), func(it SayItem) bool {
		return it.Prompt == "flow.recorded" || why == noMessageObjected && it.Prompt == "flow.not_available"
	})
}

// keeper returns what hands the message just recorded to the recording
// part, nil without one. The call's facts are read here, in the loop; the
// work runs beside it.
func (a *app) keeper(c *engine.Call, name string, d time.Duration) func(ctx context.Context) error {
	rec := a.r.Recorder
	if rec == nil || a.messageID == "" {
		return nil
	}
	r, from := c.Record(), c.LineCaller()
	m := recording.Message{ID: a.messageID, Track: name, CallID: c.ID, DepartmentID: strconv.FormatInt(a.run.Flow.DepartmentID, 10),
		Direction: string(r.Direction), TrunkID: r.TrunkID, At: a.recordStart, End: a.recordStart.Add(d), RetentionDays: a.plan.RetentionDays, NoTranscript: c.MayBeCallBack(),
		From: recording.CallParty{Number: from.Number, Name: from.Name, ExtensionID: from.ExtensionID},
		To:   recording.CallParty{Number: a.run.Flow.Number, Name: a.run.Flow.Name}}
	eng := c.Engine()
	return func(ctx context.Context) error {
		err := rec.KeepMessage(ctx, m)
		if err == nil || errors.Is(err, recording.ErrMessagePending) {
			// The flow may play the message back while the call goes on
			_ = eng.Exec(context.Background(), func() { c.OnEnd(func(*engine.Call) { rec.DropCopy(name) }) })
		}
		return err
	}
}

// messageIn is the id of the message a variable names, "" for none: the
// end of the name startRecording gave it.
func messageIn(value string) string {
	i := strings.LastIndexByte(value, '-')
	if i < 0 || !recording.IsMessageID(value[i+1:]) {
		return ""
	}
	return value[i+1:]
}

// mailRecording is the id of the message a mail step sends along, "" for
// none. A mail with a message goes only to an address its author typed.
// Nothing goes along once the caller objected to being recorded, or on a
// call nobody may record.
func (a *app) mailRecording(c *engine.Call, cfg *EmailConfig) (string, error) {
	if cfg.Recording == "" {
		return "", nil
	}
	if t, err := a.p.Template(cfg.To, false); err != nil || len(t.Names()) > 0 {
		return "", errors.New("a mail with a recording goes only to an address typed into the step")
	}
	if c.StringValue(valueRefused) != "" || c.HelpLine() || c.FaxCall() || c.Record().Emergency {
		return "", nil
	}
	return messageIn(a.vars[cfg.Recording].Text()), nil
}

// deleteRecording removes a finished recording from Asterisk's folder,
// within the engine's command timeout: it also runs in the loop.
func (a *app) deleteRecording(c *engine.Call, name string) error {
	return c.Do("delete recording", func(ctx context.Context, p asterisk.Port) error {
		if rec, ok := a.r.storedRecordings(p); ok {
			return rec.DeleteStoredRecording(ctx, name)
		}
		return nil
	})
}
