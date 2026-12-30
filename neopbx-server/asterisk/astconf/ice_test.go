package astconf

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// The closed addresses are left out of a call's sound, but never one that a
// setting names: by hand it always stays.
func TestClosedAddressesAreNotOfferedUnlessASettingNamesThem(t *testing.T) {
	c := Defaults()
	s := &c.System
	for _, a := range []string{"172.17.0.1", "172.18.0.1", "172.19.0.1", "172.20.0.1", "fd00::1"} {
		s.ClosedAddresses = append(s.ClosedAddresses, netip.MustParseAddr(a))
	}
	s.ICEHostCandidates = []ICEHostCandidate{{Local: "172.18.0.1", Public: "172.19.0.1"}}
	s.MediaAddress = "172.20.0.1"
	text, err := renderRTP(c).bytes()
	if err != nil {
		t.Fatal(err)
	}
	var denied []string
	for line := range strings.Lines(string(text)) {
		if v, ok := strings.CutPrefix(strings.ReplaceAll(strings.TrimSpace(line), " ", ""), "ice_deny="); ok {
			denied = append(denied, v)
		}
	}
	if !slices.Equal(denied, []string{"172.17.0.1/32", "fd00::1/128"}) {
		t.Errorf("denied %v", denied)
	}
}
