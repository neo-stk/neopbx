package lines

import (
	"context"
	"net"
	"strings"
	"testing"
)

// The provider's answer names the address it sees the server at, over UDP
// and TCP; an answer without one, or to another request, says nothing.
func TestTheProviderSaysWhereItSeesTheServer(t *testing.T) {
	answer := func(ask, params string) string {
		var via string
		for _, l := range strings.Split(ask, "\r\n") {
			if strings.HasPrefix(l, "Via: ") {
				via = l
			}
		}
		if !strings.HasPrefix(ask, "OPTIONS sip:127.0.0.1 SIP/2.0\r\n") || !strings.Contains(ask, ";rport\r\n") {
			t.Errorf("asked:\n%s", ask)
		}
		return "SIP/2.0 200 OK\r\n" + via + params + "\r\nContent-Length: 0\r\n\r\n"
	}
	for _, tc := range []struct{ name, transport, params, want string }{
		{"udp", "udp", "=40000;received=203.0.113.9", "203.0.113.9"},
		{"tcp", "tcp", "=40000; received=203.0.113.9", "203.0.113.9"},
		{"not said", "udp", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			port := 0
			if tc.transport == "udp" {
				c, err := net.ListenPacket("udp4", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				defer c.Close()
				port = c.LocalAddr().(*net.UDPAddr).Port
				go func() {
					buf := make([]byte, 4096)
					n, from, err := c.ReadFrom(buf)
					if err == nil {
						_, _ = c.WriteTo([]byte(answer(string(buf[:n]), tc.params)), from)
					}
				}()
			} else {
				l, err := net.Listen("tcp4", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				defer l.Close()
				port = l.Addr().(*net.TCPAddr).Port
				go func() {
					c, err := l.Accept()
					if err != nil {
						return
					}
					defer c.Close()
					buf := make([]byte, 4096)
					n, _ := c.Read(buf)
					_, _ = c.Write([]byte(answer(string(buf[:n]), tc.params)))
				}()
			}
			got, err := SeenAddress(context.Background(), Server{Host: "127.0.0.1", Port: port, Transport: tc.transport})
			if (err != nil) != (tc.want == "") || err == nil && got.String() != tc.want {
				t.Errorf("SeenAddress = %v, %v, want %q", got, err, tc.want)
			}
		})
	}
}
