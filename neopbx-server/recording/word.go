package recording

import (
	"context"
	"encoding/json"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// word is what holds for a call's recording since somebody said so: a pause, a
// stop, an objection, or the silence while a door's code goes out. Asterisk
// keeps it in a global variable, as it keeps the call and the recording, and
// has it before the call hears that it is so (#2878): one command, which waits
// for no disk. The journal and the call's snapshot follow after the step, so
// the server that takes the call over goes by the word when it is the newest.
// A variable whose call ended while no server ran stays until Asterisk stops;
// a call's id never comes again.
type word struct {
	At time.Time `json:"at"`
	// Recording is the one PausedAt and Stopped are about, "" for none.
	Recording string    `json:"recording,omitempty"`
	PausedAt  time.Time `json:"paused_at,omitzero"`
	// Quiet is until when a door's code may go out.
	Quiet    time.Time `json:"quiet,omitzero"`
	Stopped  bool      `json:"stopped,omitempty"`
	Objected bool      `json:"objected,omitempty"`
}

// The variables of a call's recorder and of the one of its conference room.
const (
	wordPrefix     = "NPBX_REC_"
	roomWordPrefix = "NPBX_RECROOM_"
)

// keepWord gives Asterisk the word of a call. When it answers false, the caller
// saves the journal (saveCall) before the call hears of it.
func (s *Service) keepWord(c *engine.Call, prefix string, w word) bool {
	b, err := json.Marshal(w)
	if err == nil {
		err = c.Do("keep what holds for the recording", func(ctx context.Context, p asterisk.Port) error {
			return p.SetGlobalVariable(ctx, prefix+c.ID, string(b))
		})
	}
	return err == nil
}

// dropWord removes the word of a call that is over.
func dropWord(c *engine.Call, prefix string) {
	_ = c.Do("forget what held for the recording", func(ctx context.Context, p asterisk.Port) error {
		return p.SetGlobalVariable(ctx, prefix+c.ID, "")
	})
}

// readWord is the word a former server kept, nil for none.
func readWord(c *engine.Call, prefix string) *word {
	var v string
	if err := c.Do("read what holds for the recording", func(ctx context.Context, p asterisk.Port) (err error) {
		v, err = p.GlobalVariable(ctx, prefix+c.ID)
		return err
	}); err != nil || v == "" {
		return nil
	}
	w := &word{}
	if json.Unmarshal([]byte(v), w) != nil {
		return nil
	}
	return w
}

// keepWord keeps what holds for the call's recording now.
func (r *recorder) keepWord(c *engine.Call) bool {
	w := word{At: c.Now(), Quiet: r.quiet, Stopped: r.stopped, Objected: r.objected}
	if r.span != nil {
		w.Recording = r.span.id
		if r.span.paused {
			w.PausedAt = r.span.pausedAt
		}
	}
	r.worded = true
	return r.svc.keepWord(c, wordPrefix, w)
}

// takeWord reads, once on a call a former server began, the word it kept.
func (r *recorder) takeWord(c *engine.Call) {
	if r.worded || r.wordRead || !c.Adopted() {
		return
	}
	r.wordRead = true
	if r.word = readWord(c, wordPrefix); r.word == nil {
		return
	}
	r.worded = true
	r.objected = r.objected || r.word.Objected
	r.stopped = r.stopped || r.word.Stopped
}

// pausedNow is whether the recording a snapshot names is paused, and since
// when, by whichever says it last: the word, the journal or the snapshot. sure
// says that its tracks are silent already: the word comes before the mute, the
// other two after it.
func (r *recorder) pausedNow(c *engine.Call, ts *takeoverSpan) (paused bool, since time.Time, segment int, sure bool) {
	i, seg := lastPause(c, ts.ID)
	resumed := i >= 0 && seg.Result == pauseResumed
	said := seg.StartedAt
	if resumed {
		said = seg.EndedAt
	}
	if w := r.word; w != nil && w.Recording == ts.ID && !said.After(w.At) {
		if w.PausedAt.IsZero() {
			return false, time.Time{}, -1, true
		}
		if i >= 0 && !resumed {
			return true, seg.StartedAt, i, true
		}
		return true, w.PausedAt, -1, ts.Paused && ts.PausedAt.Equal(w.PausedAt)
	}
	switch {
	case i >= 0 && !resumed:
		return true, seg.StartedAt, i, true
	case ts.Paused && (i < 0 || ts.PausedAt.After(seg.EndedAt)):
		// A pause the journal does not have yet
		return true, ts.PausedAt, ts.PauseSeg, true
	}
	return false, time.Time{}, -1, true
}
