package pbx

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"
)

// A line that signs in for a block of numbers is written only for an
// Asterisk that can (#211). The service reads the build before the first
// apply, so an older Asterisk never gets the option it would refuse, and
// applies again when another Asterisk connects.
func TestBlockRegistrationFollowsTheRunningAsterisk(t *testing.T) {
	h := newHarness(t)
	const level = " 24.0.0-b8bd3c992d89 @ neopbx-build on a x86_64 running Linux on 2026-11-05 13:20:25 UTC\n"
	var mu sync.Mutex
	version := "Asterisk 24.0.0 built by neopbx level 1" + level
	h.control.reply = func(command string) string {
		mu.Lock()
		defer mu.Unlock()
		switch command {
		case "core show version":
			return version
		case listTransports:
			return transportsUDPTCP
		}
		return ""
	}
	var told []bool
	h.src.fill = func(ctx context.Context, _ *Model) {
		mu.Lock()
		defer mu.Unlock()
		told = append(told, BulkRegistration(ctx))
	}
	got := func() []bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(told)
	}
	h.start()
	h.connect(time.Now())
	if g := got(); !slices.Equal(g, []bool{false}) {
		t.Fatalf("with an older Asterisk the lines were written with %v, want [false]", g)
	}
	// A look that fails does not make an older Asterisk one that can
	h.svc.mu.Lock()
	h.svc.st.build = AsteriskBuild{}
	h.svc.mu.Unlock()
	h.control.mu.Lock()
	h.control.mute = true
	h.control.mu.Unlock()
	if h.svc.learnBulkRegistration(context.Background()) {
		t.Error("an Asterisk that did not answer counts as one that can")
	}
	h.control.mu.Lock()
	h.control.mute = false
	h.control.mu.Unlock()
	mu.Lock()
	version = "Asterisk 24.0.0 built by neopbx level 2" + level
	mu.Unlock()
	h.link.setStarted(time.Now())
	h.link.Disconnect()
	h.link.Reconnect()
	h.eventually("the apply for the new Asterisk", func() bool { g := got(); return g[len(g)-1] })
}
