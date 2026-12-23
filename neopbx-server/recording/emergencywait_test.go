package recording

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// forgetful is an Asterisk that takes no word of a recording's end, so only the
// database could keep it.
type forgetful struct {
	stopHolder2
	refuses atomic.Bool
}

func (f *forgetful) SetGlobalVariable(ctx context.Context, name, value string) error {
	if f.refuses.Load() && strings.HasPrefix(name, spanPrefix) {
		return errors.New("Asterisk takes no variable")
	}
	return f.stopHolder2.SetGlobalVariable(ctx, name, value)
}

// An emergency number rings in the step that asks for it, whatever the database
// does with the end of the recording before (#2927): by a transfer, by one from
// a phone, and when the emergency service joins the call. The recording ends
// there, its entry gets the end afterwards, and nothing of the emergency call is
// in the file.
func TestAnEmergencyNeverWaitsForTheEndOfARecording(t *testing.T) {
	for _, way := range []string{"transfer", "phone", "join"} {
		for _, refuses := range []bool{false, true} {
			name := way
			if refuses {
				name += ", Asterisk keeps nothing"
			}
			t.Run(name, func(t *testing.T) {
				f := &forgetful{}
				config := waitConfig(t, &f.stopHolder2, nil)
				h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, func(cfg *engine.Config) {
					config(cfg)
					cfg.Asterisk = f
				}, func(set *Settings) { set.Stereo = false })
				caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
				agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
				service := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
				caller.Dial("202")
				h.advance(6 * time.Second) // recorded for five
				if way == "join" {
					agent.Hold()
					agent.Dial(emergencyNumber)
					h.advance(3 * time.Second)
				}
				// The database takes no end of a recording until it is let go
				held, release := make(chan struct{}, 10), make(chan struct{})
				restore := h.db.SetQueryHook(func(_ context.Context, query string) {
					if strings.HasPrefix(query, "UPDATE recordings SET ended_at") {
						held <- struct{}{}
						<-release
					}
				})
				defer restore()
				f.refuses.Store(refuses)
				asked := time.Now()
				var err error
				switch way {
				case "transfer":
					err = h.eng.Transfer(t.Context(), "c1", "2", emergencyNumber)
				case "phone":
					if !agent.Transfer(emergencyNumber) {
						t.Fatal("no phone transfer")
					}
				case "join":
					err = h.eng.JoinCalls(t.Context(), "c1", "c2", "2")
				}
				if err != nil {
					t.Fatal(err)
				}
				if serr := h.eng.Sync(t.Context()); serr != nil {
					t.Fatal(serr)
				}
				if waited := time.Since(asked); waited > rowWriteTimeout/2 {
					t.Errorf("the emergency waited %v for the database", waited)
				}
				if service.Calls() != 1 {
					t.Fatal("the emergency number does not ring while the database stands still")
				}
				select {
				case <-held:
				case <-time.After(5 * time.Second):
					t.Fatal("the recording's end was not written")
				}
				end := h.clk.Now()
				close(release)
				h.advance(10 * time.Second)
				caller.HangUp()
				h.advance(40 * time.Second)
				rows := h.recordings()
				if len(rows) != 1 || rows[0].EndedAt == nil || !rows[0].EndedAt.Time.Equal(end) || rows[0].State != StateReady {
					t.Fatalf("want one recording that ended at %v: %+v", end, rows)
				}
				info, audio := h.file(rows[0])
				if want := int(end.Sub(rows[0].StartedAt.Time)/time.Second) * info.Rate; len(audio) != want {
					t.Errorf("the file has %d samples, want the %d before the emergency", len(audio), want)
				}
				h.assertClean()
			})
		}
	}
}
