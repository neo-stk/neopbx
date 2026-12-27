package provisioning

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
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
// from: it is on this server, or https on a host of maker (the vendor's
// FirmwareHosts) or of the setting FirmwareHosts, and carries no login,
// which everyone who may see the phone would read. An address inside its
// query, which some phones follow, is held to the same rule.
func (set Settings) CheckFirmware(fw *FirmwareSet, maker []string) error {
	if fw == nil {
		return nil
	}
	return set.checkFirmwareURL(fw.URL, maker, 0)
}

func (set Settings) checkFirmwareURL(raw string, maker []string, depth int) error {
	u, err := url.Parse(raw)
	// "|" separates alternatives in Cisco's Upgrade Rule; no address holds
	// one unescaped
	if err != nil || u.User != nil || depth > 3 || strings.ContainsAny(raw, "|{}^") || checkHost("firmware.url", u.Hostname()) != nil {
		return invalid("firmware.url", "is not an address without a login")
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case (u.Scheme == "https" || u.Scheme == "http") && set.isOwnHost(host):
	case u.Scheme == "https" && (contains(maker, host) || contains(set.FirmwareHosts, host)):
	default:
		return invalid("firmware.url", "is on no host phones may load firmware from")
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return invalid("firmware.url", "has a query that does not read")
	}
	for name, values := range query {
		for _, v := range append(values, name) {
			if !strings.ContainsAny(v, "/%") {
				continue
			}
			if err := set.checkFirmwareURL(v, maker, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkFirmwareHosts holds the setting to host names and addresses in lower
// case, each once.
func checkFirmwareHosts(hosts []string) error {
	if len(hosts) > 50 {
		return invalid("firmware_hosts", "holds more than 50 hosts")
	}
	seen := map[string]bool{}
	for _, h := range hosts {
		if checkHost("firmware_hosts", h) != nil || h != strings.ToLower(h) || seen[h] {
			return invalid("firmware_hosts", "is not a list of host names")
		}
		seen[h] = true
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

// errSyslogUnresolved: a log server's name has no address just now.
var errSyslogUnresolved = invalid("syslog.host", "does not resolve")

// SyslogTarget is the host a phone's file names for a log server: the host
// itself while SyslogOutside is on, for this server and for an address
// inside the server's networks. Any other name becomes the address it has
// now, an IPv4 one first, so the phone does not look it up itself and a
// later change of the name reaches the file only through this check. Every
// address of the name has to be inside; a name that does not resolve is
// refused too.
func (set Settings) SyslogTarget(ctx context.Context, host string, dns Resolver) (string, error) {
	if set.SyslogOutside || set.isOwnHost(host) {
		return host, nil
	}
	outside := invalid("syslog.host", "is outside the server's networks")
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Zone() == "" && set.insideNetwork(ip) {
			return ip.Unmap().String(), nil
		}
		return "", outside
	}
	if err := checkHost("syslog.host", host); err != nil {
		return "", err
	}
	if dns == nil {
		dns = net.DefaultResolver
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ips, err := dns.LookupNetIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return "", errSyslogUnresolved
	}
	for i, ip := range ips {
		if ips[i] = ip.Unmap().WithZone(""); !set.insideNetwork(ip) {
			return "", outside
		}
	}
	// The same one each time while the name keeps its addresses
	slices.SortFunc(ips, netip.Addr.Compare)
	return ips[0].String(), nil
}

// resolverCache answers a name from its last lookup for resolverKeep, so a
// list of phones does not wait for the same name again and again.
type resolverCache struct {
	inner Resolver
	now   func() time.Time
	mu    sync.Mutex
	names map[string]resolved
}

type resolved struct {
	ips []netip.Addr
	err error
	at  time.Time
}

const (
	resolverKeep = time.Minute
	resolverMax  = 1000
)

func (c *resolverCache) LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error) {
	key := network + " " + strings.ToLower(host)
	c.mu.Lock()
	r, ok := c.names[key]
	c.mu.Unlock()
	if !ok || c.now().Sub(r.at) >= resolverKeep {
		inner := c.inner
		if inner == nil {
			inner = net.DefaultResolver
		}
		r.ips, r.err = inner.LookupNetIP(ctx, network, host)
		if r.err != nil && errors.Is(ctx.Err(), context.Canceled) {
			// The asker went away, which says nothing about the name
			return nil, r.err
		}
		r.at = c.now()
		c.mu.Lock()
		if c.names == nil || len(c.names) >= resolverMax {
			c.names = map[string]resolved{}
		}
		c.names[key] = r
		c.mu.Unlock()
	}
	return slices.Clone(r.ips), r.err
}

// targets holds a profile's firmware address and log server to the
// settings as they are now: one they do not allow is left out, and the
// file's warnings name it. The log server becomes its SyslogTarget.
func (s *Service) targets(ctx context.Context, set Settings, m *Model, p *Profile, ps PhoneSettings) {
	if p.Firmware != nil && set.CheckFirmware(ps.Firmware, s.Catalog.Vendor(m.VendorID).FirmwareHosts) != nil {
		p.LeftOut = append(p.LeftOut, LeftOut{WarnFirmwareAddress, ps.Firmware.URL})
		p.Firmware = nil
	}
	if p.Syslog != nil {
		host, err := set.SyslogTarget(ctx, p.Syslog.Host, &s.names)
		if err != nil {
			p.LeftOut = append(p.LeftOut, LeftOut{WarnSyslogOutside, p.Syslog.Host})
			p.Syslog, p.SyslogUnresolved = nil, errors.Is(err, errSyslogUnresolved)
			return
		}
		p.Syslog.Host = host
	}
}

// CheckTargets refuses a firmware address or a log server the settings do
// not allow for a phone of the model; nil checks nothing.
func (s *Service) CheckTargets(ctx context.Context, set Settings, model string, fw *FirmwareSet, sl *SyslogSet) error {
	m := s.Catalog.Model(model)
	if m == nil {
		return ErrUnknownModel
	}
	if err := set.CheckFirmware(fw, s.Catalog.Vendor(m.VendorID).FirmwareHosts); err != nil {
		return err
	}
	if sl == nil {
		return nil
	}
	_, err := set.SyslogTarget(ctx, sl.Host, s.names.inner)
	return err
}

// LeftOut is a setting the server's rules took out of a profile: a
// warning code and the value.
type LeftOut struct{ Code, Value string }

// writesCallHistory reports whether the model's file says if the phone keeps
// a list of its calls: Yealink's features.save_call_history (V80.14 for the
// T5 Android phones, V83.10, V86.60 and the DECT guide V85.30, "Call Log
// Configuration") and Grandstream's
// account.N.call.callLog or P182 ("Call Log": All, Disable). Snom's
// record_dialed_calls only merges repeated numbers (Service Hub), and the
// others document none.
func writesCallHistory(m *Model) bool {
	switch m.VendorID {
	case "yealink":
		// Not confirmed for the T58A, T58W and CP965 (V86.11)
		return m.Firmware != "86-android"
	case "grandstream":
		// The GHP6xx template and those of the door stations and adapters
		// have none
		return contains([]string{"GRP26xx", "GRP26xx Pro", "GRP260x", "GXP21xx", "GXP16xx", "GXP17xx", "GHP63x",
			"WP8x6", "WP8xx", "WP820", "WP856", "GAC2570", "GXV34x0", "GXV33xx"}, m.Family)
	}
	return false
}

// refreshesPhonebookOnEntry reports whether a Yealink phone can load its
// phonebook anew whenever somebody opens it
// (features.remote_phonebook.enter_update_enable: V83.10 and V86.60, all
// models). The DECT guide V85.30 has no such setting, and it is not
// confirmed for the Android phones.
func refreshesPhonebookOnEntry(m *Model) bool {
	return contains([]string{"83", "84", "86", "86-noopus"}, m.Firmware)
}

// writesDoorCode reports whether the model's file sets the code its door
// opens on during a call: the Grandstream door stations' P10457 (Remote
// PIN to Open the Door) and P14858 (Enable DTMF Open Door), in the GDS3710
// 1.0.13.15, GDS3702 and GDS3705 1.0.3.18 and GDS372x 1.0.3.9 templates.
func writesDoorCode(m *Model) bool {
	return m.VendorID == "grandstream" && strings.HasPrefix(m.Name, "GDS")
}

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
