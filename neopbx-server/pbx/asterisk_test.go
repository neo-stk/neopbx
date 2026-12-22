//go:build asterisk

// This test runs the service against the real Asterisk image. Run it with:
//
//	go test -tags asterisk -run TestRealAsterisk ./pbx/
//
// It needs Docker and the NeoPBX Asterisk image; NEOPBX_ASTERISK_IMAGE
// names it (default neopbx-asterisk:dev), NEOPBX_TEST_DOCKER_PREFIX the
// start of the container's and the network's name (default
// neopbx-wiring-). Asterisk runs in its own
// container as the test's user, so the configuration folder and the
// control socket are shared the way the server and Asterisk share them.
// It runs on an internal Docker network of its own, which has no route
// outside; the test reaches ARI on the container's private address, so no
// port of the machine is taken.

package pbx

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/ari"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
)

func docker(args ...string) (string, error) {
	var out bytes.Buffer
	cmd := exec.Command("docker", args...)
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return out.String(), err
}

// containerSource is the server's settings source with the folders as the
// container sees them and Asterisk's HTTP server on the container's own
// private address, where the test reaches it.
type containerSource struct {
	inner *SettingsSource
	ip    netip.Addr
}

func (s containerSource) Model(ctx context.Context) (Model, error) {
	m, err := s.inner.Model(ctx)
	if err != nil {
		return m, err
	}
	sys := &m.Asterisk.System
	sys.Directories.Config = "/etc/asterisk"
	sys.Directories.Spool = "/var/spool/asterisk"
	sys.Directories.Run = "/run/asterisk"
	sys.HTTP = astconf.HTTPServer{Address: s.ip.String(), Port: 8088, AllowPrivateAddress: true}
	return m, nil
}

func TestRealAsterisk(t *testing.T) {
	image := os.Getenv("NEOPBX_ASTERISK_IMAGE")
	if image == "" {
		image = "neopbx-asterisk:dev"
	}
	if out, err := docker("image", "inspect", image); err != nil {
		t.Fatalf("image %s: %v\n%s", image, err, out)
	}
	etc, run, data := t.TempDir(), t.TempDir(), t.TempDir()
	ctl := filepath.Join(run, "asterisk.ctl")
	suffix := make([]byte, 4)
	_, _ = rand.Read(suffix)
	prefix := os.Getenv("NEOPBX_TEST_DOCKER_PREFIX")
	if prefix == "" {
		prefix = "neopbx-wiring-"
	}
	name := prefix + hex.EncodeToString(suffix)
	ip, nowhere := internalNetwork(t, name)
	ariURL := "http://" + netip.AddrPortFrom(ip, 8088).String() + "/ari"

	// Asterisk refuses to start on an empty configuration folder.
	args := []string{"create", "--name", name, "--network", name, "--ip", ip.String(),
		"--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"-e", "TZ=UTC",
		"-v", etc + ":/etc/asterisk:ro",
		"-v", run + ":/run/asterisk",
		"--tmpfs", "/var/log/asterisk:mode=1777", "--tmpfs", "/var/lib/asterisk:mode=1777",
		"--tmpfs", "/var/spool/asterisk:mode=1777", "--tmpfs", "/var/cache/asterisk:mode=1777",
		image}
	if out, err := docker(args...); err != nil {
		t.Fatalf("docker create: %v\n%s", err, out)
	}
	t.Cleanup(func() {
		if t.Failed() {
			logs, _ := docker("logs", "--tail", "100", name)
			t.Logf("container log:\n%s", logs)
		}
		_, _ = docker("rm", "-f", name)
	})
	if out, _ := docker("start", "-a", name); !strings.Contains(out, "asterisk.conf is missing") {
		t.Fatalf("Asterisk started without configuration:\n%s", out)
	}
	if out, _ := docker("inspect", "-f", "{{.State.ExitCode}}", name); strings.TrimSpace(out) != "78" {
		t.Fatalf("exit code %q, want 78", out)
	}

	// The service starts while Asterisk does not run and writes the files.
	password, err := LoadARIPassword(data)
	if err != nil {
		t.Fatal(err)
	}
	// The container network has no IPv6.
	env := map[string]string{"NEOPBX_DATA_DIR": data, "NEOPBX_ASTERISK_CONFIG_DIR": etc, "NEOPBX_ASTERISK_CONTROL": ctl, "NEOPBX_SIP_IPV6": "off"}
	var mu sync.Mutex
	saved := map[string]string{}
	save := func(key, value string) {
		mu.Lock()
		defer mu.Unlock()
		saved[key] = value
	}
	settings := NewSettingsSource(func(context.Context) (*config.Config, error) {
		mu.Lock()
		defer mu.Unlock()
		return config.Load(func(k string) string { return env[k] }, saved)
	}, password)
	settings.Add(failsafePart{trunk: nowhere})
	control := Control{Path: ctl}
	link, err := ari.New(ari.Config{
		URL: ariURL, Username: astconf.ARIUser, Password: password,
		MinBackoff: 100 * time.Millisecond, MaxBackoff: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := New(Options{
		ConfigDir: etc, Source: containerSource{settings, ip}, Link: link, Control: control,
		Debounce: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	svc.Start(ctx)
	stopped := false
	t.Cleanup(func() {
		if !stopped {
			svc.Stop()
		}
	})
	waitFor(t, "the first apply", 10*time.Second, func() bool {
		st := svc.Status(ctx)
		return st.Config.Revision != "" && st.LinkError != ""
	})
	if st := svc.Status(ctx); st.Connected || st.Config.LastError != nil {
		t.Fatalf("status before Asterisk runs: %+v", st)
	}

	// Asterisk starts on the files.
	if out, err := docker("start", name); err != nil {
		t.Fatalf("docker start: %v\n%s", err, out)
	}
	waitFor(t, "the link", 60*time.Second, func() bool {
		st := svc.Status(ctx)
		return st.Connected && st.Asterisk != nil
	})
	st := svc.Status(ctx)
	if st.Asterisk.Version != "24.0.0" || st.Restart.Needed || !st.Config.MatchesDisk || st.Config.LastError != nil || len(st.Config.ReloadPending) != 0 {
		t.Fatalf("status after Asterisk came up: %+v", st)
	}
	cli := func(command string) string {
		t.Helper()
		out, err := control.Command(ctx, command)
		if err != nil {
			t.Fatalf("%s: %v", command, err)
		}
		return out
	}
	// Asterisk runs the generated files: the ARI user, the transports and
	// the failsafe contexts exist.
	for command, want := range map[string]string{
		"ari show users":                        astconf.ARIUser,
		"pjsip show transports":                 "0.0.0.0:5060",
		"dialplan show neopbx-failsafe-inbound": "created by 'pbx_config'",
		"rtp show settings":                     "10999",
	} {
		if out := cli(command); !strings.Contains(out, want) {
			t.Errorf("%s: no %q in\n%s", command, want, out)
		}
	}

	// A settings change reloads rtp.conf through ARI.
	save("rtp.port_end", "11999")
	svc.Changed()
	waitFor(t, "the reload", 10*time.Second, func() bool { return strings.Contains(cli("rtp show settings"), "11999") })
	if st := svc.Status(ctx); st.Restart.Needed || st.Config.LastError != nil {
		t.Errorf("after the reload: %+v", st)
	}

	// A transport change needs a restart; the restart brings it in and
	// the link comes back.
	save("sip.port", "5070")
	if _, err := svc.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	st = svc.Status(ctx)
	if !st.Restart.Needed || strings.Join(st.Restart.Files, ",") != astconf.FilePJSIPTransport {
		t.Fatalf("restart %+v", st.Restart)
	}
	if out := cli("pjsip show transports"); !strings.Contains(out, "0.0.0.0:5060") {
		t.Errorf("the transport moved before the restart:\n%s", out)
	}
	started := st.Asterisk.StartedAt
	if err := svc.Restart(ctx, RestartWhenIdle); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the restart", 60*time.Second, func() bool {
		st := svc.Status(ctx)
		return st.Connected && st.Asterisk != nil && st.Asterisk.StartedAt.After(started) && !st.Restart.Needed && st.Restart.Scheduled == ""
	})
	if out := cli("pjsip show transports"); !strings.Contains(out, "0.0.0.0:5070") {
		t.Errorf("the transport did not move:\n%s", out)
	}
	if st := svc.Status(ctx); st.Reconnects < 1 {
		t.Errorf("reconnects %d", st.Reconnects)
	}

	// Stopping the service leaves Asterisk running with the failsafe.
	svc.Stop()
	stopped = true
	if out, _ := docker("inspect", "-f", "{{.State.Running}}", name); strings.TrimSpace(out) != "true" {
		t.Fatalf("Asterisk stopped with the service: %q", out)
	}
	// The stop closed the ARI socket with a close frame.
	time.Sleep(500 * time.Millisecond)
	if logs, _ := docker("logs", "--since", "10s", name); strings.Contains(logs, "closed abruptly") {
		t.Errorf("Asterisk saw the socket break at the stop:\n%s", logs)
	}
	for _, ctxName := range []string{astconf.FailsafeDeviceContext, astconf.FailsafeEmergencyContext, astconf.FailsafeInboundContext} {
		if out := cli("dialplan show " + ctxName); !strings.Contains(out, "created by 'pbx_config'") {
			t.Errorf("%s is not loaded after the stop:\n%s", ctxName, out)
		}
	}
	// With no server, 110 from a device takes the failsafe: Stasis fails
	// and the call is dialled out through the emergency trunk, which
	// points at a port where nothing answers. The test's own context in
	// custom/ is the other end of the test call.
	if err := os.WriteFile(filepath.Join(etc, astconf.CustomDir, "extensions_test.conf"),
		[]byte("[test-answer]\nexten => s,1,Wait(10)\n same => n,Hangup()\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cli("module reload pbx_config.so")
	q := url.Values{"endpoint": {"Local/110@" + astconf.DeviceContext}, "context": {"test-answer"}, "extension": {"s"}, "priority": {"1"}}
	req, _ := http.NewRequest("POST", ariURL+"/channels?"+q.Encode(), nil)
	req.SetBasicAuth(astconf.ARIUser, password)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("originate: HTTP %d", res.StatusCode)
	}
	waitFor(t, "the failsafe to dial out", 10*time.Second, func() bool {
		return strings.Contains(cli("core show channels concise"), "PJSIP/110@trk-t1")
	})
	cli("channel request hangup all")
}

// failsafePart adds a device and an address-based emergency trunk that
// points at an address of the test's internal network where nothing
// answers, so every failsafe context exists and no call leaves it.
type failsafePart struct{ trunk netip.Addr }

func (p failsafePart) Fill(_ context.Context, m *Model) error {
	m.Asterisk.Devices = append(m.Asterisk.Devices, astconf.Device{
		ID: "d1", Extension: "201", DisplayName: "Test Phone", Password: "test-only-device-password",
		Transport: astconf.TransportUDP, Codecs: []string{"alaw"},
	})
	m.Asterisk.Trunks = append(m.Asterisk.Trunks, astconf.Trunk{
		ID: "t1", Mode: astconf.TrunkAddress, Host: p.trunk.String(), Port: 5099, Transport: astconf.TransportUDP, Codecs: []string{"alaw"},
	})
	m.Asterisk.Emergency.Route = []astconf.EmergencyHop{{TrunkID: "t1", CallerID: "+493023125100"}}
	m.Asterisk.InboundFallback = astconf.InboundFallback{DeviceIDs: []string{"d1"}}
	return nil
}

// internalNetwork creates a Docker network without a route outside, named
// name, and returns an address for Asterisk on it and one where nothing
// runs. The network goes when the test ends.
func internalNetwork(t *testing.T, name string) (asterisk, nowhere netip.Addr) {
	t.Helper()
	if out, err := docker("network", "create", "--internal", name); err != nil {
		t.Fatalf("network create: %v\n%s", err, out)
	}
	t.Cleanup(func() { _, _ = docker("network", "rm", name) })
	out, err := docker("network", "inspect", "-f", "{{range .IPAM.Config}}{{.Subnet}};{{end}}", name)
	if err != nil {
		t.Fatalf("network inspect: %v\n%s", err, out)
	}
	for _, part := range strings.Split(strings.TrimSpace(out), ";") {
		p, err := netip.ParsePrefix(strings.TrimSpace(part))
		if err != nil || !p.Addr().Is4() {
			continue
		}
		a := p.Masked().Addr()
		for i := 0; i < 10; i++ {
			a = a.Next()
		}
		return a, a.Next()
	}
	t.Fatalf("network %s has no IPv4 subnet: %q", name, out)
	return
}

func waitFor(t *testing.T, what string, d time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
