package astconf

import (
	"slices"
	"strings"
	"testing"
)

// A line whose provider takes other numbers has an endpoint without send_pai
// for the calls that show them (#3188), one more for its second server, with the
// line's own contacts and login. A line without the switch, without
// P-Asserted-Identity or with a fixed user in From has none, unless its provider
// reads the number from the display name: Asterisk drops that with from_user.
func TestForeignEndpoints(t *testing.T) {
	line := func(change func(*Trunk)) []string {
		cfg := sampleConfig()
		tr := Trunk{ID: "5", Mode: TrunkRegister, Host: "sip.carrier.example", Transport: TransportUDP, Username: "fernhill",
			Password: "a-sip-password", Codecs: []string{"alaw"}, SendPAI: true, ForeignNumbers: true}
		change(&tr)
		cfg.Trunks = append(cfg.Trunks, tr)
		files, err := Render(cfg)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range RenderedEndpoints(files) {
			if strings.HasPrefix(e, ForeignPrefix) {
				out = append(out, e)
			}
		}
		for name, body := range files {
			for _, section := range strings.Split(string(body), "\n[")[1:] {
				if !strings.HasPrefix(section, ForeignPrefix) {
					continue
				}
				if strings.Contains(section, "send_pai") || strings.Contains(section, "from_user") || !strings.Contains(section, "aors = trk-5") || !strings.Contains(section, "outbound_auth = trk-5\n") {
					t.Errorf("%s: %s", name, section)
				}
			}
		}
		slices.Sort(out)
		return out
	}
	for name, tc := range map[string]struct {
		change func(*Trunk)
		want   []string
	}{
		"on":                 {func(*Trunk) {}, []string{"fwd-5"}},
		"second server":      {func(tr *Trunk) { tr.Second = &TrunkServer{Host: "sip2.carrier.example"} }, []string{"fwd-5", "fwd-5-2"}},
		"off":                {func(tr *Trunk) { tr.ForeignNumbers = false }, nil},
		"no identity":        {func(tr *Trunk) { tr.SendPAI = false }, nil},
		"fixed user in From": {func(tr *Trunk) { tr.FromUser = "fernhill" }, nil},
		"display name":       {func(tr *Trunk) { tr.FromUser, tr.ForeignDisplay = "fernhill", true }, []string{"fwd-5"}},
	} {
		if got := line(tc.change); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}
