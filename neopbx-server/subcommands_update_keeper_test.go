package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The console's native update gives the SIP keeper the new binary only
// while it holds no web caller call (#2016).
func TestTheUpdateRestartsTheSIPKeeperOnlyWhileItHoldsNoCall(t *testing.T) {
	type answer struct {
		active bool
		// held is what each status answers in turn; "x" fails
		held []string
	}
	renew := func(a answer) (commands []string, log string) {
		var logged []string
		k := keeperRenewal{
			Unit:   "neopbx-sip-keeper.service",
			Binary: "/opt/neopbx/bin/neopbx-server",
			Wait:   6 * time.Second,
			Sleep:  func(time.Duration) {},
			Logf:   func(format string, v ...any) { logged = append(logged, fmt.Sprintf(format, v...)) },
			Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
				cmd := name + " " + strings.Join(args, " ")
				commands = append(commands, cmd)
				switch {
				case strings.HasPrefix(cmd, "systemctl is-active"):
					if !a.active {
						return nil, errors.New("inactive")
					}
				case strings.HasPrefix(cmd, "systemctl show -p User"):
					return []byte("neopbx\n"), nil
				case strings.HasPrefix(cmd, "runuser"):
					if len(a.held) == 0 {
						return nil, errors.New("no answer")
					}
					h := a.held[0]
					if len(a.held) > 1 {
						a.held = a.held[1:]
					}
					if h == "x" {
						return nil, errors.New("no answer")
					}
					return []byte(h + "\n"), nil
				}
				return nil, nil
			},
		}
		k.Do(t.Context())
		return commands, strings.Join(logged, "\n")
	}
	restarted := func(commands []string) bool {
		for _, c := range commands {
			if c == "systemctl restart neopbx-sip-keeper.service" {
				return true
			}
		}
		return false
	}

	commands, _ := renew(answer{active: false})
	if !strings.Contains(strings.Join(commands, "\n"), "systemctl enable --now neopbx-sip-keeper.service") {
		t.Errorf("a keeper that does not run is not started: %q", commands)
	}

	commands, _ = renew(answer{active: true, held: []string{"0"}})
	if !restarted(commands) {
		t.Errorf("a keeper that holds no call is not restarted: %q", commands)
	}
	if !strings.Contains(strings.Join(commands, "\n"), "runuser -u neopbx -- /opt/neopbx/bin/neopbx-server sip-keeper status") {
		t.Errorf("the keeper is not asked as its unit's user: %q", commands)
	}

	commands, log := renew(answer{active: true, held: []string{"2"}})
	if restarted(commands) {
		t.Error("a keeper that holds calls is restarted")
	}
	if !strings.Contains(log, "holds 2 web caller call(s)") {
		t.Errorf("the log does not say the keeper stays: %q", log)
	}

	commands, log = renew(answer{active: true, held: []string{"x"}})
	if restarted(commands) {
		t.Error("a keeper that does not say what it holds is restarted")
	}
	if !strings.Contains(log, "an unknown number of") {
		t.Errorf("the log does not say the count is unknown: %q", log)
	}

	commands, _ = renew(answer{active: true, held: []string{"1", "1", "0"}})
	if !restarted(commands) {
		t.Errorf("a keeper whose call ended within the wait is not restarted: %q", commands)
	}
}
