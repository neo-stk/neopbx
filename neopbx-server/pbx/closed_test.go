package pbx

import (
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// machine lays out /sys/class/net and /proc/net: "br0/brif/eth0" is a port,
// "eth0/device" a network card.
func machine(t *testing.T, sys []string, route, route6 string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	for _, p := range sys {
		if err := os.MkdirAll(filepath.Join(dir, "net", p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, text := range map[string]string{"route": "Iface Destination Gateway Flags RefCnt Use Metric Mask MTU Window IRTT\n" + route, "ipv6_route": route6} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "net"), dir
}

// Only the networks inside the machine are left out: whatever somebody can come
// in by stays offered, and so does the only address there is.
func TestNetworksInsideTheMachineAreClosed(t *testing.T) {
	const lan = "eth0 00000000 0102A8C0 0003 0 0 0 00000000 0 0 0\n"
	docker := []string{"eth0/device", "docker0/bridge", "docker0/brif/veth1", "docker0/lower_veth1", "veth1", "br-1/bridge", "br-1/brif"}
	for _, tc := range []struct {
		name          string
		sys           []string
		route, route6 string
		addrs         map[string]string
		closed        string
	}{
		{"Docker's networks with their ports, empty ones too", docker, lan, "",
			map[string]string{"lo": "127.0.0.1 ::1", "eth0": "192.168.2.10 fe80::1", "docker0": "172.17.0.1 fe80::2", "veth1": "fe80::3", "br-1": "172.18.0.1"},
			"172.17.0.1 172.18.0.1 fe80::2 fe80::3"},
		{"a VPN, IPv6 and a second card stay", append([]string{"wg0", "eth1/device"}, docker...), lan, "",
			map[string]string{"eth0": "192.168.2.10 2001:db8::10", "eth1": "10.9.0.4", "wg0": "10.8.0.1", "docker0": "172.17.0.1 2001:db8:1::1"},
			"172.17.0.1 2001:db8:1::1"},
		{"a bridge over a card is the LAN", []string{"eth0/device", "br0/bridge", "br0/brif/eth0", "br0/lower_eth0"}, "", "",
			map[string]string{"eth0": "", "br0": "192.168.2.10"}, ""},
		{"over a VLAN of a bond too", []string{"eth0/device", "bond0/lower_eth0", "bond0.5/lower_bond0", "br5/bridge", "br5/brif/bond0.5", "docker0/bridge"}, "", "",
			map[string]string{"br5": "10.5.0.2", "docker0": "172.17.0.1"}, "172.17.0.1"},
		{"a bridge in a container has the gateway behind it", []string{"eth0", "br0/bridge", "br0/brif/eth0", "docker0/bridge"},
			"br0 00000000 0102A8C0 0003 0 0 0 00000000 0 0 0\n", "",
			map[string]string{"br0": "192.168.2.10", "docker0": "172.17.0.1"}, "172.17.0.1"},
		{"by IPv6 only", []string{"br0/bridge", "docker0/bridge"}, "",
			strings.Repeat("0", 32) + " 00 " + strings.Repeat("0", 32) + " 00 fe800000000000000000000000000001 00000400 00000001 00000000 00000003 br0\n" +
				"fd000000000000000000000000000000 40 " + strings.Repeat("0", 32) + " 00 " + strings.Repeat("0", 32) + " 00000100 00000001 00000000 00000001 docker0\n",
			map[string]string{"br0": "2001:db8::10", "docker0": "fd00::1"}, "fd00::1"},
		{"the only address stays", []string{"eth0/device", "br0/bridge"}, "", "",
			map[string]string{"lo": "127.0.0.1", "eth0": "fe80::1", "br0": "10.0.0.1"}, ""},
		{"one that a card has too stays", docker, lan, "",
			map[string]string{"eth0": "192.168.2.10 172.17.0.1", "docker0": "172.17.0.1", "br-1": "172.18.0.1"}, "172.18.0.1"},
		{"a card without its cable is no other address", docker, lan, "",
			map[string]string{"eth0 unplugged": "192.168.2.10", "docker0": "172.17.0.1"}, ""},
		{"with a VPN that is up it is", append([]string{"wg0"}, docker...), lan, "",
			map[string]string{"eth0 unplugged": "192.168.2.10", "wg0": "10.8.0.1", "docker0": "172.17.0.1"}, "172.17.0.1"},
		{"nothing to read", nil, "", "", map[string]string{"eth0": "192.168.2.10", "docker0": "172.17.0.1"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			addrs, live := map[string][]netip.Addr{}, map[string]bool{}
			for name, list := range tc.addrs {
				name, unplugged := strings.CutSuffix(name, " unplugged")
				live[name] = !unplugged
				addrs[name] = []netip.Addr{}
				for _, a := range strings.Fields(list) {
					addrs[name] = append(addrs[name], netip.MustParseAddr(a))
				}
			}
			sys, proc := machine(t, tc.sys, tc.route, tc.route6)
			got := []string{}
			for _, ip := range closedAddresses(sys, proc, addrs, live) {
				got = append(got, ip.String())
			}
			if !slices.Equal(got, strings.Fields(tc.closed)) {
				t.Errorf("closed: %v, want %v", got, tc.closed)
			}
		})
	}
}

// A network that comes or goes changes the configuration; one look like the
// last does not.
func TestANetworkThatComesOrGoesIsNoticed(t *testing.T) {
	had := ClosedAddresses
	t.Cleanup(func() { ClosedAddresses = had })
	var now atomic.Pointer[[]netip.Addr]
	now.Store(&[]netip.Addr{})
	var looks atomic.Int32
	ClosedAddresses = func() []netip.Addr { looks.Add(1); return *now.Load() }
	ctx, cancel := context.WithCancel(t.Context())
	changed, done := make(chan struct{}, 9), make(chan struct{})
	go func() {
		defer close(done)
		watchClosed(ctx, time.Millisecond, func() { changed <- struct{}{} })
	}()
	for looks.Load() < 5 {
		time.Sleep(time.Millisecond)
	}
	now.Store(&[]netip.Addr{netip.MustParseAddr("172.17.0.1")})
	select {
	case <-changed:
	case <-time.After(5 * time.Second):
		t.Fatal("a new network is not noticed")
	}
	for n := looks.Load(); looks.Load() < n+5; {
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done
	if len(changed) != 0 {
		t.Errorf("%d changes more for the same networks", len(changed))
	}
}
