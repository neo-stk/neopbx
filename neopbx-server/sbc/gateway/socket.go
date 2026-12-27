package gateway

import (
	"context"
	"net"
	"net/netip"
	"syscall"
	"time"
)

// listenUDPShared opens the SIP port with SO_REUSEADDR, so the socket of
// SIP plug and play can join 224.0.1.75 on the same port, and messages to
// phones leave from it (sendFrom). It takes IPv4 or IPv6, whichever the
// address is.
func listenUDPShared(at netip.AddrPort) (*net.UDPConn, error) {
	lc := net.ListenConfig{Control: func(network, address string, c syscall.RawConn) error {
		var serr error
		err := c.Control(func(fd uintptr) { serr = setReuseAddr(fd) })
		if err != nil {
			return err
		}
		return serr
	}}
	network := "udp4"
	if at.Addr().Is6() {
		network = "udp6"
	}
	pc, err := lc.ListenPacket(context.Background(), network, at.String())
	if err != nil {
		return nil, err
	}
	return pc.(*net.UDPConn), nil
}

// ownSocketError says why a message could not have a socket of its own
// (sendFrom).
type ownSocketError struct{ error }

// sendWithin sends a datagram from c, or drops it when that takes longer
// than 10 milliseconds.
func sendWithin(c *net.UDPConn, to netip.AddrPort, b []byte) error {
	_ = c.SetWriteDeadline(time.Now().Add(10 * time.Millisecond))
	_, err := c.WriteToUDPAddrPort(b, to)
	return err
}
