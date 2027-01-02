package astconf

import (
	"slices"
	"strings"
	"testing"
)

// A line whose provider takes other numbers has an endpoint without send_pai
// for the calls that show them (#3188), one more for its second server, with the
// line's own contacts and login. A line without the switch, without
// P-Asserted-Identity or with a fixed user in From has none, and neither has one
// that names itself in From on every call.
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
		"line in From":       {func(tr *Trunk) { tr.LineInFrom = true }, nil},
	} {
		if got := line(tc.change); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

// A line whose provider takes only the line in From (easybell) leaves From and
// the identity headers to each call, on every endpoint it has. An emergency call
// of the failsafe then names the line, with its number beside it, and so does the
// call to the fallback number; other lines keep their own steps (#3220).
func TestALineInFromLeavesFromToEachCall(t *testing.T) {
	cfg := sampleConfig()
	cfg.Trunks = append(cfg.Trunks, Trunk{ID: "5", Mode: TrunkRegister, Host: "sip.carrier.example", Transport: TransportTCP, Username: "00493023125100",
		Password: "a-sip-password", Codecs: []string{"alaw"}, FromUser: "fernhill", SendPAI: true, LineInFrom: true, ForeignNumbers: true,
		SendsLocation: true, Second: &TrunkServer{Host: "sip2.carrier.example"}})
	cfg.Emergency.Route = append(cfg.Emergency.Route, EmergencyHop{TrunkID: "5", CallerID: "00493023125100"})
	cfg.InboundFallback = InboundFallback{Number: "03023125999", TrunkID: "5", Mark: "1234567890"}
	files, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, section := range strings.Split(string(files[FilePJSIPTrunks]), "\n[")[1:] {
		if strings.HasPrefix(section, "trk-5") && strings.Contains(section, "type = endpoint") {
			seen++
			if strings.Contains(section, "send_pai") || strings.Contains(section, "from_user") {
				t.Errorf("%s", section)
			}
		}
	}
	if seen != 4 {
		t.Errorf("%d endpoints, want the line's, its second server's and both with a location", seen)
	}
	plan := string(files[FileExtensions])
	for _, ep := range []string{"trk-5", "trk-5-2"} {
		_, steps, ok := strings.Cut(plan, "exten => "+ep+",1,")
		if !ok {
			t.Fatalf("no steps for %s", ep)
		}
		steps, _, _ = strings.Cut(steps, "exten =>")
		for _, want := range []string{"Set(CONNECTEDLINE(num,i)=fernhill)", "Set(CONNECTEDLINE(name,i)=${", "add,P-Asserted-Identity", "add,P-Preferred-Identity"} {
			if !strings.Contains(steps, want) {
				t.Errorf("%s has no %s:\n%s", ep, want, steps)
			}
		}
	}
	if _, mark, _ := strings.Cut(plan, "exten => mark,1,"); !strings.Contains(mark, `"${CHANNEL(endpoint)}" != "trk-5"`) || !strings.Contains(mark, "Set(CONNECTEDLINE(num,i)=fernhill)") {
		t.Errorf("the fallback call does not name the line:\n%.900s", mark)
	}
}
