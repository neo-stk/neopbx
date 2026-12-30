//go:build linux && (amd64 || arm64) && pluginhost_probe

package pluginhost

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHelperSandboxBlocksFileNetworkExecAndSignals(t *testing.T) {
	// Create a real file in a temporary data folder and a real TCP listener on
	// loopback so any successful file read or TCP connect proves a sandbox leak.
	secretDir := t.TempDir()
	secretFile := filepath.Join(secretDir, "server.secret")
	if err := os.WriteFile(secretFile, []byte("top-secret-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	tcpLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcpLn.Close()
	go func() {
		for {
			c, err := tcpLn.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()

	sup := startTestSupervisor(t, SupervisorOptions{
		ConfigEnabled: true,
		Limits:        Limits{Concurrency: 2},
	})
	pid := sup.HelperPID()
	snap := sup.Status()
	if !snap.Sandbox.Active || !snap.Sandbox.NoNewPrivs || !snap.Sandbox.CapsDropped || snap.Sandbox.Seccomp != "allowlist-tsync" {
		t.Fatalf("unexpected sandbox status: %+v", snap.Sandbox)
	}

	if adj, err := os.ReadFile(fmt.Sprintf("/proc/%d/oom_score_adj", pid)); err == nil {
		if strings.TrimSpace(string(adj)) != "1000" {
			t.Errorf("oom_score_adj = %q, want 1000", strings.TrimSpace(string(adj)))
		}
	}

	// Run breakout probes from INSIDE the live sandboxed helper.
	probe, err := sup.ProbeSandbox(context.Background(), SandboxProbeRequest{
		FilePath: secretFile,
		DialAddr: tcpLn.Addr().String(),
		ExecPath: "/bin/true",
		OtherPID: os.Getpid(),
	})
	if err != nil {
		t.Fatalf("ProbeSandbox: %v", err)
	}
	t.Logf("sandbox probe (seccomp=%s landlock=%s): file=%v (%s) net=%v (%s) exec=%v (%s) tgkill=%v (%s) tkill=%v (%s) setown=%v (%s) setown_ex=%v (%s) setsig=%v (%s) async=%v (%s)",
		snap.Sandbox.Seccomp, snap.Sandbox.Landlock,
		probe.FileBlocked, probe.FileError,
		probe.NetBlocked, probe.NetError,
		probe.ExecBlocked, probe.ExecError,
		probe.TgkillOtherBlocked, probe.TgkillOtherError,
		probe.TkillBlocked, probe.TkillError,
		probe.FcntlSetownBlocked, probe.FcntlSetownError,
		probe.FcntlSetownExBlocked, probe.FcntlSetownExError,
		probe.FcntlSetsigBlocked, probe.FcntlSetsigError,
		probe.FcntlAsyncBlocked, probe.FcntlAsyncError,
	)

	checks := []struct {
		name string
		ok   bool
		err  string
	}{
		{"file read", probe.FileBlocked, probe.FileError},
		{"outbound TCP dial", probe.NetBlocked, probe.NetError},
		{"exec /bin/true", probe.ExecBlocked, probe.ExecError},
		{"cross-process tgkill", probe.TgkillOtherBlocked, probe.TgkillOtherError},
		{"tkill", probe.TkillBlocked, probe.TkillError},
		{"fcntl F_SETOWN", probe.FcntlSetownBlocked, probe.FcntlSetownError},
		{"fcntl F_SETOWN_EX", probe.FcntlSetownExBlocked, probe.FcntlSetownExError},
		{"fcntl F_SETSIG", probe.FcntlSetsigBlocked, probe.FcntlSetsigError},
		{"fcntl F_SETFL|O_ASYNC", probe.FcntlAsyncBlocked, probe.FcntlAsyncError},
	}
	for _, c := range checks {
		if !c.ok {
			t.Errorf("sandbox failed to block %s with EPERM/EACCES (got %q)", c.name, c.err)
		}
	}
}
