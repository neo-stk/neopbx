package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/sipkeep"
)

// keeperRenewal gives the SIP keeper (package sipkeep) the binary an
// update installed, as neopbx.sh update does. The server's update restarts
// the server alone; the keeper holds the web callers' calls over that
// restart, so it is never restarted while it holds any.
//
// An install has two keeper units side by side (#2319), the second named
// like the first with -b, on the socket sipkeep.Sockets names. The new
// binary goes into a slot whose keeper holds nothing, or else the one that
// does not run; once that keeper answers, the other is drained: it ends once
// it holds nothing, and its unit is disabled. If the new keeper does not
// answer, the one before keeps taking the web callers' sockets. An
// install without the second unit is renewed as before: only while its
// keeper holds nothing, waiting up to Wait.
type keeperRenewal struct {
	Unit string
	// Binary is the installed server binary, which asks the keeper.
	Binary string
	// Socket is the first keeper's socket; "" is sipkeep.DefaultSocket.
	Socket string
	// Run runs a command and returns its output; nil runs it.
	Run   func(ctx context.Context, name string, args ...string) ([]byte, error)
	Sleep func(time.Duration)
	// Wait is how long it waits for a keeper to hold nothing when no slot
	// is free; zero is a minute.
	Wait time.Duration
	// Answer is how long the new keeper may take to answer; zero is 15
	// seconds.
	Answer time.Duration
	Logf   func(format string, v ...any)
}

func (k keeperRenewal) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if k.Run != nil {
		return k.Run(ctx, name, args...)
	}
	return exec.CommandContext(ctx, name, args...).Output()
}

func (k keeperRenewal) sleep(d time.Duration) {
	if k.Sleep != nil {
		k.Sleep(d)
		return
	}
	time.Sleep(d)
}

// secondKeeperUnit is the unit of the second keeper slot.
func secondKeeperUnit(unit string) string {
	return strings.TrimSuffix(unit, ".service") + "-b.service"
}

// keeperSlot is one keeper unit, its socket, and what it said.
type keeperSlot struct {
	unit, socket string
	active       bool
	// held is how many connections it holds; -1 when it does not say
	held int
}

// status asks the keeper at socket, as the keeper unit's user (the only
// one it answers), for its state.
func (k keeperRenewal) status(ctx context.Context, user, socket string) (sipkeep.State, bool) {
	out, err := k.run(ctx, "runuser", "-u", user, "--", k.Binary, "sip-keeper", "status", "--json", "--socket", socket)
	if err != nil {
		return sipkeep.State{}, false
	}
	var st sipkeep.State
	if err := json.Unmarshal(out, &st); err != nil {
		return sipkeep.State{}, false
	}
	return st, true
}

func (k keeperRenewal) Do(ctx context.Context) {
	second := secondKeeperUnit(k.Unit)
	if out, _ := k.run(ctx, "systemctl", "show", "-p", "LoadState", "--value", second); strings.TrimSpace(string(out)) != "loaded" {
		k.oneKeeper(ctx)
		return
	}
	base := k.Socket
	if base == "" {
		base = sipkeep.DefaultSocket
	}
	sockets := sipkeep.Sockets(base)
	slots := []keeperSlot{{unit: k.Unit, socket: sockets[0], held: -1}, {unit: second, socket: sockets[1], held: -1}}
	for i := range slots {
		_, err := k.run(ctx, "systemctl", "is-active", "--quiet", slots[i].unit)
		slots[i].active = err == nil
	}
	if !slots[0].active && !slots[1].active {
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
	held := func() {
		for i := range slots {
			slots[i].held = -1
			if !slots[i].active {
				continue
			}
			if st, ok := k.status(ctx, user, slots[i].socket); ok {
				slots[i].held = st.Held
			}
		}
	}
	// The new binary goes where a keeper holds nothing (it is replaced in
	// place, as with one slot), else where no keeper runs
	free := func() int {
		for i, s := range slots {
			if s.active && s.held == 0 {
				return i
			}
		}
		for i, s := range slots {
			if !s.active {
				return i
			}
		}
		return -1
	}
	held()
	target := free()
	wait := k.Wait
	if wait == 0 {
		wait = time.Minute
	}
	for waited := time.Duration(0); target < 0 && waited < wait; waited += 2 * time.Second {
		k.sleep(2 * time.Second)
		held()
		target = free()
	}
	if target < 0 {
		k.Logf("Both SIP keepers hold connections of signed-in apps and web callers (%s), so they keep running the binary before; the next update replaces one.", heldText(slots))
		return
	}
	other := slots[1-target]
	t := slots[target]
	_, _ = k.run(ctx, "systemctl", "enable", t.unit)
	if _, err := k.run(ctx, "systemctl", "restart", t.unit); err != nil {
		k.Logf("The new SIP keeper (%s) did not start, so the one before keeps taking the connections of signed-in apps and web callers: %v", t.unit, err)
		return
	}
	answer := k.Answer
	if answer == 0 {
		answer = 15 * time.Second
	}
	_, up := k.status(ctx, user, t.socket)
	for waited := time.Duration(0); !up && waited < answer; waited += time.Second {
		k.sleep(time.Second)
		_, up = k.status(ctx, user, t.socket)
	}
	if !up {
		k.Logf("WARN: The new SIP keeper (%s) does not answer, so the one before keeps taking the connections of signed-in apps and web callers. Its log: journalctl -u %s", t.unit, t.unit)
		return
	}
	if !other.active {
		k.Logf("The SIP keeper runs the new binary (%s).", t.unit)
		return
	}
	// The one before takes no new device now and ends once it holds none;
	// disabled, it does not come back at the next boot
	st, err := k.run(ctx, "runuser", "-u", user, "--", k.Binary, "sip-keeper", "drain", "--socket", other.socket)
	if err != nil {
		k.Logf("WARN: The SIP keeper before (%s) did not take the drain (a release before the second slot, #2319), so it keeps taking the connections of signed-in apps and web callers; the next update that finds it holding none replaces it: %v", other.unit, err)
		return
	}
	_, _ = k.run(ctx, "systemctl", "disable", other.unit)
	var n int
	if _, err := fmt.Sscanf(strings.TrimSpace(string(st)), "%d", &n); err == nil && n > 0 {
		k.Logf("The SIP keeper runs the new binary (%s); the one before (%s) ends once its %d connection(s) of signed-in apps and web callers are over.", t.unit, other.unit, n)
		return
	}
	k.Logf("The SIP keeper runs the new binary (%s).", t.unit)
}

func heldText(slots []keeperSlot) string {
	parts := make([]string, len(slots))
	for i, s := range slots {
		n := "an unknown number"
		if s.held >= 0 {
			n = fmt.Sprint(s.held)
		}
		parts[i] = s.unit + ": " + n
	}
	return strings.Join(parts, ", ")
}

// oneKeeper renews an install with one keeper unit: restarted only while
// its keeper holds nothing, waiting up to Wait; else it keeps running the
// binary before and the next update tries again.
func (k keeperRenewal) oneKeeper(ctx context.Context) {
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
	wait := k.Wait
	if wait == 0 {
		wait = time.Minute
	}
	held := func() int {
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
	n := held()
	for waited := time.Duration(0); n != 0 && waited < wait; waited += 2 * time.Second {
		k.sleep(2 * time.Second)
		n = held()
	}
	if n != 0 {
		count := "an unknown number of"
		if n > 0 {
			count = fmt.Sprint(n)
		}
		k.Logf("The SIP keeper holds %s connection(s) of signed-in apps and web callers, so it keeps running the binary before; the next update replaces it.", count)
		return
	}
	if _, err := k.run(ctx, "systemctl", "restart", k.Unit); err != nil {
		k.Logf("The SIP keeper (%s) did not restart: %v", k.Unit, err)
		return
	}
	k.Logf("The SIP keeper runs the new binary.")
}
