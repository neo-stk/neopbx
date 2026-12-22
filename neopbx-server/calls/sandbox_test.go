//go:build calls

package calls_test

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// outside is an address no test may reach: TEST-NET-1 (RFC 5737), which is
// never routed. If the sandbox had a way out, packets to it would leave
// the host; without one, sending fails at once.
const outside = "192.0.2.1"

// The guard: nothing in the sandbox can send a packet out of its network,
// so no call test can reach a real provider or a real emergency service.
func TestNothingLeavesTheSandbox(t *testing.T) {
	t.Parallel()
	s := sandbox.Get(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	n, err := s.Docker.InspectNetwork(ctx, s.Network)
	must(t, err)
	if !n.Internal {
		t.Fatalf("network %s is not internal", s.Network)
	}

	// The test process itself has no route out.
	if c, err := net.Dial("udp", outside+":5060"); err == nil {
		c.Close()
		t.Error("the test process can send to an outside address")
	} else if !strings.Contains(err.Error(), "unreachable") {
		t.Errorf("sending from the test process failed with %v, want network unreachable", err)
	}

	// Neither have NeoPBX's Asterisk and the carrier simulator.
	pbx := calls.Start(t, calls.Setup{Carrier: &carriersim.Options{}, NoEngine: true})
	for _, a := range []*sandbox.Asterisk{pbx.Asterisk, pbx.Carrier.Asterisk()} {
		out, code, err := a.Exec(ctx, "bash", "-c", "echo probe > /dev/udp/"+outside+"/5060")
		must(t, err)
		if code == 0 || !strings.Contains(out, "unreachable") {
			t.Errorf("%s can send to an outside address: status %d, %q", a.Role, code, out)
		}
	}
}

// Even an Asterisk whose emergency trunk points outside, which the harness
// refuses to write, cannot get the call out of the sandbox.
func TestEmergencyCallToAnOutsideTrunkCannotLeave(t *testing.T) {
	t.Parallel()
	s := sandbox.Get(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	mods, err := s.ModuleList(ctx)
	must(t, err)
	cfg := astconf.Defaults()
	cfg.Modules = mods
	cfg.System.ARIPassword = "test-only-ari-password"
	cfg.MusicOnHold = []astconf.MusicOnHoldClass{{Name: "default", Directory: "/var/lib/neopbx/moh/default"}}
	cfg.Devices = []astconf.Device{{ID: "a1", Extension: "201", Password: "test-only-device-a1", Transport: astconf.TransportUDP, Codecs: []string{"ulaw"}}}
	cfg.Trunks = []astconf.Trunk{{ID: "real", Mode: astconf.TrunkAddress, Host: outside, Port: 5060, Transport: astconf.TransportUDP, Codecs: []string{"alaw"}}}
	cfg.Emergency = astconf.Emergency{Countries: []string{"DE"}, Route: []astconf.EmergencyHop{{TrunkID: "real", CallerID: "+493023125100"}}}
	files, err := astconf.Render(cfg)
	must(t, err)
	conf := map[string][]byte{astconf.CustomDir + "/logger_calls.conf": []byte("full.log => notice,warning,error,verbose(3)\n")}
	for k, v := range files {
		conf[k] = v
	}
	a := sandbox.StartAsterisk(t, sandbox.AsteriskSpec{
		Role: "outside",
		Uploads: []sandbox.Upload{
			{Dir: sandbox.ConfigDir, Files: conf},
			{Dir: "/var/lib", Files: map[string][]byte{"neopbx/moh/default/music.wav": sandbox.ToneWAV(calls.MusicOnHoldTones, time.Second)}},
		},
		LogFiles: []string{"full.log"},
	})
	f := phonefarm.New(t, phonefarm.WithRegistrar(a.IP+":5060"), phonefarm.WithIP(s.IP))
	pctx := f.Context()
	phone := f.Phone("dev-a1", phonefarm.Password("test-only-device-a1"))
	must(t, phone.Register(pctx))
	dialled := time.Now()
	call, err := phone.Dial(pctx, "112")
	must(t, err)
	code, err := call.WaitFailed(pctx)
	elapsed := time.Since(dialled)
	must(t, err)
	if code < 400 {
		t.Errorf("the call got %d", code)
	}
	// The INVITE could not be sent at all: the dial failed at once. With
	// a route out it would have left and waited for an answer.
	if elapsed > 3*time.Second {
		t.Errorf("the call took %v to fail, want at once", elapsed)
	}
	waitForLogEntries(t, ctx, a, "PJSIP/112@trk-real", "Everyone is busy/congested")
}

func waitForLogEntries(t *testing.T, ctx context.Context, server *sandbox.Asterisk, entries ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	for {
		full, err := server.ReadFile(ctx, sandbox.LogDir+"/full.log")
		must(t, err)
		missing := ""
		for _, entry := range entries {
			if !strings.Contains(full, entry) {
				missing = entry
				break
			}
		}
		if missing == "" {
			return full
		}
		select {
		case <-ctx.Done():
			t.Fatalf("Asterisk did not log %q:\n%s", missing, full)
		case <-time.After(50 * time.Millisecond):
		}
	}
}
