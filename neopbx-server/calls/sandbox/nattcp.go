package sandbox

import (
	"encoding/binary"
	"fmt"
	"net"
	"slices"
	"sync"

	"golang.org/x/sys/unix"
)

// tcpRouter is the router's TCP side (runRouter): it rewrites the addresses
// of whole segments and leaves the connection to its two ends, as a router
// does. Segments come and go over raw sockets. The router's own kernel
// would answer a segment it has no connection for with a reset, so each port
// in use has a listening socket whose filter drops everything.
type tcpRouter struct {
	machine, public net.IP
	send            int
	toMachine       func([]byte)

	mu    sync.Mutex
	ports map[uint16]bool
}

func newTCPRouter(machine, public net.IP, ports []int, toMachine func([]byte)) (*tcpRouter, error) {
	r := &tcpRouter{machine: machine, public: public, toMachine: toMachine, ports: map[uint16]bool{}}
	for _, p := range ports {
		if err := r.open(uint16(p)); err != nil {
			return nil, err
		}
	}
	var err error
	// IPPROTO_RAW: the packets hold their IP header
	if r.send, err = unix.Socket(unix.AF_INET, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.IPPROTO_RAW); err != nil {
		return nil, fmt.Errorf("the router's raw socket: %w", err)
	}
	receive, err := unix.Socket(unix.AF_INET, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.IPPROTO_TCP)
	if err != nil {
		return nil, fmt.Errorf("the router's raw socket: %w", err)
	}
	go func() {
		buf := make([]byte, 65535)
		for {
			n, _, err := unix.Recvfrom(receive, buf, 0)
			if err != nil {
				continue
			}
			r.fromOutside(buf[:n])
		}
	}()
	return r, nil
}

// open takes a port of the public address, with r.mu held or before the
// router runs.
func (r *tcpRouter) open(port uint16) error {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	drop := []unix.SockFilter{{Code: unix.BPF_RET | unix.BPF_K, K: 0}}
	if err = unix.SetsockoptSockFprog(fd, unix.SOL_SOCKET, unix.SO_ATTACH_FILTER, &unix.SockFprog{Len: 1, Filter: &drop[0]}); err == nil {
		if err = unix.Bind(fd, &unix.SockaddrInet4{Port: int(port), Addr: [4]byte(r.public)}); err == nil {
			err = unix.Listen(fd, 1)
		}
	}
	if err != nil {
		unix.Close(fd)
		return fmt.Errorf("the router's TCP port %d: %w", port, err)
	}
	r.ports[port] = true
	return nil
}

// fromMachine takes a packet the machine sent; false says it is no TCP. It
// leaves from the public address and the port it came from.
func (r *tcpRouter) fromMachine(b []byte) bool {
	h, ok := tcpHeader(b)
	if !ok {
		return false
	}
	if !slices.Equal(b[12:16], r.machine) {
		return true
	}
	port := binary.BigEndian.Uint16(b[h:])
	r.mu.Lock()
	if !r.ports[port] && r.open(port) != nil {
		r.mu.Unlock()
		return true
	}
	r.mu.Unlock()
	copy(b[12:], r.public)
	fixChecksums(b, h)
	_ = unix.Sendto(r.send, b, 0, &unix.SockaddrInet4{Addr: [4]byte(b[16:20])})
	return true
}

// fromOutside hands a segment for a port in use to the machine.
func (r *tcpRouter) fromOutside(b []byte) {
	h, ok := tcpHeader(b)
	if !ok || !slices.Equal(b[16:20], r.public) {
		return
	}
	r.mu.Lock()
	known := r.ports[binary.BigEndian.Uint16(b[h+2:])]
	r.mu.Unlock()
	if !known {
		return
	}
	copy(b[16:], r.machine)
	fixChecksums(b, h)
	r.toMachine(b)
}

// tcpHeader is where the TCP header of an unfragmented IPv4 packet begins.
func tcpHeader(b []byte) (int, bool) {
	if len(b) < 40 || b[0]>>4 != 4 || b[9] != unix.IPPROTO_TCP || binary.BigEndian.Uint16(b[6:])&0x3fff != 0 {
		return 0, false
	}
	h := int(b[0]&15) * 4
	return h, h >= 20 && len(b) >= h+20
}

// fixChecksums writes both checksums anew: between containers the kernel
// leaves TCP's for a network card that never comes.
func fixChecksums(b []byte, h int) {
	sum := func(s uint32, b []byte) uint32 {
		for i := 0; i+1 < len(b); i += 2 {
			s += uint32(binary.BigEndian.Uint16(b[i:]))
		}
		if len(b)%2 == 1 {
			s += uint32(b[len(b)-1]) << 8
		}
		for s > 0xffff {
			s = s>>16 + s&0xffff
		}
		return s
	}
	b[10], b[11], b[h+16], b[h+17] = 0, 0, 0, 0
	binary.BigEndian.PutUint16(b[10:], ^uint16(sum(0, b[:h])))
	pseudo := uint32(unix.IPPROTO_TCP) + uint32(len(b)-h)
	binary.BigEndian.PutUint16(b[h+16:], ^uint16(sum(sum(pseudo, b[12:20]), b[h:])))
}
