package main

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// keeperRenewal gives the SIP keeper's unit (package sipkeep) the binary an
// update installed, as neopbx.sh update does: the server's update restarts
// the server alone, and the keeper, which holds the web callers' calls
// over that restart, is restarted only while it holds none. A keeper that
// still holds calls after Wait keeps running the binary before; the next
// update replaces it.
type keeperRenewal struct {
	Unit string
	// Binary is the installed server binary, which asks the keeper.
	Binary string
	// Run runs a command and returns its output; nil runs it.
	Run   func(ctx context.Context, name string, args ...string) ([]byte, error)
	Sleep func(time.Duration)
	// Wait is how long it waits for the keeper to hold nothing; zero is a
	// minute.
	Wait time.Duration
	Logf func(format string, v ...any)
}

func (k keeperRenewal) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if k.Run != nil {
		return k.Run(ctx, name, args...)
	}
	return exec.CommandContext(ctx, name, args...).Output()
}

// held asks the keeper, as the keeper unit's user (the only one it
// answers), how many connections it holds; -1 when it does not say.
func (k keeperRenewal) held(ctx context.Context, user string) int {
	out, err := k.run(ctx, "runuser", "-u", user, "--", k.Binary, "sip-keeper", "status")
	if err != nil {
		return -1
	}
	var n int
	if _, err := fmt.Sscanf(strings.TrimSpace(string(out)), "%d", &n); err != nil || n < 0 {
		return -1
	}
	return n
}

func (k keeperRenewal) Do(ctx context.Context) {
	if _, err := k.run(ctx, "systemctl", "is-active", "--quiet", k.Unit); err != nil {
		if _, err := k.run(ctx, "systemctl", "enable", "--now", k.Unit); err != nil {
			k.Logf("The SIP keeper (%s) did not start: %v", k.Unit, err)
		}
		return
	}
	out, err := k.run(ctx, "systemctl", "show", "-p", "User", "--value", k.Unit)
	user := strings.TrimSpace(string(out))
	if err != nil || user == "" {
		k.Logf("The SIP keeper (%s) names no user, so it keeps running the binary before.", k.Unit)
		return
	}
	wait, sleep := k.Wait, k.Sleep
	if wait == 0 {
		wait = time.Minute
	}
	if sleep == nil {
		sleep = time.Sleep
	}
	n := k.held(ctx, user)
	for waited := time.Duration(0); n != 0 && waited < wait; waited += 2 * time.Second {
		sleep(2 * time.Second)
		n = k.held(ctx, user)
	}
	if n != 0 {
		calls := "an unknown number of"
		if n > 0 {
			calls = fmt.Sprint(n)
		}
		k.Logf("The SIP keeper holds %s web caller call(s), so it keeps running the binary before; the next update replaces it.", calls)
		return
	}
	if _, err := k.run(ctx, "systemctl", "restart", k.Unit); err != nil {
		k.Logf("The SIP keeper (%s) did not restart: %v", k.Unit, err)
		return
	}
	k.Logf("The SIP keeper runs the new binary.")
}
