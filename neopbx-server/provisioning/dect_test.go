package provisioning

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// dectEnv is a DP752 base on device 17 (department 1) with handsets 2 and
// 4 on devices 20 and 21; device 22 is turned off, device 23 is of
// department 2.
func dectEnv(t *testing.T) (*testEnv, Phone) {
	t.Helper()
	e := newTestEnv(t)
	for _, d := range []Device{
		{ID: "20", DepartmentID: 1, Username: "dev-20", Password: "sip-pass-20", Name: "Carla Weber", Extension: "220", Enabled: true},
		{ID: "21", DepartmentID: 1, Username: "dev-21", Password: "sip-pass-21", Name: "Dana Roth", Extension: "221", Enabled: true},
		{ID: "22", DepartmentID: 1, Username: "dev-22", Password: "sip-pass-22", Name: "Off", Extension: "222", Enabled: false},
		{ID: "23", DepartmentID: 2, Username: "dev-23", Password: "sip-pass-23", Name: "Support", Extension: "223", Enabled: true},
	} {
		e.store.AddDevice(d)
	}
	ph := e.phone("00005e005302", "grandstream-dp752", "17")
	ph.Handsets = []Handset{{Slot: 4, DeviceID: "21"}, {Slot: 2, DeviceID: "20"}}
	if err := e.store.UpdatePhone(context.Background(), ph); err != nil {
		t.Fatal(err)
	}
	return e, e.reload(ph.ID)
}

// TestEveryHandsetGetsItsOwnLine: the base's device is handset 1, every
// further handset a line of its own device in slot order, and a handset
// whose device is off or moved to another department gets none.
func TestEveryHandsetGetsItsOwnLine(t *testing.T) {
	e, ph := dectEnv(t)
	p, err := e.svc.Profile(context.Background(), e.set, ph)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, l := range p.Lines {
		got = append(got, l.User+"@"+string(rune('0'+l.Handset)))
	}
	if strings.Join(got, " ") != "dev-17@1 dev-20@2 dev-21@4" {
		t.Fatalf("lines: %v", got)
	}
	ph.Handsets = append(ph.Handsets, Handset{Slot: 3, DeviceID: "22"}, Handset{Slot: 5, DeviceID: "23"})
	p, err = e.svc.Profile(context.Background(), e.set, ph)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range p.Lines {
		if l.User == "dev-22" || l.User == "dev-23" {
			t.Errorf("handset %d got the line of %s", l.Handset, l.User)
		}
	}
}

// TestADP752GivesEachHandsetItsAccount: handset h's first line is the
// account of its line, its other lines and a handset without a line get
// none (DP75x 1.0.21.33, Handset Line Settings).
func TestADP752GivesEachHandsetItsAccount(t *testing.T) {
	e, ph := dectEnv(t)
	m := e.svc.Catalog.Model(ph.Model)
	files, err := e.svc.Preview(context.Background(), e.set, ph)
	if err != nil || len(files) != 1 {
		t.Fatalf("%v %v", files, err)
	}
	body := files[0].Content
	_, params := grandstreamParameters(t, []byte(body))
	want := map[string]string{
		"P4300": "1", "P4301": "0", "P4309": "0", "P4310": "2", "P4319": "0", "P4320": "0", "P4329": "0", "P4250": "3", "P4251": "0",
		"P21320": "0", "P21327": "0", "P21328": "0", "P21337": "0",
		"P27020": "201", "P27021": "220", "P27023": "221",
		"P4060": "dev-17", "P4061": "dev-20", "P4062": "dev-21",
	}
	for k, v := range want {
		if got := one(t, params, k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if len(params["P27022"]) != 0 || len(params["P27024"]) != 0 {
		t.Error("a handset without a line got a name")
	}
	if m.DECTHandsets != 5 {
		t.Fatalf("the DP752 pairs %d handsets", m.DECTHandsets)
	}
}

// A handset's part of the base's file says what the handset's own device
// does in Asterisk, not what the base's does (#2574, #2602). A base with
// one SIP setting for all offers every handset's codecs and names the
// handset it cannot serve.
func TestAHandsetGetsItsOwnTransportSRTPAndCodecs(t *testing.T) {
	render := func(t *testing.T, model string) (string, string) {
		t.Helper()
		e := newTestEnv(t)
		for _, d := range []Device{
			{ID: "40", DepartmentID: 1, Username: "dev-40", Password: "sip-pass-40", Extension: "240", Enabled: true,
				Transport: TransportTLS, SRTP: SRTPRequired, Codecs: []string{CodecPCMA}},
			{ID: "41", DepartmentID: 1, Username: "dev-41", Password: "sip-pass-41", Extension: "241", Enabled: true,
				Transport: TransportUDP, SRTP: SRTPOff, Codecs: []string{CodecG722}},
			{ID: "42", DepartmentID: 1, Username: "dev-42", Password: "sip-pass-42", Extension: "242", Enabled: true,
				Transport: TransportTLS, SRTP: SRTPRequired, Codecs: []string{CodecPCMA}},
		} {
			e.store.AddDevice(d)
		}
		ph := e.phone("00005e005340", model, "40")
		ph.Handsets = []Handset{{Slot: 2, DeviceID: "41"}, {Slot: 3, DeviceID: "42"}}
		if err := e.store.UpdatePhone(context.Background(), ph); err != nil {
			t.Fatal(err)
		}
		files, err := e.svc.Preview(context.Background(), e.set, e.reload(ph.ID))
		if err != nil {
			t.Fatal(err)
		}
		var body, warnings string
		for _, f := range files {
			body += f.Content
			warnings += strings.Join(f.Warnings, "\n")
		}
		return body, warnings
	}
	for model, want := range map[string][]string{
		"yealink-w70b": {
			"account.1.sip_server.1.transport_type = 2", "account.1.sip_server.1.port = 5061", "account.1.srtp_encryption = 2",
			"account.1.codec.pcma.enable = 1", "account.1.codec.g722.enable = 0",
			"account.2.sip_server.1.transport_type = 0", "account.2.sip_server.1.port = 5060", "account.2.srtp_encryption = 0",
			"account.2.codec.pcma.enable = 0", "account.2.codec.g722.enable = 1",
			"account.3.sip_server.1.transport_type = 2", "account.3.codec.pcma.enable = 1", "account.3.codec.g722.enable = 0",
		},
		"snom-m900": {
			`<srv_sip_transport idx="1">tls<`, `<user_srtp idx="1">on<`, `<codec_priority_list idx="1">pcma<`,
			`<srv_sip_transport idx="2">udp<`, `<user_srtp idx="2">off<`, `<srv_srtp_auth idx="2">off<`, `<codec_priority_list idx="2">g722<`,
			`<user_outbound idx="2">pbx.example.com:5060<`,
			`<subscr_sip_ua_data_server_id idx="1">1<`, `<subscr_sip_ua_data_server_id idx="2">2<`, `<subscr_sip_ua_data_server_id idx="3">1<`,
		},
		"grandstream-dp755": {
			"<P130>2<", "<P183>2<", "<P57>8<", "<P448>0<", "<P443>0<", "<P451>9<", "<P548>2<", "<P543>2<", "<P551>8<",
		},
		"grandstream-dp752": {"<P130>2<", "<P183>2<", "<P57>8<", "<P58>9<"},
	} {
		t.Run(model, func(t *testing.T) {
			body, warnings := render(t, model)
			for _, w := range want {
				if !strings.Contains(body, w) {
					t.Errorf("the file lacks %q", w)
				}
			}
			if strings.Contains(body, `idx="3">udp`) || strings.Contains(body, `srv_sip_transport idx="3"`) {
				t.Error("two handsets that do the same got a server each")
			}
			if shared := strings.Contains(warnings, "handset 2's device uses udp"); shared != (model == "grandstream-dp752") {
				t.Errorf("warnings: %s", warnings)
			}
			if t.Failed() {
				t.Log(body)
			}
		})
	}
}

// A Snom base holds ten sets of transport, SRTP and codecs: the handsets
// whose device has a further one are named for the base's page (#2616).
func TestASnomBaseNamesTheHandsetsPastItsTenSets(t *testing.T) {
	e := newTestEnv(t)
	ph := e.phone("000413000040", "snom-m900", "17")
	var sets [][]string
	for _, a := range []string{CodecPCMA, CodecPCMU, CodecG722} {
		for _, b := range []string{CodecPCMA, CodecPCMU, CodecG722} {
			if a != b {
				sets = append(sets, []string{a, b})
			}
		}
	}
	for i := range 12 {
		id := strconv.Itoa(50 + i)
		// Six codec orders on two transports: twelve sets besides the base's
		e.store.AddDevice(Device{ID: id, DepartmentID: 1, Username: "dev-" + id, Password: "sip-pass-" + id, Extension: "2" + id, Enabled: true,
			Transport: []string{TransportUDP, TransportTCP}[i/6], SRTP: SRTPOff, Codecs: sets[i%6]})
		ph.Handsets = append(ph.Handsets, Handset{Slot: i + 2, DeviceID: id})
	}
	over, err := e.svc.HandsetsOverSets(context.Background(), e.set, ph)
	if err != nil || !slices.Equal(over, []int{11, 12, 13}) {
		t.Errorf("handsets past the ten sets: %v, %v", over, err)
	}
	ph.Handsets = ph.Handsets[:9]
	if over, err := e.svc.HandsetsOverSets(context.Background(), e.set, ph); err != nil || len(over) != 0 {
		t.Errorf("ten sets fit, got %v, %v", over, err)
	}
}

// TestADeviceIsOnOnePhoneOrHandset: a device on a base's handset cannot
// be another phone's device, another base's handset, or a second handset
// of the same base; a handset slot outside the model is refused.
func TestADeviceIsOnOnePhoneOrHandset(t *testing.T) {
	e, ph := dectEnv(t)
	ctx := context.Background()
	other := Phone{MAC: "00005e005309", Model: "grandstream-grp2602", DeviceID: "20"}
	if _, err := e.store.CreatePhone(ctx, other); !errors.Is(err, ErrDeviceTaken) {
		t.Errorf("a phone on a handset's device: %v", err)
	}
	base2 := Phone{MAC: "00005e00530a", Model: "grandstream-dp750", DeviceID: "18", Handsets: []Handset{{Slot: 2, DeviceID: "21"}}}
	if _, err := e.store.CreatePhone(ctx, base2); !errors.Is(err, ErrDeviceTaken) {
		t.Errorf("another base's handset on a handset's device: %v", err)
	}
	twice := ph
	twice.Handsets = []Handset{{Slot: 2, DeviceID: "20"}, {Slot: 3, DeviceID: "20"}}
	if err := e.store.UpdatePhone(ctx, twice); !errors.Is(err, ErrDeviceTaken) {
		t.Errorf("one device on two handsets: %v", err)
	}
	own := ph
	own.Handsets = []Handset{{Slot: 2, DeviceID: "17"}}
	if err := e.store.UpdatePhone(ctx, own); !errors.Is(err, ErrDeviceTaken) {
		t.Errorf("the base's own device on a handset: %v", err)
	}
	for _, slot := range []int{1, 6} {
		bad := ph
		bad.Handsets = []Handset{{Slot: slot, DeviceID: "20"}}
		if err := e.svc.CheckPhone(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("handset %d on a DP752: %v", slot, err)
		}
	}
	desk := ph
	desk.Model = "grandstream-grp2602"
	if err := e.svc.CheckPhone(desk); !errors.Is(err, ErrInvalid) {
		t.Errorf("handsets on a desk phone: %v", err)
	}
}

// A phone plays the tones of its own country setting, else those of its
// device's site (P156), else the server's.
func TestAPhoneAtASitePlaysTheSitesTones(t *testing.T) {
	e := newTestEnv(t)
	e.set.Country = "DE"
	e.store.AddDevice(Device{ID: "30", DepartmentID: 1, Username: "dev-30", Password: "sip-pass-30", Name: "Lena Huber", Extension: "230",
		Country: "AT", Enabled: true})
	ph := e.phone("00005e005330", "grandstream-dp752", "30")
	p, err := e.svc.Profile(context.Background(), e.set, ph)
	if err != nil || p.Country != "AT" {
		t.Fatalf("the site's phone: %q %v", p.Country, err)
	}
	ph.Settings.Country = "CH"
	if p, err := e.svc.Profile(context.Background(), e.set, ph); err != nil || p.Country != "CH" {
		t.Fatalf("the phone's own country: %q %v", p.Country, err)
	}
	office := e.phone("00005e005317", "grandstream-dp752", "17")
	if p, err := e.svc.Profile(context.Background(), e.set, office); err != nil || p.Country != "DE" {
		t.Fatalf("the head office's phone: %q %v", p.Country, err)
	}
}
