package main

import (
	"context"
	"testing"
	"time"
)

// Two of the farm's phones call each other through the stand-in: they hear each other, a hold and its end
// arrive, a transfer reaches the third, and a number nobody has is refused.
func TestTheStandInCarriesACall(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	sip, err := startStandinSIP("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer sip.close()
	a, err := newStandinPhone(ctx, sip.addr(), "200", "A", engineToneHz)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	b, err := newStandinPhone(ctx, sip.addr(), "201", "B", phoneBToneHz)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	c, err := newStandinPhone(ctx, sip.addr(), "203", "C", phoneCToneHz)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if !sip.registered("200") || sip.registered("204") {
		t.Fatal("the stand-in does not know who registered")
	}
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}

	out, err := a.Dial(ctx, "201")
	must("dial", err)
	in, err := b.WaitCall(ctx)
	must("ring", err)
	must("ring", in.Ring(ctx))
	must("ringing here", out.WaitRinging(ctx))
	must("answer", in.Answer(ctx))
	must("answered", out.WaitAnswered(ctx))
	must("B hears A", in.HearsOnly(ctx, engineToneHz))
	must("A hears B", out.HearsOnly(ctx, phoneBToneHz))
	must("hold", out.Hold(ctx))
	must("B is told", in.WaitRemoteHold(ctx, true))
	must("resume", out.Resume(ctx))
	must("B is told", in.WaitRemoteHold(ctx, false))
	must("B hears A again", in.HearsOnly(ctx, engineToneHz))

	must("transfer", out.Transfer(ctx, "203"))
	third, err := c.WaitCall(ctx)
	must("C rings", err)
	must("C answers", third.Answer(ctx))
	must("C hears B", third.HearsOnly(ctx, phoneBToneHz))
	must("C hangs up", third.Hangup(ctx))

	nobody, err := a.Dial(ctx, "299")
	if err == nil {
		if code, err := nobody.WaitFailed(ctx); err != nil || code != 404 {
			t.Fatalf("a number nobody has: %d, %v", code, err)
		}
	}
}
