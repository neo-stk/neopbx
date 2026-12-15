package recording

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// bridgeWatch notes a channel that joins the bridge of a recording that
// still runs.
type bridgeWatch struct {
	stopFailer
	live    map[string]asterisk.BridgeID
	overlap []string
}

func (p *bridgeWatch) Record(ctx context.Context, req asterisk.RecordRequest) error {
	err := p.stopFailer.Record(ctx, req)
	p.mu.Lock()
	defer p.mu.Unlock()
	if err == nil && req.Bridge != "" {
		if p.live == nil {
			p.live = map[string]asterisk.BridgeID{}
		}
		p.live[req.Name] = req.Bridge
	}
	return err
}

func (p *bridgeWatch) AddToBridge(ctx context.Context, bridge asterisk.BridgeID, channel asterisk.ChannelID, opts asterisk.BridgeOptions) error {
	err := p.stopFailer.Port.AddToBridge(ctx, bridge, channel, opts)
	p.mu.Lock()
	defer p.mu.Unlock()
	for name, b := range p.live {
		if b == bridge && err == nil {
			p.overlap = append(p.overlap, string(channel)+" while "+name+" runs")
		}
	}
	return err
}

func (p *bridgeWatch) StopRecording(ctx context.Context, name string) error {
	err := p.stopFailer.StopRecording(ctx, name)
	p.mu.Lock()
	defer p.mu.Unlock()
	if err == nil {
		delete(p.live, name)
	}
	return err
}

// A recording a caller's yes started stops before the person at the phone
// number a call moves to is bridged; when it cannot be stopped, the move
// is refused and the call stays where it was (P138a).
func TestAYesRecordingStopsBeforeAMoveToANumber(t *testing.T) {
	for _, stop := range []string{"works", "fails"} {
		t.Run(stop, func(t *testing.T) {
			p := &bridgeWatch{}
			plan, err := numbering.Get("DE")
			if err != nil {
				t.Fatal(err)
			}
			routing := &engine.Routing{Plan: plan,
				Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Inbound: true, Outbound: true,
					MainNumber: "+493023125001", Numbers: []string{"+493023125001"}, Domain: "carrier.example", NetworkHeader: "pai",
					CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatE164, InboundFormat: numbering.FormatNational,
					InboundSource: "request_uri"}},
				Outbound: []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}},
				DIDs: map[string]engine.DID{"+493023125001": {Number: "+493023125001", TrunkID: "1", DepartmentID: "10",
					Destination: engine.Ref{Kind: engine.DestinationExtension, ID: "2"}}},
			}
			h := newEngineHarness(t, nil, func(cfg *engine.Config) {
				cfg.Routing = engine.StaticRouting{R: routing}
				p.stopFailer.install(cfg)
				cfg.Asterisk = p
			}, func(s *Settings) { s.Stereo = false })
			b1 := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{})
			carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
			carrier.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
			h.yesOn("c1", "yes")
			b1.Answer()
			h.advance(3 * time.Second)
			if len(h.recordings()) != 1 {
				t.Fatal("the yes does not record the call")
			}
			if stop == "fails" {
				p.failAll()
			}
			if _, err := h.eng.MoveCall(t.Context(), engine.MoveRequest{CallID: "c1", ExtensionID: "2", Number: "+493023125100"}); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if carrier.Calls() != 2 {
				t.Fatal("the phone number does not ring")
			}
			carrier.Answer()
			h.advance(3 * time.Second)
			if len(p.overlap) != 0 {
				t.Errorf("the person at the phone number joined while the yes recording ran: %v", p.overlap)
			}
			switch stop {
			case "works":
				if b1.Calls() != 0 || carrier.Calls() != 2 {
					t.Errorf("the call did not move: agent calls %d", b1.Calls())
				}
				for _, r := range h.recordings() {
					if r.EndedAt == nil {
						t.Errorf("a recording runs with the person at the number: %+v", r)
					}
				}
			case "fails":
				if b1.Calls() != 1 || carrier.Calls() != 1 {
					t.Errorf("the refused move did not keep the call where it was: agent calls %d, provider calls %d", b1.Calls(), carrier.Calls())
				}
				if !played(h, "sound:recording.not_stopped") {
					t.Error("the call did not hear why the move was refused")
				}
			}
			p.fail = nil
			carrier.HangUp()
			b1.HangUp()
			h.advance(40 * time.Second)
			h.assertClean()
		})
	}
}
