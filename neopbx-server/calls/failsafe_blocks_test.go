//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// blockedFallbackSetup is a server with the engine down whose inbound
// failsafe rings a1 and applies the given blocks, each in the form it was
// written and in E.164 as the server writes them, read with the German
// plan; the registration trunk's provider sends numbers without the plus.
func blockedFallbackSetup(blocks []string) calls.Setup {
	plan, err := numbering.Get("DE")
	if err != nil {
		panic(err)
	}
	var patterns []string
	for _, b := range blocks {
		for _, p := range []string{b, plan.PatternE164(b)} {
			if !slices.Contains(patterns, p) {
				patterns = append(patterns, p)
			}
		}
	}
	return calls.Setup{
		Extensions: failsafeUsers(),
		Carrier:    &carriersim.Options{},
		Fallback:   []string{"a1"},
		NoEngine:   true,
		Configure: func(_ *calls.PBX, cfg *astconf.Config) error {
			cfg.InboundFallback.Blocks = astconf.CallerBlocks{
				Patterns: patterns, CountryCode: "49", NationalPrefix: "0", InternationalPrefix: "00",
				TrunksWithoutPlus: []string{calls.TrunkRegistration},
			}
			return nil
		},
	}
}

// fallbackRings calls the server from the simulator and reports whether
// the fallback phone rang, and how long after the call started.
func fallbackRings(t *testing.T, pbx *calls.PBX, req carriersim.CallRequest) (bool, time.Duration) {
	t.Helper()
	ctx := pbx.Context()
	if req.Trunk == "" {
		req.Trunk = carriersim.Address
	}
	req.Tone = carriersim.EmergencyTone
	if req.To == "" {
		req.To = carriersim.AddressDID(0)
		if req.Trunk == carriersim.Registration {
			req.To = carriersim.RegistrationDID(0)
		}
	}
	start := time.Now()
	key, err := pbx.Carrier.Call(ctx, req)
	must(t, err)
	wctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	in, err := pbx.Phone("a1").WaitCall(wctx)
	cancel()
	took := time.Since(start)
	if err == nil {
		must(t, in.Hangup(ctx))
	}
	if _, err := pbx.Carrier.WaitRecord(ctx, func(r carriersim.Record) bool { return r.Key == key && r.Ended() }); err != nil {
		t.Fatalf("%q: %v", req.From, err)
	}
	return err == nil, took
}

// With the engine down, the inbound failsafe refuses a caller the server
// blocks, in every form a line sends the number, and rings the fallback
// for everyone else.
func TestTheInboundFailsafeRefusesABlockedCaller(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, blockedFallbackSetup([]string{"+493023125150", "03023125160", "+4940*", "*777", "anonymous"}))
	pbx.WaitRegistered()
	for _, c := range []struct {
		from    string
		trunk   carriersim.Trunk
		anon    bool
		blocked bool
	}{
		{from: "+493023125150", blocked: true},
		{from: "03023125150", blocked: true},
		{from: "00493023125150", blocked: true},
		{from: "+49-30-2312-5150", blocked: true},
		{from: "030/2312.5150", blocked: true},
		{from: "+493023125150x5", blocked: true},
		{from: "493023125150", trunk: carriersim.Registration, blocked: true},
		// written in national form, matched in E.164 too
		{from: "+493023125160", blocked: true},
		{from: "04066969123", blocked: true},
		{from: "+4930555777", blocked: true},
		{anon: true, blocked: true},
		{from: "+493023125151"},
		{from: "03023125151"},
		{from: "+4930231251500"},
		{from: "+4930555778"},
		{from: "+4941555123"},
	} {
		name := c.from
		if c.anon {
			name = "anonymous"
		}
		rang, _ := fallbackRings(t, pbx, carriersim.CallRequest{From: c.from, Trunk: c.trunk, Anonymous: c.anon})
		if rang == c.blocked {
			t.Errorf("%s on the %s trunk: the fallback rang %v, want %v", name, orAddress(c.trunk), rang, !c.blocked)
		}
	}
	pbx.AssertIdle(pbx.Context())
}

func orAddress(t carriersim.Trunk) carriersim.Trunk {
	if t == "" {
		return carriersim.Address
	}
	return t
}

// One pass of the block check with 10,001 blocks: a caller the check
// reads to the end rings the fallback about as soon as one it skips
// (a number it cannot read). Without the anonymous block, a number
// without the plus on the address trunk is such a caller, and the blocks
// still hold on the trunk whose provider leaves the plus out.
func TestTheInboundFailsafeChecksALongBlockListInOnePass(t *testing.T) {
	t.Parallel()
	var patterns []string
	for i := range 10000 {
		patterns = append(patterns, fmt.Sprintf("+49301%08d", i))
	}
	// The last step holds the blocked number
	patterns = append(patterns, "+493023125150")
	pbx := calls.Start(t, blockedFallbackSetup(patterns))
	pbx.WaitRegistered()
	files, err := astconf.Render(pbx.Config)
	must(t, err)
	dialplan := string(files["extensions.conf"])
	steps := strings.Count(dialplan, "?blocked)")
	if steps < 2 || !strings.Contains(dialplan, "^[+]493023125150$") {
		t.Fatalf("the dialplan lacks the block steps (%d)", steps)
	}
	if rang, _ := fallbackRings(t, pbx, carriersim.CallRequest{From: "+493023125150"}); rang {
		t.Error("the blocked caller in the last step rang the fallback")
	}
	if rang, _ := fallbackRings(t, pbx, carriersim.CallRequest{From: "493023125150", Trunk: carriersim.Registration}); rang {
		t.Error("the blocked caller without the plus rang the fallback")
	}
	median := func(from string) time.Duration {
		var took []time.Duration
		for range 3 {
			rang, d := fallbackRings(t, pbx, carriersim.CallRequest{From: from})
			if !rang {
				t.Fatalf("%s did not ring the fallback", from)
			}
			took = append(took, d)
		}
		slices.Sort(took)
		return took[1]
	}
	read := median("+493023125151")
	skipped := median("493023125150")
	t.Logf("the fallback rang %v after the call started for a caller read through %d blocks in %d steps, %v for one the check skips", read, len(patterns), steps, skipped)
	if read-skipped > time.Second {
		t.Errorf("one pass of the block check took %v", read-skipped)
	}
	pbx.AssertIdle(pbx.Context())
}
