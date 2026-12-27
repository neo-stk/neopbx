package engine

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// A recording is asked for with record. When Asterisk does not answer, nobody
// knows whether it records, now or once it goes on: the engine gives such a
// recording up, whoever asked goes on without one, and the engine sees to it
// that nothing is recorded (#2963). It looks for the recording until Asterisk
// had it and it is over, or its channel or bridge is gone, stops it, and removes
// its audio.
//
// The next server has to know it too, so a variable of Asterisk names each
// recording from before it is asked for until Asterisk confirmed it, or until
// nothing of it can be left. A server that starts looks for the variables of the
// recordings in Asterisk's folder, and when a recording starts that it does not
// know. The next server also gives up one that was asked for when the former
// server stopped: nobody was told that it runs.

const askedPrefix = "NPBX_RECASK_"

// AskedVar is the global variable of Asterisk that is set while the start of a
// recording is not confirmed.
func AskedVar(recording string) string { return askedPrefix + recording }

// recordingTarget is what a recording records.
type recordingTarget struct {
	Channel asterisk.ChannelID `json:"channel,omitempty"`
	Bridge  asterisk.BridgeID  `json:"bridge,omitempty"`
}

// givenUp is a recording that must not be.
type givenUp struct {
	of recordingTarget
	// sure: Asterisk had it, or its target is gone, so it cannot begin after a
	// look that finds nothing.
	sure           bool
	looking, again bool
	pause          time.Duration
	timer          *timer
}

const (
	giveUpFirst = 250 * time.Millisecond
	giveUpLast  = 5 * time.Second
	// giveUpSure is the pause before the look that has to find nothing.
	giveUpSure = 2 * time.Second
)

// unconfirmed reports whether a request may have reached Asterisk although it
// failed.
func unconfirmed(err error) bool { return errors.Is(err, asterisk.ErrUnavailable) }

// record asks Asterisk for a recording. Every recording the engine starts goes
// through it. After an error nothing is recorded: when the request may have
// reached Asterisk, the engine has given the recording up. With late it answers
// no error then: the recording goes on as asked for, whenever it begins, until
// it begins or GiveUpRecording.
func (e *Engine) record(req asterisk.RecordRequest, late bool) error {
	const op = "record"
	if _, ok := e.givenUp[req.Name]; ok {
		return asterisk.NewError(op, asterisk.ErrConflict, "the last recording of this name is not gone yet")
	}
	of := recordingTarget{Channel: req.Channel, Bridge: req.Bridge}
	b, err := json.Marshal(of)
	if err != nil {
		return err
	}
	delete(e.settled, req.Name)
	ctx, cancel := e.command()
	err = e.port.SetGlobalVariable(ctx, AskedVar(req.Name), string(b))
	cancel()
	if err != nil {
		if unconfirmed(err) {
			return err // Asterisk does not answer: it is not even asked
		}
		e.log.Warn("Asterisk does not keep that a recording is asked for", "recording", req.Name, "err", err)
	}
	ctx, cancel = e.command()
	err = e.port.Record(ctx, req)
	cancel()
	switch {
	case !unconfirmed(err):
		e.confirmed(req.Name) // or refused
		if err == nil {
			// From the answer: Asterisk may have taken a while to begin
			e.listenFor(req.Name, e.now())
		}
	case late:
		e.log.Warn("Asterisk did not confirm yet that a recording began", "recording", req.Name)
		e.awaitRecording(req.Name, of)
		return nil
	default:
		e.giveUp(req.Name, of)
	}
	return err
}

func (e *Engine) awaitRecording(name string, of recordingTarget) {
	if e.late == nil {
		e.late = map[string]recordingTarget{}
	}
	e.late[name] = of
	e.listenFor(name, time.Time{})
}

// confirmed removes the variable of a recording, beside the loop.
func (e *Engine) confirmed(name string) {
	if e.settled == nil {
		e.settled = map[string]int{}
	}
	e.settles++
	e.settled[name] = e.settles
	e.forgetAsked(name, e.settles)
}

// forgetAsked tries until Asterisk took it, or the name is asked for again.
func (e *Engine) forgetAsked(name string, seq int) {
	if e.settled[name] != seq {
		return
	}
	e.beside(func(ctx context.Context, p asterisk.Port) error {
		return p.SetGlobalVariable(ctx, AskedVar(name), "")
	}, func(err error) {
		switch {
		case err != nil:
			e.after(giveUpLast, func() { e.forgetAsked(name, seq) })
		case e.settled[name] == seq:
			delete(e.settled, name)
		}
	})
}

// beside runs commands on Asterisk outside the loop, and done in it with the
// answer.
func (e *Engine) beside(fn func(ctx context.Context, p asterisk.Port) error, done func(err error)) {
	e.besideFor(e.cfg.CommandTimeout, fn, done)
}

// besideFor is beside with a time limit of its own.
func (e *Engine) besideFor(timeout time.Duration, fn func(ctx context.Context, p asterisk.Port) error, done func(err error)) {
	e.stopsOut.Add(1)
	port, parent := e.port, e.runCtx
	go func() {
		ctx, cancel := context.WithTimeout(parent, timeout)
		err := fn(ctx, port)
		cancel()
		if !e.post(func() {
			defer e.stopsOut.Add(-1)
			done(err)
		}) {
			e.stopsOut.Add(-1)
		}
	}()
}

// giveUp has a recording stopped and removed, whenever it begins.
func (e *Engine) giveUp(name string, of recordingTarget) {
	if _, ok := e.givenUp[name]; ok {
		return
	}
	if e.givenUp == nil {
		e.givenUp = map[string]*givenUp{}
	}
	delete(e.late, name)
	e.heard(name)
	e.log.Warn("Asterisk did not confirm that a recording began; it is stopped and removed if it did", "recording", name)
	g := &givenUp{of: of, pause: giveUpFirst}
	e.givenUp[name] = g
	e.lookFor(name, g)
}

// gaveUp reports whether the engine gave a recording up.
func (e *Engine) gaveUp(name string) bool { _, ok := e.givenUp[name]; return ok }

// lookFor looks once for a recording that was given up, and again later until
// nothing of it can come any more.
func (e *Engine) lookFor(name string, g *givenUp) {
	if g.looking {
		g.again = true
		return
	}
	g.looking = true
	e.cancel(g.timer)
	files := e.recordings()
	var gone, had, failed bool
	e.beside(func(ctx context.Context, p asterisk.Port) error {
		// The target first: what is asked of one that is gone is refused
		var err error
		if g.of.Bridge != "" {
			_, err = p.Bridge(ctx, g.of.Bridge)
		} else {
			_, err = p.Channel(ctx, g.of.Channel)
		}
		gone = errors.Is(err, asterisk.ErrNotFound)
		is := func(err error) {
			had = had || err == nil
			failed = failed || err != nil && !errors.Is(err, asterisk.ErrNotFound)
		}
		is(p.StopRecording(ctx, name))
		if !failed && files != nil {
			is(files.DeleteStoredRecording(ctx, name))
		}
		return nil
	}, func(error) {
		g.looking = false
		if g.sure && !had && !failed {
			delete(e.givenUp, name)
			e.confirmed(name)
			return
		}
		if had {
			e.log.Warn("removed a recording that began after it was given up", "recording", name)
		}
		g.sure = g.sure || gone || had
		again := g.again
		g.again = false
		switch {
		case again:
			e.lookFor(name, g)
			return
		case g.sure && !failed:
			g.pause = giveUpSure
		}
		g.timer = e.after(g.pause, func() { e.lookFor(name, g) })
		g.pause = min(2*g.pause, giveUpLast)
	})
}

// recordings are Asterisk's stored recordings, nil when the port has none.
func (e *Engine) recordings() asterisk.Recordings {
	if e.cfg.Recordings != nil {
		return e.cfg.Recordings
	}
	r, _ := e.port.(asterisk.Recordings)
	return r
}

// recordingSeen follows Asterisk's events about a recording the engine gave up,
// or knows nothing of.
func (e *Engine) recordingSeen(name string, began bool) {
	e.heard(name)
	if g, ok := e.givenUp[name]; ok {
		e.lookFor(name, g)
		return
	}
	if _, ok := e.late[name]; ok && began {
		delete(e.late, name)
		e.confirmed(name)
	}
	if _, ok := e.media[recordingKey(name)]; ok || !began || e.settled[name] != 0 {
		return
	}
	e.lookAsked([]string{name})
}

// findUnconfirmed gives up the recordings whose start a former server did not
// see confirmed. It runs once, after the calls are taken over.
func (e *Engine) findUnconfirmed() {
	files, ok := e.recordings().(interface {
		StoredRecordings(ctx context.Context) ([]string, error)
	})
	if !ok {
		return
	}
	// Asterisk lists the files it is writing too
	var names []string
	e.beside(func(ctx context.Context, _ asterisk.Port) (err error) {
		names, err = files.StoredRecordings(ctx)
		return err
	}, func(err error) {
		if err != nil {
			e.after(giveUpLast, e.findUnconfirmed)
			return
		}
		e.lookAsked(names)
	})
}

// lookAsked gives up those of the recordings whose variable is set and that no
// call or room has.
func (e *Engine) lookAsked(names []string) {
	if len(names) == 0 {
		return
	}
	asked := map[string]string{}
	var left []string
	e.beside(func(ctx context.Context, p asterisk.Port) error {
		for i, name := range names {
			v, err := p.GlobalVariable(ctx, AskedVar(name))
			if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
				left = names[i:]
				break
			}
			if v != "" {
				asked[name] = v
			}
		}
		return nil
	}, func(error) {
		if len(left) > 0 {
			e.after(giveUpLast, func() { e.lookAsked(left) })
		}
		for name, v := range asked {
			var of recordingTarget
			_, known := e.media[recordingKey(name)]
			_, late := e.late[name]
			switch {
			case late, e.settled[name] != 0:
			case known:
				e.confirmed(name) // taken over: it runs
			case json.Unmarshal([]byte(v), &of) == nil:
				e.giveUp(name, of)
			}
		}
	})
}

// Unconfirmed asks Asterisk whether a former server never saw the start of a
// recording confirmed. The engine removes such a recording by itself.
func (c *Call) Unconfirmed(name string) bool {
	v := ""
	_ = c.Do("read whether a recording was confirmed", func(ctx context.Context, p asterisk.Port) (err error) {
		v, err = p.GlobalVariable(ctx, AskedVar(name))
		return err
	})
	return v != ""
}

// lateChannel hangs up a channel the engine asked for and has forgotten:
// Asterisk made it after the engine gave it up, or its call ended meanwhile. It
// is no call of its own.
func (e *Engine) lateChannel(id asterisk.ChannelID, kind string) {
	if e.heldChans[id] || e.unmarked[id] {
		return
	}
	e.log.Warn("a channel came after it was given up; it is hung up", "channel", id, "kind", kind)
	e.beside(func(ctx context.Context, p asterisk.Port) error {
		return p.Hangup(ctx, id, asterisk.CauseNormal)
	}, func(err error) {
		if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			e.after(giveUpLast, func() { e.lateChannel(id, kind) })
		}
	})
}

// lateBridgeFor is how long Asterisk has to say that it knows no such bridge
// before the engine believes that it will not make it any more. An Asterisk that
// answers again carries out what it was asked before within moments.
const lateBridgeFor = 15 * time.Second

// lateBridge removes a bridge nobody needs any more, whenever Asterisk makes it:
// it did not answer the request in time (#3026). An empty bridge is in no list of
// the application, so the orphan check does not find it.
func (e *Engine) lateBridge(id asterisk.BridgeID) {
	pause, unknown := giveUpFirst, time.Time{}
	var look func()
	look = func() {
		e.beside(func(ctx context.Context, p asterisk.Port) error {
			return p.DestroyBridge(ctx, id)
		}, func(err error) {
			switch {
			case err == nil:
				e.log.Warn("removed a bridge that came after it was given up", "bridge", id)
				return
			case !errors.Is(err, asterisk.ErrNotFound):
				unknown = time.Time{}
			case unknown.IsZero():
				unknown = e.now()
			case e.now().Sub(unknown) >= lateBridgeFor:
				return
			}
			e.after(pause, look)
			pause = min(2*pause, giveUpLast)
		})
	}
	look()
}

// GiveUpRecording has the engine stop and remove a recording a companion asked
// for and that had not begun when it ended it, should it still begin. of is the
// channel it records, "" for the call's bridge.
func (c *Call) GiveUpRecording(name string, of asterisk.ChannelID) {
	delete(c.e.media, recordingKey(name))
	to := recordingTarget{Channel: of}
	if of == "" {
		to.Bridge = c.bridge
	}
	c.e.giveUp(name, to)
}

// AwaitRecording says that a recording of a channel a former server asked for
// may still begin, as after RecordLateFor.
func (c *Call) AwaitRecording(name string, of asterisk.ChannelID) {
	c.e.awaitRecording(name, recordingTarget{Channel: of})
}

// GaveUp reports whether the engine gave a recording of the room up.
func (l *LiveRoom) GaveUp(name string) bool { return l.e.gaveUp(name) }
