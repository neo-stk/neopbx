package provisioning

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"text/template"
)

// The Algo driver writes the configuration files of the 8301, 8305 and
// 8373 paging adapters (Algo, "Paging Adapter Provisioning Parameters",
// firmware 5.5): `parameter = value` lines, # comments on lines of their
// own. A unit fetches algop<model>.conf, the same for every unit of a
// model, and algom<MAC>.conf, its own, the MAC address in upper case
// ("Central Provisioning of Algo IP Endpoints"), from the server DHCP
// option 66 names; the option may carry the protocol and path.
//
// On the MAC path algom<MAC>.conf points the unit at its own folder
// (prov.server.static, prov.download.cfgpath, HTTPS) and holds no login.
// Line 1 is the page extension (sip.u1), line 2 on the 8301 and 8305 the
// ring extension (sip.alert1), which rings the speaker with a tone.

func init() {
	driverMakers["algo"] = func(v *Vendor) (Driver, error) {
		d, err := newTemplateDriver(v, template.FuncMap{"v": algoValue}, algoView)
		if err != nil {
			return nil, err
		}
		return &algoDriver{d}, nil
	}
}

type algoDriver struct{ *templateDriver }

const algoText = "text/plain; charset=utf-8"

var (
	algoOwnFile     = regexp.MustCompile(`^algom([0-9A-Fa-f]{12})\.conf$`)
	algoGenericFile = regexp.MustCompile(`^algop(8301|8305|8373)\.conf$`)
	// No document names the HTTP User-Agent; the parser takes a header
	// that names Algo and the model
	algoUA = regexp.MustCompile(`(?i)\bAlgo\b[ /_-]*(8301|8305|8373)\b(?:[ /_-]+v?([0-9]+(?:\.[0-9]+)+))?`)
)

func algoFileName(mac string) string { return "algom" + strings.ToUpper(mac) + ".conf" }

func (d *algoDriver) Files(m *Model, mac string) []FileSpec {
	return []FileSpec{
		{Name: "algop" + m.UserAgentModel + ".conf", Kind: FilePlaceholder, Template: "generic.conf.tmpl", ContentType: algoText},
		{Name: algoFileName(mac), Kind: FileConfig, Template: "unit.conf.tmpl", Secret: true, ContentType: algoText},
	}
}

// PhoneURL is the unit's folder: Advanced Settings, Provisioning takes a
// static server and a configuration path.
func (d *algoDriver) PhoneURL(folder string) string { return folder }

func (d *algoDriver) BootstrapFile(name string) (FileSpec, string, bool) {
	if algoGenericFile.MatchString(name) {
		return FileSpec{Name: name, Kind: FilePlaceholder, Template: "generic.conf.tmpl", ContentType: algoText}, "", true
	}
	if m := algoOwnFile.FindStringSubmatch(name); m != nil {
		mac, _ := NormalizeMAC(m[1])
		return FileSpec{Name: name, Kind: FileBootstrap, Template: "bootstrap.conf.tmpl", Secret: true, ContentType: algoText}, mac, true
	}
	return FileSpec{}, "", false
}

func (d *algoDriver) ParseUserAgent(header string) (UserAgent, bool) {
	m := algoUA.FindStringSubmatch(header)
	if m == nil {
		return UserAgent{}, false
	}
	return UserAgent{Model: m[1], Firmware: m[2], MAC: macInUserAgent(header)}, true
}

// algoValue writes a value as it is: a line break would end it, and
// spaces at either end would not survive the parser.
func algoValue(v any) (string, error) {
	s := fmt.Sprint(v)
	if strings.ContainsAny(s, "\r\n\x00") || strings.TrimSpace(s) != s {
		return "", fmt.Errorf("a value holds a line break or spaces at its ends")
	}
	return s, nil
}

type algoData struct {
	*Profile
	ModelName, MACColons, ProvServer, Path string
	Page, Ring                             *Line
	G722, SRTP, TimeZone, NTP              string
	Proxy, Transport, LogServer            string
	LogProtocol                            string
	// AuthorityZip is the ZIP file with the authorities of the server's
	// certificate, and CheckFetch and CheckSIP turn the check of the server on
	AuthorityZip         string
	CheckFetch, CheckSIP bool
}

func algoFolder(u string) (server, path string, err error) {
	p, err := url.Parse(u)
	if err != nil || p.Host == "" || p.Scheme != "https" {
		return "", "", fmt.Errorf("provisioning: the phone URL %q is no HTTPS URL", u)
	}
	return p.Host, strings.Trim(p.Path, "/"), nil
}

func algoView(v *Vendor, spec FileSpec, in RenderInput, warn func(string, ...any)) (any, error) {
	if spec.Kind == FilePlaceholder {
		// The same for every unit: no model, no MAC
		return algoData{}, nil
	}
	m := in.Model
	d := algoData{MACColons: FormatMAC(in.MAC)}
	if m != nil {
		d.ModelName = m.Name
	}
	switch spec.Kind {
	case FileBootstrap:
		var err error
		if d.ProvServer, d.Path, err = algoFolder(in.PhoneURL); err != nil {
			return nil, err
		}
		return d, nil
	}
	p := in.Profile
	d.Profile = p
	if len(p.Lines) > m.Lines {
		return nil, invalid("lines", "the %s holds %d extensions", m.Name, m.Lines)
	}
	if p.ProvisioningURL != "" {
		var err error
		if d.ProvServer, d.Path, err = algoFolder(p.ProvisioningURL); err != nil {
			return nil, err
		}
	}
	for i, l := range p.Lines {
		for field, val := range map[string]string{"display_name": l.DisplayName, "password": l.Password} {
			if strings.TrimSpace(val) != val {
				return nil, invalid(field, "the %s drops spaces at the ends of a value", m.Name)
			}
		}
		if i == 0 {
			d.Page = &p.Lines[0]
		} else {
			d.Ring = &p.Lines[1]
		}
	}
	if strings.TrimSpace(p.AdminPassword) != p.AdminPassword {
		return nil, invalid("admin_password", "the %s drops spaces at the ends of a value", m.Name)
	}
	codecs := codecsFor(p, m, warn)
	if len(codecs) == 0 {
		return nil, invalid("codecs", "the %s has none of the codecs", m.Name)
	}
	d.G722 = "0"
	if contains(codecs, CodecG722) {
		d.G722 = "1"
	}
	if t := in.Trust; t.givenURL() != "" {
		// "The device will first download and apply the new configuration file,
		// followed by a reboot, before attempting to download the specified
		// certificate": a check turned on with it could shut the unit out
		d.AuthorityZip = t.zipName() + ".zip"
		ready := t.Held && t.Unnamed == ""
		d.CheckFetch, d.CheckSIP = ready && t.HTTPS, ready && t.SIP
	}
	d.Proxy = fmt.Sprintf("%s:%d", hostForURI(p.Server.Host), p.Server.Port)
	d.Transport = p.Server.Transport
	// sip.srtp: "" off, "avp" optional (non-standard AVP), "savp" standard
	d.SRTP = map[string]string{SRTPOff: "", SRTPOptional: "avp", SRTPRequired: "savp"}[p.Server.SRTP]
	d.TimeZone = lookup(v, "time_zone", p.TimeZone, "time zone", warn)
	if len(p.NTPServers) > 0 {
		d.NTP = p.NTPServers[0]
		if len(p.NTPServers) > 1 {
			warn("NeoPBX gives the %s one time server, %s", m.Name, d.NTP)
		}
	}
	if sl := p.Syslog; sl != nil {
		// log.server takes an address; the port is the protocol's own
		d.LogServer, d.LogProtocol = sl.Host, sl.Transport
		if sl.Port != 514 {
			warn("the %s sends syslog to the standard port; %d is left out", m.Name, sl.Port)
		}
	}
	if p.Network.VLANID != 0 {
		warn("set the %s's VLAN on the unit: a wrong network setting in a file cuts it off", m.Name)
	}
	if p.Firmware != nil {
		warn("NeoPBX does not upgrade the %s's firmware yet", m.Name)
	}
	if p.Server.TLSMinVersion == "1.3" {
		warn("NeoPBX does not set the %s's TLS version; the unit negotiates", m.Name)
	}
	if p.ResyncMinutes > 0 {
		warn("the %s checks for its file at start and on check-sync; NeoPBX does not set a daily time", m.Name)
	}
	if len(p.Keys) > 0 || p.Phonebook != nil {
		warn("a paging adapter takes no keys or phone book")
	}
	if len(p.Paging) > 0 {
		warn("NeoPBX does not set the %s's multicast zones yet", m.Name)
	}
	return d, nil
}
