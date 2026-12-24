//go:build calls

package calls_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// frozenDial freezes Asterisk while it is asked for the channel of a line, for
// longer than the server waits, each time freeze is armed.
type frozenDial struct {
	asterisk.Port
	pbx   func() *calls.PBX
	armed chan struct{}
}

func (p frozenDial) Originate(ctx context.Context, req asterisk.OriginateRequest) (asterisk.Channel, error) {
	if !strings.Contains(req.Endpoint, "@") {
		return p.Port.Originate(ctx, req)
	}
	select {
	case <-p.armed:
	default:
		return p.Port.Originate(ctx, req)
	}
	docker, id := p.pbx().Sandbox.Docker, p.pbx().Asterisk.ID
	if err := docker.PauseContainer(context.Background(), id); err != nil {
		return asterisk.Channel{}, err
	}
	ch, err := p.Port.Originate(ctx, req)
	if uerr := docker.UnpauseContainer(context.Background(), id); uerr != nil {
		return ch, uerr
	}
	return ch, err
}

// Asterisk does not answer in time as the engine asks for the channel of the
// first line, and makes it once it goes on. The call goes out over the next
// line, and nothing of the first attempt stays in Asterisk, also for an emergency
// call, whose channels no clean-up ends (#2964).
func TestAChannelAsteriskMadeLateDoesNotStay(t *testing.T) {
	t.Parallel()
	setup := emergencyFormsSetup(false)
	armed := make(chan struct{}, 1)
	var pbx *calls.PBX
	setup.Engine = func(p *calls.PBX, cfg *engine.Config) {
		cfg.CommandTimeout = time.Second
		cfg.Asterisk = frozenDial{cfg.Asterisk, func() *calls.PBX { return pbx }, armed}
	}
	pbx = calls.Start(t, setup)
	pbx.WaitRegistered()
	a1 := pbx.Phone("a1")
	for i := range 6 {
		ctx := pbx.Context()
		armed <- struct{}{}
		out, err := a1.Dial(ctx, "112")
		must(t, err)
		must(t, out.WaitAnswered(ctx))
		must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
		must(t, out.Hangup(ctx))
		recs := waitRecords(t, pbx, answeredEmergencies(i+1))
		if r := recs[len(recs)-1]; !r.Emergency() || r.Number != "112" {
			t.Errorf("the carrier saw %+v", r)
		}
	}
	pbx.AssertIdle(pbx.Context())
}
