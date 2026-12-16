// Package sipfirewall is the firewall table for blocked SIP addresses
// (decisions P154, P154a, P154b) and the small helper that keeps it.
//
// The server holds no right to change the host's firewall. A separate
// helper (cmd/neopbx-sip-firewall) holds CAP_NET_ADMIN and nothing else:
// on a native install its own systemd unit, in Docker its own container,
// both only where the installer's --sip-firewall is on. The server talks
// to it over a Unix socket that only the server's user may use, one JSON
// message a line, in a typed form: the instance's name, networks, and
// ports with their protocol, or "remove". The helper checks every value
// itself, refuses what it cannot read, builds the nftables script itself
// and can write nothing but the table named after its own instance. It
// takes no nft text and runs no command built from a message.
package sipfirewall

import (
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// TablePrefix starts the name of every table; the instance's name ends it.
const TablePrefix = "neopbx_sip_"

var instanceName = regexp.MustCompile(`^[a-z0-9]{1,32}$`)

// TableName is the table of an instance. ok is false for a name that is
// not 1 to 32 lower-case letters and digits.
func TableName(instance string) (string, bool) {
	if !instanceName.MatchString(instance) {
		return "", false
	}
	return TablePrefix + instance, true
}

// Port is a SIP listener's port with its transport's protocol: "udp" for
// UDP, "tcp" for TCP and TLS.
type Port struct {
	Proto string `json:"proto"`
	Port  int    `json:"port"`
}

// Valid reports a port of 1 to 65535 with protocol udp or tcp.
func (p Port) Valid() bool {
	return (p.Proto == "udp" || p.Proto == "tcp") && p.Port > 0 && p.Port <= 65535
}

func (p Port) String() string { return p.Proto + "/" + strconv.Itoa(p.Port) }

// NeverBlocked reports a network that holds loopback or the unspecified
// address: such a network never goes into the table.
func NeverBlocked(p netip.Prefix) bool {
	for _, a := range []netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.IPv4Unspecified(), netip.IPv6Loopback(), netip.IPv6Unspecified()} {
		if p.Contains(a) {
			return true
		}
	}
	return p.Addr().Is4() && p.Addr().As4()[0] == 127
}

// Script is the nftables script that replaces the table in one
// transaction: a set for IPv4 and one for IPv6 networks, and one input
// chain that drops what they send to each listener's port, with that
// listener's protocol only. Without networks or ports the table is only
// removed. The table name comes from TableName, the networks from netip
// and the ports are numbers: nothing else reaches the script.
func Script(table string, networks []netip.Prefix, ports []Port) string {
	var b strings.Builder
	// "add" before "delete" makes the delete succeed when the table is
	// not there yet; the whole script applies or nothing does
	fmt.Fprintf(&b, "add table inet %s\ndelete table inet %s\n", table, table)
	byProto := map[string][]int{}
	for _, p := range ports {
		if p.Valid() && !slices.Contains(byProto[p.Proto], p.Port) {
			byProto[p.Proto] = append(byProto[p.Proto], p.Port)
		}
	}
	if len(networks) == 0 || len(byProto) == 0 {
		return b.String()
	}
	var v4, v6 []string
	for _, n := range networks {
		if n.Addr().Is4() {
			v4 = append(v4, n.String())
		} else {
			v6 = append(v6, n.String())
		}
	}
	fmt.Fprintf(&b, "table inet %s {\n", table)
	set := func(name, typ string, elems []string) {
		fmt.Fprintf(&b, "\tset %s {\n\t\ttype %s\n\t\tflags interval\n", name, typ)
		if len(elems) > 0 {
			fmt.Fprintf(&b, "\t\telements = { %s }\n", strings.Join(elems, ", "))
		}
		b.WriteString("\t}\n")
	}
	set("blocked4", "ipv4_addr", v4)
	set("blocked6", "ipv6_addr", v6)
	b.WriteString("\tchain input {\n\t\ttype filter hook input priority filter - 10; policy accept;\n")
	for _, proto := range []string{"udp", "tcp"} {
		ps := byProto[proto]
		if len(ps) == 0 {
			continue
		}
		slices.Sort(ps)
		s := make([]string, len(ps))
		for i, p := range ps {
			s[i] = strconv.Itoa(p)
		}
		set := "{ " + strings.Join(s, ", ") + " }"
		fmt.Fprintf(&b, "\t\tip saddr @blocked4 %s dport %s drop\n", proto, set)
		fmt.Fprintf(&b, "\t\tip6 saddr @blocked6 %s dport %s drop\n", proto, set)
	}
	b.WriteString("\t}\n}\n")
	return b.String()
}
