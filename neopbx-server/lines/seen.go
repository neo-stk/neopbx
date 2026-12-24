package lines

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// Server is where a line's requests go: its outbound proxy, or else its
// provider's host.
type Server struct {
	Host      string
	Port      int
	Transport string
	// Bind is the server's own address when its SIP is bound to one.
	Bind string
}

// seenWait is how long SeenAddress waits for the provider.
const seenWait = 3 * time.Second

var errNotSaid = errors.New("lines: the provider did not say where the request came from")

// SeenAddress asks the line's own provider at which IPv4 address it sees
// this server: every SIP server writes the address a request came from into
// its answer (Via's received, RFC 3261 18.2.1) when it is not the one the
// request names, as behind a NAT. It sends one OPTIONS request, the same
// question Asterisk asks the provider all the time, over the line's
// transport. No other service is asked, and nothing is set from the answer.
func SeenAddress(ctx context.Context, to Server) (netip.Addr, error) {
	ctx, cancel := context.WithTimeout(ctx, seenWait)
	defer cancel()
	host, port := to.Host, to.Port
	if port == 0 {
		port = 5060
		service, proto := "sip", "udp"
		switch to.Transport {
		case "tcp":
			proto = "tcp"
		case "tls":
			service, proto, port = "sips", "tcp", 5061
		}
		if net.ParseIP(host) == nil {
			if _, srv, err := net.DefaultResolver.LookupSRV(ctx, service, proto, host); err == nil && len(srv) > 0 {
				host, port = strings.TrimSuffix(srv[0].Target, "."), int(srv[0].Port)
			}
		}
	}
	network := "udp4"
	d := net.Dialer{}
	if to.Transport != "udp" {
		network = "tcp4"
		if to.Bind != "" {
			d.LocalAddr = &net.TCPAddr{IP: net.ParseIP(to.Bind)}
		}
	} else if to.Bind != "" {
		d.LocalAddr = &net.UDPAddr{IP: net.ParseIP(to.Bind)}
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	var c net.Conn
	var err error
	if to.Transport == "tls" {
		c, err = (&tls.Dialer{NetDialer: &d, Config: &tls.Config{ServerName: to.Host, MinVersion: tls.VersionTLS12}}).DialContext(ctx, network, addr)
	} else {
		c, err = d.DialContext(ctx, network, addr)
	}
	if err != nil {
		return netip.Addr{}, err
	}
	defer c.Close()
	deadline, _ := ctx.Deadline()
	_ = c.SetDeadline(deadline)
	var id [12]byte
	_, _ = rand.Read(id[:])
	branch := "z9hG4bK" + hex.EncodeToString(id[:])
	uri := to.Host
	if strings.Contains(uri, ":") {
		uri = "[" + uri + "]"
	}
	ask := fmt.Sprintf("OPTIONS sip:%s SIP/2.0\r\nVia: SIP/2.0/%s %s;branch=%s;rport\r\nMax-Forwards: 70\r\nFrom: <sip:neopbx@%s>;tag=%s\r\nTo: <sip:%s>\r\n"+
		"Call-ID: %s\r\nCSeq: 1 OPTIONS\r\nContact: <sip:neopbx@%s>\r\nContent-Length: 0\r\n\r\n",
		uri, strings.ToUpper(to.Transport), c.LocalAddr(), branch, uri, branch[7:15], uri, branch[7:], c.LocalAddr())
	if _, err := io.WriteString(c, ask); err != nil {
		return netip.Addr{}, err
	}
	if to.Transport == "udp" {
		// UDP may lose the question
		done := make(chan struct{})
		defer close(done)
		go func() {
			for _, wait := range []time.Duration{500 * time.Millisecond, time.Second} {
				select {
				case <-done:
					return
				case <-time.After(wait):
					_, _ = io.WriteString(c, ask)
				}
			}
		}()
	}
	r := bufio.NewReader(io.LimitReader(c, 64<<10))
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return netip.Addr{}, errors.Join(errNotSaid, err)
		}
		name, value, _ := strings.Cut(strings.TrimSpace(line), ":")
		if name = strings.ToLower(strings.TrimSpace(name)); name != "via" && name != "v" || !strings.Contains(value, branch) {
			continue
		}
		for _, p := range strings.Split(value, ";") {
			if k, v, ok := strings.Cut(strings.TrimSpace(p), "="); ok && strings.EqualFold(k, "received") {
				a, err := netip.ParseAddr(strings.Trim(v, `[]" `))
				return a.Unmap(), err
			}
		}
		return netip.Addr{}, errNotSaid
	}
}
