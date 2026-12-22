package provisioning

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// The manager of a Yealink multi-cell system gets one file: a server template
// for each transport, and per handset its IPUI, its account and its
// template. A slot nobody has keeps no login, and a handset without an IPUI
// is named (#1279).
func TestAMultiCellManagerBindsItsHandsetsByIPUI(t *testing.T) {
	e := newTestEnv(t)
	for _, d := range []Device{
		{ID: "40", DepartmentID: 1, Username: "dev-40", Password: "sip-pass-40", Name: "Carla Weber", Extension: "240", Enabled: true, Transport: TransportTLS, SRTP: SRTPRequired},
		{ID: "41", DepartmentID: 1, Username: "dev-41", Password: "sip-pass-41", Name: "Dana Roth", Extension: "241", Enabled: true, Transport: TransportUDP, SRTP: SRTPOff},
		{ID: "42", DepartmentID: 1, Username: "dev-42", Password: "sip-pass-42", Name: "Emil Kern", Extension: "242", Enabled: true, Transport: TransportTLS, SRTP: SRTPRequired},
	} {
		e.store.AddDevice(d)
	}
	ph := e.phone("001565aabb80", "yealink-w80dm", "40")
	ph.IPUI = "02A1B2C3D4"
	ph.Handsets = []Handset{{Slot: 7, DeviceID: "42"}, {Slot: 3, DeviceID: "41", IPUI: "02A1B2C3D5"}}
	if err := e.svc.CheckPhone(ph); err != nil {
		t.Fatal(err)
	}
	if err := e.store.UpdatePhone(context.Background(), ph); err != nil {
		t.Fatal(err)
	}
	files, err := e.svc.Preview(context.Background(), e.set, e.reload(ph.ID))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Name != "001565aabb80.cfg" {
		t.Fatalf("files %+v", files)
	}
	body := "\n" + files[0].Content + "\n"
	for _, want := range []string{
		"template.1.sip_server.1.address = pbx.example.com", "template.1.sip_server.1.transport_type = 2", "template.1.sip_server.1.port = 5061",
		"template.2.sip_server.1.transport_type = 0", "template.2.sip_server.1.port = 5060",
		"handset.1.ipui = 02A1B2C3D4", "handset.1.reg.enable = 1", "account.1.user_name = dev-40", "account.1.sip_server.template = 1", "account.1.srtp_encryption = 2",
		"handset.3.ipui = 02A1B2C3D5", "account.3.user_name = dev-41", "account.3.sip_server.template = 2", "account.3.srtp_encryption = 0",
		"account.7.user_name = dev-42", "account.7.sip_server.template = 1",
		"account.2.enable = 0", "account.100.enable = 0",
	} {
		if !strings.Contains(body, "\n"+want+"\n") {
			t.Errorf("the file lacks %q", want)
		}
	}
	for _, not := range []string{"template.3.", "handset.7.", "handset.2.", "account.101.", "account.1.sip_server.1.", "linekey."} {
		if strings.Contains(body, "\n"+not) {
			t.Errorf("the file holds %q", not)
		}
	}
	if w := strings.Join(files[0].Warnings, "\n"); !strings.Contains(w, "handset 7 has no IPUI") || strings.Contains(w, "handset 3 has no IPUI") {
		t.Errorf("warnings %q", w)
	}

	// The names Yealink's documents show for the manager
	m := e.svc.Catalog.Model("yealink-w80dm")
	if !m.NamesItself("W80B") || !m.NamesItself("w80dm") || m.NamesItself("W90DM") {
		t.Error("the W80DM does not know its names")
	}

	for name, tc := range map[string]struct {
		change func(*Phone)
		field  string
	}{
		"twice":             {func(p *Phone) { p.Handsets[0].IPUI = "02A1B2C3D4" }, "handsets.ipui_taken"},
		"too short":         {func(p *Phone) { p.IPUI = "02A1" }, "handsets.ipui"},
		"a line break":      {func(p *Phone) { p.IPUI = "02A1B2C3\nX" }, "handsets.ipui"},
		"on another base":   {func(p *Phone) { p.Model = "yealink-w70b" }, "handsets.ipui"},
		"past its handsets": {func(p *Phone) { p.Handsets[0].Slot = 101 }, "handsets"},
	} {
		bad := e.reload(ph.ID)
		tc.change(&bad)
		var fe *FieldError
		if err := e.svc.CheckPhone(bad); !errors.As(err, &fe) || fe.Field != tc.field {
			t.Errorf("%s: %v, want field %s", name, err, tc.field)
		}
	}
}
