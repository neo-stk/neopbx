package relay

import (
	"fmt"
	"testing"
	"time"
)

var start = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

func TestSourceCannotMultiplyItsShareWithServerIDs(t *testing.T) {
	a := newAdmission(DefaultLimits)
	admitted := 0
	now := start
	for range 100 {
		for id := range 20 {
			for range 10 {
				if a.admit("198.51.100.7", fmt.Sprintf("server-%d", id), true, now) {
					admitted++
				}
			}
		}
		now = now.Add(100 * time.Millisecond)
	}
	// Ten seconds at 60 a second plus a burst of 240.
	if limit := 240 + 10*60; admitted > limit {
		t.Fatalf("one source got %d wakes through 20 ids, limit %d", admitted, limit)
	}
	if !a.admit("198.51.100.8", "server-0", true, now) {
		t.Fatal("a server id that moved to a new address is still blocked by the old address")
	}
}

func TestCallsGoBeforeChatWhenShort(t *testing.T) {
	a := newAdmission(DefaultLimits)
	for i := range 400 {
		a.admit(fmt.Sprintf("198.18.%d.%d", i/200, i%200+1), fmt.Sprintf("flood-%d", i), true, start)
	}
	if a.global.tokens >= a.globalCap/2 {
		t.Fatalf("setup: global budget not short, %v left", a.global.tokens)
	}
	if a.admit("192.0.2.10", "honest", false, start) {
		t.Fatal("a chat wake took the budget left for calls")
	}
	if !a.admit("192.0.2.10", "honest", true, start) {
		t.Fatal("a call wake was refused while calls had budget left")
	}

	// A server's own chat wakes leave part of its bucket for its calls.
	b := newAdmission(DefaultLimits)
	for range 200 {
		b.admit("192.0.2.20", "chatty", false, start)
	}
	if !b.admit("192.0.2.20", "chatty", true, start) {
		t.Fatal("a server's chat wakes used up its own call budget")
	}
}

func TestShortBudgetIsSharedByNetwork(t *testing.T) {
	a := newAdmission(DefaultLimits)
	now := start
	// One party on many /64s of one /48 and one on many addresses of one /24.
	sources := []string{}
	for i := range 64 {
		sources = append(sources, fmt.Sprintf("2001:db8:1:%x::/64", i), fmt.Sprintf("203.0.113.%d", i+1))
	}
	honest, flood := 0, 0
	for step := range 200 {
		for i, s := range sources {
			for range 3 {
				if a.admit(s, fmt.Sprintf("flood-%d", i), true, now) {
					flood++
				}
			}
		}
		if step%5 == 0 && a.admit("192.0.2.10", "honest", true, now) {
			honest++
		}
		now = now.Add(50 * time.Millisecond)
	}
	if honest != 40 {
		t.Fatalf("honest server got %d of 40 call wakes through", honest)
	}
	// The flood may use what nobody else needs, never more than the budget.
	if limit := int(a.globalCap) + 300*10; flood > limit {
		t.Fatalf("two networks got %d wakes in 10 s, limit %d", flood, limit)
	}
}

func TestAdmissionMemoryStaysBounded(t *testing.T) {
	a := newAdmission(DefaultLimits)
	now := start
	for i := range 3 * mapCapacity {
		a.admit(fmt.Sprintf("10.%d.%d.%d", i>>16&255, i>>8&255, i&255), fmt.Sprintf("id-%d", i), true, now)
		if i%1000 == 0 {
			now = now.Add(time.Millisecond)
		}
	}
	if len(a.sources.entries) > mapCapacity || len(a.servers.entries) > mapCapacity || len(a.networks.by) > mapCapacity {
		t.Fatalf("maps grew to %d sources, %d servers, %d networks", len(a.sources.entries), len(a.servers.entries), len(a.networks.by))
	}
	now = now.Add(2 * time.Second)
	if !a.admit("192.0.2.10", "honest", true, now) {
		t.Fatal("a new sender was locked out after the maps filled")
	}
}

func TestFailedWakesCostMore(t *testing.T) {
	a := newAdmission(DefaultLimits)
	sent := 0
	for range 240 {
		if a.admit("192.0.2.30", "stale-tokens", true, start) {
			sent++
			a.charge("192.0.2.30", "stale-tokens", failedWakeCost, start)
		}
	}
	if sent > 120/(1+failedWakeCost)+1 {
		t.Fatalf("%d wakes to gone tokens got through, want at most %d", sent, 120/(1+failedWakeCost)+1)
	}
}

func TestRegistrationLimiterEvictsWhenFull(t *testing.T) {
	l := limiter{burst: 5, perSecond: 1.0 / 60, capacity: 4}
	for i := range 4 {
		for range 5 {
			l.allow(fmt.Sprintf("198.51.100.%d", i), start)
		}
	}
	if !l.allow("192.0.2.10", start) {
		t.Fatal("a new source was refused because the limiter was full")
	}
	if len(l.clients) > 4 {
		t.Fatalf("limiter grew to %d entries", len(l.clients))
	}
}
