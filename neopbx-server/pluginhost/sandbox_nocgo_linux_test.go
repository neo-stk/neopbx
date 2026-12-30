//go:build linux && (amd64 || arm64) && !cgo

package pluginhost

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func init() {
	if os.Getenv("NEOPBX_TEST_ALL_THREADS_LANDLOCK") == "1" {
		runAllThreadsLandlockChild()
		os.Exit(0)
	}
}

func runAllThreadsLandlockChild() {
	const workers = 4
	ready := make(chan struct{}, workers)
	proceed := make(chan struct{})
	results := make(chan error, workers)

	for range workers {
		go func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			ready <- struct{}{}
			<-proceed
			_, err := os.ReadFile("/etc/passwd")
			results <- err
		}()
	}
	for range workers {
		<-ready
	}

	if err := dropAllCapabilitiesAllThreads(); err != nil {
		fmt.Fprintf(os.Stderr, "drop caps: %v\n", err)
		os.Exit(2)
	}
	if _, _, errno := syscall.AllThreadsSyscall6(unix.SYS_PRCTL, unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0, 0); errno != 0 {
		fmt.Fprintf(os.Stderr, "no_new_privs: %v\n", errno)
		os.Exit(3)
	}
	ll, err := applyDenyAllLandlockAllThreads()
	if err != nil {
		fmt.Fprintf(os.Stderr, "landlock: %v\n", err)
		os.Exit(4)
	}
	if ll == "unavailable" {
		fmt.Println("LANDLOCK_UNAVAILABLE")
		close(proceed)
		return
	}

	close(proceed)
	for i := range workers {
		err := <-results
		if !errors.Is(err, syscall.EACCES) {
			fmt.Fprintf(os.Stderr, "worker %d got %v, want EACCES\n", i, err)
			os.Exit(5)
		}
	}
	fmt.Printf("LANDLOCK_OK=%s\n", ll)
}

func TestAllThreadsLandlockEnforcedOnExistingThreads(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), "NEOPBX_TEST_ALL_THREADS_LANDLOCK=1")
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	if err := cmd.Run(); err != nil {
		t.Fatalf("all-threads Landlock subprocess failed: %v (stdout=%q stderr=%q)", err, out.String(), errOut.String())
	}
	got := strings.TrimSpace(out.String())
	if got == "LANDLOCK_UNAVAILABLE" {
		t.Skip("kernel does not expose Landlock ABI")
	}
	if !strings.HasPrefix(got, "LANDLOCK_OK=") {
		t.Fatalf("unexpected subprocess output %q (stderr=%q)", got, errOut.String())
	}
}
