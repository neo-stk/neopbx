package engine

import (
	"context"
	"testing"
)

// An extension dialled with separators, as a pasted " 202" carries one,
// is that extension, also with a rule that takes every number; and a rule
// for 0 takes a number with a space in front (#1971).
func TestAnExtensionDialledWithSeparatorsIsThatExtension(t *testing.T) {
	h := newRoutingHarness(t)
	ctx := context.Background()
	for _, dialled := range []string{" 202", "(202", "-202", ".202", " 202", "–202", "20 2", "(202)"} {
		d, err := Decide(ctx, h.dir, h.r, h.alice, Device{}, dialled, false)
		if err != nil {
			t.Fatal(err)
		}
		if d.Kind != DecideInternal || d.Destination.Extension.ID != "bob" {
			t.Errorf("%q: %s %q, want extension 202", dialled, d.Kind, d.Number)
		}
	}
	h.r.Outbound = []OutboundRule{{ID: "r0", Prefix: "0", StripDigits: 0, TrunkIDs: []string{"1"}}}
	for _, dialled := range []string{"03023125100", " 03023125100", "(030) 23125100"} {
		d, err := Decide(ctx, h.dir, h.r, h.alice, Device{}, dialled, false)
		if err != nil {
			t.Fatal(err)
		}
		if d.Kind != DecideOutbound || d.Number != "+493023125100" || d.RuleID != "r0" {
			t.Errorf("%q: %s %q by %q, want +493023125100 by r0", dialled, d.Kind, d.Number, d.RuleID)
		}
	}
}
