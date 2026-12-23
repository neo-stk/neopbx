package security

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
)

// TestASourceOverTheRequestLimitIsOneEventAndShowsWhileItGoesOn: the
// reports of one flood make one event with a growing count and one bus
// event, Admin Home gets the source after a minute and loses it when the
// flood ends, and nobody is blocked.
func TestASourceOverTheRequestLimitIsOneEventAndShowsWhileItGoesOn(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	bus := events.NewBus()
	sub := bus.Subscribe(EventRequestsLimited)
	s := New(Options{DB: db, Bus: bus, Now: func() time.Time { return now }})
	report := func(address, user, limit string) {
		s.HandleRequestLimit(ctx, LimitReport{Address: address, User: user, Limit: limit, Dropped: 100})
	}
	for range 25 { // two minutes, one report every 5 s
		report("203.0.113.9", "dev-a1", LimitPhone)
		if since := now.Sub(time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)); since < limitedShown && len(s.LimitedNow()) != 0 {
			t.Fatalf("shown after %s", since)
		}
		now = now.Add(5 * time.Second)
	}
	got := s.LimitedNow()
	if len(got) != 1 || got[0].Address != "203.0.113.9" || got[0].User != "dev-a1" || got[0].Dropped != 2500 {
		t.Fatalf("LimitedNow = %+v", got)
	}
	// Reports nobody can read count nothing
	report("not an address", "x", LimitPhone)
	report("203.0.113.9", "x", "other")
	list, total, err := ListEvents(ctx, db, EventFilter{Kind: EventKindLimited}, 10, 0)
	if err != nil || total != 1 {
		t.Fatalf("events: %+v, %v", list, err)
	}
	if e := list[0]; e.Address != "203.0.113.9" || e.Username != "dev-a1" || e.Detail != LimitPhone || e.Attempts < 1000 || e.EntryID != nil {
		t.Errorf("event: %+v", e)
	}
	if s.Check("203.0.113.9").Blocked() {
		t.Error("the limit blocked the address")
	}
	if n := len(sub.Ch); n != 1 {
		t.Errorf("%d bus events, want 1", n)
	}
	now = now.Add(limitedQuiet + time.Second)
	if got := s.LimitedNow(); len(got) != 0 {
		t.Errorf("shown after the flood ended: %+v", got)
	}

	// A flood from many addresses does not fill the log
	for i := range 300 {
		report(netip.AddrFrom4([4]byte{198, 51, byte(i / 200), byte(i % 200)}).String(), "", LimitAddress)
	}
	if _, total, err = ListEvents(ctx, db, EventFilter{Kind: EventKindLimited}, 1, 0); err != nil || total > maxLimitedEvents {
		t.Errorf("%d events, %v; want at most %d", total, err, maxLimitedEvents)
	}
}

// TestTheRequestLimitLeavesTheLinesOut: providers are never counted, also
// those named by a host name; the server itself, a remote site's gateway
// and allowed addresses count per phone only.
func TestTheRequestLimitLeavesTheLinesOut(t *testing.T) {
	s := New(Options{})
	s.matcher.Store(NewMatcher([]Rule{
		{Action: ActionAllow, Prefix: netip.MustParsePrefix("192.0.2.0/24"), EntryID: "1"},
		{Action: ActionBlock, Prefix: netip.MustParsePrefix("198.51.100.0/24"), EntryID: "2"},
	}))
	trunks := []astconf.Trunk{{ID: "1", Mode: astconf.TrunkAddress, Host: "203.0.113.5", Match: []string{"203.0.113.16/28"}},
		{ID: "2", Mode: astconf.TrunkAddress, Host: "sip.example.net"}}
	b := &SIPBlocker{S: s, Resolve: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("203.0.113.77")}, nil
	}}
	s.SetSIPBlocker(b)
	b.protected(context.Background(), &sipModel{trunkHosts: []string{"sip.example.net"}}, nil)

	l := s.requestLimit(trunks, []netip.Addr{netip.MustParseAddr("10.0.0.2")})
	if want := []string{"203.0.113.5/32", "203.0.113.16/28", "203.0.113.77/32"}; !slices.Equal(l.Exempt, want) {
		t.Errorf("exempt %v, want %v", l.Exempt, want)
	}
	if want := []string{"127.0.0.0/8", "::1/128", "10.0.0.2/32", "192.0.2.0/24"}; !slices.Equal(l.Shared, want) {
		t.Errorf("shared %v, want %v", l.Shared, want)
	}
	if d := DefaultSettings(); l.AddressPerSecond != d.SIPAddressRequests || l.PhonePerSecond != d.SIPPhoneRequests {
		t.Errorf("limits %d and %d", l.AddressPerSecond, l.PhonePerSecond)
	}
	for _, c := range []struct {
		phone, address int
		low, ok        bool
	}{
		{0, 0, false, true}, {10, 20, false, true}, {astconf.MaxRequestsPerSecond, 20, false, true},
		{1, 20, true, false}, {9, 20, true, false}, {10, 1, true, false}, {10, 19, true, false},
		{-1, 20, false, false}, {astconf.MaxRequestsPerSecond + 1, 20, false, false},
	} {
		set := DefaultSettings()
		set.SIPPhoneRequests, set.SIPAddressRequests = c.phone, c.address
		if err := set.Check(); (err == nil) != c.ok || errors.Is(err, ErrRequestLimitLow) != c.low {
			t.Errorf("%d a phone and %d an address: %v", c.phone, c.address, err)
		}
	}
}
