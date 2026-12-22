package provisioning

import (
	"bytes"
	"sync"
)

// The settings of a phone's own that not every model takes from its file.
const (
	CarriesPhonebook   = "phonebook"
	CarriesFirmware    = "firmware"
	CarriesSyslog      = "syslog"
	CarriesVLAN        = "vlan"
	CarriesLLDP        = "lldp"
	CarriesPaging      = "paging"
	CarriesKeyTransfer = "key_transfer"
)

// carriesProbes change one setting of a profile each, in the order the API
// lists them.
var carriesProbes = []struct {
	name  string
	apply func(m *Model, p *Profile)
}{
	{CarriesPhonebook, func(_ *Model, p *Profile) {
		p.Phonebook = &Phonebook{Name: "Probe", URL: "https://probe.example.com/book.xml", RefreshSeconds: 3600 * 6}
	}},
	{CarriesFirmware, func(m *Model, p *Profile) {
		p.Firmware = &Firmware{URL: "https://probe.example.com/" + firstString(m.Vars["firmware_file"], "firmware.bin")}
	}},
	{CarriesSyslog, func(_ *Model, p *Profile) {
		p.Syslog = &Syslog{Host: "192.0.2.99", Port: 514, Transport: TransportUDP, Level: 6}
	}},
	{CarriesVLAN, func(_ *Model, p *Profile) { p.Network.VLANID = 77 }},
	{CarriesLLDP, func(_ *Model, p *Profile) { p.Network.LLDP = false }},
	{CarriesPaging, func(_ *Model, p *Profile) { p.Paging = []PagingGroup{{Address: "239.77.77.77:5077"}} }},
	{CarriesKeyTransfer, func(_ *Model, p *Profile) { p.KeyTransfer = KeyTransferAttended }},
}

// carriesCache holds Carries' answers: the drivers and the catalog do not
// change while the server runs.
var carriesCache sync.Map

// Carries lists which of a phone's own settings NeoPBX writes into the
// model's files. It asks the driver itself: a setting is carried when the
// files differ with it.
func (s *Service) Carries(m *Model) []string {
	if v, ok := carriesCache.Load(m); ok {
		return v.([]string)
	}
	out := []string{}
	d := s.Drivers[m.VendorID]
	const mac = "00005e0053ff"
	render := func(apply func(*Model, *Profile)) ([]byte, bool) {
		p := Profile{MAC: mac, Model: m.ID, Lines: []Line{{User: "dev-1", Password: "probe", Extension: "1"}},
			Server: Server{Host: "probe.example.com", Port: 5060, Transport: TransportUDP, SRTP: SRTPOff, TLSMinVersion: "1.2", RegisterSeconds: 600},
			Codecs: m.Codecs, Network: Network{LLDP: true}, ProvisioningURL: "https://probe.example.com/p/"}
		if m.DECTHandsets > 0 {
			p.Lines[0].Handset = 1
		}
		if apply != nil {
			apply(m, &p)
		}
		var all bytes.Buffer
		for _, spec := range d.Files(m, mac) {
			r, err := d.Render(spec, RenderInput{Profile: &p, Model: m, MAC: mac})
			if err != nil {
				return nil, false
			}
			all.Write(r.Body)
		}
		return all.Bytes(), true
	}
	plain, ok := render(nil)
	if !ok {
		return out
	}
	for _, probe := range carriesProbes {
		if with, ok := render(probe.apply); ok && !bytes.Equal(plain, with) {
			out = append(out, probe.name)
		}
	}
	carriesCache.Store(m, out)
	return out
}
