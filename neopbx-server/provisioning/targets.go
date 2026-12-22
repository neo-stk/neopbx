package provisioning

import (
	"context"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// The transfer methods of a key pressed during a call (PHN-24).
const (
	KeyTransferBlind    = "blind"
	KeyTransferAttended = "attended"
)

func validKeyTransfer(s string) bool {
	return s == "" || s == KeyTransferBlind || s == KeyTransferAttended
}

// ownHosts are the names and addresses phones know this server by.
func (set Settings) ownHosts() []string {
	var out []string
	for _, base := range []string{set.BaseURL, set.DefaultBaseURL} {
		if u, err := url.Parse(base); err == nil && u.Hostname() != "" {
			out = append(out, strings.ToLower(u.Hostname()))
		}
	}
	if set.SIPHost != "" {
		out = append(out, strings.ToLower(set.SIPHost))
	}
	return out
}

func (set Settings) isOwnHost(host string) bool {
	return host != "" && contains(set.ownHosts(), strings.ToLower(host))
}

// CheckFirmware refuses a firmware address a phone must not load code
// from: it is https, or an address of this server itself, and carries no
// login, which everyone who may see the phone would read.
func (set Settings) CheckFirmware(fw *FirmwareSet) error {
	if fw == nil {
		return nil
	}
	u, err := url.Parse(fw.URL)
	if err != nil || u.Hostname() == "" || u.User != nil {
		return invalid("firmware.url", "is not an address without a login")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && set.isOwnHost(u.Hostname())) {
		return invalid("firmware.url", "is neither https nor an address of this server")
	}
	return nil
}

// insideNetwork reports whether an address belongs to the server's
// networks: a private, link-local or loopback address, or one of the
// networks the network settings name as local.
func (set Settings) insideNetwork(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLoopback() {
		return true
	}
	for _, n := range set.LocalNetworks {
		if p, err := netip.ParsePrefix(n); err == nil && p.Contains(ip) {
			return true
		}
	}
	return false
}

// Resolver looks a host name up; net.DefaultResolver is one.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// CheckSyslog refuses a log server outside the server's networks while
// SyslogOutside is off. Every address of a name has to be inside; a name
// that does not resolve is refused too.
func (set Settings) CheckSyslog(ctx context.Context, sl *SyslogSet, dns Resolver) error {
	if sl == nil || set.SyslogOutside || set.isOwnHost(sl.Host) {
		return nil
	}
	outside := invalid("syslog.host", "is outside the server's networks")
	if ip, err := netip.ParseAddr(sl.Host); err == nil {
		if set.insideNetwork(ip) {
			return nil
		}
		return outside
	}
	if err := checkHost("syslog.host", sl.Host); err != nil {
		return err
	}
	if dns == nil {
		dns = net.DefaultResolver
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ips, err := dns.LookupNetIP(ctx, "ip", sl.Host)
	if err != nil || len(ips) == 0 {
		return invalid("syslog.host", "does not resolve")
	}
	for _, ip := range ips {
		if !set.insideNetwork(ip) {
			return outside
		}
	}
	return nil
}

// leaveOutTargets takes a firmware address and a log server out of a
// profile that the settings do not allow now: saved before the rule, or
// before SyslogOutside went off. The file's warnings name them. A log
// server's name was looked up when it was saved.
func (set Settings) leaveOutTargets(p *Profile, ps PhoneSettings) {
	if p.Firmware != nil && set.CheckFirmware(ps.Firmware) != nil {
		p.LeftOut = append(p.LeftOut, LeftOut{WarnFirmwareAddress, ps.Firmware.URL})
		p.Firmware = nil
	}
	if p.Syslog != nil && !set.SyslogOutside && !set.isOwnHost(p.Syslog.Host) {
		if ip, err := netip.ParseAddr(p.Syslog.Host); err == nil && !set.insideNetwork(ip) {
			p.LeftOut = append(p.LeftOut, LeftOut{WarnSyslogOutside, p.Syslog.Host})
			p.Syslog = nil
		}
	}
}

// LeftOut is a setting the server's rules took out of a profile: a
// warning code and the value.
type LeftOut struct{ Code, Value string }

// writesKeyTransfer reports whether NeoPBX writes KeyTransfer into the
// model's files: the makers whose documents name the setting, on the
// models with keys to press.
func writesKeyTransfer(m *Model) bool {
	switch m.VendorID {
	case "yealink":
		// V86.60: "All phones except T30P, T30, T19(P) E2 and CP920"; the
		// DECT guide has none. Those are the models without keys
		return m.KeyCapacity() > 0
	case "snom":
		return m.LineKeys > 0 && m.Vars["format"] == "" && m.Vars["button"] == ""
	case "grandstream":
		return contains([]string{"GRP26xx", "GRP26xx Pro", "GRP260x", "GXP21xx", "GXP16xx", "GXP17xx", "GHP63x"}, m.Family)
	}
	return false
}
