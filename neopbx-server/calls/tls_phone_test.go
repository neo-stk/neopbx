//go:build calls

package calls_test

import (
	"crypto/tls"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// A desk phone on SIP over TLS has a certificate of its own that nobody
// knows. Its calls reach it all the same, also with the NAT helpers off: over
// the connection it registered with, never over one Asterisk opens to it and
// whose certificate it would refuse (#110).
func TestAPhoneWithItsOwnCertificateIsCalledOverItsConnection(t *testing.T) {
	t.Parallel()
	own, err := certs.SelfSigned("phone.example", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, natOff := range []bool{false, true} {
		t.Run(map[bool]string{false: "NAT helpers on", true: "NAT helpers off"}[natOff], func(t *testing.T) {
			t.Parallel()
			pbx := calls.Start(t, calls.Setup{
				Extensions: []calls.Extension{
					{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1", SRTP: true, Configure: func(c *phonefarm.Config) {
						cfg := c.TLSConfig.Clone()
						cfg.Certificates = []tls.Certificate{own.TLS}
						c.TLSConfig = cfg
					}}}},
					{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1"}}},
				},
				Configure: func(_ *calls.PBX, cfg *astconf.Config) error {
					for i := range cfg.Devices {
						cfg.Devices[i].NATOff = natOff
					}
					return nil
				},
			})
			ctx := pbx.Context()
			out, err := pbx.Phone("b1").Dial(ctx, "201")
			must(t, err)
			in, err := pbx.Phone("a1").WaitCall(ctx)
			must(t, err)
			must(t, in.Answer(ctx))
			must(t, out.WaitAnswered(ctx))
			must(t, out.HearsOnly(ctx, pbx.Phone("a1").Tone()))
			must(t, out.Hangup(ctx))
			must(t, in.WaitEnded(ctx))
		})
	}
}
