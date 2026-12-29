//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
)

// lateHangUp brings the first hang-up of the call's first line to Asterisk only once
// now is closed, and the server gets no answer to it.
type lateHangUp struct {
	asterisk.Port
	once *sync.Once
	now  chan struct{}
	done chan error
}

func (p lateHangUp) Hangup(ctx context.Context, id asterisk.ChannelID, cause asterisk.Cause) error {
	first := false
	if id == "c1-1" {
		p.once.Do(func() { first = true })
	}
	if !first {
		return p.Port.Hangup(ctx, id, cause)
	}
	go func() {
		<-p.now
		p.done <- p.Port.Hangup(context.Background(), id, cause)
	}()
	<-ctx.Done()
	return fmt.Errorf("%w: %w", asterisk.ErrUnavailable, ctx.Err())
}

// The server leaves a line at the end of its ring time and gets no answer to the
// hang-up. The provider answers, the caller is connected, and Asterisk carries the
// hang-up out after that: the call goes on with the next line (#3246). So it does when
// the server restarts in between.
func TestALineIsHungUpLateAfterItsAnswer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		stops bool // the server does, before the hang-up
		later bool // the next one is there only after it
		waits bool // the hang-up does, until the next one has the call
	}{
		{"by the same server", false, false, false},
		{"after a restart", true, false, true},
		{"as the next server starts", true, false, false},
		{"while no server runs", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var once sync.Once
			now, done := make(chan struct{}), make(chan error, 1)
			pbx := emergencyOverRingingLine(t, false, frozenAfter+500*time.Millisecond, func(_ int, p asterisk.Port) asterisk.Port {
				return lateHangUp{p, &once, now, done}
			})
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			out, err := pbx.Phone("b1").Dial(ctx, "112")
			must(t, err)
			must(t, out.WaitAnswered(ctx))
			must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
			if tc.stops {
				waitSaved(ctx, t, pbx, "c1-1")
				pbx.StopEngine()
			}
			if tc.stops && !tc.later {
				pbx.StartEngine()
			}
			for tc.waits {
				live, err := pbx.Engine().Calls(ctx)
				must(t, err)
				if tc.waits = len(live) == 0; !tc.waits {
					must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
				}
				time.Sleep(20 * time.Millisecond)
			}
			close(now)
			select {
			case err := <-done:
				must(t, err)
			case <-ctx.Done():
				t.Fatal("the hang-up did not reach Asterisk")
			}
			if tc.later {
				waitRecords(t, pbx, func(recs []carriersim.Record) bool { return len(recs) == 1 && recs[0].Ended() })
				pbx.StartEngine()
			}
			waitRecords(t, pbx, func(recs []carriersim.Record) bool {
				return len(recs) == 2 && recs[0].Answered() && recs[0].Ended() && recs[1].Answered()
			})
			connected(ctx, t, pbx, calls.TrunkRegistration, func() error { return out.HearsOnly(ctx, carriersim.EmergencyTone) }, func() error { return out.Hangup(ctx) })
		})
	}
}
