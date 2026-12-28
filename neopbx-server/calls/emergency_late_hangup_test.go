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

// lateHangUp brings the first hang-up of the call's first line to Asterisk only
// after late, and the server gets no answer to it.
type lateHangUp struct {
	asterisk.Port
	once *sync.Once
	late time.Duration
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
	time.AfterFunc(p.late, func() { p.done <- p.Port.Hangup(context.Background(), id, cause) })
	<-ctx.Done()
	return fmt.Errorf("%w: %w", asterisk.ErrUnavailable, ctx.Err())
}

// The server leaves a line at the end of its ring time and gets no answer to the
// hang-up. The provider answers, the caller is connected, and Asterisk carries the
// hang-up out after that: the call goes on with the next line (#3246).
func TestALineIsHungUpLateAfterItsAnswer(t *testing.T) {
	t.Parallel()
	var once sync.Once
	done := make(chan error, 1)
	pbx := emergencyOverRingingLine(t, false, frozenAfter+500*time.Millisecond, func(_ int, p asterisk.Port) asterisk.Port {
		return lateHangUp{p, &once, 6 * time.Second, done}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	out, err := pbx.Phone("b1").Dial(ctx, "112")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
	select {
	case err := <-done:
		must(t, err)
	case <-ctx.Done():
		t.Fatal("the hang-up did not reach Asterisk")
	}
	waitRecords(t, pbx, func(recs []carriersim.Record) bool {
		return len(recs) == 2 && recs[0].Answered() && recs[0].Ended() && recs[1].Answered()
	})
	connected(ctx, t, pbx, calls.TrunkRegistration, func() error { return out.HearsOnly(ctx, carriersim.EmergencyTone) }, func() error { return out.Hangup(ctx) })
}
