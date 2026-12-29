//go:build calls

package calls_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The server stops before it saved anything of an emergency call: the next one finds
// only channels. A caller nobody was connected to reaches the next line, whether theirs
// went before the start or after it. One who was connected is not put through again after
// the emergency service hung up.
func TestAnEmergencyCallWithoutASavedStateAfterARestart(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		talks, later bool // they talk before the stop; the line goes after the start
	}{
		"the line goes while no server runs": {},
		"the line goes after the start":      {later: true},
		"the emergency service hung up":      {talks: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			answers := time.Duration(0)
			if tc.talks {
				answers = time.Second
			}
			pbx := emergencyOverRingingLine(t, false, answers, func(_ int, p asterisk.Port) asterisk.Port { return p })
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			cli := func(command string) string {
				t.Helper()
				out, err := pbx.Asterisk.CLI(ctx, command)
				must(t, err)
				return out
			}
			lineGoes := func() {
				t.Helper()
				for _, l := range strings.Split(cli("core show channels concise"), "\n") {
					if channel, _, _ := strings.Cut(l, "!"); strings.HasPrefix(channel, "PJSIP/trk-") {
						cli("channel request hangup " + channel)
						return
					}
				}
				t.Fatal("no line has the call")
			}
			out, err := pbx.Phone("b1").Dial(ctx, "112")
			must(t, err)
			if must(t, out.WaitRinging(ctx)); tc.talks {
				must(t, out.WaitAnswered(ctx))
			}
			waitSaved(ctx, t, pbx, "c1-1")
			pbx.StopEngine()
			for _, l := range strings.Split(cli("dialplan show globals"), "\n") {
				if name, _, _ := strings.Cut(strings.TrimSpace(l), "="); strings.HasPrefix(name, engine.AdoptVar+"_") {
					cli("dialplan set global " + name + " none")
				}
			}
			if !tc.later {
				lineGoes()
			}
			pbx.StartEngine()
			if tc.later {
				time.Sleep(2 * time.Second)
				lineGoes()
			}
			records := func() []carriersim.Record {
				t.Helper()
				recs, err := pbx.Carrier.Records(ctx)
				must(t, err)
				return recs
			}
			if tc.talks {
				must(t, out.WaitEnded(ctx))
				if recs := records(); len(recs) != 1 {
					t.Errorf("the emergency service was called %d times: %+v", len(recs), recs)
				}
				return
			}
			must(t, out.WaitAnswered(ctx))
			must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
			must(t, out.Hangup(ctx))
			if recs := records(); recs[len(recs)-1].Trunk != carriersim.Registration {
				t.Errorf("the carrier saw %+v, want the registration line last", recs)
			}
			pbx.AssertIdle(pbx.Context())
		})
	}
}
