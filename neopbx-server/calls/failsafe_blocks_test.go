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
// failsafe rings a1 and applies the given blocks in the forms the server
// writes for it (numbering.Plan.E164Patterns), read with the plan of the
// country; the registration trunk's provider sends numbers without the
// plus.
func blockedFallbackSetup(country string, blocks []string) calls.Setup {
	plan, err := numbering.Get(country)
	if err != nil {
		panic(err)
	}
	var patterns []string
	for _, b := range blocks {
		for _, p := range plan.E164Patterns(b) {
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
				Patterns: patterns, CountryCode: plan.CountryCode, NationalPrefix: plan.NationalPrefix,
				InternationalPrefix: plan.InternationalPrefix, TrunksWithoutPlus: []string{calls.TrunkRegistration},
			}
			if plan.NationalPrefixOptional {
				cfg.InboundFallback.Blocks.NationalWithoutPrefix = plan.NationalMax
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
	if _, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Key == key && r.Ended() }); err != nil {
		t.Fatalf("%q: %v", req.From, err)
	}
	return err == nil, took
}

// With the engine down, the inbound failsafe refuses a caller the server
// blocks, in every form a line sends the number, and rings the fallback
// for everyone else.
func TestTheInboundFailsafeRefusesABlockedCaller(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, blockedFallbackSetup("DE", []string{"+493023125150", "03023125160", "+4940*", "*777", "anonymous"}))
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
		{from: "+493023125777", blocked: true},
		{anon: true, blocked: true},
		{from: "+493023125151"},
		{from: "03023125151"},
		{from: "+4930231251500"},
		{from: "+493023125778"},
		{from: "+496990009123"},
		// A separator may stand before the plus; a caller with digits is
		// never anonymous, also one the failsafe cannot read (#1976)
		{from: "-+493023125150", blocked: true},
		{from: ".+493023125150x5", blocked: true},
		{from: "-+493023125151"},
		{from: ".+493023125151"},
		{from: "115"},
		{from: "3023125151"},
		// A plus after a digit ends the number
		{from: "030+777"},
		// The failsafe reads the caller up to byte 79
		{from: "+49" + strings.Repeat("-", 62) + "3023125777", blocked: true},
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
	// The blocked number is the last pattern of the first, full step (210
	// patterns of 18 bytes fill one), where a step cut short by Asterisk
	// would lose it, and the last pattern of all
	patterns[209] = "+493023125150"
	patterns = append(patterns, "+493023125150")
	pbx := calls.Start(t, blockedFallbackSetup("DE", patterns))
	pbx.WaitRegistered()
	files, err := astconf.Render(pbx.Config)
	must(t, err)
	dialplan := string(files["extensions.conf"])
	steps := strings.Count(dialplan, ",1,Return(${REGEX(")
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

// Where the plan has no national prefix (Italy), a caller without a
// number is anonymous all the same, and a national number is read as
// dialled (#1976).
func TestTheInboundFailsafeReadsCallersInOpenNumbering(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, blockedFallbackSetup("IT", []string{"+390612345678", "anonymous"}))
	pbx.WaitRegistered()
	for _, c := range []struct {
		from    string
		anon    bool
		blocked bool
	}{
		{anon: true, blocked: true},
		{from: "anonymous", blocked: true},
		{from: "+390612345678", blocked: true},
		{from: "0612345678", blocked: true},
		{from: "00390612345678", blocked: true},
		{from: "+390612345679"},
		{from: "0612345679"},
	} {
		name := c.from
		if c.anon {
			name = "withheld"
		}
		rang, _ := fallbackRings(t, pbx, carriersim.CallRequest{From: c.from, Anonymous: c.anon})
		if rang == c.blocked {
			t.Errorf("%s: the fallback rang %v, want %v", name, rang, !c.blocked)
		}
	}
	pbx.AssertIdle(pbx.Context())
}

// In North America a line may send a caller as ten digits without the 1
// (#2673): the failsafe refuses a blocked one in that form too.
func TestTheInboundFailsafeReadsTenDigitCallersInTheUnitedStates(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, blockedFallbackSetup("US", []string{"+12125550123", "13125550*"}))
	pbx.WaitRegistered()
	for _, c := range []struct {
		from    string
		blocked bool
	}{
		{from: "2125550123", blocked: true},
		{from: "212-555-0123", blocked: true},
		{from: "12125550123", blocked: true},
		{from: "+12125550123", blocked: true},
		{from: "01112125550123", blocked: true},
		{from: "3125550188", blocked: true},
		{from: "2125550124"},
		{from: "5550123"},
		// A digit too many
		{from: "2125550123" + "0"},
	} {
		if rang, _ := fallbackRings(t, pbx, carriersim.CallRequest{From: c.from}); rang == c.blocked {
			t.Errorf("%s: the fallback rang %v, want %v", c.from, rang, !c.blocked)
		}
	}
	pbx.AssertIdle(pbx.Context())
}
