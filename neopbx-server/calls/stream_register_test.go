//go:build calls

package calls_test

import (
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
)

// Asterisk forgets a phone on TCP or TLS when it restarts. It grants such a phone
// a short registration, so the phone signs in again soon, also when it does not
// notice that its connection is gone; one on UDP gets the time it asks for (#3077).
func TestAPhoneOnTLSGetsAShortRegistration(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: []calls.Extension{
		{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1", SRTP: true}}},
		{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1"}}},
	}})
	ctx := pbx.Context()
	must(t, pbx.WaitOnline(ctx, "a1"))
	must(t, pbx.WaitOnline(ctx, "b1"))
	out, err := pbx.Asterisk.CLI(ctx, "database show registrar/contact")
	must(t, err)
	left := func(device string) time.Duration {
		m := regexp.MustCompile(`/registrar/contact/dev-` + device + `;.*"expiration_time":"(\d+)"`).FindStringSubmatch(out)
		if m == nil {
			t.Fatalf("no contact of %s:\n%s", device, out)
		}
		at, err := strconv.ParseInt(m[1], 10, 64)
		must(t, err)
		return time.Until(time.Unix(at, 0))
	}
	const longest = astconf.StreamRegisterSeconds * time.Second
	if tls, udp := left("a1"), left("b1"); tls > longest+time.Second || tls < longest/2 || udp < 2*longest {
		t.Errorf("registered for %s over TLS and %s over UDP", tls, udp)
	}
}
