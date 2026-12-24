package provisioning

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The manual names no User-Agent: this is the form the parser takes
const audiocodesTestAgent = "AudioCodes 445HD 3.5.1.1 00:00:5e:00:53:c0"

// audiocodesParameters reads a configuration file the way the manual
// describes it: name=value, no spaces around =, one per line.
func audiocodesParameters(t *testing.T, body []byte) (map[string][]string, []string) {
	t.Helper()
	line := regexp.MustCompile(`^([a-z_][A-Za-z0-9_/]*)=(.*)$`)
	out := map[string][]string{}
	var order []string
	for i, l := range strings.Split(strings.TrimSuffix(string(body), "\n"), "\n") {
		m := line.FindStringSubmatch(l)
		if m == nil {
			t.Fatalf("line %d is not name=value: %q", i+1, l)
		}
		if len(out[m[1]]) > 0 {
			t.Errorf("%s is written twice", m[1])
		}
		out[m[1]] = append(out[m[1]], m[2])
		order = append(order, m[1])
	}
	return out, order
}

var audiocodesIndex = regexp.MustCompile(`/[0-9]+/`)

var _ = readsFirmwareSettings("audiocodes", func(t *testing.T, body []byte) []string {
	_, order := audiocodesParameters(t, body)
	out := make([]string, len(order))
	for i, n := range order {
		out[i] = audiocodesIndex.ReplaceAllString(n, "/n/")
	}
	return out
})

var _ = checksInjection("audiocodes", injectionCheck{
	model: "audiocodes-445hd",
	read: func(t *testing.T, body []byte) map[string][]string {
		p, _ := audiocodesParameters(t, body)
		return p
	},
	// The test's first key is a BLF key, which AudioCodes has not: it
	// stays empty, without its label
	unwritten: []string{"label", "admin_password", "key_label", "phonebook_name", "paging_label", "firmware_url"},
})

func TestAudiocodesConfigurationFile(t *testing.T) {
	c, drivers := testDrivers(t)
	m := c.Model("audiocodes-445hd")
	mac := macFor("audiocodes")
	p := richProfile(m, mac)
	p.Server.Transport, p.Server.SRTP, p.Server.Port = TransportTLS, SRTPOptional, 5061
	p.Codecs = []string{CodecG722, CodecOpus, CodecPCMA}
	p.ProvisioningURL = "https://pbx.example.com/provisioning/7/token/" + mac + ".cfg"
	p.Keys = []Key{
		{Index: 12, Kind: KeySpeedDial, Value: "+493023125000", Label: "Main"},
		{Index: 13, Kind: KeySpeedDial, Value: "203"},
		{Index: 3, Kind: KeyBLF, Value: "202"},
	}
	d := drivers["audiocodes"]
	spec := d.Files(m, mac)[0]
	r, err := d.Render(spec, RenderInput{Profile: &p, Model: m, MAC: mac})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := audiocodesParameters(t, r.Body)
	for name, want := range map[string]string{
		"voip/signalling/sip/transport_protocol":        "TLS",
		"voip/signalling/sip/proxy_port":                "5061",
		"voip/media/srtp/mode":                          "SupportEncryption",
		"voip/codec/codec_info/0/name":                  "G722",
		"voip/codec/codec_info/1/name":                  "PCMA",
		"voip/line/0/enabled":                           "1",
		"voip/line/0/id":                                p.Lines[0].User,
		"voip/line/0/auth_password":                     p.Lines[0].Password,
		"voip/line/29/enabled":                          "0",
		"personal_settings/functional_key/0/type":       "SIP_ACCOUNT",
		"personal_settings/functional_key/2/type":       "EMPTY",
		"personal_settings/functional_key/11/type":      "SPEED_DIAL",
		"personal_settings/functional_key/11/key_label": "Main",
		// function key 13 is n 18 on the 445HD
		"personal_settings/functional_key/18/speed_dial_number": "203",
		"provisioning/method":            "Static",
		"provisioning/configuration/url": p.ProvisioningURL,
	} {
		if got := s[name]; len(got) != 1 || got[0] != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if _, ok := s["voip/codec/codec_info/2/name"]; ok {
		t.Error("a third codec was written: Opus is not in the catalog")
	}
	if _, ok := s["personal_settings/functional_key/12/type"]; ok {
		t.Error("a programmable key (n 12-17) was written")
	}
}

// TestAnAudiocodesAndAYealinkPhoneShareTheMACFileName: both makers name
// the MAC file <mac>.cfg. On the MAC path each phone gets its own
// vendor's bootstrap; an AudioCodes phone's names its own URL as a static
// provisioning URL, over HTTPS only.
func TestAnAudiocodesAndAYealinkPhoneShareTheMACFileName(t *testing.T) {
	e := newTestEnv(t)
	mac := macFor("audiocodes")
	ph := e.phone(mac, "audiocodes-445hd", "17")
	yl := e.phone("001565aabb01", "yealink-t54w", "18")
	agent := strings.Replace(audiocodesTestAgent, "00:00:5e:00:53:c0", FormatMAC(mac), 1)
	got := e.get(PhoneRequest{File: mac + ".cfg", UserAgent: agent, Secure: true})
	if got.status != 200 || strings.Contains(got.body, "sip-pass-17") {
		t.Fatalf("the AudioCodes bootstrap: %d (%s)\n%s", got.status, e.lastFetch().Reason, got.body)
	}
	s, _ := audiocodesParameters(t, []byte(got.body))
	token := e.svc.Tokens.For(ph.ID, ph.TokenGeneration)
	if want := "https://pbx.example.com/provisioning/" + ph.ID + "/" + token + "/" + mac + ".cfg"; s["provisioning/configuration/url"][0] != want || s["provisioning/method"][0] != "Static" {
		t.Errorf("the bootstrap: %v, want %s", s, want)
	}
	if got := e.get(PhoneRequest{File: "001565aabb01.cfg", UserAgent: "Yealink SIP-T54W 96.86.0.100 00:15:65:aa:bb:01", Secure: true}); got.status != 200 || !strings.Contains(got.body, "static.auto_provision.server.url") {
		t.Errorf("the Yealink bootstrap: %d (%s)", got.status, e.lastFetch().Reason)
	}
	_ = yl
	if got := e.get(PhoneRequest{File: mac + ".cfg", UserAgent: "Yealink SIP-T54W 96.86.0.100", Secure: true}); got.status != 404 {
		t.Errorf("the AudioCodes file with a Yealink header: %d", got.status)
	}
	own := e.get(e.own(ph, strings.ToUpper(mac)+".cfg", agent))
	if own.status != 200 || !strings.Contains(own.body, "voip/line/0/auth_password=sip-pass-17") {
		t.Fatalf("own file by its upper case name: %d (%s)", own.status, e.lastFetch().Reason)
	}
	e.clock.Add(25 * time.Hour)
	late := e.own(ph, mac+".cfg", agent)
	late.Address = "198.51.100.7"
	if got := e.get(late); got.status != 404 || e.lastFetch().Reason != ReasonFirstContact {
		t.Errorf("a new address after the window: %d (%s)", got.status, e.lastFetch().Reason)
	}
}

// TestTheSharedMACFileNameIsAnsweredByTheRegisteredPhone: on the MAC path
// <mac>.cfg belongs to AudioCodes and to Yealink. The maker is the one of
// the phone registered for that MAC address; the User-Agent cannot choose
// it. Every refusal below sends no file and no login.
func TestTheSharedMACFileNameIsAnsweredByTheRegisteredPhone(t *testing.T) {
	e := newTestEnv(t)
	acMAC, ylMAC, snomMAC := macFor("audiocodes"), "001565aabb01", "000413aabb01"
	// Device 17 is in department 1, device 18 in department 2
	e.store.AddDevice(Device{ID: "19", DepartmentID: 1, Username: "dev-19", Password: "sip-pass-19", Name: "Door", Extension: "203", Enabled: true})
	e.phone(acMAC, "audiocodes-445hd", "17")
	e.phone(ylMAC, "yealink-t54w", "18")
	e.phone(snomMAC, "snom-d385", "19")
	// A MAC address belongs to one phone in the whole server: the MAC path
	// has no department, and a second phone with the same address in
	// another department is refused
	if _, err := e.store.CreatePhone(context.Background(), Phone{MAC: acMAC, Model: "yealink-t54w", DeviceID: "18"}); err == nil {
		t.Fatal("a second phone with the AudioCodes phone's MAC address was stored")
	}
	acAgent := strings.Replace(audiocodesTestAgent, "00:00:5e:00:53:c0", FormatMAC(acMAC), 1)
	ylAgent := "Yealink SIP-T54W 96.86.0.100 00:15:65:aa:bb:01"
	refused := func(name string, req PhoneRequest, reason string) {
		t.Helper()
		got := e.get(req)
		if got.status != 404 || e.lastFetch().Reason != reason || strings.Contains(got.body, "provisioning/") || strings.Contains(got.body, "sip-pass") {
			t.Errorf("%s: %d (%s), want 404 (%s)\n%s", name, got.status, e.lastFetch().Reason, reason, got.body)
		}
	}
	// No phone is registered for the MAC address: no maker answers
	refused("an unknown MAC address with an AudioCodes header",
		PhoneRequest{File: "00005e0053ee.cfg", UserAgent: strings.Replace(acAgent, FormatMAC(acMAC), "00:00:5e:00:53:ee", 1), Secure: true}, ReasonUnknownPhone)
	refused("an unknown MAC address with a Yealink header",
		PhoneRequest{File: "00005e0053ee.cfg", UserAgent: "Yealink SIP-T54W 96.86.0.100", Secure: true}, ReasonUnknownPhone)
	// The registered phone's maker decides, whatever the header claims
	refused("an AudioCodes phone's MAC with a Yealink header",
		PhoneRequest{File: acMAC + ".cfg", UserAgent: "Yealink SIP-T54W 96.86.0.100", Secure: true}, ReasonUserAgent)
	refused("a Yealink phone's MAC with an AudioCodes header",
		PhoneRequest{File: ylMAC + ".cfg", UserAgent: strings.Replace(acAgent, FormatMAC(acMAC), FormatMAC(ylMAC), 1), Secure: true}, ReasonUserAgent)
	// A phone of a third maker, which does not use the name, gets nothing
	refused("a Snom phone's MAC with either header",
		PhoneRequest{File: snomMAC + ".cfg", UserAgent: ylAgent, Secure: true}, ReasonUserAgent)
	// The right maker with another model's header is refused too
	refused("an AudioCodes phone's MAC with a C450HD header",
		PhoneRequest{File: acMAC + ".cfg", UserAgent: strings.Replace(acAgent, "445HD", "C450HD", 1), Secure: true}, ReasonUserAgent)
	// And each phone with its own header gets its own maker's file
	if got := e.get(PhoneRequest{File: acMAC + ".cfg", UserAgent: acAgent, Secure: true}); got.status != 200 || !strings.Contains(got.body, "provisioning/method=Static") {
		t.Errorf("the AudioCodes phone: %d (%s)", got.status, e.lastFetch().Reason)
	}
	if got := e.get(PhoneRequest{File: ylMAC + ".cfg", UserAgent: ylAgent, Secure: true}); got.status != 200 || !strings.Contains(got.body, "static.auto_provision.server.url") {
		t.Errorf("the Yealink phone: %d (%s)", got.status, e.lastFetch().Reason)
	}
}

func TestAudiocodesUserAgents(t *testing.T) {
	_, drivers := testDrivers(t)
	for header, want := range map[string]UserAgent{
		audiocodesTestAgent:            {Model: "445HD", Firmware: "3.5.1.1", MAC: "00005e0053c0"},
		"AUDIOCODES/C450HD/3.5.0":      {Model: "C450HD", Firmware: "3.5.0"},
		"Yealink SIP-T54W 96.86.0.100": {},
	} {
		got, ok := drivers["audiocodes"].ParseUserAgent(header)
		if ok != (want.Model != "") || got != want {
			t.Errorf("%q: %+v (%t), want %+v", header, got, ok, want)
		}
	}
}
