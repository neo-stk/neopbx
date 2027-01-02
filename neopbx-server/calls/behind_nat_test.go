//go:build calls

package calls_test

import (
	"context"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/lines"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// The addresses the server names in its SIP messages and its SDP, towards
// the provider, towards a phone outside and towards a phone inside its
// local networks, read from the messages each of them received, with the
// audio of a call both ways (#156).
func TestTheServerNamesTheAddressEachSideReachesItAt(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		title   string
		outside calls.Outside
		// configure sets the NAT settings.
		configure func(p *calls.PBX, s *astconf.System)
		// streams puts the address line on TCP, the registration line on
		// TLS and the phone outside on TLS with SRTP (#2971).
		streams bool
	}{
		{"behind a NAT with the public address set", calls.BehindNAT, func(p *calls.PBX, s *astconf.System) {
			s.ExternalAddress = p.PublicIP
			s.LocalNetworks = []string{p.Sandbox.IP + "/32"}
			s.InterfaceAddresses = []netip.Addr{netip.MustParseAddr(s.HTTP.Address)}
		}, false},
		{"behind a NAT over TCP and TLS", calls.BehindNAT, func(p *calls.PBX, s *astconf.System) {
			s.ExternalAddress = p.PublicIP
			s.LocalNetworks = []string{p.Sandbox.IP + "/32"}
			s.InterfaceAddresses = []netip.Addr{netip.MustParseAddr(s.HTTP.Address)}
		}, true},
		{"with a public address of its own", calls.OwnPublicAddress, func(p *calls.PBX, s *astconf.System) {
			// What WithPublicAddress learns from the kernel of a server
			s.PublicAddress = netip.MustParseAddr(p.PublicIP)
		}, false},
		{"with its own public address set as the external one", calls.OwnPublicAddress, func(p *calls.PBX, s *astconf.System) {
			s.ExternalAddress = p.PublicIP
			s.LocalNetworks = []string{p.Sandbox.IP + "/32"}
			s.InterfaceAddresses = []netip.Addr{netip.MustParseAddr(s.HTTP.Address), netip.MustParseAddr(p.PublicIP)}
		}, false},
	} {
		t.Run(tc.title, func(t *testing.T) {
			t.Parallel()
			const caller, outside = "+493023125041", "+493023125042"
			sys := calls.Start(t, calls.Setup{
				Outside: tc.outside, Streams: tc.streams,
				Extensions: []calls.Extension{
					{ID: "alice", Number: "201", Name: "Alice Example", DepartmentID: "d1", OutboundCallerID: caller, Devices: []calls.Device{{ID: "a1"}}},
					{ID: "bob", Number: "202", Name: "Bob Example", DepartmentID: "d1", Devices: []calls.Device{{ID: "b1", Offline: true, SRTP: tc.streams}}},
				},
				// UseSDPForRTP: the provider sends its audio where the SDP
				// says, and not back to where ours comes from
				Carrier:      &carriersim.Options{Phones: []carriersim.Phone{{User: "outside", Number: outside}}, UseSDPForRTP: true},
				PhoneTimeout: 20 * time.Second,
				Configure: func(p *calls.PBX, cfg *astconf.Config) error {
					tc.configure(p, &cfg.System)
					for i := range cfg.Trunks {
						if tr := &cfg.Trunks[i]; tc.streams && tr.ID == calls.TrunkRegistration {
							tr.Transport, tr.Port = astconf.TransportTLS, 5061
						} else if tc.streams {
							tr.Transport = astconf.TransportTCP
						}
					}
					return nil
				},
				Routing: func(p *calls.PBX) *engine.Routing {
					r := calls.SimRouting(p, map[string]string{carriersim.AddressDID(1): "alice", carriersim.RegistrationDID(1): "alice"})
					r.Outbound[0].TrunkIDs = []string{calls.TrunkAddress}
					return r
				},
			})
			ctx := sys.Context()
			carrier := sys.Carrier.Asterisk()
			_, err := carrier.CLI(ctx, "pjsip set logger on")
			must(t, err)

			// Bob's phone is at home: on the public network, registered at
			// the public address
			home := phonefarm.New(t, phonefarm.WithRegistrar(sys.PublicIP+":5060"), phonefarm.WithIP(sys.Public.IP), phonefarm.WithTimeout(20*time.Second))
			bob := home.Phone(astconf.DeviceEndpoint("b1"), phonefarm.Password(sys.DevicePassword("b1")), phonefarm.Tone(phonefarm.Tones[3]),
				phonefarm.Configure(func(c *phonefarm.Config) {
					if tc.streams {
						c.Transport, c.TLSConfig, c.Registrar, c.Media = phonefarm.TLS, sys.TLSConfig(), sys.PublicIP+":5061", phonefarm.SDESSRTP
					}
				}))
			must(t, bob.Register(ctx))
			must(t, sys.WaitOnline(ctx, "b1"))
			alice := sys.Phone("a1")
			far, err := sys.Carrier.RegisterPhone(ctx, home, "outside", phonefarm.Tone(phonefarm.Tones[4]))
			must(t, err)
			must(t, sys.Carrier.WaitRegistered(ctx, carriersim.RegistrationUser))

			call := func(name string, from, to *phonefarm.Phone, number string) {
				t.Helper()
				ctx := sys.Context()
				out, err := from.Dial(ctx, number)
				must(t, err)
				in, err := to.WaitCall(ctx)
				must(t, err)
				must(t, in.Answer(ctx))
				must(t, out.WaitAnswered(ctx))
				// Each way for longer than a tone's start, twice
				for range 2 {
					if err := in.HearsOnly(ctx, from.Tone()); err != nil {
						t.Errorf("%s: the called side: %v", name, err)
					}
					if err := out.HearsOnly(ctx, to.Tone()); err != nil {
						t.Errorf("%s: the caller: %v", name, err)
					}
				}
				must(t, out.Hangup(ctx))
				must(t, in.WaitEnded(ctx))
				sys.AssertIdle(ctx)
			}
			call("inside to the provider", alice, far, carriersim.National(outside))
			call("the provider to inside", far, alice, carriersim.AddressDID(1))
			call("the provider to inside on the registration", far, alice, carriersim.RegistrationDID(1))
			call("outside to the provider", bob, far, carriersim.National(outside))
			call("inside to outside", alice, bob, "202")
			call("outside to inside", bob, alice, "201")

			private := sys.Asterisk.IP
			// The line may have signed in before the provider wrote down what it
			// gets. It signs in again then
			var log string
			for again := false; ; time.Sleep(500 * time.Millisecond) {
				log, err = carrier.ReadFile(ctx, sandbox.LogDir+"/carrier.log")
				must(t, err)
				if slices.ContainsFunc(asteriskReceived(log, sys.PublicIP), func(m string) bool { return strings.HasPrefix(m, "REGISTER ") }) {
					break
				}
				must(t, ctx.Err())
				if !again {
					again = true
					_, err = sys.Asterisk.CLI(ctx, "pjsip send register "+astconf.TrunkEndpoint(calls.TrunkRegistration))
					must(t, err)
				}
			}
			// From and P-Asserted-Identity carry the public address for
			// everybody (#277, #2973)
			if tc.streams {
				for _, over := range []string{"from TCP:" + sys.PublicIP + ":", "from TLS:" + sys.PublicIP + ":"} {
					if !strings.Contains(log, over) {
						t.Errorf("the provider got nothing %s", over)
					}
				}
				if strings.Contains(log, "from UDP:"+sys.PublicIP+":") {
					t.Error("a line that is on TCP or TLS sent over UDP")
				}
			}
			namesOnly(t, "the provider", asteriskReceived(log, sys.PublicIP), sys.PublicIP, private, "REGISTER", "INVITE", "SIP/2.0 200 INVITE")
			namesOnly(t, "the phone outside", phoneReceived(bob.Log()), sys.PublicIP, private, "INVITE", "SIP/2.0 200 INVITE")
			namesOnly(t, "the phone inside", phoneReceived(alice.Log()), private, "", "INVITE", "SIP/2.0 200 INVITE")
		})
	}
}

func init() {
	sandbox.Checks["nat"] = func(args []string) (string, error) {
		external, provider := args[0], args[1]
		system := astconf.System{ExternalAddress: external}
		view := astconf.NATView{Source: astconf.Source}
		line := pbx.LineNAT{External: external}
		var public netip.Addr
		line.NATProblem, public = view.Line(context.Background(), system, astconf.Trunk{ID: "1", Mode: astconf.TrunkAddress, Host: provider})
		line.Behind = public.IsValid()
		line.ExternalIPs, _ = view.ExternalIPs(context.Background(), system)
		seen, err := lines.SeenAddress(context.Background(), lines.Server{Host: provider, Port: 5060, Transport: "udp"})
		if err != nil {
			return "", err
		}
		line = line.SeenAt(seen)
		return strings.TrimSpace(line.Kind + " " + strings.TrimPrefix(line.Address.String(), "invalid IP")), nil
	}
}

// The check of the external address, run on a machine that is behind a NAT:
// it knows the machine's own address from the kernel and the public one from
// the answer of the line's provider (#156).
func TestTheCheckSeesTheExternalAddressIsMissingOrWrong(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	host, err := sandbox.Get(t).NATHost(ctx, []int{5060}, nil)
	t.Cleanup(func() { _ = host.Close(context.Background()) })
	must(t, err)
	provider := carriersim.Start(t, carriersim.Options{Sandbox: host.Public})
	for _, tc := range []struct{ external, want string }{
		{"", astconf.NATExternalMissing + " " + host.PublicIP},
		{"203.0.113.99", astconf.NATExternalWrong + " " + host.PublicIP},
		{"192.168.200.7", astconf.NATExternalPrivate + " 192.168.200.7"},
		{host.PublicIP, ""},
	} {
		got, err := host.Run(ctx, "nat", tc.external, provider.IP())
		must(t, err)
		if got != tc.want {
			t.Errorf("external address %q: the check says %q, want %q", tc.external, got, tc.want)
		}
	}
}

// asteriskReceived returns the SIP messages an Asterisk with its SIP logger
// on received from an address.
func asteriskReceived(log, from string) []string {
	var out []string
	for _, b := range strings.Split(strings.ReplaceAll(log, "\r", ""), "<--- ")[1:] {
		if head, body, _ := strings.Cut(b, "\n"); strings.HasPrefix(head, "Received SIP") && strings.Contains(head, ":"+from+":") {
			// The next line of the log starts with its time in brackets
			body, _, _ = strings.Cut(body, "\n[")
			out = append(out, strings.TrimSpace(body))
		}
	}
	return out
}

var reTraced = regexp.MustCompile(`(?m)^.*sip: (received|sent) over .*\n((?:    .*\n?)*)`)

// phoneReceived returns the SIP messages a phone of the farm received.
func phoneReceived(log string) []string {
	var out []string
	for _, m := range reTraced.FindAllStringSubmatch(log, -1) {
		if m[1] == "received" {
			out = append(out, strings.ReplaceAll(strings.TrimSpace(m[2]), "\n    ", "\n"))
		}
	}
	return out
}

var (
	reVia     = regexp.MustCompile(`(?mi)^Via: *SIP/2\.0/\w+ +([^\s;:]+)`)
	reContact = regexp.MustCompile(`(?mi)^Contact: *(?:"[^"]*" *)?<sip:(?:[^@>]*@)?([^>;:]+)`)
	reMedia   = regexp.MustCompile(`(?m)^c=IN IP4 (\S+)`)
	reCSeq    = regexp.MustCompile(`(?mi)^CSeq: *\d+ (\w+)`)
)

// namesOnly checks the server's messages one side received: Via of a
// request, Contact and the SDP name want, and no line at all names never,
// unless it is empty. kinds are messages that must be among them: a request by its method,
// an answer as "SIP/2.0 <code> <method>".
func namesOnly(t *testing.T, who string, messages []string, want, never string, kinds ...string) {
	t.Helper()
	seen := map[string]bool{}
	for _, m := range messages {
		start, _, _ := strings.Cut(m, "\n")
		method := ""
		if f := reCSeq.FindStringSubmatch(m); f != nil {
			method = f[1]
		}
		request := !strings.HasPrefix(start, "SIP/2.0")
		kind := method
		if !request {
			kind = start[:min(len("SIP/2.0 200"), len(start))] + " " + method
		}
		check := func(what string, re *regexp.Regexp, must bool) {
			f := re.FindStringSubmatch(m)
			if f == nil {
				if must {
					t.Errorf("%s got a %s without %s:\n%s", who, kind, what, m)
				}
				return
			}
			if f[1] != want {
				t.Errorf("%s got a %s with %s in %s, want %s:\n%s", who, kind, f[1], what, want, m)
			}
		}
		sdp := strings.Contains(m, "\nm=audio")
		if request {
			check("Via", reVia, true)
		}
		if request && (method == "INVITE" || method == "REGISTER") || !request && method == "INVITE" && sdp {
			check("Contact", reContact, true)
		}
		if sdp {
			check("the SDP", reMedia, true)
		}
		for _, l := range strings.Split(m, "\n") {
			if never != "" && strings.Contains(l, never) {
				t.Errorf("%s got a %s that names %s: %s", who, kind, never, l)
			}
		}
		if request || sdp {
			seen[kind] = true
		}
	}
	for _, k := range kinds {
		if !seen[k] {
			t.Errorf("%s got no %s among %d messages", who, k, len(messages))
		}
	}
}
