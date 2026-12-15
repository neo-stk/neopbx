//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// playTrace is the engine's Asterisk with a log of every playback the
// engine asks for (with Asterisk's answer) and of the playback and bridge
// events that come back, in order and with the time since the test began.
// The test's log gets it only when the test fails, so a missed prompt on
// the phone farm says whether the playback was asked for, refused, started
// or played into a bridge the caller had left (#1643).
type playTrace struct {
	asterisk.Port
	began  time.Time
	mu     sync.Mutex
	lines  []string
	once   sync.Once
	events chan asterisk.Event
}

// tracePlays puts a playTrace between the engine and Asterisk.
func tracePlays(t *testing.T, cfg *engine.Config) {
	p := &playTrace{Port: cfg.Asterisk, began: time.Now()}
	cfg.Asterisk = p
	t.Cleanup(func() {
		if t.Failed() {
			t.Log("what the engine asked Asterisk to play, and the playback and bridge events:\n" + p.String())
		}
	})
}

func (p *playTrace) note(format string, args ...any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lines = append(p.lines, fmt.Sprintf("%8.3fs ", time.Since(p.began).Seconds())+fmt.Sprintf(format, args...))
}

func (p *playTrace) String() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.lines, "\n")
}

func (p *playTrace) Play(ctx context.Context, req asterisk.PlayRequest) error {
	p.note("play %s channel=%q bridge=%q media=%v", req.ID, req.Channel, req.Bridge, req.Media)
	err := p.Port.Play(ctx, req)
	p.note("play %s answered: %v", req.ID, err)
	return err
}

func (p *playTrace) StopPlayback(ctx context.Context, id asterisk.PlaybackID) error {
	err := p.Port.StopPlayback(ctx, id)
	p.note("stop playback %s: %v", id, err)
	return err
}

// Events hands on Asterisk's events unchanged and notes the playback and
// bridge events among them.
func (p *playTrace) Events() <-chan asterisk.Event {
	p.once.Do(func() {
		in := p.Port.Events()
		p.events = make(chan asterisk.Event, 256)
		go func() {
			defer close(p.events)
			for ev := range in {
				switch ev.(type) {
				case asterisk.PlaybackStarted, asterisk.PlaybackFinished, asterisk.ChannelEnteredBridge,
					asterisk.ChannelLeftBridge, asterisk.BridgeDestroyed, asterisk.StasisEnd:
					p.note("event %T %+v", ev, ev)
				}
				p.events <- ev
			}
		}()
	})
	return p.events
}
