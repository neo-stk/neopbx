//go:build asterisk

// This test loads the generated configuration into a real Asterisk in a
// container. Run it with:
//
//	go test -tags asterisk -run TestRealAsterisk ./asterisk/astconf/
//
// It needs Docker and the NeoPBX Asterisk image. NEOPBX_ASTERISK_IMAGE
// names the image (default neopbx-asterisk:dev), NEOPBX_ASTERISK_PREFIX the
// install prefix inside it (default /opt/neopbx/asterisk), and
// NEOPBX_TEST_DOCKER_PREFIX the start of the names of the container and the
// networks the test makes (default neopbx-astconf-test-). The container runs
// on internal networks only, so no SIP leaves the machine.

package astconf

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
)

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

type container struct {
	t    *testing.T
	name string
	bin  string
}

func docker(args ...string) (string, error) {
	var out bytes.Buffer
	cmd := exec.Command("docker", args...)
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return out.String(), err
}

// cli runs one command on Asterisk's remote console.
func (c *container) cli(command string) string {
	c.t.Helper()
	out, err := docker("exec", c.name, c.bin, "-rx", command)
	if err != nil {
		c.t.Fatalf("asterisk -rx %q: %v\n%s", command, err, out)
	}
	return out
}

// output is what Asterisk wrote to its output so far: the console log
// channel, where it logs by default.
func (c *container) output() string {
	c.t.Helper()
	out, err := docker("logs", c.name)
	if err != nil {
		c.t.Fatalf("docker logs: %v\n%s", err, out)
	}
	return out
}

func (c *container) file(path string) string {
	c.t.Helper()
	out, err := docker("exec", c.name, "cat", path)
	if err != nil {
		c.t.Fatalf("cat %s: %v\n%s", path, err, out)
	}
	return out
}

// dockerReloader reloads modules through the remote console, the way the
// port does it over ARI.
type dockerReloader struct{ c *container }

func (r dockerReloader) ReloadModule(_ context.Context, name string) error {
	out, err := docker("exec", r.c.name, r.c.bin, "-rx", "module reload "+name)
	if err != nil {
		return fmt.Errorf("%v: %s", err, out)
	}
	if !strings.Contains(out, "reloaded successfully") {
		return fmt.Errorf("module reload %s: %s", name, strings.TrimSpace(out))
	}
	return nil
}

// PJSIPEndpoints lists the endpoints Asterisk runs, so Apply checks that
// a res_pjsip.so reload took effect.
func (r dockerReloader) PJSIPEndpoints(context.Context) ([]string, error) {
	out, err := docker("exec", r.c.name, r.c.bin, "-rx", "pjsip show endpoints")
	if err != nil {
		return nil, fmt.Errorf("%v: %s", err, out)
	}
	var names []string
	for _, l := range strings.Split(out, "\n") {
		f := strings.Fields(l)
		if len(f) < 2 || f[0] != "Endpoint:" || strings.HasPrefix(f[1], "<") {
			continue
		}
		name, _, _ := strings.Cut(f[1], "/")
		names = append(names, name)
	}
	return names, nil
}

func writeSelfSignedCert(t *testing.T, dir string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "pbx.example.com"},
		DNSNames:     []string{"pbx.example.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	if err := os.WriteFile(filepath.Join(dir, "fullchain.pem"), certPEM, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "privkey.pem"), keyPEM, 0o644); err != nil {
		t.Fatal(err)
	}
}

// problems returns the WARNING and ERROR lines of a log, without the
// warnings Asterisk logs by chance while it starts (sandbox.ProblemLines).
func problems(log string) []string {
	return sandbox.ProblemLines(log)
}

func mustContain(t *testing.T, what, out string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("%s: no %q in:\n%s", what, w, out)
		}
	}
}

func TestRealAsterisk(t *testing.T) {
	image := envOr("NEOPBX_ASTERISK_IMAGE", "neopbx-asterisk:dev")
	prefix := envOr("NEOPBX_ASTERISK_PREFIX", "/opt/neopbx/asterisk")
	if out, err := docker("image", "inspect", image); err != nil {
		t.Fatalf("image %s: %v\n%s", image, err, out)
	}

	// The module list the image was built with.
	out, err := docker("run", "--rm", "--network", "none", "--entrypoint", "cat", image, prefix+"/share/neopbx/modules.txt")
	if err != nil {
		t.Fatalf("modules.txt: %v\n%s", err, out)
	}
	modules, err := ParseModuleList(strings.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}

	// Asterisk runs on internal Docker networks, which have no route
	// outside. The providers are containers too: trunk t1's on network a,
	// the emergency trunk t2's on network b. Network c has no trunk; the
	// test's phone sends from there. The host reaches Asterisk directly.
	suffix := make([]byte, 4)
	_, _ = rand.Read(suffix)
	name := envOr("NEOPBX_TEST_DOCKER_PREFIX", "neopbx-astconf-test-") + hex.EncodeToString(suffix)
	netA := newTestNetwork(t, name+"-a")
	netB := newTestNetwork(t, name+"-b")
	// Network c also has IPv6 (#154): Docker picks a private range.
	netC := newTestNetwork(t, name+"-c", "--ipv6")
	astA, astB, astC := netA.host(10), netB.host(10), netC.host(10)
	provA, provA2, provB, phoneIP := netA.host(20), netA.host(21), netB.host(20), netC.host(20)

	cfg := sampleConfig()
	cfg.System.Directories = Directories{}
	cfg.System.RunUser, cfg.System.RunGroup = "", ""
	cfg.Modules = modules
	for i := range cfg.Trunks {
		tr := &cfg.Trunks[i]
		switch tr.ID {
		case "t1":
			// TLS to a provider whose certificate the test's CA signed,
			// with a contact user that starts with a letter (#34).
			tr.Host, tr.Port, tr.Transport = provA.String(), 5061, TransportTLS
			tr.ContactUser = "inbound-calls"
			// It sends locations, so the modules for them load (#2696)
			tr.SendsLocation = true
		case "t2":
			tr.Host, tr.Port, tr.Transport, tr.Match = provB.String(), 5099, TransportUDP, nil
		case "t4":
			// The options of a trunk like Telekom's, registering with
			// provider B through an outbound proxy (provider B too), over
			// UDP because the proxy has no certificate.
			tr.Host, tr.Port, tr.Transport = provB.String(), 5099, TransportUDP
			tr.OutboundProxy, tr.OutboundProxyPort = provB.String(), 5099
			tr.ClientDomain, tr.ClientPort = "", 0
			tr.SRTPOptional, tr.SendsLocation = false, false
		case "b6":
			// A bridge that registers at another system: provider B
			// plays it.
			tr.Host, tr.Port, tr.Transport = provB.String(), 5099, TransportUDP
		}
	}
	// The sandbox has no DNS: Asterisk would warn that it cannot look the
	// STUN and TURN servers up.
	cfg.System.STUNServer, cfg.System.TURNServer, cfg.System.TURNUsername, cfg.System.TURNPassword = "", "", "", ""
	// t3 is TLS to a server with a self-signed certificate for another
	// name: someone posing as a provider. Asterisk must not talk to it.
	// It is qualified only by hand below: Asterisk's own first qualify
	// comes at a random moment after the load and would log the refused
	// certificate while the test checks that loading was clean.
	cfg.Trunks = append(cfg.Trunks, Trunk{ID: "t3", Mode: TrunkAddress, Host: provA2.String(), Port: 5061,
		Transport: TransportTLS, Codecs: []string{"alaw"}, QualifySeconds: -1})
	// t6 reaches its provider at an IPv6 address (#1134): it goes on the
	// IPv6 transport with audio over IPv6. Nothing is sent to it.
	cfg.Trunks = append(cfg.Trunks, Trunk{ID: "t6", Mode: TrunkAddress, Host: "2001:db8:100:657::1",
		Transport: TransportUDP, Codecs: []string{"alaw"}, QualifySeconds: -1})
	// t6 after t2, so t2 rings for the emergency ring time (#2264).
	cfg.Emergency.Route = []EmergencyHop{{TrunkID: "t2", CallerID: "+493023125100"}, {TrunkID: "t6"}}
	cfg.InboundFallback.TrunkID = "t2"
	// A queue login key's hint: a name of digits and stars that follows a
	// state of its own (#308)
	cfg.Hints = append(cfg.Hints, Hint{Extension: "*64801*100", State: "queuelogin-7-1", Department: "2"})
	cfg.System.TLSCAFile = "/etc/neopbx/tls/ca.pem"
	// ARI is reached from the host on the container's address on network
	// a, a private address the test has to allow.
	cfg.System.HTTP.Address = astA.String()
	cfg.System.HTTP.AllowPrivateAddress = true
	cfg.System.IPv6Address = "::"
	files, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}

	peerDir := buildPeer(t)
	ca := newTestCA(t)
	certs := t.TempDir()
	writeServerCert(t, filepath.Join(certs, "a"), &ca, provA, "provider-a")
	writeServerCert(t, filepath.Join(certs, "a2"), nil, netip.Addr{}, "attacker.invalid")
	providerA := startPeer(t, image, name+"-prov-a", peerDir, netA, provA, filepath.Join(certs, "a"),
		"tls", "0.0.0.0:5061", "/files/cert.pem", "/files/key.pem")
	providerA2 := startPeer(t, image, name+"-prov-a2", peerDir, netA, provA2, filepath.Join(certs, "a2"),
		"tls", "0.0.0.0:5061", "/files/cert.pem", "/files/key.pem")
	providerB := startPeer(t, image, name+"-prov-b", peerDir, netB, provB, "", "udp", "0.0.0.0:5099")
	phone := startPeer(t, image, name+"-phone", peerDir, netC, phoneIP, "", "udp", "0.0.0.0:5060")

	etc := t.TempDir()
	tlsDir := t.TempDir()
	moh := t.TempDir()
	writeSelfSignedCert(t, tlsDir)
	if err := os.WriteFile(filepath.Join(tlsDir, "ca.pem"), ca.pem, 0o644); err != nil {
		t.Fatal(err)
	}
	// A class without files does not load, so each folder gets a short
	// silence.
	for _, class := range []string{"default", "jazz"} {
		if err := os.MkdirAll(filepath.Join(moh, class), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(moh, class, "silence.wav"), silenceWAV(), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// First write, before Asterisk runs: nothing to reload yet.
	res, err := Apply(context.Background(), etc, files, nil, Options{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Changes) != len(files) {
		t.Fatalf("dry run on an empty folder: %+v", res)
	}
	if _, err := Apply(context.Background(), etc, files, nil, Options{}); err != nil {
		t.Fatal(err)
	}
	// The custom hooks work: a log file with the dialplan steps, which the
	// failsafe checks below read, and a context for the other end of the
	// test calls.
	if err := os.WriteFile(filepath.Join(etc, CustomDir, "logger_test.conf"),
		[]byte("full.log => notice,warning,error,verbose(4)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(etc, CustomDir, "extensions_test.conf"),
		[]byte("[test-answer]\nexten => s,1,Wait(2)\n same => n,Hangup()\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	c := &container{t: t, name: name, bin: prefix + "/sbin/asterisk"}
	args := []string{"create", "--name", c.name, "--user", "0:0",
		"--network", netA.name, "--ip", astA.String(),
		"-e", "TZ=UTC",
		"-v", etc + ":/etc/asterisk",
		"-v", tlsDir + ":/etc/neopbx/tls:ro",
		"-v", moh + ":/var/lib/neopbx/moh:ro",
		"--tmpfs", "/var/log/asterisk", "--tmpfs", "/var/lib/asterisk", "--tmpfs", "/var/spool/asterisk",
		"--tmpfs", "/run/asterisk", "--tmpfs", "/var/cache/asterisk",
		"--entrypoint", c.bin, image, "-f"}
	// Removed also when it was created but did not start.
	t.Cleanup(func() {
		if t.Failed() {
			logs, _ := docker("logs", "--tail", "200", c.name)
			if p := problems(logs); len(p) > 0 {
				t.Logf("warnings and errors in the container log:\n%s", strings.Join(p, "\n"))
			}
			t.Logf("container log:\n%s", logs)
		}
		_, _ = docker("rm", "-f", c.name)
	})
	if out, err := docker(args...); err != nil {
		t.Fatalf("docker create: %v\n%s", err, out)
	}
	for _, n := range []struct {
		net testNetwork
		ip  netip.Addr
	}{{netB, astB}, {netC, astC}} {
		if out, err := docker("network", "connect", "--ip", n.ip.String(), n.net.name, c.name); err != nil {
			t.Fatalf("network connect: %v\n%s", err, out)
		}
	}
	if out, err := docker("start", c.name); err != nil {
		t.Fatalf("docker start: %v\n%s", err, out)
	}

	booted := false
	for i := 0; i < 120; i++ {
		out, err := docker("exec", c.name, c.bin, "-rx", "core waitfullybooted")
		if err == nil && strings.Contains(out, "fully booted") {
			booted = true
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if !booted {
		t.Fatal("Asterisk did not boot")
	}
	ari := "http://" + netip.AddrPortFrom(astA, uint16(cfg.System.HTTP.Port)).String() + "/ari"

	// Loading: no warnings and no errors.
	if p := problems(c.output()); len(p) > 0 {
		t.Errorf("Asterisk warned while loading the configuration:\n%s", strings.Join(p, "\n"))
	}
	// Asterisk logs to its output only, unless the settings ask for its
	// log files (#576); full.log is the test's own, from custom/.
	if out, _ := docker("exec", c.name, "ls", "/var/log/asterisk"); strings.TrimSpace(out) != "full.log" {
		t.Errorf("log files without System.LogFiles: %q, want only the test's full.log", out)
	}

	// Every module of the list runs.
	running := map[string]bool{}
	for _, l := range strings.Split(c.cli("module show"), "\n") {
		if f := strings.Fields(l); len(f) > 0 && strings.HasSuffix(f[0], ".so") && strings.Contains(l, " Running ") {
			running[strings.TrimSuffix(f[0], ".so")] = true
		}
	}
	for _, m := range modules {
		if !running[m] {
			t.Errorf("module %s is not running", m)
		}
	}

	// The objects exist.
	mustContain(t, "transports", c.cli("pjsip show transports"),
		"transport-udp", "transport-tcp", "transport-tls", "transport-ws",
		"transport-udp6", "transport-tcp6", "transport-tls6")

	// SIP answers on both address families, on UDP and TCP (#154).
	v6, err := docker("inspect", "-f", "{{(index .NetworkSettings.Networks \""+netC.name+"\").GlobalIPv6Address}}", c.name)
	if err != nil || strings.TrimSpace(v6) == "" {
		t.Fatalf("Asterisk has no IPv6 address on %s: %v %q", netC.name, err, v6)
	}
	for _, addr := range []string{netip.AddrPortFrom(astC, 5060).String(), net.JoinHostPort(strings.TrimSpace(v6), "5060")} {
		for _, network := range []string{"udp", "tcp"} {
			if err := sipOptions(network, addr); err != nil {
				t.Errorf("OPTIONS over %s to %s: %v", network, addr, err)
			}
		}
	}
	mustContain(t, "endpoints", c.cli("pjsip show endpoints"),
		"dev-d1a2", "dev-d2b3", "dev-s4c5", "dev-w9c8", "trk-b5", "trk-b6", "trk-t1", "trk-t2", "trk-t3", "trk-t4")
	mustContain(t, "registrations", c.cli("pjsip show registrations"), "trk-t1", "trk-t4", "trk-b6")
	// A bridge's other system registers at the peer endpoint with its
	// name and password, like a device.
	mustContain(t, "endpoint trk-b5", c.cli("pjsip show endpoint trk-b5"), "identify_by", "username", "trk-b5")
	mustContain(t, "endpoint dev-s4c5", c.cli("pjsip show endpoint dev-s4c5"), "ice_support", "media_encryption_optimistic")
	mustContain(t, "endpoint dev-d1a2 dtmf", c.cli("pjsip show endpoint dev-d1a2"), "info")
	proxy := "sip:" + provB.String() + ":5099;lr"
	mustContain(t, "endpoint trk-t4", c.cli("pjsip show endpoint trk-t4"),
		"t38_udptl", "redundancy", "timers_sess_expires", proxy, "dtmf_mode")
	mustContain(t, "aor trk-t4", c.cli("pjsip show aor trk-t4"), proxy)
	mustContain(t, "auth trk-t4", c.cli("pjsip show auth trk-t4"), "example.net")
	mustContain(t, "endpoint dev-d2b3", c.cli("pjsip show endpoint dev-d2b3"), "NPBX_EMERGENCY_TRUNK", "trk-t4")
	mustContain(t, "identifies", c.cli("pjsip show identifies"), "trk-t1", "trk-t2", "trk-t6")
	mustContain(t, "endpoint trk-t6", c.cli("pjsip show endpoint trk-t6"), "transport-udp6", "rtp_ipv6")
	mustContain(t, "aor trk-t6", c.cli("pjsip show aor trk-t6"), "sip:[2001:db8:100:657::1]")
	mustContain(t, "endpoint dev-w9c8", c.cli("pjsip show endpoint dev-w9c8"),
		"webrtc", "media_encryption", "dtls", "neopbx-devices", "vp8", "h264")
	mustContain(t, "endpoint dev-d1a2", c.cli("pjsip show endpoint dev-d1a2"),
		"Anna Example", "NPBX_EMERGENCY_CALLERID", "+493023125101")
	mustContain(t, "auth dev-d1a2", c.cli("pjsip show auth dev-d1a2"), "dev-d1a2")
	mustContain(t, "ARI users", c.cli("ari show users"), ARIUser)
	if code := ariCall(t, "GET", ari+"/asterisk/info", cfg.System.ARIPassword); code != 200 {
		t.Errorf("ARI with the generated user: HTTP %d", code)
	}
	if code := ariCall(t, "GET", ari+"/asterisk/info", "wrong-password"); code != 401 {
		t.Errorf("ARI with a wrong password: HTTP %d", code)
	}
	mustContain(t, "HTTP", c.cli("http show status"), astA.String()+":8088", "/ari", "/ws")
	mustContain(t, "music on hold", c.cli("moh show classes"), "Class: default", "Class: jazz")
	mustContain(t, "hints", c.cli("core show hints"), "100@neopbx-hints-d2", "101@neopbx-hints ",
		"Stasis:ext-100", "CustomPresence:", "*64801*100@neopbx-hints-d2", "Stasis:queuelogin-7-1")
	mustContain(t, "hint 100", c.cli("dialplan show 100@neopbx-hints-d2"), "CustomPresence:100")
	mustContain(t, "subscribe scope", c.cli("dialplan show neopbx-blf-s1"),
		"Include =>        'neopbx-hints-d2'", "Include =>        'neopbx-hints-d3'")
	for _, ctx := range []string{DeviceContext, TrunkContext, HintContext, FailsafeDeviceContext,
		FailsafeEmergencyContext, FailsafeInboundContext} {
		mustContain(t, "dialplan "+ctx, c.cli("dialplan show "+ctx), "'"+ctx+"' created by 'pbx_config'")
	}
	// Asterisk took the entry's steps that hide a caller as they are written
	// (#2909, #2933); calls/hidden_entry_test.go runs them
	entry := c.cli("dialplan show s@" + TrunkContext)
	for _, step := range []string{`[caller]`, `^(none|session|history|critical)*$`, `[.]invalid[.]?([^a-z0-9.@<-]|$)|^anonymous<`,
		`privacy=full|privacy=uri`, `[hidden]`, `Set(CALLERID(pres)=prohib)`,
		`GotoIf($["${NPBX_BRIDGE}" = "1"]?enter)`, `Set(NPBX_CALLER_HIDDEN=1)`} {
		mustContain(t, "line entry", entry, step)
	}
	// A line's endpoint keeps its caller ID (#2950)
	mustContain(t, "line endpoint", strings.Join(strings.Fields(c.cli("pjsip show endpoint "+TrunkEndpoint("t1"))), " "),
		"NPBX_NUMBER_KEPT : 1", "send_connected_line : no")
	// The failsafe marks its emergency calls and what may be a call back
	// (#2959, #2976); calls/silent_line_test.go runs the steps
	mustContain(t, "failsafe emergency", c.cli("dialplan show 112@"+FailsafeEmergencyContext), "Set(_NPBX_LINE_STAYS=1)",
		"Set(GLOBAL(NPBX_FS_EMERGENCY_AT)=${EPOCH})", "Set(CHANNEL(hangup_handler_push)="+FailsafeEmergencyEndContext+",s,1)")
	mustContain(t, "failsafe emergency end", c.cli("dialplan show s@"+FailsafeEmergencyEndContext), "Set(DB(neopbx-failsafe/emergency)=${EPOCH})")
	mustContain(t, "failsafe inbound", c.cli("dialplan show s@"+FailsafeInboundContext),
		"Set(_NPBX_LINE_STAYS=${IF($[${EPOCH} - 0${FILTER(0-9,${NPBX_EMERGENCY_AT})} <= 3600 | ")
	mustContain(t, "functions", c.cli("core show functions like GLOBAL"), "\nGLOBAL ")
	mustContain(t, "rtp", c.cli("rtp show settings"), "10082", "10999")
	mustContain(t, "cdr", c.cli("cdr show status"), "Logging:", "Disabled")

	// A malformed packet such as internet scanners send (a CSeq number
	// out of range, #153) is dropped with a warning and logs no ERROR.
	malformed := "OPTIONS sip:100@" + astC.String() + " SIP/2.0\r\n" +
		"Via: SIP/2.0/UDP " + phoneIP.String() + ":5070;branch=z9hG4bKscan\r\n" +
		"From: <sip:scan@" + phoneIP.String() + ">;tag=scan\r\nTo: <sip:100@" + astC.String() + ">\r\n" +
		"Call-ID: scan-153\r\nCSeq: 3534813644 OPTIONS\r\nMax-Forwards: 70\r\nContent-Length: 0\r\n\r\n"
	sendMalformed := func() {
		if conn, err := net.Dial("udp", netip.AddrPortFrom(astC, 5060).String()); err != nil {
			t.Errorf("udp to Asterisk: %v", err)
		} else {
			_, _ = conn.Write([]byte(malformed))
			conn.Close()
		}
	}
	logBeforeScan := c.output()
	sendMalformed()
	var scanLog string
	if !waitFor(10*time.Second, func() bool {
		scanLog = strings.TrimPrefix(c.output(), logBeforeScan)
		return strings.Contains(scanLog, "Dropping")
	}) {
		t.Errorf("Asterisk did not log the malformed packet:\n%s", scanLog)
	}
	for _, l := range strings.Split(scanLog, "\n") {
		if strings.Contains(l, " ERROR[") {
			t.Errorf("a malformed packet logged an error: %s", l)
		}
	}

	// TLS (#58, #109): the listener speaks TLS 1.2 and 1.3 and refuses
	// older versions.
	tlsAddr := netip.AddrPortFrom(astA, 5061).String()
	for _, v := range []uint16{tls.VersionTLS12, tls.VersionTLS13} {
		if err := tlsHandshake(tlsAddr, v); err != nil {
			t.Errorf("TLS version %x to Asterisk: %v", v, err)
		}
	}
	for _, v := range []uint16{tls.VersionTLS10, tls.VersionTLS11} {
		if err := tlsHandshake(tlsAddr, v); err == nil {
			t.Errorf("Asterisk accepted TLS version %x", v)
		}
	}
	// Outbound (#58, #59, #109): the registration reaches the provider
	// whose certificate the CA signed, over TLS 1.3, which the provider
	// offers. The server with the self-signed certificate gets a handshake
	// and not a single request.
	if !waitFor(15*time.Second, func() bool { return len(providerA.lines("REQ REGISTER")) > 0 }) {
		t.Errorf("no REGISTER reached the TLS provider:\n%s", providerA.output())
	}
	if v := providerA.lines("TLS "); len(v) == 0 || v[0] != "TLS 304" {
		t.Errorf("TLS to the provider: %v, want TLS 1.3 (304)", v)
	}
	c.cli("pjsip qualify trk-t3")
	if !waitFor(15*time.Second, func() bool {
		return len(providerA2.lines("TLS")) > 0 || len(providerA2.lines("CLOSED")) > 0
	}) {
		t.Errorf("Asterisk never connected to the server with the self-signed certificate:\n%s", providerA2.output())
	}
	time.Sleep(2 * time.Second)
	if r := providerA2.lines("REQ "); len(r) > 0 {
		t.Errorf("Asterisk sent requests to a server whose certificate it cannot verify: %v", r)
	}

	// The failsafe: Stasis fails (no application is connected), so 110 from
	// a device goes out through the emergency trunk with the emergency
	// caller ID, and an inbound call rings the fallback.
	for _, endpoint := range []string{"Local/110@neopbx-devices", "Local/0112@neopbx-devices", "Local/493023125@neopbx-trunks", "Local/inbound-calls@neopbx-trunks"} {
		q := url.Values{"endpoint": {endpoint}, "context": {"test-answer"}, "extension": {"s"}, "priority": {"1"}}
		if code := ariCall(t, "POST", ari+"/channels?"+q.Encode(), cfg.System.ARIPassword); code != 200 {
			t.Fatalf("originate %s: HTTP %d", endpoint, code)
		}
	}
	time.Sleep(3 * time.Second)
	full := c.file("/var/log/asterisk/full.log")
	for _, want := range []*regexp.Regexp{
		regexp.MustCompile(`Executing \[110@neopbx-devices:\d+\] Stasis\(.*"neopbx,device"\)`),
		regexp.MustCompile(`Executing \[110@neopbx-failsafe-emergency:\d+\] Set\(.*"CALLERID\(num\)=\+493023125100"\)`),
		// A hop with another after it rings for the emergency ring time
		// (#2264).
		regexp.MustCompile(`Executing \[110@neopbx-failsafe-emergency:\d+\] Dial\(.*"PJSIP/110@trk-t2,30,i[^"]*"\)`),
		// The next hop comes from the subroutine, which reads the route
		// on (#2264)
		regexp.MustCompile(`Executing \[s@neopbx-failsafe-emergency-next:\d+\] Set\(.*"NPBX_TRUNK=trk-t6"\)`),
		// A line that failed at once is not left: the check reads as a
		// valid expression, false, on this image (#2264)
		regexp.MustCompile(`Executing \[s@neopbx-failsafe-emergency-next:1\] GotoIf\(.*"0\?left"\)`),
		// An outside-line 0 before 112 goes out as 112.
		regexp.MustCompile(`Executing \[0112@neopbx-failsafe-devices:1\] Goto\(.*"neopbx-failsafe-emergency,112,1"\)`),
		regexp.MustCompile(`Executing \[112@neopbx-failsafe-emergency:\d+\] Dial\(.*"PJSIP/112@trk-t2,30,i[^"]*"\)`),
		regexp.MustCompile(`Executing \[493023125@neopbx-trunks:\d+\] Stasis\(.*"neopbx,trunk"\)`),
		regexp.MustCompile(`Executing \[inbound-calls@neopbx-trunks:\d+\] Stasis\(.*"neopbx,trunk"\)`),
		regexp.MustCompile(`Executing \[inbound-calls@neopbx-trunks:\d+\] Goto\(.*"neopbx-failsafe-inbound,s,1"\)`),
		regexp.MustCompile(`Executing \[s@neopbx-failsafe-inbound:\d+\] Dial\(.*"PJSIP/dev-d1a2&PJSIP/dev-w9c8&PJSIP/\+491713920023@trk-t2,45,ib\(neopbx-failsafe-loop\^mark\^1\)"\)`),
		// The calls to the fallback carry the failsafe's mark (#111)
		regexp.MustCompile(`Executing \[mark@neopbx-failsafe-loop:1\] Set\(.*"PJSIP_HEADER\(add,X-NeoPBX-Failsafe\)=40718263955104827361"\)`),
	} {
		if !want.MatchString(full) {
			t.Errorf("failsafe: no line matching %s", want)
		}
	}
	// Both calls reach the provider on the emergency trunk's address.
	wantInvites := []string{"REQ INVITE sip:110@" + provB.String() + ":5099", "REQ INVITE sip:112@" + provB.String() + ":5099", "REQ INVITE sip:+491713920023@" + provB.String() + ":5099"}
	got := strings.Join(providerB.lines("REQ INVITE"), "\n")
	for _, w := range wantInvites {
		if !strings.Contains(got, w) {
			t.Errorf("the provider did not receive %q; got:\n%s", w, got)
		}
	}

	// The calls the failsafe has up to the outside number (#111), as
	// entries in Asterisk's database: five recent ones without a caller
	// hold a sixth back, and one that is missing, empty, too old, in the
	// future or broken is a free one. A caller with a number is held by
	// their own call only. Reading them logs no error, and a call that
	// ended leaves no entry.
	outside := regexp.MustCompile(`Executing \[s@neopbx-failsafe-inbound:\d+\] Dial\(.*@trk-t2,45,ib\(neopbx-failsafe-loop`)
	devicesOnly := regexp.MustCompile(`Executing \[s@neopbx-failsafe-inbound:\d+\] Dial\(.*"PJSIP/dev-d1a2&PJSIP/dev-w9c8,45,i"\)`)
	now := time.Now().Unix()
	recent := fmt.Sprintf("%d-1797474855.7", now-2)
	const caller = "+493023125410"
	for _, st := range []struct {
		name, last string // last is out5, "-" deletes the key
		caller     string
		own        string // the caller's own entry
		number     bool
	}{
		{"five calls up", recent, "", "", false},
		{"a missing entry", "-", "", "", true},
		{"an empty entry", `""`, "", "", true},
		{"an old entry", fmt.Sprintf("%d-1797474855.7", now-61), "", "", true},
		{"an entry in the future", fmt.Sprintf("%d-1797474855.7", now+3600), "", "", true},
		{"a broken entry", `"1 2 ) &"`, "", "", true},
		{"a caller with a number while five without one are up", recent, caller, "", true},
		{"a caller whose own call is up", "-", caller, recent, false},
		{"a caller whose own call was up a while ago", "-", caller, fmt.Sprintf("%d-1797474855.7", now-61), true},
	} {
		c.cli("database deltree neopbx-failsafe")
		for i := 1; i <= 5; i++ {
			v := recent
			if i == 5 {
				v = st.last
			}
			if v != "-" {
				c.cli(fmt.Sprintf("database put neopbx-failsafe out%d %s", i, v))
			}
		}
		if st.own != "" {
			c.cli("database put neopbx-failsafe from023125410 " + st.own)
		}
		before := len(c.file("/var/log/asterisk/full.log"))
		q := url.Values{"endpoint": {"Local/inbound-calls@neopbx-trunks"}, "context": {"test-answer"}, "extension": {"s"}, "priority": {"1"}}
		if st.caller != "" {
			q.Set("callerId", st.caller)
		}
		if code := ariCall(t, "POST", ari+"/channels?"+q.Encode(), cfg.System.ARIPassword); code != 200 {
			t.Fatalf("%s: originate: HTTP %d", st.name, code)
		}
		var added string
		waitFor(5*time.Second, func() bool {
			added = c.file("/var/log/asterisk/full.log")[before:]
			return outside.MatchString(added) || devicesOnly.MatchString(added)
		})
		if outside.MatchString(added) != st.number || devicesOnly.MatchString(added) == st.number {
			t.Errorf("%s: the failsafe rang the outside number: %v, want %v:\n%s", st.name, !st.number, st.number, added)
		}
		for _, l := range strings.Split(added, "\n") {
			if (strings.Contains(l, "ERROR[") || strings.Contains(l, "WARNING[")) && (strings.Contains(l, "func_strings") || strings.Contains(l, "FILTER") || strings.Contains(l, "pbx_expr") || strings.Contains(l, "ast_expr") || strings.Contains(l, "func_db")) {
				t.Errorf("%s: %s", st.name, l)
			}
		}
		if st.number && st.caller != "" {
			var left string
			if !waitFor(5*time.Second, func() bool {
				left = c.cli("database show neopbx-failsafe")
				return !strings.Contains(left, "from023125410")
			}) {
				t.Errorf("%s: the call left its entry behind:\n%s", st.name, left)
			}
		}
	}

	// A SIP MESSAGE never reaches the call dialplan (#57): not from a
	// device to an emergency number, not from a trunk's address. Both are
	// refused and the provider receives nothing.
	callIDs := func() map[string]bool {
		out := map[string]bool{}
		for _, l := range providerB.lines("REQ INVITE") {
			f := strings.Fields(l)
			out[f[len(f)-1]] = true
		}
		return out
	}
	callsBefore := callIDs()
	devPassword := cfg.Devices[1].Password
	if cfg.Devices[1].ID != "d1a2" {
		t.Fatalf("the sample's second device is %s, not d1a2", cfg.Devices[1].ID)
	}
	sipAt := func(ip netip.Addr) string { return netip.AddrPortFrom(ip, 5060).String() }
	if got := phone.exec("message", sipAt(astC), "sip:110@"+astC.String(), "dev-d1a2", devPassword); got != "STATUS 404" {
		t.Errorf("MESSAGE to 110 from a device: %s, want STATUS 404", got)
	}
	if got := providerB.exec("message", sipAt(astB), "sip:493023125@"+astB.String()); got != "STATUS 404" {
		t.Errorf("MESSAGE from the trunk's address: %s, want STATUS 404", got)
	}
	// A request that names a device in From is that device's and gets a
	// challenge, also from a trunk's address (#63).
	if got := providerB.exec("message", sipAt(astB), "sip:110@"+astB.String(), "dev-d1a2"); got != "STATUS 401" {
		t.Errorf("MESSAGE as dev-d1a2 from the trunk's address: %s, want STATUS 401", got)
	}
	time.Sleep(2 * time.Second)
	for id := range callIDs() {
		if !callsBefore[id] {
			t.Errorf("a MESSAGE made Asterisk call out: %v", providerB.lines("REQ INVITE"))
			break
		}
	}

	// A change reloads only what it touches, and the reload is clean.
	logBefore := c.output()
	oldARI := cfg.System.ARIPassword
	cfg.Devices[1].Password = "test-only-changed-password"
	cfg.Hints[0].Presence = true
	cfg.System.ARIPassword = "test-only-changed-ari-password"
	cfg.System.RTPPortEnd = 11999
	cfg.MusicOnHold[0].Sort = "random"
	// The longest fallback Validate takes (#64): every device with an id of
	// the full length. Asterisk must still read the line.
	longIDs := manyDevices(&cfg, MaxRingDevices-len(cfg.InboundFallback.DeviceIDs))
	cfg.InboundFallback.DeviceIDs = append(cfg.InboundFallback.DeviceIDs, longIDs...)
	files, err = Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	res, err = Apply(context.Background(), etc, files, dockerReloader{c}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"res_ari.so", "res_rtp_asterisk.so", "res_musiconhold.so", "res_pjsip.so", "pbx_config.so"}
	if strings.Join(res.Reloaded, ",") != strings.Join(want, ",") || res.RestartNeeded {
		t.Errorf("reload plan: %+v", res)
	}
	logAfter := c.output()
	if p := problems(strings.TrimPrefix(logAfter, logBefore)); len(p) > 0 {
		t.Errorf("Asterisk warned on reload:\n%s", strings.Join(p, "\n"))
	}

	// With System.LogFiles the logger reload opens messages.log and
	// security.log, and a scanner's packet is logged there as well as to
	// the output.
	cfg.System.LogFiles = true
	files, err = Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	res, err = Apply(context.Background(), etc, files, dockerReloader{c}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.Reloaded, ",") != "logger" || res.RestartNeeded {
		t.Errorf("reload plan for the log files: %+v", res)
	}
	mustContain(t, "logger channels", c.cli("logger show channels"),
		"/var/log/asterisk/messages.log", "/var/log/asterisk/security.log")
	sendMalformed()
	if !waitFor(10*time.Second, func() bool {
		return strings.Contains(c.file("/var/log/asterisk/messages.log"), "Dropping")
	}) {
		t.Errorf("messages.log does not log the malformed packet:\n%s", c.file("/var/log/asterisk/messages.log"))
	}
	c.file("/var/log/asterisk/security.log")
	mustContain(t, "hints after reload", c.cli("core show hints"), "CustomPresence:101")
	mustContain(t, "rtp after reload", c.cli("rtp show settings"), "11999")
	mustContain(t, "moh after reload", c.cli("moh show classes"), "Class: jazz")
	// The CLI cuts the line; a skipped line would leave no extension.
	// The block check stands in front of the Dial, whose line is whole.
	mustContain(t, "the longest fallback", c.cli("dialplan show s@"+FailsafeInboundContext),
		". Dial(PJSIP/dev-"+longIDs[0], "-= 1 extension (")
	if code := ariCall(t, "GET", ari+"/asterisk/info", cfg.System.ARIPassword); code != 200 {
		t.Errorf("ARI with the new password after reload: HTTP %d", code)
	}
	if code := ariCall(t, "GET", ari+"/asterisk/info", oldARI); code != 401 {
		t.Errorf("ARI with the old password after reload: HTTP %d", code)
	}

	// A custom PJSIP section with a NeoPBX name (#61) would make Asterisk
	// refuse every later pjsip.conf while the reload reports success.
	// Apply refuses before it writes anything.
	custom := filepath.Join(etc, CustomDir, "pjsip_extra.conf")
	if err := os.WriteFile(custom, []byte("[dev-d2b3]\ntype = endpoint\ncontext = neopbx-failsafe-inbound\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	removeDevice := func(c *Config, id string) {
		var devs []Device
		for _, d := range c.Devices {
			if d.ID != id {
				devs = append(devs, d)
			}
		}
		c.Devices = devs
		var fb []string
		for _, d := range c.InboundFallback.DeviceIDs {
			if d != id {
				fb = append(fb, d)
			}
		}
		c.InboundFallback.DeviceIDs = fb
		for i := range c.Hints {
			var h []string
			for _, d := range c.Hints[i].DeviceIDs {
				if d != id {
					h = append(h, d)
				}
			}
			c.Hints[i].DeviceIDs = h
		}
	}
	removeDevice(&cfg, "d1a2")
	files, err = Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(context.Background(), etc, files, dockerReloader{c}, Options{}); err == nil ||
		!strings.Contains(err.Error(), "[dev-d2b3] in custom/pjsip_extra.conf") {
		t.Errorf("Apply with a conflicting custom section: %v", err)
	}
	mustContain(t, "endpoints while custom/ conflicts", c.cli("pjsip show endpoints"), "dev-d1a2")
	if err := os.Remove(custom); err != nil {
		t.Fatal(err)
	}
	// Without it the device goes, and the reloader's endpoint list proves
	// that the reload took effect.
	if _, err := Apply(context.Background(), etc, files, dockerReloader{c}, Options{}); err != nil {
		t.Fatalf("Apply after the custom file went: %v", err)
	}
	if out := c.cli("pjsip show endpoints"); strings.Contains(out, "dev-d1a2") {
		t.Errorf("dev-d1a2 still runs after it was removed:\n%s", out)
	}
}

// ariCall sends one request to ARI as the user neopbx and returns the
// status code.
func ariCall(t *testing.T, method, u, password string) int {
	t.Helper()
	req, err := http.NewRequest(method, u, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth(ARIUser, password)
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, u, err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// silenceWAV returns a tenth of a second of silence as 8 kHz 16-bit mono.
func silenceWAV() []byte {
	const samples = 800
	var b bytes.Buffer
	le := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	b.WriteString("RIFF")
	le(uint32(36 + samples*2))
	b.WriteString("WAVEfmt ")
	le(uint32(16))
	le(uint16(1))
	le(uint16(1))
	le(uint32(8000))
	le(uint32(16000))
	le(uint16(2))
	le(uint16(16))
	b.WriteString("data")
	le(uint32(samples * 2))
	b.Write(make([]byte, samples*2))
	return b.Bytes()
}

// sipOptions sends an OPTIONS request to addr and waits for any SIP answer.
func sipOptions(network, addr string) error {
	conn, err := net.DialTimeout(network, addr, 3*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	local := conn.LocalAddr().String()
	tr := "UDP"
	if network == "tcp" {
		tr = "TCP"
	}
	req := "OPTIONS sip:" + addr + " SIP/2.0\r\n" +
		"Via: SIP/2.0/" + tr + " " + local + ";branch=z9hG4bK" + fmt.Sprint(time.Now().UnixNano()) + ";rport\r\n" +
		"From: <sip:probe@example.invalid>;tag=probe\r\nTo: <sip:" + addr + ">\r\n" +
		"Call-ID: probe-" + fmt.Sprint(time.Now().UnixNano()) + "\r\nCSeq: 1 OPTIONS\r\nMax-Forwards: 70\r\nContent-Length: 0\r\n\r\n"
	if _, err := conn.Write([]byte(req)); err != nil {
		return err
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	buf := make([]byte, 4096)
	n, err := conn.Read(buf)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(string(buf[:n]), "SIP/2.0 ") {
		return fmt.Errorf("not a SIP answer: %q", buf[:n])
	}
	return nil
}
