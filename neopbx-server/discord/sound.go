package discord

import (
	"context"
	"math"
	"sync"
	"time"
)

// Sounds the bot plays into the voice channel only: the people in Discord
// hear them, the callers do not. They are mixed into the callers' audio on
// its way up, or go up alone while no audio comes from Asterisk.

// MaxSound is the longest sound; the rest is cut.
const MaxSound = 5 * time.Second

// The standard sounds.
const (
	SoundJoin  = "join"
	SoundLeave = "leave"
	SoundRing  = "ring"
)

// StandardSound is a standard sound at SampleRate, mono: two soft notes, up
// when a caller joins, down when one leaves, and twice the same for a call
// that rings. nil for an unknown name.
func StandardSound(name string) []int16 {
	switch name {
	case SoundJoin:
		return notes(523.25, 659.25)
	case SoundLeave:
		return notes(659.25, 523.25)
	case SoundRing:
		return notes(587.33, 587.33)
	}
	return nil
}

// notes are soft notes one after the other, about -26 dBFS, each fading in
// and out so nothing clicks.
func notes(hz ...float64) []int16 {
	const each, peak = 180 * time.Millisecond, 1640.0
	n := int(each.Seconds() * SampleRate)
	fade := SampleRate / 50
	out := make([]int16, 0, n*len(hz))
	for _, f := range hz {
		for i := range n {
			v := peak * math.Sin(2*math.Pi*f*float64(i)/SampleRate)
			if i < fade {
				v *= float64(i) / float64(fade)
			}
			// It rings out over the note
			v *= math.Pow(1-float64(i)/float64(n), 1.5)
			out = append(out, int16(v))
		}
	}
	return out
}

// sounds are what waits to be played into the channel.
type sounds struct {
	mu  sync.Mutex
	pcm []int16
	// last is when audio went up, for the clock that takes over while
	// Asterisk sends none.
	last time.Time
}

// Play plays a sound at SampleRate, mono, into the voice channel, after
// what still plays. With nobody there it plays nothing.
func (l *Link) Play(pcm []int16) {
	if l.Humans() == 0 {
		return
	}
	if most := int(MaxSound.Seconds() * SampleRate); len(pcm) > most {
		pcm = pcm[:most]
	}
	l.sound.mu.Lock()
	if len(l.sound.pcm) < int(2*MaxSound.Seconds()*SampleRate) {
		l.sound.pcm = append(l.sound.pcm, pcm...)
	}
	l.sound.mu.Unlock()
}

// Played waits until every sound went out, at most until ctx ends, and not
// at all when nobody can hear it.
func (l *Link) Played(ctx context.Context) {
	for {
		l.sound.mu.Lock()
		left := len(l.sound.pcm)
		l.sound.mu.Unlock()
		if vc := l.vc.Load(); left == 0 || vc == nil || !vc.ready() || l.Humans() == 0 {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-l.ctx.Done():
			return
		case <-time.After(FrameMillis * time.Millisecond):
		}
	}
}

// mix adds the next frame of the sounds to a frame of the callers' and
// reports whether there was any.
func (s *sounds) mix(frame []int16) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.pcm) == 0 {
		return false
	}
	n := min(len(frame), len(s.pcm))
	for i, v := range s.pcm[:n] {
		frame[i] = int16(max(math.MinInt16, min(math.MaxInt16, int32(frame[i])+int32(v))))
	}
	s.pcm = s.pcm[n:]
	if len(s.pcm) == 0 {
		s.pcm = nil
	}
	return true
}

// phone notes that audio came from Asterisk.
func (s *sounds) phone() {
	s.mu.Lock()
	s.last = time.Now()
	s.mu.Unlock()
}

// waits reports whether sounds wait, and whether Asterisk sends audio now
// that takes them along.
func (s *sounds) waits() (some, taken bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.pcm) > 0, time.Since(s.last) < 3*FrameMillis*time.Millisecond
}

// soundClock takes over while no audio comes from Asterisk: before the first
// caller is in the room, after the last one left, and while every caller is
// muted. It sends the sounds, and silence until the speech gate is closed, so
// Discord does not go on showing the bot as speaking.
func (l *Link) soundClock() {
	t := time.NewTicker(FrameMillis * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-l.ctx.Done():
			return
		case <-t.C:
		}
		some, taken := l.sound.waits()
		if vc := l.vc.Load(); taken || vc == nil || !vc.ready() {
			continue
		}
		l.upMu.Lock()
		open := l.gate.open
		l.upMu.Unlock()
		if some || open {
			l.up(make([]int16, FrameLen))
		}
	}
}
