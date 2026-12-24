package sandbox

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/neodeskapp/neopbx/neopbx-server/calls/docker"
)

// A server behind a NAT, as in an office: Asterisk's machine has a private
// address on the run's network and no other, a router holds the public
// address on a second network, and the outside world (the provider, phones
// at home) is on that one.
//
//	run's network (private)          the public network
//	inside phones ─┐
//	               ├─ machine ─ router ─┬─ provider
//	test process ──┘   (Asterisk)       └─ outside phones
//
// The machine sends what goes to the public network to the router, and the
// router replaces the private source address with its own, as a router does.
// It forwards the UDP and TCP ports it was told to the machine, with the
// sender's address left as it is. A packet that names the private address cannot
// come from or reach the outside, so audio flows only when Asterisk names
// the public address.
//
// Both ends are the test binary itself in another role (runRole), so the
// farm needs no other image and no firewall tools. Between the machine and
// the router the packets travel inside UDP: with br_netfilter loaded, Docker
// drops a packet on an internal network whose addresses are not that
// network's.

const (
	// envRole makes the test binary run one end of the NAT instead of the
	// tests, envRoleArgs are its addresses.
	envRole     = "NEOPBX_SANDBOX_ROLE"
	envRoleArgs = "NEOPBX_SANDBOX_ROLE_ARGS"
	// envBinary is the test binary's path on the host, for the containers
	// the tests start with it.
	envBinary = "NEOPBX_SANDBOX_BINARY"

	roleMachine = "machine"
	roleRouter  = "router"

	// wirePort carries the packets between the machine and the router.
	wirePort = 47000
	// roleCheck runs a function of Checks on the machine.
	roleCheck = "check"

	// roleReady is what a role prints once packets flow.
	roleReady = "neopbx sandbox role ready"
)

// NATHost is a machine behind a NAT, for AsteriskSpec.Host.
type NATHost struct {
	// IP is its private address on the run's network, PublicIP the
	// router's address on the public network.
	IP, PublicIP string
	// Public is the sandbox on the public network: a carrier simulator
	// started on it is outside, and its IP is the test process's address
	// there, for outside phones.
	Public *Sandbox

	s          *Sandbox
	id, router string
}

// Close removes the machine and the router.
func (h *NATHost) Close(ctx context.Context) error {
	var errs []error
	for _, id := range []string{h.id, h.router} {
		if id != "" {
			errs = append(errs, h.s.Docker.RemoveContainer(ctx, id))
		}
	}
	return errors.Join(errs...)
}

// NATHost starts a machine behind a NAT whose router forwards the UDP and
// TCP ports. On an error the host is returned with what exists of it.
func (s *Sandbox) NATHost(ctx context.Context, ports, tcpPorts []int) (*NATHost, error) {
	h := &NATHost{s: s}
	network, public, err := s.PublicNetwork(ctx)
	if err != nil {
		return h, err
	}
	self, err := FixedIP(public, 1)
	if err != nil {
		return h, err
	}
	if h.PublicIP, err = FixedIP(public, 2); err != nil {
		return h, err
	}
	if err := s.Docker.ConnectNetwork(ctx, network, s.Self(), self); err != nil {
		return h, err
	}
	h.Public = s.On(network, self)
	if h.IP, err = s.NewIP(ctx); err != nil {
		return h, err
	}
	inside, err := s.NewIP(ctx)
	if err != nil {
		return h, err
	}
	args := roleArgs{Machine: h.IP, RouterInside: inside, RouterPublic: h.PublicIP, Public: public, Ports: ports, TCPPorts: tcpPorts}
	if h.router, err = s.startRole(ctx, roleRouter, inside, args, map[string]string{network: h.PublicIP}); err != nil {
		return h, err
	}
	if h.id, err = s.startRole(ctx, roleMachine, h.IP, args, nil); err != nil {
		return h, err
	}
	return h, nil
}

// roleArgs are the addresses of the NAT, the same for both ends.
type roleArgs struct {
	Machine, RouterInside, RouterPublic, Public string
	Ports, TCPPorts                             []int
}

func (a roleArgs) String() string {
	list := func(ports []int) string {
		out := []string{"0"} // never an empty field
		for _, p := range ports {
			out = append(out, strconv.Itoa(p))
		}
		return strings.Join(out, ",")
	}
	return strings.Join([]string{a.Machine, a.RouterInside, a.RouterPublic, a.Public, list(a.Ports), list(a.TCPPorts)}, " ")
}

func parseRoleArgs(v string) (roleArgs, error) {
	f := strings.Fields(v)
	if len(f) != 6 {
		return roleArgs{}, fmt.Errorf("sandbox: %s=%q", envRoleArgs, v)
	}
	a := roleArgs{Machine: f[0], RouterInside: f[1], RouterPublic: f[2], Public: f[3]}
	for i, to := range []*[]int{&a.Ports, &a.TCPPorts} {
		for _, p := range strings.Split(f[4+i], ",") {
			n, err := strconv.Atoi(p)
			if err != nil {
				return a, err
			}
			if n > 0 {
				*to = append(*to, n)
			}
		}
	}
	return a, nil
}

// Checks are functions a test runs on a machine behind a NAT (NATHost.Run),
// by name. A test package adds its own in an init function, so that its
// binary knows them in the other container too.
var Checks = map[string]func(args []string) (string, error){}

// Run runs a function of Checks on the machine, where the kernel's addresses
// and routes are the machine's, and returns what it returned.
func (h *NATHost) Run(ctx context.Context, check string, args ...string) (string, error) {
	d := h.s.Docker
	id, err := d.CreateContainer(ctx, docker.ContainerSpec{
		Name: h.s.Name(roleCheck), Image: h.s.Image, Entrypoint: []string{binPath}, Cmd: append([]string{check}, args...),
		Env:    []string{envRole + "=" + roleCheck},
		Labels: map[string]string{LabelRun: h.s.Run, "io.neopbx.sandbox.role": roleCheck},
		Binds:  []string{os.Getenv(envBinary) + ":" + binPath + ":ro"}, ShareNetworkOf: h.id,
	})
	if err != nil {
		return "", err
	}
	defer func() { _ = d.RemoveContainer(context.WithoutCancel(ctx), id) }()
	if err := d.StartContainer(ctx, id); err != nil {
		return "", err
	}
	code, err := d.WaitContainer(ctx, id)
	if err != nil {
		return "", err
	}
	out, err := d.Logs(ctx, id, 0)
	if err != nil {
		return "", err
	}
	if out = strings.TrimSpace(out); code != 0 {
		return "", fmt.Errorf("sandbox: the check %s: %s", check, out)
	}
	return out, nil
}

// startRole starts a container with the test binary in a role and waits
// until it is ready.
func (s *Sandbox) startRole(ctx context.Context, role, ip string, args roleArgs, alsoOn map[string]string) (string, error) {
	binary := os.Getenv(envBinary)
	if binary == "" {
		return "", errors.New("sandbox: a NAT needs the tests to run in the sandbox")
	}
	spec := docker.ContainerSpec{
		Name: s.Name(role), Image: s.Image, Entrypoint: []string{binPath}, User: "0:0",
		Env:    []string{envRole + "=" + role, envRoleArgs + "=" + args.String()},
		Labels: map[string]string{LabelRun: s.Run, "io.neopbx.sandbox.role": role},
		Binds:  []string{binary + ":" + binPath + ":ro"}, Network: s.Network, IP: ip,
		// The test's name server (ServeNames), for Asterisk on the machine
		DNS: []string{s.IP},
	}
	// The machine makes a device and a route, the router attaches a filter
	// to its sockets (tcpRouter)
	spec.CapAdd = []string{"NET_ADMIN"}
	if role == roleMachine {
		spec.Devices = []string{"/dev/net/tun"}
	}
	id, err := s.Docker.CreateContainer(ctx, spec)
	if err != nil {
		return "", err
	}
	for n, addr := range alsoOn {
		if err := s.Docker.ConnectNetwork(ctx, n, id, addr); err != nil {
			return id, err
		}
	}
	if err := s.Docker.StartContainer(ctx, id); err != nil {
		return id, err
	}
	for {
		out, err := s.Docker.Logs(ctx, id, 0)
		if err != nil {
			return id, err
		}
		if strings.Contains(out, roleReady) {
			return id, nil
		}
		if ct, err := s.Docker.InspectContainer(ctx, id); err == nil && !ct.State.Running && ct.State.FinishedAt > "0002" {
			return id, fmt.Errorf("sandbox: the %s stopped with status %d: %s", role, ct.State.ExitCode, strings.TrimSpace(out))
		}
		select {
		case <-ctx.Done():
			return id, fmt.Errorf("sandbox: the %s is not ready: %w", role, ctx.Err())
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// runRole runs one end of the NAT until the container is removed.
func runRole(role string) int {
	if role == roleCheck {
		fn := Checks[os.Args[1]]
		if fn == nil {
			fmt.Println("no check", os.Args[1])
			return 1
		}
		out, err := fn(os.Args[2:])
		if err != nil {
			fmt.Println(err)
			return 1
		}
		fmt.Println(out)
		return 0
	}
	args, err := parseRoleArgs(os.Getenv(envRoleArgs))
	if err == nil {
		switch role {
		case roleMachine:
			err = runMachine(args)
		case roleRouter:
			err = runRouter(args)
		default:
			err = fmt.Errorf("sandbox: no role %q", role)
		}
	}
	fmt.Fprintln(os.Stderr, "sandbox:", err)
	return 1
}

// runMachine gives the machine its way to the public network: a tun device
// whose packets go to the router inside UDP, and back.
func runMachine(a roleArgs) error {
	tun, err := openTun("public0")
	if err != nil {
		return err
	}
	prefix, err := netip.ParsePrefix(a.Public)
	if err != nil {
		return err
	}
	src, err := netip.ParseAddr(a.Machine)
	if err != nil {
		return err
	}
	if err := addRoute("public0", prefix, src); err != nil {
		return fmt.Errorf("the route to %s: %w", prefix, err)
	}
	wire, err := net.DialUDP("udp4", &net.UDPAddr{IP: net.ParseIP(a.Machine), Port: wirePort}, &net.UDPAddr{IP: net.ParseIP(a.RouterInside), Port: wirePort})
	if err != nil {
		return err
	}
	fmt.Println(roleReady)
	go func() {
		buf := make([]byte, 65535)
		for {
			n, err := wire.Read(buf)
			if err != nil {
				continue
			}
			_, _ = tun.Write(buf[:n])
		}
	}()
	buf := make([]byte, 65535)
	for {
		n, err := tun.Read(buf)
		if err != nil {
			return err
		}
		_, _ = wire.Write(buf[:n])
	}
}

// runRouter translates between the machine and the public network. The
// machine's packets leave from the public address: from the same port for a
// forwarded one, else from a port of the router's own, which takes the
// answers. A packet to one of these goes to the machine from the address it
// came from. Everything else is dropped.
func runRouter(a roleArgs) error {
	machine := net.ParseIP(a.Machine).To4()
	wire, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(a.RouterInside), Port: wirePort})
	if err != nil {
		return err
	}
	to := &net.UDPAddr{IP: machine, Port: wirePort}
	public := map[uint16]*net.UDPConn{}
	open := func(port uint16, outside int) error {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(a.RouterPublic), Port: outside})
		if err != nil {
			return err
		}
		public[port] = c
		go func() {
			buf := make([]byte, 65535)
			for {
				n, from, err := c.ReadFromUDP(buf)
				if err != nil {
					continue
				}
				_, _ = wire.WriteToUDP(udpPacket(from.IP.To4(), machine, uint16(from.Port), port, buf[:n]), to)
			}
		}()
		return nil
	}
	for _, port := range a.Ports {
		if err := open(uint16(port), port); err != nil {
			return err
		}
	}
	tcp, err := newTCPRouter(machine, net.ParseIP(a.RouterPublic).To4(), a.TCPPorts, func(packet []byte) { _, _ = wire.WriteToUDP(packet, to) })
	if err != nil {
		return err
	}
	fmt.Println(roleReady)
	buf := make([]byte, 65535)
	for {
		n, _, err := wire.ReadFromUDP(buf)
		if err != nil {
			return err
		}
		if tcp.fromMachine(buf[:n]) {
			continue
		}
		src, dst, sport, dport, data, ok := readUDPPacket(buf[:n])
		if !ok || !slices.Equal(src, machine) {
			continue
		}
		if public[sport] == nil {
			if err := open(sport, 0); err != nil {
				continue
			}
		}
		_, _ = public[sport].WriteToUDP(data, &net.UDPAddr{IP: slices.Clone(dst), Port: int(dport)})
	}
}

// udpPacket is an IPv4 packet with a UDP datagram, whose optional checksum
// stays empty.
func udpPacket(src, dst net.IP, sport, dport uint16, data []byte) []byte {
	b := make([]byte, 28+len(data))
	b[0], b[8], b[9] = 0x45, 64, unix.IPPROTO_UDP
	binary.BigEndian.PutUint16(b[2:], uint16(len(b)))
	copy(b[12:], src.To4())
	copy(b[16:], dst.To4())
	var sum uint32
	for i := 0; i < 20; i += 2 {
		sum += uint32(binary.BigEndian.Uint16(b[i:]))
	}
	for sum > 0xffff {
		sum = sum>>16 + sum&0xffff
	}
	binary.BigEndian.PutUint16(b[10:], ^uint16(sum))
	binary.BigEndian.PutUint16(b[20:], sport)
	binary.BigEndian.PutUint16(b[22:], dport)
	binary.BigEndian.PutUint16(b[24:], uint16(8+len(data)))
	copy(b[28:], data)
	return b
}

// readUDPPacket reads an unfragmented IPv4 packet with UDP. The tun device
// takes 64 KB at once, so Asterisk's packets are never fragments.
func readUDPPacket(b []byte) (src, dst net.IP, sport, dport uint16, data []byte, ok bool) {
	if len(b) < 28 || b[0]>>4 != 4 || b[9] != unix.IPPROTO_UDP || binary.BigEndian.Uint16(b[6:])&0x3fff != 0 {
		return nil, nil, 0, 0, nil, false
	}
	h := int(b[0]&15) * 4
	if len(b) < h+8 {
		return nil, nil, 0, 0, nil, false
	}
	return b[12:16], b[16:20], binary.BigEndian.Uint16(b[h:]), binary.BigEndian.Uint16(b[h+2:]), b[h+8:], true
}

// openTun makes a tun device and brings it up.
func openTun(name string) (*os.File, error) {
	fd, err := unix.Open("/dev/net/tun", unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("/dev/net/tun: %w", err)
	}
	req, err := unix.NewIfreq(name)
	if err != nil {
		return nil, err
	}
	req.SetUint16(unix.IFF_TUN | unix.IFF_NO_PI)
	if err := unix.IoctlIfreq(fd, unix.TUNSETIFF, req); err != nil {
		return nil, fmt.Errorf("the tun device: %w", err)
	}
	sock, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	defer unix.Close(sock)
	if req, err = unix.NewIfreq(name); err != nil {
		return nil, err
	}
	req.SetUint32(65000)
	if err := unix.IoctlIfreq(sock, unix.SIOCSIFMTU, req); err != nil {
		return nil, fmt.Errorf("the tun device's packet size: %w", err)
	}
	if req, err = unix.NewIfreq(name); err != nil {
		return nil, err
	}
	req.SetUint16(unix.IFF_UP | unix.IFF_RUNNING)
	if err := unix.IoctlIfreq(sock, unix.SIOCSIFFLAGS, req); err != nil {
		return nil, fmt.Errorf("bring the tun device up: %w", err)
	}
	return os.NewFile(uintptr(fd), name), nil
}

// addRoute sends what goes to the prefix through the device, with src as
// the machine's own address on it ("ip route add <prefix> dev <name> src
// <src>").
func addRoute(device string, prefix netip.Prefix, src netip.Addr) error {
	ifc, err := net.InterfaceByName(device)
	if err != nil {
		return err
	}
	sock, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.NETLINK_ROUTE)
	if err != nil {
		return err
	}
	defer unix.Close(sock)
	attr := func(b []byte, kind uint16, v []byte) []byte {
		b = binary.NativeEndian.AppendUint16(b, uint16(4+len(v)))
		b = binary.NativeEndian.AppendUint16(b, kind)
		return append(b, v...) // every value is 4 bytes long
	}
	msg := []byte{unix.AF_INET, byte(prefix.Bits()), 0, 0, unix.RT_TABLE_MAIN, unix.RTPROT_STATIC, unix.RT_SCOPE_LINK, unix.RTN_UNICAST, 0, 0, 0, 0}
	msg = attr(msg, unix.RTA_DST, prefix.Masked().Addr().AsSlice())
	msg = attr(msg, unix.RTA_PREFSRC, src.AsSlice())
	msg = attr(msg, unix.RTA_OIF, binary.NativeEndian.AppendUint32(nil, uint32(ifc.Index)))
	b := binary.NativeEndian.AppendUint32(nil, uint32(16+len(msg)))
	b = binary.NativeEndian.AppendUint16(b, unix.RTM_NEWROUTE)
	b = binary.NativeEndian.AppendUint16(b, unix.NLM_F_REQUEST|unix.NLM_F_CREATE|unix.NLM_F_EXCL|unix.NLM_F_ACK)
	b = binary.NativeEndian.AppendUint32(b, 1)
	b = binary.NativeEndian.AppendUint32(b, 0)
	if err := unix.Sendto(sock, append(b, msg...), 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return err
	}
	answer := make([]byte, 4096)
	n, _, err := unix.Recvfrom(sock, answer, 0)
	if err != nil {
		return err
	}
	if n < 20 || binary.NativeEndian.Uint16(answer[4:]) != unix.NLMSG_ERROR {
		return errors.New("unreadable answer from the kernel")
	}
	if code := int32(binary.NativeEndian.Uint32(answer[16:])); code != 0 {
		return unix.Errno(-code)
	}
	return nil
}
