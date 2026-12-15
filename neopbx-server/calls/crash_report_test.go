//go:build calls

package calls_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
)

// A farm Asterisk that dies says how in a failed test's report: Docker's
// state with the signal, its log files read from the stopped container,
// and the core it left, saved for .github/test-stack/backtrace.sh, when
// the kernel's core_pattern puts cores into the container (CI sets
// /tmp/core.%e.%p.%t). #1270 lost all of that: the report read the files
// with docker exec, which a stopped container refuses.
func TestADeadAsteriskSaysHowItDied(t *testing.T) {
	t.Parallel()
	p := calls.Start(t, calls.Setup{Extensions: aliceAndBob(), OmitFailureLogs: true})
	sb := sandbox.Get(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// Asterisk dies on purpose here; the engine's end would otherwise
	// fail the test over the session it can no longer close
	p.StopEngine()
	mine := filepath.Join(sandbox.CoreDir(), p.Asterisk.Name+"-*core*")
	t.Cleanup(func() {
		left, _ := filepath.Glob(mine)
		for _, f := range left {
			_ = os.Remove(f)
		}
	})

	// To Asterisk itself: docker-init forwards no SIGSEGV
	out, code, err := sb.Docker.Exec(ctx, p.Asterisk.ID, "sh", "-c",
		`for d in /proc/[0-9]*; do [ "$(cat $d/comm 2>/dev/null)" = asterisk.bin ] && kill -SEGV "${d#/proc/}"; done; true`)
	if err != nil || code != 0 {
		t.Fatalf("could not send SIGSEGV to Asterisk: %v %d %s", err, code, out)
	}
	if _, err := sb.Docker.WaitContainer(ctx, p.Asterisk.ID); err != nil {
		t.Fatalf("the container did not stop: %v", err)
	}
	report := p.Asterisk.Report(ctx)
	t.Logf("the report:\n%s", firstLines(report, 12))
	if !strings.Contains(report, "--- container: exited, exit code 139 (SIGSEGV)") {
		t.Error("the report does not say Asterisk died of SIGSEGV")
	}
	if !strings.Contains(report, "--- full.log\n") || !strings.Contains(report, "Asterisk Ready") {
		t.Error("the report does not have full.log of the stopped container")
	}

	pattern, err := os.ReadFile("/proc/sys/kernel/core_pattern")
	must(t, err)
	// A pattern that pipes to a program (apport, systemd-coredump) keeps
	// the core out of the container; a bare "core" leaves it in Asterisk's
	// folder, an absolute one under /tmp in /tmp
	if strings.HasPrefix(string(pattern), "|") {
		t.Logf("core_pattern is %q: no core expected in the container", strings.TrimSpace(string(pattern)))
		if !strings.Contains(report, "--- no core in the container") {
			t.Error("the report does not say why there is no core")
		}
		return
	}
	cores, _ := filepath.Glob(mine)
	if len(cores) != 1 || !strings.Contains(report, "--- cores, for .github/test-stack/backtrace.sh") {
		t.Fatalf("saved cores %v, report says cores: %v", cores, strings.Contains(report, "--- cores"))
	}
	if st, err := os.Stat(cores[0]); err != nil || st.Size() < 1<<20 {
		t.Errorf("the core %s: %v", cores[0], err)
	}
}

func firstLines(s string, n int) string {
	lines := strings.SplitN(s, "\n", n+1)
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n")
}
