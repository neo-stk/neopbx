//go:build calls

package calls_test

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// Lines that reach their provider by name, with SIP over IPv6 on (#2657): a
// name with an IPv6 address only runs over IPv6, one with both runs over
// IPv4 unless the line is set to IPv6. The registration, the calls each way
// and their audio are on that version, read from what the provider received,
// and the line's first request is on it too.
func TestALineReachesItsProviderByNameOverIPv6(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, host, addresses string
		version               astconf.IPVersion
		over6                 bool
	}{
		{"an IPv6 address only", "six.provider.invalid", "6", astconf.IPAuto, true},
		{"both", "both.provider.invalid", "46", astconf.IPAuto, false},
		{"both, set to IPv6", "chosen.provider.invalid", "46", astconf.IPv6, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const caller, outside = "+493023125043", "+493023125044"
			pbx := calls.Start(t, calls.Setup{
				IPv6:  true,
				Names: map[string]string{tc.host: tc.addresses},
				Extensions: []calls.Extension{{ID: "alice", Number: "201", Name: "Alice Example", DepartmentID: "d1", OutboundCallerID: caller,
					Devices: []calls.Device{{ID: "a1"}}}},
				Carrier:      &carriersim.Options{Phones: []carriersim.Phone{{User: "outside", Number: outside}}, UseSDPForRTP: true},
				PhoneTimeout: 20 * time.Second,
				Configure: func(p *calls.PBX, cfg *astconf.Config) error {
					cfg.System.IPv6Address = "::"
					for i := range cfg.Trunks {
						cfg.Trunks[i].Host, cfg.Trunks[i].IPVersion = tc.host, tc.version
					}
					return nil
				},
				Routing: func(p *calls.PBX) *engine.Routing {
					return calls.SimRouting(p, map[string]string{carriersim.AddressDID(1): "alice", carriersim.RegistrationDID(1): "alice"})
				},
			})
			ctx := pbx.Context()
			carrier := pbx.Carrier.Asterisk()
			from, never, media := pbx.Asterisk.IP, "["+pbx.IPv6+"]", "c=IN IP4 "+pbx.Asterisk.IP
			if tc.over6 {
				from, never, media = never, from, "c=IN IP6 "+pbx.IPv6
				// The provider sends the address line's calls to the server's
				// IPv6 address
				must(t, pbx.Carrier.ConnectPBX(ctx, pbx.IPv6, 5060))
			}
			_, err := carrier.CLI(ctx, "pjsip set logger on")
			must(t, err)
			must(t, pbx.Carrier.WaitRegistered(ctx, carriersim.RegistrationUser))
			contacts, err := carrier.CLI(ctx, "pjsip show contacts")
			must(t, err)
			if m := regexp.MustCompile(carriersim.RegistrationUser + `/sip:\S+`).FindString(contacts); !strings.Contains(m, "@"+from) {
				t.Errorf("the line registered as %s, want it at %s:\n%s", m, from, contacts)
			}
			far, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside", phonefarm.Tone(phonefarm.Tones[4]))
			must(t, err)
			alice := pbx.Phone("a1")
			for _, c := range []struct {
				name     string
				from, to *phonefarm.Phone
				number   string
			}{
				{"to the provider", alice, far, carriersim.National(outside)},
				{"from the provider", far, alice, carriersim.AddressDID(1)},
				{"from the provider on the registration", far, alice, carriersim.RegistrationDID(1)},
			} {
				ctx := pbx.Context()
				out, err := c.from.Dial(ctx, c.number)
				must(t, err)
				in, err := c.to.WaitCall(ctx)
				must(t, err)
				must(t, in.Answer(ctx))
				must(t, out.WaitAnswered(ctx))
				for range 2 {
					if err := in.HearsOnly(ctx, c.from.Tone()); err != nil {
						t.Errorf("%s: the called side: %v", c.name, err)
					}
					if err := out.HearsOnly(ctx, c.to.Tone()); err != nil {
						t.Errorf("%s: the caller: %v", c.name, err)
					}
				}
				must(t, out.Hangup(ctx))
				must(t, in.WaitEnded(ctx))
				pbx.AssertIdle(ctx)
			}
			// Asterisk has the addresses of the line's version alone, so it
			// never picks one its transport cannot send to (#3008)
			full, err := pbx.Asterisk.ReadFile(ctx, sandbox.LogDir+"/full.log")
			must(t, err)
			for _, l := range strings.Split(full, "\n") {
				if strings.Contains(l, "Unsuitable transport") {
					t.Errorf("a request of the line was not sent: %s", l)
				}
			}
			log, err := carrier.ReadFile(ctx, sandbox.LogDir+"/carrier.log")
			must(t, err)
			if wrong := asteriskReceived(log, never); len(wrong) > 0 {
				t.Errorf("%d messages came from %s, want all from %s:\n%s", len(wrong), never, from, wrong[0])
			}
			offers := 0
			for _, m := range asteriskReceived(log, from) {
				if strings.Contains(m, "\nm=audio") {
					offers++
					if !strings.Contains(m, media+"\n") {
						t.Errorf("the provider got audio at another address than %q:\n%s", media, m)
					}
				}
			}
			if offers < 3 {
				t.Errorf("the provider got %d messages with SDP from %s, want one of each of 3 calls", offers, from)
			}
		})
	}
}
