//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// Two lines at a provider known by name, on the server's own service: one it
// recognises by the provider's address and one that registers. Alice has a
// number on each.
func startNamedLines(t *testing.T, prefix string, change func(*calls.Setup)) (s *namedServer, address, register string) {
	t.Helper()
	address, register = "address."+prefix+".line-names.invalid", "register."+prefix+".line-names.invalid"
	s = &namedServer{t: t, dir: t.TempDir()}
	s.routing = func() *engine.Routing {
		return calls.SimRouting(s.sys, map[string]string{carriersim.AddressDID(1): "alice", carriersim.RegistrationDID(1): "alice"})
	}
	setup := calls.Setup{
		NoEngine: true, PhoneTimeout: 5 * time.Minute, Names: map[string]string{address: "4", register: "4"},
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice Example", DepartmentID: "d1", OutboundCallerID: namedCaller, Devices: []calls.Device{{ID: "a1"}}},
			{ID: "bob", Number: "202", Name: "Bob Example", DepartmentID: "d1", Devices: []calls.Device{{ID: "b1"}}},
		},
		Carrier: &carriersim.Options{Phones: []carriersim.Phone{{User: "outside", Number: namedOutside}}},
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			for i := range cfg.Trunks {
				if tr := &cfg.Trunks[i]; tr.ID == calls.TrunkRegistration {
					tr.Host = register
				} else {
					tr.Host, tr.Port = address, 0
				}
			}
			return nil
		},
	}
	if change != nil {
		change(&setup)
	}
	s.sys = calls.Start(t, setup)
	s.names = s.sys.NameServer
	s.model = pbx.Model{Asterisk: s.sys.Config}
	files, err := astconf.Render(s.sys.Config)
	must(t, err)
	_, err = astconf.Apply(context.Background(), s.dir, files, nil, astconf.Options{})
	must(t, err)
	s.far, err = s.sys.Carrier.RegisterPhone(s.sys.Context(), s.sys.Farm, "outside", phonefarm.Tone(phonefarm.Tones[4]))
	must(t, err)
	return s, address, register
}

// in places a call from outside to Alice's number and listens both ways.
func (s *namedServer) in(when, did string) {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	to := s.sys.Phone("a1")
	out, err := s.far.Dial(ctx, did)
	must(s.t, err)
	in, err := to.WaitCall(ctx)
	if err != nil {
		s.t.Errorf("%s: a call to %s does not ring: %v", when, did, err)
		return
	}
	must(s.t, in.Answer(ctx))
	must(s.t, out.WaitAnswered(ctx))
	if err := in.HearsOnly(ctx, s.far.Tone()); err != nil {
		s.t.Errorf("%s: the phone called at %s hears: %v", when, did, err)
	}
	if err := out.HearsOnly(ctx, to.Tone()); err != nil {
		s.t.Errorf("%s: the caller of %s hears: %v", when, did, err)
	}
	must(s.t, out.Hangup(ctx))
	must(s.t, in.WaitEnded(ctx))
}

// registered waits until the line that registers has done so since Asterisk or its settings were
// loaded last. The provider alone does not tell: it keeps the registration from before, and what it
// calls there does not reach the line any more.
func (s *namedServer) registered() {
	s.t.Helper()
	waitRegistration(s.t, s.sys, astconf.TrunkEndpoint(calls.TrunkRegistration), "Registered")
	must(s.t, s.sys.Carrier.WaitRegistered(s.sys.Context(), carriersim.RegistrationUser))
}

// restarted restarts Asterisk and waits until the phones are back.
func (s *namedServer) restarted(server bool) {
	s.t.Helper()
	ctx := s.sys.Context()
	must(s.t, s.sys.Asterisk.Restart(ctx))
	if server {
		s.connected()
	}
	for _, id := range []string{"a1", "b1"} {
		must(s.t, s.sys.Phone(id).Register(ctx))
		must(s.t, s.sys.WaitOnline(ctx, id))
	}
	// The server and Asterisk's own check of the lines
	time.Sleep(2 * time.Second)
}

// askedBy are the names an Asterisk asked the test's name server for.
func (s *namedServer) askedBy(ast *sandbox.Asterisk) (out []sandbox.Question) {
	for _, q := range s.names.Asked() {
		if q.From == ast.IP {
			out = append(out, q)
		}
	}
	return out
}

// Lines at a name need no name server in Asterisk: calls in and out and
// emergency calls work with a silent one over a reload, a restart of
// Asterisk, in the failsafe and over a restart of the server, and Asterisk
// itself asks for none of the names (#2991).
func TestALineAtANameNeedsNoNameServerInAsterisk(t *testing.T) {
	t.Parallel()
	s, _, _ := startNamedLines(t, "silent", nil)
	s.start()
	s.restarted(true)
	before := len(s.askedBy(s.sys.Asterisk))
	all := func(when string) {
		t.Helper()
		s.in(when, carriersim.AddressDID(1))
		s.emergency(when, true)
		s.outside(when)
	}
	all("DNS works")

	s.names.Silence(true)
	if took := s.reload("Silent Name Server"); took > 5*time.Second {
		t.Errorf("a reload took %s while the name server is silent", took)
	}
	all("a reload in silence")
	s.restarted(true)
	all("Asterisk's restart in silence")

	s.svc.Stop()
	s.emergency("the failsafe in silence", true)
	s.restarted(false)
	s.emergency("Asterisk's restart in the failsafe", true)
	_, err := s.sys.Asterisk.CLI(s.sys.Context(), "module reload "+astconf.ModuleNames)
	must(t, err)
	s.emergency("a reload by hand in the failsafe", true)

	s.start()
	all("the server's restart in silence")
	s.registered()
	s.in("the line that registers", carriersim.RegistrationDID(1))
	if asked := s.askedBy(s.sys.Asterisk); len(asked) != before {
		t.Errorf("Asterisk asked for %v itself", asked[before:])
	}
}

// Without any answer since the first start, calls in on both lines work
// within a minute of the first one (#2991).
func TestALineAtANameWorksSoonAfterTheFirstAnswer(t *testing.T) {
	t.Parallel()
	s, _, _ := startNamedLines(t, "first", nil)
	s.names.Silence(true)
	s.start()
	s.restarted(true)
	s.call("nothing is known", s.sys.Phone("b1"), "202")

	s.names.Silence(false)
	back := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	for {
		out, err := s.sys.Asterisk.CLI(ctx, "pjsip show identifies")
		must(t, err)
		if strings.Contains(out, s.sys.Carrier.IP()) {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	known := time.Since(back)
	time.Sleep(2 * time.Second) // the server has Asterisk ask the provider
	s.in("the first answer", carriersim.AddressDID(1))
	s.emergency("the first answer", true)
	s.outside("the first answer")
	s.registered()
	s.in("the first answer, registered", carriersim.RegistrationDID(1))
	t.Logf("the provider is recognised %s after DNS came back", known.Round(100*time.Millisecond))
	if known > time.Minute {
		t.Errorf("the provider is recognised %s after DNS came back", known)
	}
}

// A line's requests go only to the addresses the server checked: a name that
// leads to the server itself later changes nothing for Asterisk, neither in
// what it sends nor at a reload or a restart.
func TestALinesRequestsGoOnlyWhereTheServerChecked(t *testing.T) {
	t.Parallel()
	s, address, register := startNamedLines(t, "checked", nil)
	s.start()
	s.registered()
	ctx := s.sys.Context()
	_, err := s.sys.Asterisk.CLI(ctx, "pjsip set logger on")
	must(t, err)
	refused := []string{"127.0.0.1", s.sys.Asterisk.IP}
	s.names.Set(address, netip.MustParseAddr(refused[0]))
	s.names.Set(register, netip.MustParseAddr(refused[1]))
	s.names.Serve("_sip._udp."+address, net.SRV{Target: register, Port: 5060})
	time.Sleep(3 * time.Second) // the server looks every second
	send := func(when string) {
		t.Helper()
		s.emergency(when, true)
		s.outside(when)
		for _, id := range []string{calls.TrunkAddress, calls.TrunkRegistration} {
			_, err := s.sys.Asterisk.CLI(ctx, "pjsip qualify "+astconf.TrunkEndpoint(id))
			must(t, err)
		}
		_, err := s.sys.Asterisk.CLI(ctx, "pjsip send register "+astconf.TrunkEndpoint(calls.TrunkRegistration))
		must(t, err)
	}
	send("the names lead here")
	_, err = s.sys.Asterisk.CLI(ctx, "module reload res_pjsip.so")
	must(t, err)
	send("after a reload")
	time.Sleep(2 * time.Second)
	log, err := s.sys.Asterisk.ReadFile(ctx, sandbox.LogDir+"/full.log")
	must(t, err)
	sent := 0
	for _, line := range strings.Split(log, "\n") {
		if !strings.Contains(line, "Transmitting SIP request") {
			continue
		}
		sent++
		for _, ip := range refused {
			if strings.Contains(line, ":"+ip+":") {
				t.Errorf("Asterisk sent a request to %s: %s", ip, line)
			}
		}
	}
	if sent == 0 {
		t.Error("the log shows no request at all")
	}

	// The next apply takes the lines out: nothing leads there either
	s.reload("Lines Out")
	if out := s.svc.LeftOut(); len(out) != 2 {
		t.Errorf("the lines left out are %v, want both", out)
	}
}

// Lookups for names that are no line's wait in a queue with a bound. One that
// finds it full has an answer at once, also the STUN server's, which Asterisk
// looks up again and again, and Asterisk goes on. It says nothing about the
// name: the lines' names keep their addresses, and a name that got such an
// answer works as soon as a line has it (#2991).
func TestALookupThatFindsTheQueueFullHasAnAnswer(t *testing.T) {
	t.Parallel()
	const stun, later, contacts, bound = "stun.full.other-names.invalid", "later.full.line-names.invalid", 200, 400
	others, err := sandbox.ServeNames(map[string][]netip.Addr{stun: {netip.MustParseAddr("192.0.2.1")}})
	must(t, err)
	t.Cleanup(func() { _ = others.Close() })
	s, _, _ := startNamedLines(t, "full", func(setup *calls.Setup) {
		configure := setup.Configure
		setup.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
			cfg.System.STUNServer = stun
			return configure(p, cfg)
		}
	})
	s.names.Set(later, netip.MustParseAddr(s.sys.Carrier.IP()))
	s.start()
	ctx := s.sys.Context()
	cli := func(command string) string {
		t.Helper()
		out, err := s.sys.Asterisk.CLI(ctx, command)
		must(t, err)
		return out
	}
	// ask has Asterisk look up the names of some of the contacts
	ask := func(from, to int) {
		t.Helper()
		_, _, err := s.sys.Asterisk.Exec(ctx, "sh", "-c", fmt.Sprintf(`PATH="$PATH:/opt/neopbx/asterisk/sbin"; i=%d
			while [ $i -lt %d ]; do asterisk -rx "pjsip qualify other-$i" >/dev/null 2>&1 & i=$((i+1)); [ $((i %% 20)) -eq 0 ] && wait; done; wait`, from, to))
		must(t, err)
	}
	full := func(when string) {
		t.Helper()
		ask(0, 5) // for the lookups that ended by now
		m := regexp.MustCompile(`neopbx/names-system +\d+ +(\d+)`).FindStringSubmatch(cli("core show taskprocessors"))
		if m == nil {
			t.Fatalf("%s: Asterisk has no queue for other names", when)
		}
		// Threads that ask at the same moment may each add one more
		if n, _ := strconv.Atoi(m[1]); n > bound+10 || n < bound-1 {
			t.Fatalf("%s: %d lookups wait, want about %d", when, n, bound)
		}
	}
	var conf strings.Builder
	contact := func(id, host string) {
		fmt.Fprintf(&conf, "[%s]\ntype=aor\nqualify_frequency=0\ncontact=sip:x@%s\n\n[%s]\ntype=endpoint\naors=%s\ncontext=none\ndisallow=all\nallow=alaw\n\n", id, host, id, id)
	}
	contact("later", later)
	for i := range contacts {
		id := fmt.Sprintf("other-%d", i)
		others.Set(id+".full.other-names.invalid", netip.MustParseAddr("192.0.2.1"))
		contact(id, id+".full.other-names.invalid")
	}
	must(t, s.sys.Asterisk.Put(ctx, sandbox.Upload{Dir: sandbox.ConfigDir, Files: map[string][]byte{"custom/pjsip_other_names.conf": []byte(conf.String())}}))
	cli("module reload res_pjsip.so")

	// The answer holds for 5 seconds; Asterisk asks again 2 seconds later
	cli("rtp resolve stun hostname")
	for !slices.Contains(others.Asked(), sandbox.Question{From: s.sys.Asterisk.IP, Name: stun, Kind: "A"}) {
		must(t, ctx.Err())
		time.Sleep(20 * time.Millisecond)
	}
	again := time.Now().Add(9 * time.Second)
	others.Silence(true)
	ask(0, contacts)
	full("before the STUN server's name is looked up again")
	if left := time.Until(again); left < 3*time.Second {
		t.Fatalf("the queue was full %s before the next lookup, too late for it", left-2*time.Second)
	}
	s.emergency("the queue is full", true)
	for time.Now().Before(again) {
		full("while the STUN server's name is looked up again")
	}
	cli("rtp resolve stun hostname")
	cli("pjsip qualify later")
	s.emergency("lookups found the queue full", true)

	carrier := s.sys.Carrier.Asterisk()
	_, err = carrier.CLI(ctx, "pjsip set logger on")
	must(t, err)
	s.mu.Lock()
	s.model.Asterisk.Trunks = slices.Clone(s.model.Asterisk.Trunks)
	for i := range s.model.Asterisk.Trunks {
		s.model.Asterisk.Trunks[i].Host = later
	}
	s.mu.Unlock()
	s.reload("Later Name")
	s.emergency("a line at a name that found the queue full", true)
	full("at the end")
	log, err := carrier.ReadFile(ctx, sandbox.LogDir+"/carrier.log")
	must(t, err)
	if !strings.Contains(log, "INVITE sip:112@"+later) {
		t.Error("the provider got no emergency call at the new name")
	}
}

// The servers of a line's SRV records keep their order, and a call goes on
// to the next one when the first is dead, an emergency call too.
func TestACallGoesOnToTheNextServerOfALinesName(t *testing.T) {
	t.Parallel()
	const live = "live.next.line-names.invalid"
	s, address, _ := startNamedLines(t, "next", func(setup *calls.Setup) {
		setup.Names[live] = "4"
		setup.Streams = true
		configure := setup.Configure
		setup.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
			err := configure(p, cfg)
			for i := range cfg.Trunks {
				if cfg.Trunks[i].ID == calls.TrunkAddress {
					cfg.Trunks[i].Transport = astconf.TransportTCP
				}
			}
			return err
		}
	})
	// The first server refuses connections: it is the test process
	const dead = "dead.next.line-names.invalid"
	s.names.Set(dead, netip.MustParseAddr(s.sys.Sandbox.IP))
	s.names.Serve("_sip._tcp."+address, net.SRV{Target: live, Port: 5060, Priority: 20, Weight: 5}, net.SRV{Target: dead, Port: 5999, Priority: 10, Weight: 5})
	routing := s.routing
	s.routing = func() *engine.Routing {
		r := routing()
		r.Outbound[0].TrunkIDs = []string{calls.TrunkAddress}
		return r
	}
	s.start()
	carrier := s.sys.Carrier.Asterisk()
	_, err := carrier.CLI(s.sys.Context(), "pjsip set logger on")
	must(t, err)
	s.emergency("the first server is dead", true)
	s.outside("the first server is dead")
	s.in("the first server is dead", carriersim.AddressDID(1))
	s.svc.Stop()
	s.emergency("the first server is dead, the failsafe", true)
	log, err := carrier.ReadFile(s.sys.Context(), sandbox.LogDir+"/carrier.log")
	must(t, err)
	if !strings.Contains(log, "from TCP:"+s.sys.Asterisk.IP+":") {
		t.Error("the provider got nothing over TCP")
	}
}

// A server the provider takes out of its SRV records is gone for Asterisk with
// the next file, though the host name stays: the calls go to the host's own
// address. A file the module cannot use fails every reload and changes nothing.
func TestALineLeavesTheServersItsProviderTookAway(t *testing.T) {
	t.Parallel()
	const gone = "gone.leaves.line-names.invalid"
	s, address, _ := startNamedLines(t, "leaves", nil)
	s.names.Set(gone, netip.MustParseAddr("192.0.2.1"))
	s.names.Serve("_sip._udp."+address, net.SRV{Target: gone, Port: 5060})
	routing := s.routing
	s.routing = func() *engine.Routing {
		r := routing()
		r.Outbound[0].TrunkIDs = []string{calls.TrunkAddress}
		return r
	}
	s.start()
	ctx := s.sys.Context()
	inAsterisk := func() string {
		t.Helper()
		got, err := s.sys.Asterisk.ReadFile(ctx, sandbox.ConfigDir+"/"+astconf.FileNames)
		must(t, err)
		return string(got)
	}
	const record = "srv = _sip._udp."
	if !strings.Contains(inAsterisk(), record) {
		t.Fatal("Asterisk never had the SRV records")
	}
	s.names.Serve("_sip._udp." + address)
	for strings.Contains(inAsterisk(), record) {
		must(t, ctx.Err())
		time.Sleep(200 * time.Millisecond)
	}
	// Asterisk's last check went to the server that is gone, the next one of
	// its own is up to a minute away (#3024)
	changed := time.Now()
	for reachable := false; !reachable; {
		out, err := s.sys.Asterisk.CLI(ctx, "pjsip show contacts")
		must(t, err)
		reachable = pbx.ParseContactLines(out)[astconf.TrunkEndpoint(calls.TrunkAddress)].Status == "Avail"
		if time.Since(changed) > 15*time.Second {
			t.Fatal("the line is still unreachable 15 seconds after the change")
		}
		time.Sleep(100 * time.Millisecond)
	}
	s.outside("the provider took its SRV records away")

	whole := inAsterisk()
	put := func(content string) {
		t.Helper()
		must(t, s.sys.Asterisk.Put(ctx, sandbox.Upload{Dir: sandbox.ConfigDir, Files: map[string][]byte{astconf.FileNames: []byte(content)}}))
	}
	reload := func(when string, works bool) {
		t.Helper()
		out, err := s.sys.Asterisk.CLI(ctx, "module reload "+astconf.ModuleNames)
		must(t, err)
		if strings.Contains(out, "reloaded successfully") != works {
			t.Errorf("%s: %q, want it to work: %v", when, out, works)
		}
	}
	put(strings.Replace(whole, "complete = yes", "", 1))
	reload("half a file", false)
	reload("half a file, once more", false)
	s.outside("half a file")
	put(whole)
	reload("the whole file again", true)
}

// A line on TLS goes to the address the server looked up and checks the
// certificate against the provider's name: one for another name is refused.
func TestALineOnTLSChecksTheNameOfItsProvider(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		title string
		right bool
	}{{"a certificate for the name", true}, {"a certificate for the address only", false}} {
		t.Run(tc.title, func(t *testing.T) {
			t.Parallel()
			prefix := map[bool]string{true: "tls-right", false: "tls-wrong"}[tc.right]
			s, _, register := startNamedLines(t, prefix, func(setup *calls.Setup) {
				setup.Streams = true
				setup.Extensions[1].Devices[0].SRTP, setup.Extensions[1].Devices[0].Offline = true, true
				if tc.right {
					setup.StreamNames = []string{"register." + prefix + ".line-names.invalid"}
				}
				configure := setup.Configure
				setup.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
					err := configure(p, cfg)
					for i := range cfg.Trunks {
						if tr := &cfg.Trunks[i]; tr.ID == calls.TrunkRegistration {
							tr.Transport, tr.Port = astconf.TransportTLS, 5061
						}
					}
					return err
				}
			})
			routing := s.routing
			s.routing = func() *engine.Routing {
				r := routing()
				r.Outbound[0].TrunkIDs = []string{calls.TrunkRegistration}
				return r
			}
			ctx := s.sys.Context()
			carrier := s.sys.Carrier.Asterisk()
			_, err := carrier.CLI(ctx, "pjsip set logger on")
			must(t, err)
			s.start()
			s.names.Silence(true)
			must(t, s.sys.Asterisk.Restart(ctx))
			s.connected()
			must(t, s.sys.Phone("a1").Register(ctx))
			must(t, s.sys.WaitOnline(ctx, "a1"))
			if tc.right {
				// The provider still has the sign-in from before the restart
				waitRegistration(t, s.sys, astconf.TrunkEndpoint(calls.TrunkRegistration), "Registered")
				// and the server looks at the lines every 2 seconds while one is out
				_, err = s.svc.TrunkRegistrations(ctx, []string{astconf.TrunkEndpoint(calls.TrunkRegistration)})
				must(t, err)
				s.outside("over TLS")
				s.in("over TLS", carriersim.RegistrationDID(1))
				log, err := carrier.ReadFile(ctx, sandbox.LogDir+"/carrier.log")
				must(t, err)
				if !strings.Contains(log, "INVITE sip:"+carriersim.National(namedOutside)+"@"+register+":5061") {
					t.Error("the Request-URI does not name the provider")
				}
				return
			}
			time.Sleep(5 * time.Second)
			log, err := carrier.ReadFile(ctx, sandbox.LogDir+"/carrier.log")
			must(t, err)
			if strings.Contains(log, "from TLS:"+s.sys.Asterisk.IP+":") {
				t.Error("the line sent a request to a server whose certificate is not for its name")
			}
			if ok, err := s.sys.Carrier.Registered(ctx, carriersim.RegistrationUser); err != nil || ok {
				t.Errorf("the line is registered: %v (%v)", ok, err)
			}
		})
	}
}
