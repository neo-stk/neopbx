package failover

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"syscall"
	"time"
)

var (
	// hookTime is how long a hook script may take.
	hookTime = 2 * time.Minute
	// hookRest is how long the takeover waits for the output of what a hook
	// that ended left running.
	hookRest = 5 * time.Second
)

// runHook runs the hook script of a takeover and answers what it printed. After
// hookTime it is ended with every program it started, such as a curl that gets
// no answer: one that goes on would hold the takeover up. A program that a
// script which worked leaves running goes on.
func runHook(ctx context.Context, path, backupID string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, hookTime)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, path, "take-over", backupID)
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = hookRest
	err := cmd.Run()
	if errors.Is(err, exec.ErrWaitDelay) {
		// It worked, and something of it still holds the output
		err = nil
	}
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = errors.New("it did not end within " + hookTime.String())
	}
	return out.Bytes(), err
}
