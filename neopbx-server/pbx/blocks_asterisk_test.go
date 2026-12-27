//go:build asterisk

package pbx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/ari"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
)

// blockPart blocks one address, as security.Part writes it.
type blockPart struct{ address string }

func (p blockPart) Fill(_ context.Context, m *Model) error {
	m.Asterisk.ACL = astconf.ACL{Deny: []string{p.address + "/32"}}
	m.Asterisk.Blocked = &astconf.Blocked{Networks: []string{p.address + "/32"}}
	return nil
}

// sipStatus sends one request and returns the status of its answer, 0 for none.
func sipStatus(t *testing.T, server netip.Addr, method, user string) int {
	t.Helper()
	conn, err := net.Dial("udp4", netip.AddrPortFrom(server, 5060).String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	local := conn.LocalAddr().String()
	id := make([]byte, 6)
	_, _ = rand.Read(id)
	fmt.Fprintf(conn, "%s sip:%s@%s SIP/2.0\r\nVia: SIP/2.0/UDP %s;branch=z9hG4bK%x;rport\r\nMax-Forwards: 70\r\nFrom: <sip:x%x@%s>;tag=a\r\n"+
		"To: <sip:%s@%s>\r\nCall-ID: %x\r\nCSeq: 1 %s\r\nContact: <sip:x@%s>\r\nContent-Length: 0\r\n\r\n",
		method, user, server, local, id, id, server, user, server, id, method, local)
	_ = conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	buf := make([]byte, 4096)
	n, _ := conn.Read(buf)
	var code int
	_, _ = fmt.Sscanf(string(buf[:n]), "SIP/2.0 %d", &code)
	return code
}

// TestRealAsteriskKeepsABlockedAddressOutWhoeverHoldsTheList: a build whose
// module can hold the address list gets it, and a blocked address then reaches
// the check of the password with a call to 112 and with nothing else. All the
// time every other request is refused. When Asterisk starts without the
// module, its own list is back and refuses 112 too. An older build keeps its
// own list throughout. A file the module could not read is never taken for one
// it holds, however often it is asked.
func TestRealAsteriskKeepsABlockedAddressOutWhoeverHoldsTheList(t *testing.T) {
	image := os.Getenv("NEOPBX_ASTERISK_IMAGE")
	if image == "" {
		image = "neopbx-asterisk:dev"
	}
	etc, run, data := t.TempDir(), t.TempDir(), t.TempDir()
	ctl := filepath.Join(run, "asterisk.ctl")
	suffix := make([]byte, 4)
	_, _ = rand.Read(suffix)
	name := "neopbx-blocks-" + hex.EncodeToString(suffix)
	ip, _ := internalNetwork(t, name)
	if out, err := docker("create", "--name", name, "--network", name, "--ip", ip.String(),
		"--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()), "-e", "TZ=UTC",
		"-v", etc+":/etc/asterisk:ro", "-v", run+":/run/asterisk",
		"--tmpfs", "/var/log/asterisk:mode=1777", "--tmpfs", "/var/lib/asterisk:mode=1777",
		"--tmpfs", "/var/spool/asterisk:mode=1777", "--tmpfs", "/var/cache/asterisk:mode=1777", image); err != nil {
		t.Fatalf("docker create: %v\n%s", err, out)
	}
	t.Cleanup(func() {
		if t.Failed() {
			logs, _ := docker("logs", "--tail", "60", name)
			t.Logf("container log:\n%s", logs)
		}
		_, _ = docker("rm", "-f", name)
	})
	// The requests come from the host's address on the container's network
	conn, err := net.Dial("udp4", netip.AddrPortFrom(ip, 5060).String())
	if err != nil {
		t.Fatal(err)
	}
	here := conn.LocalAddr().(*net.UDPAddr).IP.String()
	conn.Close()

	password, err := LoadARIPassword(data)
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"NEOPBX_DATA_DIR": data, "NEOPBX_ASTERISK_CONFIG_DIR": etc, "NEOPBX_ASTERISK_CONTROL": ctl, "NEOPBX_SIP_IPV6": "off"}
	settings := NewSettingsSource(func(context.Context) (*config.Config, error) {
		return config.Load(func(k string) string { return env[k] }, nil)
	}, password)
	settings.Add(blockPart{here})
	link, err := ari.New(ari.Config{URL: "http://" + netip.AddrPortFrom(ip, 8088).String() + "/ari", Username: astconf.ARIUser, Password: password,
		MinBackoff: 100 * time.Millisecond, MaxBackoff: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := New(Options{ConfigDir: etc, Source: containerSource{settings, ip}, Link: link, Control: Control{Path: ctl}, Debounce: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	svc.Start(ctx)
	t.Cleanup(svc.Stop)
	waitFor(t, "the first apply", 10*time.Second, func() bool { return svc.Status(ctx).Config.Revision != "" })
	if out, err := docker("start", name); err != nil {
		t.Fatalf("docker start: %v\n%s", err, out)
	}
	waitFor(t, "the first answer", 60*time.Second, func() bool { return sipStatus(t, ip, "OPTIONS", "x") != 0 })

	// Beside everything below the address asks to register again and again
	var refused, passed atomic.Int64
	watch := func() (stop func()) {
		done, over := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(over)
			for {
				select {
				case <-done:
					return
				default:
				}
				switch sipStatus(t, ip, "REGISTER", "x") {
				case 0:
				case 403:
					refused.Add(1)
				default:
					passed.Add(1)
				}
			}
		}()
		return func() { close(done); <-over }
	}
	stop := watch()
	waitFor(t, "the link", 60*time.Second, func() bool { st := svc.Status(ctx); return st.Connected && st.Asterisk != nil })
	build, err := svc.AsteriskBuild(ctx)
	if err != nil {
		t.Fatal(err)
	}
	calls := func(want int) func() bool { return func() bool { return sipStatus(t, ip, "INVITE", "112") == want } }
	if build.Level < LevelBlockedEmergency {
		time.Sleep(3 * time.Second)
		stop()
		acl, _ := os.ReadFile(filepath.Join(etc, astconf.FilePJSIPACL))
		limits, _ := os.ReadFile(filepath.Join(etc, astconf.FileLimits))
		if !calls(403)() || svc.ModuleHoldsBlocks() || !strings.Contains(string(acl), here) || astconf.HoldsBlocked(limits) || passed.Load() > 0 {
			t.Errorf("level %d does not keep its own list; %d requests passed", build.Level, passed.Load())
		}
		return
	}
	waitFor(t, "a call to 112 that is asked for its password", 30*time.Second, calls(401))
	if !svc.ModuleHoldsBlocks() || !calls(401)() || sipStatus(t, ip, "INVITE", "202") != 403 {
		t.Error("the module does not hold the list alone")
	}
	time.Sleep(2 * time.Second)
	stop()
	if passed.Load() > 0 || refused.Load() < 20 {
		t.Errorf("while the list moved to the module %d requests passed and %d were refused", passed.Load(), refused.Load())
	}

	// Asterisk takes the file it failed to read for one it knows
	limits := filepath.Join(etc, astconf.FileLimits)
	good, err := os.ReadFile(limits)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(limits, append(slices.Clone(good), "[broken\n"...), 0o640); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if err, clear := svc.confirmBlocks(ctx); err == nil || !clear {
			t.Errorf("question %d with a file that does not read: %v, clear %t", i+1, err, clear)
		}
	}
	if err := os.WriteFile(limits, good, 0o640); err != nil {
		t.Fatal(err)
	}
	if err, _ := svc.confirmBlocks(ctx); err != nil {
		t.Errorf("with the file as it was: %v", err)
	}
	// A module that did not load, because it could not open its file, is loaded
	if err := os.Chmod(limits, 0); err != nil {
		t.Fatal(err)
	}
	for _, step := range [][2]string{{"module unload ", "Unloaded"}, {"module load ", "Unable to load"}} {
		if out, err := svc.o.Control.Command(ctx, step[0]+astconf.ModuleLimits); err != nil || !strings.Contains(out, step[1]) {
			t.Fatalf("%s: %q %v", step[0], out, err)
		}
	}
	if err := os.Chmod(limits, 0o640); err != nil {
		t.Fatal(err)
	}
	if err, _ := svc.confirmBlocks(ctx); err != nil || sipStatus(t, ip, "REGISTER", "x") != 403 || !calls(401)() {
		t.Errorf("after a start without the module: %v", err)
	}

	// The next start finds no module
	module := path.Join("/opt/neopbx/asterisk/lib/asterisk/modules", astconf.ModuleLimits)
	started := func() time.Time { return svc.Status(ctx).Asterisk.StartedAt }
	restart := func(from, to string) {
		t.Helper()
		was := started()
		if out, err := docker("exec", "-u", "0", name, "mv", from, to); err != nil {
			t.Fatalf("mv: %v\n%s", err, out)
		}
		if out, err := docker("restart", "-t", "5", name); err != nil {
			t.Fatalf("docker restart: %v\n%s", err, out)
		}
		waitFor(t, "the link after a start", 60*time.Second, func() bool {
			st := svc.Status(ctx)
			return st.Connected && st.Asterisk != nil && st.Asterisk.StartedAt.After(was)
		})
	}
	restart(module, module+".away")
	waitFor(t, "Asterisk's own list", 15*time.Second, func() bool {
		return !svc.ModuleHoldsBlocks() && calls(403)() && sipStatus(t, ip, "REGISTER", "x") == 403
	})
	restart(module+".away", module)
	passed.Store(0)
	stop = watch()
	waitFor(t, "the module's list again", 30*time.Second, calls(401))
	stop()
	if passed.Load() > 0 {
		t.Errorf("while the list moved back to the module %d requests passed", passed.Load())
	}
}
