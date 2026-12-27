//go:build calls

package calls_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// frozenConnect freezes Asterisk for longer than the server waits as it is sent
// the request at: "create", "add" or "answer".
type frozenConnect struct {
	asterisk.Port
	t   *testing.T
	pbx func() *calls.PBX
	mu  sync.Mutex
	at  string
	n   int // how many times Asterisk was frozen
}

func (p *frozenConnect) freeze(op string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.at != op {
		return
	}
	p.at = ""
	p.n++
	docker, id := p.pbx().Sandbox.Docker, p.pbx().Asterisk.ID
	if err := docker.PauseContainer(context.Background(), id); err != nil {
		p.t.Error(err)
		return
	}
	time.AfterFunc(2500*time.Millisecond, func() {
		if err := docker.UnpauseContainer(context.Background(), id); err != nil {
			p.t.Error(err)
		}
	})
}

func (p *frozenConnect) arm(op string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.at = op
}

func (p *frozenConnect) CreateBridge(ctx context.Context, req asterisk.BridgeRequest) (asterisk.Bridge, error) {
	p.freeze("create")
	return p.Port.CreateBridge(ctx, req)
}

func (p *frozenConnect) AddToBridge(ctx context.Context, id asterisk.BridgeID, ch asterisk.ChannelID, o asterisk.BridgeOptions) error {
	p.freeze("add")
	return p.Port.AddToBridge(ctx, id, ch, o)
}

func (p *frozenConnect) Answer(ctx context.Context, ch asterisk.ChannelID) error {
	p.freeze("answer")
	return p.Port.Answer(ctx, ch)
}

// Asterisk stands still for longer than the server waits, in the moment two
// people are connected. They talk once it goes on (#3015); when the caller hung
// up as the bridge was made, nothing of the call stays, also no bridge (#3026).
func TestAsteriskStandsStillAsACallIsAnswered(t *testing.T) {
	t.Parallel()
	for _, at := range []string{"create", "add", "answer"} {
		t.Run(at, func(t *testing.T) {
			t.Parallel()
			setup := emergencyFormsSetup(false)
			setup.Extensions = aliceAndBob()
			var pbx *calls.PBX
			port := &frozenConnect{t: t, pbx: func() *calls.PBX { return pbx }}
			setup.Engine = func(_ *calls.PBX, cfg *engine.Config) {
				cfg.CommandTimeout = time.Second
				port.Port = cfg.Asterisk
				cfg.Asterisk = port
			}
			pbx = calls.Start(t, setup)
			pbx.WaitRegistered()
			alice, bob := pbx.Phone("a1"), pbx.Phone("b1")
			ring := func(ctx context.Context) (out, in *phonefarm.Call) {
				out, err := alice.Dial(ctx, "202")
				must(t, err)
				in, err = bob.WaitCall(ctx)
				must(t, err)
				port.arm(at)
				must(t, in.Answer(ctx))
				return out, in
			}

			ctx := pbx.Context()
			out, in := ring(ctx)
			must(t, out.WaitAnswered(ctx))
			talk(t, pbx, out, in, alice.Tone(), bob.Tone(), time.Second)
			must(t, out.Hangup(ctx))
			must(t, in.WaitEnded(ctx))

			ctx = pbx.Context()
			port.arm(at)
			help, err := alice.Dial(ctx, "112")
			must(t, err)
			must(t, help.WaitAnswered(ctx))
			must(t, help.HearsOnly(ctx, carriersim.EmergencyTone))
			must(t, help.Hangup(ctx))

			want := 2
			if at == "create" {
				want++
				ctx = pbx.Context()
				out, in = ring(ctx)
				time.Sleep(time.Second)
				go func() { _ = out.Hangup(ctx) }()
				must(t, in.WaitEnded(ctx))
			}
			if port.n != want {
				t.Errorf("Asterisk was frozen %d times, want %d", port.n, want)
			}
			// The engine looks for a bridge that may still come for up to 20 seconds
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			pbx.AssertIdle(ctx)
		})
	}
}
