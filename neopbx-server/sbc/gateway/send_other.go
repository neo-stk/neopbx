//go:build !linux

package gateway

import (
	"net"
	"net/netip"
)

// sendFrom sends a datagram from c. The gateway runs on Linux.
func sendFrom(c *net.UDPConn, to netip.AddrPort, b []byte) error { return sendWithin(c, to, b) }
