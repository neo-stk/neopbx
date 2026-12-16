package security

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The firewall set (decision P154, #1187). Where the server may manage
// the operating system's packet filter (nftables), packets to the SIP
// ports from a blocked network are dropped there, without an answer and
// without a log line per packet. The set holds only the block list's
// networks, minus every address that must never be cut off, and only the
// SIP ports; the server rebuilds it from the list and empties it when it
// stops. Elsewhere Asterisk's ACL rejects such packets as before.

// FirewallTablePrefix starts the name of every nftables table a server
// owns; FirewallTableName adds the instance. Nothing else of the packet
// filter is touched.
const FirewallTablePrefix = "neopbx_sip_"

var instanceName = regexp.MustCompile(`^[a-z0-9]{1,32}$`)

// FirewallTableName is the table of one server instance, named after its
// id, so two servers on one host keep a table each. ok is false for an
// id that is not 1 to 32 lower-case letters and digits.
func FirewallTableName(instance string) (name string, ok bool) {
	if !instanceName.MatchString(instance) {
		return "", false
	}
	return FirewallTablePrefix + instance, true
}

// SIPPort is a SIP listener's port with its transport's protocol: "udp"
// for UDP, "tcp" for TCP and TLS.
type SIPPort struct {
	Proto string
	Port  int
}

// Valid reports a port of 1 to 65535 with protocol udp or tcp.
func (p SIPPort) Valid() bool {
	return (p.Proto == "udp" || p.Proto == "tcp") && p.Port > 0 && p.Port <= 65535
}

// FirewallEntries are the networks of the block list the firewall drops:
// each blocked network minus every protected one (an allowed network, a
// trunk's or a registered phone's address, loopback, the server's own),
// split into the smallest number of CIDR networks that leave them out.
// The result holds no protected address, whatever the block list says.
func FirewallEntries(blocked, protected []netip.Prefix) []netip.Prefix {
	var keep []netip.Prefix
	for _, p := range protected {
		if p.IsValid() {
			keep = append(keep, p.Masked())
		}
	}
	var out []netip.Prefix
	for _, b := range blocked {
		if !b.IsValid() {
			continue
		}
		b = b.Masked()
		if Protected(b) {
			// Loopback or the unspecified address: never, not even in part
			continue
		}
		out = append(out, subtract(b, keep)...)
	}
	return normalize(out)
}

// subtract is p without every network of cut.
func subtract(p netip.Prefix, cut []netip.Prefix) []netip.Prefix {
	for _, c := range cut {
		if c.Addr().BitLen() != p.Addr().BitLen() || !c.Overlaps(p) {
			continue
		}
		if c.Bits() <= p.Bits() {
			// c holds all of p
			return nil
		}
		// c lies inside p: split p in two and cut each half
		lo, hi := halves(p)
		return append(subtract(lo, cut), subtract(hi, cut)...)
	}
	return []netip.Prefix{p}
}

// halves splits a network into its two halves.
func halves(p netip.Prefix) (netip.Prefix, netip.Prefix) {
	bits := p.Bits() + 1
	lo := netip.PrefixFrom(p.Addr(), bits).Masked()
	b := lo.Addr().AsSlice()
	idx := (bits - 1) / 8
	b[idx] |= 0x80 >> ((bits - 1) % 8)
	a, _ := netip.AddrFromSlice(b)
	return lo, netip.PrefixFrom(a, bits)
}

// normalize sorts the networks and drops each one another holds. CIDR
// networks either nest or do not overlap, so what is left is disjoint, as
// an nftables interval set needs.
func normalize(in []netip.Prefix) []netip.Prefix {
	slices.SortFunc(in, func(a, b netip.Prefix) int {
		if c := a.Addr().Compare(b.Addr()); c != 0 {
			return c
		}
		return a.Bits() - b.Bits()
	})
	var out []netip.Prefix
	for _, p := range in {
		if n := len(out); n > 0 && out[n-1].Addr().BitLen() == p.Addr().BitLen() && out[n-1].Contains(p.Addr()) && out[n-1].Bits() <= p.Bits() {
			continue
		}
		out = append(out, p)
	}
	return out
}

// FirewallScript is the nftables script that replaces the table in one
// transaction: a set for IPv4 and one for IPv6 networks, and one input
// chain that drops what they send to each SIP listener's port, with that
// listener's protocol only. Without entries or ports the table is only
// removed. The table name comes from FirewallTableName, the networks from
// netip and the ports are numbers: nothing else reaches the script.
func FirewallScript(table string, entries []netip.Prefix, ports []SIPPort) string {
	var b strings.Builder
	// "add" before "delete" makes the delete succeed when the table is
	// not there yet; the whole script applies or nothing does
	fmt.Fprintf(&b, "add table inet %s\ndelete table inet %s\n", table, table)
	byProto := map[string][]string{}
	for _, p := range ports {
		if p.Valid() && !slices.Contains(byProto[p.Proto], strconv.Itoa(p.Port)) {
			byProto[p.Proto] = append(byProto[p.Proto], strconv.Itoa(p.Port))
		}
	}
	if len(entries) == 0 || len(byProto) == 0 {
		return b.String()
	}
	var v4, v6 []string
	for _, e := range entries {
		if e.Addr().Is4() {
			v4 = append(v4, e.String())
		} else {
			v6 = append(v6, e.String())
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
		if ps := byProto[proto]; len(ps) > 0 {
			slices.SortFunc(ps, func(a, b string) int { x, _ := strconv.Atoi(a); y, _ := strconv.Atoi(b); return x - y })
			set := "{ " + strings.Join(ps, ", ") + " }"
			fmt.Fprintf(&b, "\t\tip saddr @blocked4 %s dport %s drop\n", proto, set)
			fmt.Fprintf(&b, "\t\tip6 saddr @blocked6 %s dport %s drop\n", proto, set)
		}
	}
	b.WriteString("\t}\n}\n")
	return b.String()
}

// Firewall is the packet filter the server keeps its table in.
type Firewall interface {
	// Apply replaces the table with these entries and ports.
	Apply(ctx context.Context, entries []netip.Prefix, ports []SIPPort) error
	// Clear removes the table.
	Clear(ctx context.Context) error
	// Present reports whether the table is there: a reload of the host's
	// firewall rules (flush ruleset) removes it.
	Present(ctx context.Context) (bool, error)
}

// NFTables runs the nft command on one table.
type NFTables struct {
	// Table is the table's name (FirewallTableName).
	Table string
	// Run runs nft with the script on its standard input; nil runs the
	// nft on the path.
	Run func(ctx context.Context, script string) error
	// List lists the inet tables as "nft list tables inet" does; nil runs
	// the nft on the path.
	List func(ctx context.Context) ([]byte, error)
}

func (n NFTables) run(ctx context.Context, script string) error {
	if n.Run != nil {
		return n.Run(ctx, script)
	}
	cmd := exec.CommandContext(ctx, "nft", "-f", "-")
	cmd.Stdin = strings.NewReader(script)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("nft: %w: %s", err, strings.TrimSpace(out.String()))
	}
	return nil
}

// Apply implements Firewall.
func (n NFTables) Apply(ctx context.Context, entries []netip.Prefix, ports []SIPPort) error {
	return n.run(ctx, FirewallScript(n.Table, entries, ports))
}

// Present implements Firewall. It lists the tables' names only, not
// their sets.
func (n NFTables) Present(ctx context.Context) (bool, error) {
	var out []byte
	var err error
	if n.List != nil {
		out, err = n.List(ctx)
	} else {
		out, err = exec.CommandContext(ctx, "nft", "list", "tables", "inet").Output()
	}
	if err != nil {
		return false, fmt.Errorf("nft list tables: %w", err)
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		if strings.TrimSpace(line) == "table inet "+n.Table {
			return true, nil
		}
	}
	return false, nil
}

// Clear implements Firewall.
func (n NFTables) Clear(ctx context.Context) error {
	return n.run(ctx, FirewallScript(n.Table, nil, nil))
}

// Why the server does not manage the firewall.
const (
	FirewallOff          = "off"           // NEOPBX_SIP_FIREWALL=off
	FirewallNoNFT        = "no_nft"        // nft is not installed
	FirewallNoPermission = "no_permission" // the server may not change it
	FirewallFailed       = "failed"        // nft refused the table
)

// ErrNoNFT is what DetectNFTables answers without the nft command.
var ErrNoNFT = errors.New("nft is not installed")

// DetectNFTables reports whether the server may manage its table: nft is
// installed and an empty table goes in, which needs the right to change
// the packet filter (CAP_NET_ADMIN). It answers the reason when not.
func DetectNFTables(ctx context.Context, table string) (*NFTables, string) {
	if _, err := exec.LookPath("nft"); err != nil {
		return nil, FirewallNoNFT
	}
	n := &NFTables{Table: table}
	if err := n.Clear(ctx); err != nil {
		if strings.Contains(err.Error(), "Operation not permitted") || strings.Contains(err.Error(), "Permission denied") {
			return nil, FirewallNoPermission
		}
		return nil, FirewallFailed
	}
	return n, ""
}
