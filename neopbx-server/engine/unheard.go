package engine

import (
	"context"
	"errors"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Asterisk reports that a recording began with an event, which is lost when the
// connection for events breaks in that moment. The people on the call were told
// that they are recorded, so the engine asks Asterisk for the state of each
// recording whose start it has not heard of, and takes one that runs for begun
// (#2983). A recording that was given up is never asked for: people were told
// that there is none (unconfirmed.go).

// unheard is a recording of a companion whose start was asked for and not
// reported yet.
type unheard struct {
	ref *mediaRef
	// asked is when Asterisk said yes to it: it begins within milliseconds of
	// that. Zero when nobody knows when it began: Asterisk did not
	// answer, or had it waiting.
	asked  time.Time
	asking bool
	pause  time.Duration
	timer  *timer
}

const (
	askRunsFirst = 250 * time.Millisecond
	askRunsLast  = 2 * time.Second
	// askRunsAtOnce are the questions that wait for an answer at the same time:
	// Asterisk takes 100 connections, and the calls need them.
	askRunsAtOnce = 16
)

// listenFor asks for a companion's recording until its start is known. asked is
// as in unheard.
func (e *Engine) listenFor(name string, asked time.Time) {
	ref := e.media[recordingKey(name)]
	if ref == nil || ref.comp == nil && ref.room == nil {
		return
	}
	if e.unheard == nil {
		e.unheard = map[string]*unheard{}
	}
	e.heard(name)
	u := &unheard{ref: ref, asked: asked, pause: askRunsFirst}
	e.unheard[name] = u
	u.timer = e.after(u.pause, func() { e.askRuns(name, u) })
}

// heard ends the questions about a recording.
func (e *Engine) heard(name string) {
	if u := e.unheard[name]; u != nil {
		e.cancel(u.timer)
		delete(e.unheard, name)
	}
}

// askRuns asks Asterisk once, beside the loop, whether a recording runs.
func (e *Engine) askRuns(name string, u *unheard) {
	if u.asking || e.unheard[name] != u {
		return
	}
	e.cancel(u.timer)
	states, ok := e.recordings().(interface {
		RecordingState(ctx context.Context, name string) (asterisk.RecordingState, error)
	})
	if !ok {
		e.heard(name)
		return
	}
	u.asking = true
	var state asterisk.RecordingState
	if e.askSlots == nil {
		e.askSlots = make(chan struct{}, askRunsAtOnce)
	}
	slots := e.askSlots
	e.beside(func(ctx context.Context, _ asterisk.Port) (err error) {
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-ctx.Done():
			return ctx.Err() // asked again later
		}
		state, err = states.RecordingState(ctx, name)
		return err
	}, func(err error) {
		u.asking = false
		key := recordingKey(name)
		switch {
		case e.unheard[name] != u:
			return // reported, stopped or given up meanwhile
		case e.media[key] != u.ref:
			e.heard(name)
			return
		case err == nil && (state == asterisk.RecordingStateRecording || state == asterisk.RecordingStatePaused):
			began := u.asked
			if began.IsZero() {
				// Not before now for sure: a file is cut by this moment, and
				// may not hold more than it should
				began = e.now()
			}
			e.log.Warn("a recording runs whose start Asterisk did not report", "recording", name)
			ev := asterisk.RecordingStarted{At: asterisk.At{At: began}, Recording: asterisk.Recording{Name: name, State: state}}
			e.recordingSeen(name, true)
			e.mediaEvent(key, false, ev)
			return
		case err == nil && state != asterisk.RecordingStateQueued,
			errors.Is(err, asterisk.ErrNotFound) && !u.asked.IsZero():
			// Asterisk had it, and it is over
			e.log.Warn("a recording is over whose start Asterisk did not report", "recording", name, "state", state)
			e.heard(name)
			return
		case err == nil:
			u.asked = time.Time{}
		}
		u.timer = e.after(u.pause, func() { e.askRuns(name, u) })
		u.pause = min(2*u.pause, askRunsLast)
	})
}

// AskRecording asks Asterisk now whether a recording runs whose start it has not
// reported, such as when it has to be silent. A recording that runs gets its
// RecordingStarted.
func (c *Call) AskRecording(name string) {
	if u := c.e.unheard[name]; u != nil {
		c.e.askRuns(name, u)
	}
}
