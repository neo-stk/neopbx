//go:build calls

package calls_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// frozenAtStart freezes Asterisk once, at the first question about a channel, for
// longer than the server waits for an answer.
type frozenAtStart struct {
	asterisk.Port
	once   *sync.Once
	freeze func()
}

func (p frozenAtStart) Channel(ctx context.Context, id asterisk.ChannelID) (asterisk.Channel, error) {
	p.once.Do(p.freeze)
	return p.Port.Channel(ctx, id)
}

// emergencyOverRingingLine is a server whose address line rings, and answers after
// answers (0 for never); with last it is the only one. port changes what the n-th
// engine asks Asterisk.
func emergencyOverRingingLine(t *testing.T, last bool, answers time.Duration, port func(n int, p asterisk.Port) asterisk.Port) *calls.PBX {
	engines := 0
	pbx := calls.Start(t, calls.Setup{
		Extensions: failsafeUsers(),
		Carrier:    &carriersim.Options{RingEmergency: carriersim.Address, AnswerEmergencyAfter: answers},
		Routing: func(p *calls.PBX) *engine.Routing {
			r := calls.SimRouting(p, nil)
			r.EmergencyRing = frozenAfter
			if last {
				delete(r.Trunks, calls.TrunkRegistration)
			}
			return r
		},
		Engine: func(_ *calls.PBX, cfg *engine.Config) {
			engines++
			cfg.CommandTimeout = 2 * time.Second
			cfg.Asterisk = port(engines, cfg.Asterisk)
		},
	})
	pbx.WaitRegistered()
	return pbx
}

// waitSaved waits until Asterisk has the state of a call with this channel in it, or
// of one that has no line leg for "".
func waitSaved(ctx context.Context, t *testing.T, pbx *calls.PBX, channel string) {
	t.Helper()
	for {
		out, err := pbx.Asterisk.CLI(ctx, "dialplan show globals")
		must(t, err)
		saved := strings.Contains(out, engine.AdoptVar+"_"+channel+"=")
		if channel == "" {
			saved = strings.Contains(out, engine.AdoptVar+"_") && !strings.Contains(out, engine.AdoptVar+"_c1-")
		}
		if saved {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// frozenLater is Asterisk for the servers after the first one: frozen for stands at
// the second one's first question.
func frozenLater(t *testing.T, pbx func() *calls.PBX, stands time.Duration) func(int, asterisk.Port) asterisk.Port {
	var once sync.Once
	return func(n int, p asterisk.Port) asterisk.Port {
		if n == 1 {
			return p
		}
		return frozenAtStart{p, &once, func() {
			docker, id := pbx().Sandbox.Docker, pbx().Asterisk.ID
			if err := docker.PauseContainer(context.Background(), id); err != nil {
				t.Error(err)
			}
			time.AfterFunc(stands, func() {
				if err := docker.UnpauseContainer(context.Background(), id); err != nil {
					t.Error(err)
				}
			})
		}}
	}
}

// connected checks that the caller talks to the emergency service over line, that
// the address line was dialled once, and that nothing is left after the call.
func connected(ctx context.Context, t *testing.T, pbx *calls.PBX, line string, hear func() error, hangUp func() error) {
	t.Helper()
	must(t, hear())
	must(t, hangUp())
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.Outcome != engine.OutcomeAnswered || rec.TrunkID != line {
		t.Errorf("the record says %s on line %q, want answered on %q", rec.Outcome, rec.TrunkID, line)
	}
	recs, err := pbx.Carrier.Records(ctx)
	must(t, err)
	seen := map[carriersim.Trunk]int{}
	for _, r := range recs {
		seen[r.Trunk]++
	}
	if seen[carriersim.Address] != 1 || line == calls.TrunkRegistration && len(recs) != 2 {
		t.Errorf("the carrier saw %v, want the address line once: %+v", seen, recs)
	}
	pbx.AssertIdle(pbx.Context())
}

// The server restarts while an emergency call rings, and Asterisk stands still as
// it asks about the call. The call goes on: the line's answer connects the caller,
// and the next line has its turn once the ring time is over (#3230).
func TestAsteriskStandsStillAsTheServerStartsDuringAnEmergencyCall(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		last    bool
		answers time.Duration
		line    string
	}{
		{"the line only rings", false, 0, calls.TrunkRegistration},
		{"the line answers meanwhile", false, 5 * time.Second, calls.TrunkAddress},
		{"the only line answers later", true, 28 * time.Second, calls.TrunkAddress},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var pbx *calls.PBX
			pbx = emergencyOverRingingLine(t, tc.last, tc.answers, frozenLater(t, func() *calls.PBX { return pbx }, 7*time.Second))
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			began := time.Now()
			out, err := pbx.Phone("b1").Dial(ctx, "112")
			must(t, err)
			must(t, out.WaitRinging(ctx))
			waitSaved(ctx, t, pbx, "c1-1")
			pbx.StopEngine()
			pbx.StartEngine()
			must(t, out.WaitAnswered(ctx))
			t.Logf("answered after %s", time.Since(began))
			connected(ctx, t, pbx, tc.line, func() error { return out.HearsOnly(ctx, carriersim.EmergencyTone) }, func() error { return out.Hangup(ctx) })
		})
	}
}

// The only line refuses an emergency call while the server stops, so the call waits
// without a line for the next server (#3271). Asterisk stands still as that one asks
// about it: the caller stays, and reaches the line that is back by then (#3230).
func TestAsteriskStandsStillAsTheNextServerFindsAnEmergencyCallWithoutALine(t *testing.T) {
	t.Parallel()
	var pbx *calls.PBX
	var routing *engine.Routing
	var back engine.Trunk
	engines := 0
	port := frozenLater(t, func() *calls.PBX { return pbx }, 7*time.Second)
	pbx = calls.Start(t, calls.Setup{
		Extensions: failsafeUsers(),
		Carrier:    &carriersim.Options{RefuseEmergency: carriersim.Address},
		Routing: func(p *calls.PBX) *engine.Routing {
			routing = calls.SimRouting(p, nil)
			back = routing.Trunks[calls.TrunkRegistration]
			delete(routing.Trunks, calls.TrunkRegistration)
			return routing
		},
		Engine: func(_ *calls.PBX, cfg *engine.Config) {
			engines++
			cfg.CommandTimeout = 2 * time.Second
			cfg.Asterisk = port(engines, cfg.Asterisk)
		},
	})
	pbx.WaitRegistered()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	pbx.Engine().Leaving()
	began := time.Now()
	out, err := pbx.Phone("b1").Dial(ctx, "112")
	must(t, err)
	waitRecords(t, pbx, func(recs []carriersim.Record) bool { return len(recs) > 0 && recs[0].Ended() })
	waitSaved(ctx, t, pbx, "")
	pbx.StopEngine()
	routing.Trunks[calls.TrunkRegistration] = back
	pbx.StartEngine()
	must(t, out.WaitAnswered(ctx))
	t.Logf("answered after %s", time.Since(began))
	must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.Outcome != engine.OutcomeAnswered || rec.TrunkID != calls.TrunkRegistration {
		t.Errorf("the record says %s on line %q", rec.Outcome, rec.TrunkID)
	}
	pbx.AssertIdle(pbx.Context())
}
