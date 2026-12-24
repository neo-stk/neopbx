//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
)

// An emergency number with a separator in front of it, as a pasted
// " 112" carries one, reaches the engine and the failsafe and is placed,
// one case per kind of separator, with the engine up and down (P158a (1),
// #1957). A string that starts with a letter or a slash, and the special
// extension h, still match nothing.
func TestAnEmergencyNumberWithASeparatorInFrontIsPlaced(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"engine", "failsafe"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			pbx := calls.Start(t, emergencyFormsSetup(mode == "failsafe"))
			ctx := pbx.Context()
			a1 := pbx.Phone("a1")
			placed := []string{
				"%20112",       // a space
				")112",         // a closing bracket
				"-112",         // a hyphen, which matched already: Asterisk skips it
				".112",         // a dot
				"%C2%A0112",    // a no-break space
				"%C2%AD112",    // a soft hyphen
				"%E2%80%93112", // an en dash
				"%E2%80%89112", // a thin space
				"%E3%80%80112", // an ideographic space
				"/112",         // a slash (#1972)
				"/%20112",      // a slash and a space
			}
			for _, dialled := range placed {
				ctx := pbx.Context()
				out, err := a1.Dial(ctx, dialled)
				must(t, err)
				if err := out.WaitAnswered(ctx); err != nil {
					t.Errorf("%s: %v", dialled, err)
					_ = out.Hangup(ctx)
					continue
				}
				must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
				must(t, out.Hangup(ctx))
			}
			recs := waitRecords(t, pbx, answeredEmergencies(len(placed)))
			emergency := 0
			for _, r := range recs {
				if r.Emergency() && r.Number == "112" {
					emergency++
				}
			}
			if emergency != len(placed) {
				t.Errorf("%d emergency calls to 112 for %d strings: %+v", emergency, len(placed), recs)
			}
			// A letter, the special extension h, a tab (it cannot be
			// written into the dialplan) and a comma in front (no number to
			// the engine) match nothing at the entry: 404, with the engine
			// up and down, and no warning (#1972)
			before, _ := pbx.Asterisk.Output(ctx)
			for _, dialled := range []string{"a112", "h", "%09112", ",112", ",", ",,112"} {
				out, err := a1.Dial(ctx, dialled)
				must(t, err)
				wctx, cancel := context.WithTimeout(ctx, 3*time.Second)
				code, err := out.WaitFailed(wctx)
				cancel()
				if err != nil {
					t.Errorf("%s: %v", dialled, err)
					_ = out.Hangup(ctx)
				} else if code != 404 {
					t.Errorf("%s: %d, want 404", dialled, code)
				}
			}
			after, _ := pbx.Asterisk.Output(ctx)
			if strings.Contains(strings.TrimPrefix(after, before), "invalid extension") {
				t.Errorf("Asterisk logged a jump to an extension that does not exist:\n%s", strings.TrimPrefix(after, before))
			}
			pbx.AssertIdle(ctx)
		})
	}
}

// The engine and the failsafe read a long string with a separator in
// front alike, at 78, 79 and 80 bytes (Asterisk keeps 79): the failsafe
// reads every byte the engine reads, so ")" and 75 dashes before 112 are
// placed and ")" and 74 dashes before 1125 are not, with the engine up and
// down (#1957).
func TestTheEngineAndTheFailsafeReadALongStringWithASeparatorInFrontAlike(t *testing.T) {
	t.Parallel()
	pad := func(first, fill, number string, size int) string {
		return first + strings.Repeat(fill, size-len(first)-len(number)) + number
	}
	var dialled []string
	for _, size := range []int{78, 79, 80} {
		for _, fill := range []string{"-", ".", "/"} {
			dialled = append(dialled, pad(")", fill, "112", size), pad(")", fill, "1125", size),
				pad("/", fill, "112", size), pad("/", fill, "1125", size))
		}
	}
	// What the engine's reading gives for the strings Asterisk keeps whole
	want := map[string]bool{}
	for _, size := range []int{78, 79} {
		for _, fill := range []string{"-", ".", "/"} {
			want[pad(")", fill, "112", size)] = true
			want[pad(")", fill, "1125", size)] = false
			want[pad("/", fill, "112", size)] = true
			want[pad("/", fill, "1125", size)] = false
		}
	}
	var mu sync.Mutex
	placed := map[string]map[string]bool{}
	t.Run("modes", func(t *testing.T) {
		for _, mode := range []string{"engine", "failsafe"} {
			t.Run(mode, func(t *testing.T) {
				t.Parallel()
				pbx := calls.Start(t, emergencyFormsSetup(mode == "failsafe"))
				ctx := pbx.Context()
				// Both phones dial, half of the strings each: whether a
				// string is placed is what counts here; the audio of a
				// placed call is TestAnEmergencyNumberWithASeparatorInFrontIsPlaced's
				var gotMu sync.Mutex
				got := map[string]bool{}
				var wg sync.WaitGroup
				for i, phone := range []string{"a1", "b1"} {
					p := pbx.Phone(phone)
					wg.Add(1)
					go func() {
						defer wg.Done()
						for j := i; j < len(dialled); j += 2 {
							d := dialled[j]
							out, err := p.Dial(ctx, d)
							if err != nil {
								t.Errorf("%s dials %q: %v", phone, d, err)
								return
							}
							wctx, cancel := context.WithTimeout(ctx, 8*time.Second)
							placed := out.WaitAnswered(wctx) == nil
							cancel()
							gotMu.Lock()
							got[d] = placed
							gotMu.Unlock()
							if !placed {
								_ = out.Hangup(ctx)
								continue
							}
							if err := out.Hangup(ctx); err != nil {
								t.Errorf("%s hangs up %q: %v", phone, d, err)
							}
						}
					}()
				}
				wg.Wait()
				recs, err := pbx.Carrier.Records(pbx.Context())
				must(t, err)
				for _, r := range recs {
					if r.Emergency() && r.Number != "112" {
						t.Errorf("an emergency call went out as %q", r.Number)
					}
				}
				pbx.AssertIdle(ctx)
				mu.Lock()
				placed[mode] = got
				mu.Unlock()
			})
		}
	})
	if len(placed) != 2 {
		t.Fatal("a mode did not finish")
	}
	for _, d := range dialled {
		name := fmt.Sprintf("%d bytes, %q first, %q between, ends %s", len(d), d[:1], d[1:2], d[len(d)-4:])
		if placed["engine"][d] != placed["failsafe"][d] {
			t.Errorf("%s: the engine placed it %v, the failsafe %v", name, placed["engine"][d], placed["failsafe"][d])
		}
		if w, ok := want[d]; ok && placed["engine"][d] != w {
			t.Errorf("%s: placed %v, want %v", name, placed["engine"][d], w)
		}
	}
}
