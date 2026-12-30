//go:build calls

package calls_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// frozenRing freezes Asterisk just before the address line has rung for the
// emergency ring time, for longer than the server waits for an answer.
type frozenRing struct {
	asterisk.Port
	t      *testing.T
	pbx    func() *calls.PBX
	after  time.Duration
	stands time.Duration
	frozen chan struct{} // one for each time
}

func (p frozenRing) Originate(ctx context.Context, req asterisk.OriginateRequest) (asterisk.Channel, error) {
	ch, err := p.Port.Originate(ctx, req)
	if strings.HasSuffix(req.Endpoint, "@"+engine.TrunkEndpointPrefix+calls.TrunkAddress) {
		time.AfterFunc(p.after, func() {
			docker, id := p.pbx().Sandbox.Docker, p.pbx().Asterisk.ID
			if err := docker.PauseContainer(context.Background(), id); err != nil {
				p.t.Error(err)
			}
			p.frozen <- struct{}{}
			time.Sleep(p.stands)
			if err := docker.UnpauseContainer(context.Background(), id); err != nil {
				p.t.Error(err)
			}
		})
	}
	return ch, err
}

// standsStill is an emergency call whose address line rings for the ring time,
// and is answered answers after it rang (0 for never), while Asterisk is frozen
// from just before the ring time's end for longer than the server waits for an
// answer. With last it is the only line, and Asterisk is frozen past the 5 seconds
// after which it ends any other dial by itself.
func standsStill(t *testing.T, last bool, answers time.Duration) (*calls.PBX, chan struct{}) {
	var pbx *calls.PBX
	frozen, stands := make(chan struct{}, 9), 3500*time.Millisecond
	if last {
		stands = 8 * time.Second
	}
	pbx = calls.Start(t, calls.Setup{
		Extensions: failsafeUsers(),
		Carrier:    &carriersim.Options{RingEmergency: carriersim.Address, AnswerEmergencyAfter: answers},
		Routing: func(p *calls.PBX) *engine.Routing {
			// The address line first, the registration line after it
			r := calls.SimRouting(p, nil)
			r.EmergencyRing = frozenAfter
			if last {
				delete(r.Trunks, calls.TrunkRegistration)
			}
			return r
		},
		Engine: func(_ *calls.PBX, cfg *engine.Config) {
			cfg.CommandTimeout = 2 * time.Second
			if last {
				cfg.OutboundRingTimeout, cfg.EmergencyStays = frozenAfter, frozenAfter
			}
			cfg.Asterisk = frozenRing{cfg.Asterisk, t, func() *calls.PBX { return pbx }, frozenAfter - 500*time.Millisecond, stands, frozen}
		},
	})
	pbx.WaitRegistered()
	return pbx, frozen
}

// frozenAfter is the ring time in these tests.
const frozenAfter = astconf.MinEmergencyRingSeconds * time.Second

// Asterisk stands still as an emergency call's line has rung for its ring time,
// and goes on some seconds later. The call moves on to the second line, which
// rings once and is answered; an answer of the first line that came meanwhile
// connects the caller, and the second is not dialled. On the last line such an
// answer connects too, and without one the call ends once Asterisk goes on.
func TestAsteriskStandsStillAsAnEmergencyLinesRingTimeEnds(t *testing.T) {
	t.Parallel()
	const ring = frozenAfter
	for _, tc := range []struct {
		name    string
		last    bool
		answers time.Duration // the first line, 0 for never
		line    string        // which connects, "" for none
	}{
		{"it only rang", false, 0, calls.TrunkRegistration},
		{"it answers meanwhile", false, ring + time.Second, calls.TrunkAddress},
		{"the last line only rang", true, 0, ""},
		{"the last line answers meanwhile", true, ring + time.Second, calls.TrunkAddress},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pbx, frozen := standsStill(t, tc.last, tc.answers)
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			began, outcome := time.Now(), engine.OutcomeAnswered
			out, err := pbx.Phone("b1").Dial(ctx, "112")
			must(t, err)
			if tc.line == "" {
				outcome = engine.OutcomeNoAnswer
				_, err = out.WaitFailed(ctx)
				must(t, err)
			} else {
				must(t, out.WaitAnswered(ctx))
			}
			took := time.Since(began)
			if tc.line != "" {
				must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
				must(t, out.Hangup(ctx))
			}
			if len(frozen) != 1 || took < ring+3*time.Second || took > ring+12*time.Second {
				t.Errorf("answered or over after %s with Asterisk frozen %d times, want once and a few seconds after the ring time of %s", took, len(frozen), ring)
			}
			rec, err := pbx.WaitEnded(ctx, "c1")
			must(t, err)
			lines := map[string]int{}
			for _, l := range rec.Legs {
				if l.Role == engine.RoleCallee {
					lines[l.TrunkID]++
				}
			}
			t.Logf("%s after %s on line %s, dialled %v", rec.Outcome, took, rec.TrunkID, lines)
			if rec.Outcome != outcome || tc.line != "" && rec.TrunkID != tc.line || lines[calls.TrunkAddress] != 1 ||
				tc.line == calls.TrunkRegistration && lines[tc.line] != 1 || tc.line != calls.TrunkRegistration && len(lines) != 1 {
				t.Errorf("the record says %s on line %q, dialled %v; want %s on %q and each line dialled once at most", rec.Outcome, rec.TrunkID, lines, outcome, tc.line)
			}
			if outcome == engine.OutcomeAnswered {
				recs := waitRecords(t, pbx, answeredEmergencies(1))
				if len(recs) != len(lines) {
					t.Errorf("the carrier saw %+v, want one call on each line of %v", recs, lines)
				}
			}
			pbx.AssertIdle(pbx.Context())
		})
	}
}
