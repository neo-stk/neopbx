package gateway

import (
	"net"
	"net/netip"
	"syscall"
)

// sendFrom sends a datagram from the address and port of c, over a socket
// that lives for this one message. Linux counts a datagram against its
// socket until it is on its way, so with one each no message waits for
// another. The loops that read the tunnel and the phones rely on that.
//
// For IPv4 it is an IPv6 socket that sends over IPv4. What arrives on the
// port goes on to c, since Linux gives an IPv4 datagram to an IPv4 socket
// first. For a phone on IPv6, and without IPv6 in the kernel, there is no
// such order: a message can arrive at the short-lived socket, and the phone
// sends it again.
//
// An error that is an ownSocketError came before the message was sent.
func sendFrom(c *net.UDPConn, to netip.AddrPort, b []byte) error {
	at := c.LocalAddr().(*net.UDPAddr).AddrPort()
	if to.Addr().Is6() {
		own, err := listenUDPShared(netip.AddrPortFrom(netip.IPv6Unspecified(), at.Port()))
		if err != nil {
			return ownSocketError{err}
		}
		defer own.Close()
		_, err = own.WriteToUDPAddrPort(b, to)
		return err
	}
	const kind = syscall.SOCK_DGRAM | syscall.SOCK_NONBLOCK | syscall.SOCK_CLOEXEC
	addr := func(a netip.AddrPort) syscall.Sockaddr {
		if a.Addr() == netip.IPv4Unspecified() {
			a = netip.AddrPortFrom(netip.IPv6Unspecified(), a.Port())
		}
		return &syscall.SockaddrInet6{Port: int(a.Port()), Addr: a.Addr().As16()}
	}
	six := true
	fd, err := syscall.Socket(syscall.AF_INET6, kind, 0)
	if err != nil {
		six = false
		addr = func(a netip.AddrPort) syscall.Sockaddr {
			return &syscall.SockaddrInet4{Port: int(a.Port()), Addr: a.Addr().As4()}
		}
		if fd, err = syscall.Socket(syscall.AF_INET, kind, 0); err != nil {
			return ownSocketError{err}
		}
	}
	defer syscall.Close(fd)
	if six {
		if err := syscall.SetsockoptInt(fd, syscall.IPPROTO_IPV6, syscall.IPV6_V6ONLY, 0); err != nil {
			return ownSocketError{err}
		}
	}
	if err := setReuseAddr(uintptr(fd)); err != nil {
		return ownSocketError{err}
	}
	if err := syscall.Bind(fd, addr(netip.AddrPortFrom(at.Addr().Unmap(), at.Port()))); err != nil {
		return ownSocketError{err}
	}
	return syscall.Sendto(fd, b, 0, addr(to))
}
