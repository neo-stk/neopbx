package security

import (
	"errors"
	"math/rand/v2"
	"net/netip"
	"strings"
	"testing"
)

func TestParseAddressReadsAddressesNetworksAndRanges(t *testing.T) {
	for _, c := range []struct {
		in, text string
		n        int
	}{
		{"203.0.113.7", "203.0.113.7", 1},
		{" 203.0.113.9/24 ", "203.0.113.0/24", 1},
		{"::ffff:203.0.113.7", "203.0.113.7", 1},
		{"2001:db8::1", "2001:db8::1", 1},
		{"2001:db8:1:2:3::/64", "2001:db8:1:2::/64", 1},
		{"203.0.113.0-203.0.113.255", "203.0.113.0/24", 1},
		{"203.0.113.10-203.0.113.20", "203.0.113.10-203.0.113.20", 4},
		{"2001:db8::-2001:db8::ff", "2001:db8::/120", 1},
	} {
		n, err := ParseAddress(c.in)
		if err != nil {
			t.Fatalf("%q: %v", c.in, err)
		}
		if n.Text != c.text || len(n.Prefixes) != c.n {
			t.Errorf("%q: %q with %d networks %v, want %q with %d", c.in, n.Text, len(n.Prefixes), n.Prefixes, c.text, c.n)
		}
	}
	for in, want := range map[string]error{
		"":                          ErrAddress,
		"pbx.example.com":           ErrAddress,
		"203.0.113.20-203.0.113.10": ErrAddress,
		"203.0.113.1-2001:db8::1":   ErrAddress,
		"fe80::1%eth0":              ErrAddress,
		"10.0.0.0/7":                ErrTooWide,
		"2001::/15":                 ErrTooWide,
		"127.0.0.1":                 ErrProtected,
		"127.0.0.0/8":               ErrProtected,
		"::1":                       ErrProtected,
		"0.0.0.0/8":                 ErrProtected,
	} {
		if _, err := ParseAddress(in); !errors.Is(err, want) {
			t.Errorf("%q: %v, want %v", in, err, want)
		}
	}
}

func TestRangePrefixesCoverARangeExactly(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 200 {
		a := netip.AddrFrom4([4]byte{198, 51, byte(r.IntN(4)), byte(r.IntN(256))})
		b := netip.AddrFrom4([4]byte{198, 51, byte(r.IntN(4)), byte(r.IntN(256))})
		if b.Less(a) {
			a, b = b, a
		}
		ps := RangePrefixes(a, b)
		// Every address of 198.51.0.0/22 is in the range exactly when one
		// of the networks holds it.
		for x := netip.MustParseAddr("198.51.0.0"); x.Less(netip.MustParseAddr("198.51.4.0")); x = x.Next() {
			in := !x.Less(a) && !b.Less(x)
			held := 0
			for _, p := range ps {
				if p.Contains(x) {
					held++
				}
			}
			if (held == 1) != in || held > 1 {
				t.Fatalf("%s-%s as %v: %s held %d times, in range %v", a, b, ps, x, held, in)
			}
		}
	}
}

func TestAnAllowEntryWinsOverEveryBlock(t *testing.T) {
	m := NewMatcher([]Rule{
		{Action: ActionBlock, Prefix: netip.MustParsePrefix("203.0.113.0/24"), EntryID: "1"},
		{Action: ActionBlock, Prefix: netip.MustParsePrefix("203.0.113.7/32"), FeedID: "9"},
		{Action: ActionAllow, Prefix: netip.MustParsePrefix("203.0.113.7/32"), EntryID: "2"},
		{Action: ActionBlock, Prefix: netip.MustParsePrefix("2001:db8:bad::/48"), EntryID: "3"},
		{Action: ActionAllow, Prefix: netip.MustParsePrefix("2001:db8:bad:1::/64"), EntryID: "4"},
	})
	for addr, want := range map[string]Verdict{
		"203.0.113.7":        {Action: ActionAllow, EntryID: "2"},
		"203.0.113.8":        {Action: ActionBlock, EntryID: "1"},
		"198.51.100.1":       {},
		"2001:db8:bad::5":    {Action: ActionBlock, EntryID: "3"},
		"2001:db8:bad:1::99": {Action: ActionAllow, EntryID: "4"},
		"2001:db8:900d::1":   {},
	} {
		if got := m.Check(netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s: %+v, want %+v", addr, got, want)
		}
	}
	if !m.AllowsAll(netip.MustParsePrefix("2001:db8:bad:1::/80")) || m.AllowsAll(netip.MustParsePrefix("2001:db8:bad::/64")) {
		t.Error("AllowsAll got the networks wrong")
	}
}

func TestHostKeyIsTheAddressOrItsSlash64(t *testing.T) {
	if k := HostKey(netip.MustParseAddr("2001:db8:1:2:aaaa::1")); k.String() != "2001:db8:1:2::/64" {
		t.Errorf("IPv6: %s", k)
	}
	if k := HostKey(netip.MustParseAddr("::ffff:198.51.100.4")); k.String() != "198.51.100.4/32" {
		t.Errorf("IPv4: %s", k)
	}
}

func TestCountryCodesArePrefixFree(t *testing.T) {
	for a := range CountryCodes {
		for b := range CountryCodes {
			if a != b && strings.HasPrefix(b, a) {
				t.Errorf("%s is the start of %s", a, b)
			}
		}
	}
	for number, want := range map[string]string{"+493023125000": "49", "+10000000000": "1", "+3510000": "351", "+8000000": ""} {
		if got := CountryCodeOf(number); got != want {
			t.Errorf("%s: %q, want %q", number, got, want)
		}
	}
}
