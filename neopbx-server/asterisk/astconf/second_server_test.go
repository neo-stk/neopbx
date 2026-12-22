package astconf

import (
	"context"
	"fmt"
	"net/netip"
	"reflect"
	"strings"
	"testing"
)

// A line's second server takes the line's calls in from the start, and
// the line signs in there with its own login only while SecondRegisters
// (#213).
func TestALinesSecondServerTakesItsCallsAndRegistersOnlyWhenAsked(t *testing.T) {
	second := &TrunkServer{Host: "sip2.example.net", Port: 5070, OutboundProxy: "proxy2.example.net", OutboundProxyPort: 5080}
	for _, registers := range []bool{false, true} {
		files := renderSample(t, func(c *Config) {
			c.Trunks[1].Second = second
			c.Trunks[1].SecondRegisters = registers
		})
		tr := files[FilePJSIPTrunks]
		var first map[string][]string
		for _, s := range sectionsNamed(t, tr, TrunkEndpoint("t1")) {
			switch s["type"][0] {
			case "identify":
				if !reflect.DeepEqual(s["match"], []string{"203.0.113.20"}) {
					t.Errorf("registers %v: identify match %v, want the first host", registers, s["match"])
				}
			case "registration":
				first = s
			}
		}
		if first == nil {
			t.Fatal("the line's own registration is gone")
		}
		for i, host := range []string{"proxy2.example.net", "sip2.example.net"} {
			from := sectionsNamed(t, tr, fmt.Sprintf("%s-match%d", TrunkEndpoint("t1"), i+2))
			if len(from) != 1 || !reflect.DeepEqual(from[0]["match"], []string{host}) || !reflect.DeepEqual(from[0]["endpoint"], []string{TrunkEndpoint("t1")}) {
				t.Errorf("registers %v: calls from %s are not the line's: %v", registers, host, from)
			}
		}
		byType := map[string]map[string][]string{}
		for _, sec := range sectionsNamed(t, tr, SecondEndpoint("t1")) {
			byType[sec["type"][0]] = sec
		}
		// Calls out to the second server: the line's endpoint with the
		// second's address and proxy and the line's login
		ep, aor := byType["endpoint"], byType["aor"]
		if ep == nil || aor == nil {
			t.Fatalf("registers %v: no endpoint or AOR of the second server: %v", registers, byType)
		}
		for k, v := range map[string]string{"aors": SecondEndpoint("t1"), "outbound_auth": first["outbound_auth"][0],
			"outbound_proxy": `sip:proxy2.example.net:5080\;lr`, "from_user": "23125100", "send_pai": "yes"} {
			if !reflect.DeepEqual(ep[k], []string{v}) {
				t.Errorf("second endpoint %s = %v, want %s", k, ep[k], v)
			}
		}
		if !reflect.DeepEqual(aor["contact"], []string{"sip:sip2.example.net:5070"}) {
			t.Errorf("second AOR contact %v", aor["contact"])
		}
		r := byType["registration"]
		if !registers {
			if r != nil {
				t.Error("the line registers at its second server without being asked")
			}
			continue
		}
		if r == nil {
			t.Fatal("no registration at the second server")
		}
		want := map[string]string{
			"type": "registration", "endpoint": TrunkEndpoint("t1"), "outbound_auth": first["outbound_auth"][0],
			"client_uri": first["client_uri"][0], "transport": first["transport"][0], "line": "yes",
			"server_uri":     "sip:sip2.example.net:5070",
			"outbound_proxy": `sip:proxy2.example.net:5080\;lr`,
		}
		for k, v := range want {
			if !reflect.DeepEqual(r[k], []string{v}) {
				t.Errorf("second registration %s = %v, want %s", k, r[k], v)
			}
		}
	}
}

func TestASecondServerIsCheckedLikeTheFirst(t *testing.T) {
	for _, c := range []struct {
		name  string
		set   func(*Trunk)
		field string
	}{
		{"no host", func(t *Trunk) { t.Second = &TrunkServer{} }, "second.host"},
		{"loopback", func(t *Trunk) { t.Second = &TrunkServer{Host: "127.0.0.1"} }, "second.host"},
		{"port", func(t *Trunk) { t.Second = &TrunkServer{Host: "sip2.example.net", Port: 70000} }, "second.port"},
		{"proxy port alone", func(t *Trunk) { t.Second = &TrunkServer{Host: "sip2.example.net", OutboundProxyPort: 5060} }, "second.outbound_proxy_port"},
		{"registers without one", func(t *Trunk) { t.SecondRegisters = true }, "second"},
		{"peer", func(t *Trunk) { t.Mode, t.Second = TrunkPeer, &TrunkServer{Host: "sip2.example.net"} }, "second.host"},
	} {
		cfg := sampleConfig()
		c.set(&cfg.Trunks[1])
		err := Validate(cfg)
		if err == nil || !strings.Contains(err.Error(), "trunks[1]."+c.field+":") {
			t.Errorf("%s: Validate = %v, want trunks[1].%s refused", c.name, err, c.field)
		}
	}
	cfg := sampleConfig()
	cfg.Trunks[1].Second = &TrunkServer{Host: "sip2.example.net", OutboundProxy: "proxy2.example.net", OutboundProxyPort: 5080}
	cfg.Trunks[1].SecondRegisters = true
	if err := Validate(cfg); err != nil {
		t.Errorf("a good second server: %v", err)
	}
	// A name that leads to the server itself is refused as the first's is
	lookup := func(_ context.Context, name string) ([]netip.Addr, error) {
		if name == "sip2.example.net" {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("192.0.2.40")}, nil
	}
	if err := CheckTrunkNames(context.Background(), cfg, lookup); err == nil || !strings.Contains(err.Error(), "trunks[1].second.host") {
		t.Errorf("CheckTrunkNames = %v, want the second host refused", err)
	}
}

// An emergency hop at a line's second server dials trk-<id>-2, in a
// device's route as in the server's, and a line that sends the caller ID
// in P-Preferred-Identity sends it from its second server too. A hop at
// the second server of a line without one, or the same hop twice, is
// refused (#213).
func TestAnEmergencyHopAtTheSecondServer(t *testing.T) {
	cfg := sampleConfig()
	cfg.System.IPv6Address = ""
	cfg.Modules = append(cfg.Modules, "res_pjsip_header_funcs")
	for i := range cfg.Trunks {
		switch cfg.Trunks[i].ID {
		case "t1":
			cfg.Trunks[i].Second = &TrunkServer{Host: "sip2.example.net"}
			cfg.Trunks[i].SendPAI, cfg.Trunks[i].SendPPI = false, true
		case "t2":
			// A P-Preferred-Identity line without a second server keeps
			// its own step, and gets none for a server it has not
			cfg.Trunks[i].SendPAI, cfg.Trunks[i].SendPPI = false, true
		}
	}
	cfg.Emergency.Route = []EmergencyHop{{TrunkID: "t1", CallerID: "+493023125100", Chosen: true},
		{TrunkID: "t1", CallerID: "+493023125100", Chosen: true, Second: true}, {TrunkID: "t2"}}
	cfg.Devices[0].EmergencyRoute = []EmergencyHop{{TrunkID: "t1", CallerID: "+493023125101"}, {TrunkID: "t1", CallerID: "+493023125101", Second: true}}
	if err := Validate(cfg); err != nil {
		t.Fatal(err)
	}
	files, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ext := string(files[FileExtensions])
	for _, want := range []string{
		"Set(" + EmergencyTrunkVar + "1=trk-t1)", "Set(" + EmergencyTrunkVar + "2=trk-t1-2)", "Set(" + EmergencyTrunkVar + "3=trk-t2)",
		"exten => trk-t1-2,1,GotoIf(", "exten => trk-t1,1,GotoIf(", "exten => trk-t2,1,GotoIf(",
	} {
		if !strings.Contains(ext, want) {
			t.Errorf("the failsafe has no %q", want)
		}
	}
	if strings.Contains(ext, "exten => trk-t2-2,") {
		t.Error("a line without a second server got a P-Preferred-Identity step for one")
	}
	if !strings.Contains(string(files[FilePJSIPDevices]), "set_var = "+EmergencyTrunkVar+"2=trk-t1-2") &&
		!strings.Contains(string(files[FilePJSIP]), "set_var = "+EmergencyTrunkVar+"2=trk-t1-2") {
		t.Error("the device's own route does not name the second server")
	}

	twice := cfg
	twice.Emergency.Route = append(append([]EmergencyHop(nil), cfg.Emergency.Route...), EmergencyHop{TrunkID: "t1", Second: true})
	if err := Validate(twice); err == nil || !strings.Contains(err.Error(), "listed twice") {
		t.Errorf("the second server twice: %v", err)
	}
	none := cfg
	none.Emergency.Route = []EmergencyHop{{TrunkID: "t2"}, {TrunkID: "t2", Second: true}}
	if err := Validate(none); err == nil || !strings.Contains(err.Error(), "has no second server") {
		t.Errorf("a line without a second server: %v", err)
	}
}
