//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
)

// A caller who reaches a department's menu over a bridge limited to that
// department dials an extension of another department there and is
// refused: that phone never rings, the menu says the choice is invalid.
// An extension of the menu's own department rings and both talk (#2529).
func TestABridgeCallerDialsInAMenuOnlyTheBridgesDepartment(t *testing.T) {
	t.Parallel()
	m := salesMenu()
	m.DirectDial = true
	menus := menuStore{1: m}
	hamburg, berlin := startBridgedWith(t, func(s *calls.Setup) {
		s.Extensions[0].DepartmentID = "1"
		s.Extensions = append(s.Extensions, calls.Extension{ID: "paul", Number: "202", Name: "Paul Lager", DepartmentID: "2",
			Devices: []calls.Device{{ID: "p1"}}})
		routing := s.Routing
		s.Routing = func(p *calls.PBX) *engine.Routing {
			r := routing(p)
			for id, t := range r.Trunks {
				t.Departments = map[string]int{"1": 0}
				r.Trunks[id] = t
			}
			r.Departments = map[engine.Ref]string{{Kind: ivr.Kind, ID: "1"}: "1"}
			return r
		}
		speaker := ivr.ToneSpeaker{Dir: toneDir, Tones: map[string]float64{"ivr.welcome": greetingTone}, Fallback: []float64{optionTone}}
		s.Engine = func(p *calls.PBX, cfg *engine.Config) {
			dests := engine.NewDestinations(20 * time.Second)
			dests.Register(ivr.Kind, &ivr.Resolver{Menus: menus, Speaker: speaker,
				Extensions: func(context.Context) ([]engine.Extension, error) {
					return []engine.Extension{{ID: "hanna", Number: "201", DepartmentID: "1"}, {ID: "paul", Number: "202", DepartmentID: "2"}}, nil
				}})
			cfg.Destinations = dests
			cfg.Directory = menuDirectory{Directory: cfg.Directory, menus: menus}
		}
	})
	files := map[string][]byte{}
	for _, hz := range []float64{greetingTone, optionTone} {
		files[fmt.Sprintf("neopbx/ivr-test/%d.wav", int(hz))] = sandbox.ToneWAV([]float64{hz}, 4*time.Second)
	}
	must(t, hamburg.Asterisk.Put(hamburg.Context(), sandbox.Upload{Dir: "/var/lib", Files: files}))
	ctx := berlin.Context()

	out, err := berlin.Phone("b1").Dial(ctx, "9500")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hears(ctx, greetingTone))
	must(t, out.SendDTMF(ctx, "202"))
	// The menu says the choice is invalid and greets again; Paul's phone
	// stays silent
	must(t, out.Hears(ctx, optionTone))
	must(t, out.Hears(ctx, greetingTone))
	quiet, cancel := context.WithTimeout(ctx, 3*time.Second)
	if c, err := hamburg.Phone("p1").WaitCall(quiet); err == nil {
		cancel()
		t.Fatalf("Paul's phone in department 2 rang for a caller over the bridge of department 1: %+v", c.Remote())
	}
	cancel()
	must(t, out.SendDTMF(ctx, "201"))
	in, err := hamburg.Phone("h1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	if _, err := hamburg.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() }); err != nil {
		t.Fatal(err)
	}
	must(t, out.HearsOnly(ctx, hamburg.Phone("h1").Tone()))
	must(t, in.HearsOnly(ctx, berlin.Phone("b1").Tone()))
	must(t, out.Hangup(ctx))
	rec, err := hamburg.WaitEnded(ctx, "c1")
	must(t, err)
	if seg := ivrSegment(t, rec); seg.Result != ivr.ResultDirectDial || seg.Detail != "202,201" {
		t.Errorf("segment %+v", seg)
	}
	if rec.AnsweredBy == nil || rec.AnsweredBy.DeviceID != "h1" {
		t.Errorf("record %+v", rec)
	}
	_, err = berlin.WaitEnded(ctx, "c1")
	must(t, err)
	hamburg.AssertIdle(ctx)
	berlin.AssertIdle(ctx)
}
