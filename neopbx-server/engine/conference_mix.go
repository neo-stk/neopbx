package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// A room is recorded from its bridge, which mixes everybody. To leave one person
// out of the recording while the others go on hearing them, the companion has a
// second bridge recorded instead (LiveRoom.RecordPeople): it holds a listening
// channel for each person who is recorded, and nobody hears it. Such a channel
// gives silence while its person's phone sends nothing, so the file keeps its
// time line. After a restart nothing of it is taken over: the companion ends the
// recording, and the orphan check removes the channels and the bridge.

type confMix struct {
	name   string
	bridge asterisk.BridgeID
	people map[string]asterisk.ChannelID // the channel it listens to, by call
	seq    int
	asked  bool // Asterisk was asked to record the bridge
	over   bool
}

// RecordPeople starts a recording of some of the people in the room. It begins
// with the first of their channels in its bridge; RecordingStarted and then
// RecordingFinished or RecordingFailed go to the companion's Event.
func (l *LiveRoom) RecordPeople(name string, who []*Call) error {
	l.EndPeople()
	m := &confMix{name: name, bridge: asterisk.BridgeID("mix-" + name), people: map[string]asterisk.ChannelID{}}
	if err := l.Do("make a bridge to record", func(ctx context.Context, p asterisk.Port) error {
		_, err := p.CreateBridge(ctx, asterisk.BridgeRequest{ID: m.bridge, Type: asterisk.BridgeMixing, Name: "recording " + l.r.room.Number, DTMFEvents: true})
		return err
	}); err != nil {
		return err
	}
	l.e.media[recordingKey(name)] = &mediaRef{room: l.r, bridge: m.bridge}
	l.r.mix = m
	for _, c := range who {
		l.AlsoRecord(c)
	}
	return nil
}

// AlsoRecord adds a person to the recording RecordPeople started, unless they
// are in it. Whoever moved to another device is in it with that one from then on.
func (l *LiveRoom) AlsoRecord(c *Call) {
	e, m := l.e, l.r.mix
	if m == nil || c.caller == nil || c.caller.Gone || m.people[c.ID] == c.caller.Channel {
		return
	}
	of := c.caller.Channel
	m.people[c.ID] = of
	m.seq++
	id := asterisk.ChannelID(fmt.Sprintf("%s-p%d", m.name, m.seq))
	e.snoops[id] = &snoopRef{call: c, mix: m, of: of, room: l.r}
	req := asterisk.SnoopRequest{ID: id, Channel: of, Spy: asterisk.DirectionIn, Whisper: asterisk.DirectionNone, AppArgs: []string{"snoop", c.ID}}
	l.beside(func(ctx context.Context, p asterisk.Port) error {
		_, err := p.Snoop(ctx, req)
		return err
	}, func(err error) {
		if err != nil {
			delete(e.snoops, id)
			l.forget(m, c, of)
			l.Logger().Warn("could not add a person to the conference's recording", "call", c.ID, "err", err)
		}
	})
}

// mixRetry is when a person whose listening channel failed gets another one.
const mixRetry = 2 * time.Second

// forget has a person listened to again a moment later: the room says that they
// are recorded.
func (l *LiveRoom) forget(m *confMix, c *Call, of asterisk.ChannelID) {
	if m.people[c.ID] != of {
		return
	}
	delete(m.people, c.ID)
	l.After(mixRetry, func() {
		if l.r.mix == m && slices.ContainsFunc(l.r.members, func(a *confApp) bool { return a.call == c }) {
			l.AlsoRecord(c)
		}
	})
}

// recordingEnd is how long the bridge of a recording whose stop was asked for
// stays for Asterisk to report the end.
const recordingEnd = 10 * time.Second

// afterRecording runs remove, which takes away the bridge of a recording, once
// Asterisk reported the recording's end: it reports that through the bridge, and
// to nobody when the bridge went first (#2944). A recording that does not end
// within recordingEnd ends with its bridge.
func (e *Engine) afterRecording(key string, remove func()) {
	ref := e.media[key]
	if ref == nil {
		remove()
		return
	}
	late := e.after(recordingEnd, func() {
		ref.ended = nil
		remove()
		e.mediaEvent(key, true, asterisk.RecordingFailed{At: asterisk.At{At: e.now()}, Recording: asterisk.Recording{
			Name: strings.TrimPrefix(key, recordingKey("")), State: asterisk.RecordingStateFailed, Cause: "it did not stop and ended with its bridge"}})
	})
	ref.ended = func() {
		e.cancel(late)
		remove()
	}
}

// EndPeople removes what RecordPeople made. The companion asked for the stop of
// the recording before.
func (l *LiveRoom) EndPeople() {
	m := l.r.mix
	if m == nil {
		return
	}
	l.r.mix, m.over = nil, true
	if !m.asked {
		delete(l.e.media, recordingKey(m.name)) // nothing tells of its end
	}
	l.e.afterRecording(recordingKey(m.name), func() { l.removeMix(m) })
}

func (l *LiveRoom) removeMix(m *confMix) {
	var ids []asterisk.ChannelID
	for id, ref := range l.e.snoops {
		if ref.mix == m {
			ids = append(ids, id)
		}
	}
	l.beside(func(ctx context.Context, p asterisk.Port) error {
		for _, id := range ids {
			_ = p.Hangup(ctx, id, asterisk.CauseNormal)
		}
		return p.DestroyBridge(ctx, m.bridge)
	}, func(err error) {
		if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			l.Logger().Warn("could not remove the bridge of a conference's recording; the orphan check removes it", "err", err)
		}
	})
}

// beside runs commands on Asterisk outside the loop, and done in it with the
// answer.
func (l *LiveRoom) beside(fn func(ctx context.Context, p asterisk.Port) error, done func(err error)) {
	e := l.e
	e.stopsOut.Add(1)
	port, parent, timeout := e.port, e.runCtx, e.cfg.CommandTimeout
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

// mixEvent follows the channels RecordPeople listens with: each goes into its
// bridge, which is recorded from the first one on.
func (e *Engine) mixEvent(id asterisk.ChannelID, ref *snoopRef, ev asterisk.Event) {
	m, l := ref.mix, e.liveRoom(ref.room)
	switch ev.(type) {
	case asterisk.ChannelDestroyed:
		delete(e.snoops, id)
	case asterisk.StasisEnd, asterisk.ChannelHangupRequest:
		ref.gone = true
	case asterisk.StasisStart:
		if m.over {
			_ = l.Do("hang up snoop", func(ctx context.Context, p asterisk.Port) error { return p.Hangup(ctx, id, asterisk.CauseNormal) })
			return
		}
		err := l.Do("add a person to the recording", func(ctx context.Context, p asterisk.Port) error {
			return p.AddToBridge(ctx, m.bridge, id, asterisk.BridgeOptions{})
		})
		if err != nil {
			_ = l.Do("hang up snoop", func(ctx context.Context, p asterisk.Port) error { return p.Hangup(ctx, id, asterisk.CauseNormal) })
			l.forget(m, ref.call, ref.of)
			return
		}
		if m.asked {
			return
		}
		m.asked = true
		if err := l.Do("record", func(ctx context.Context, p asterisk.Port) error {
			return p.Record(ctx, asterisk.RecordRequest{Name: m.name, Bridge: m.bridge, Format: "wav"})
		}); err != nil {
			e.mediaEvent(recordingKey(m.name), true, asterisk.RecordingFailed{At: asterisk.At{At: e.now()},
				Recording: asterisk.Recording{Name: m.name, State: asterisk.RecordingStateFailed, Cause: err.Error()}})
		}
	}
}
