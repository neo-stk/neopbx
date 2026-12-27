package pbx

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
)

func init() {
	blocksPause, blocksPatience, blocksLoadPause = 5*time.Millisecond, 5*time.Second, 50*time.Millisecond
}

// blockingAsterisk is a stand-in for the Asterisk behind the link and the
// control socket that remembers which address list it has loaded: its own, the
// module's or none. A reload that takes the last one away is a gap.
type blockingAsterisk struct {
	*testLink
	dir string

	mu sync.Mutex
	// level is its build's; answer is what it says to a reload of the module,
	// "" for what it does.
	level       int
	answer      []string
	acl, module bool
	reloads     []string
	gaps        []string
	// loadsAfter is how many tries to load the module fail before one works, 0
	// for one that never does; loads counts them.
	loadsAfter, loads int
}

func (a *blockingAsterisk) read(name string) string {
	b, _ := os.ReadFile(filepath.Join(a.dir, name))
	return string(b)
}

// boot is a start of Asterisk: it reads every file.
func (a *blockingAsterisk) boot(level int, answer ...string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.level, a.answer = level, answer
	a.acl = strings.Contains(a.read(astconf.FilePJSIPACL), "deny = ")
	a.module = level >= LevelBlockedEmergency && len(answer) == 0 && astconf.HoldsBlocked([]byte(a.read(astconf.FileLimits)))
}

func (a *blockingAsterisk) load(name string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	held := a.acl || a.module
	switch name {
	case "res_pjsip.so":
		a.acl = strings.Contains(a.read(astconf.FilePJSIPACL), "deny = ")
	case astconf.ModuleLimits:
		if len(a.answer) == 0 {
			a.module = a.level >= LevelBlockedEmergency && astconf.HoldsBlocked([]byte(a.read(astconf.FileLimits)))
		}
	}
	a.reloads = append(a.reloads, name)
	if held && !a.acl && !a.module {
		a.gaps = append(a.gaps, name)
	}
}

func (a *blockingAsterisk) ReloadModule(ctx context.Context, name string) error {
	a.mu.Lock()
	missing := name == astconf.ModuleLimits && slices.Contains(a.answer, "No such module")
	a.mu.Unlock()
	if missing {
		return asterisk.ErrNotFound
	}
	a.load(name)
	return a.testLink.ReloadModule(ctx, name)
}

func (a *blockingAsterisk) reply(command string) string {
	a.mu.Lock()
	level := a.level
	said := ""
	if command == "module reload "+astconf.ModuleLimits && len(a.answer) > 0 {
		said = a.answer[0]
		if len(a.answer) > 1 || strings.Contains(said, "queued") {
			a.answer = a.answer[1:]
		}
	}
	a.mu.Unlock()
	switch {
	case command == "core show version":
		return fmt.Sprintf("Asterisk 24.0.0 built by neopbx level %d 24.0.0-b8bd3c992d89 @ neopbx-build on a x86_64 running Linux on 2026-11-05 13:20:25 UTC\n", level)
	case said != "":
		return said
	case strings.HasPrefix(command, "module load "):
		a.mu.Lock()
		a.loads++
		works := a.loadsAfter > 0 && a.loads > a.loadsAfter
		if works {
			a.answer = nil
		}
		a.mu.Unlock()
		if !works {
			return "Unable to load module " + astconf.ModuleLimits + "\n"
		}
		a.load(astconf.ModuleLimits)
		return "Loaded " + astconf.ModuleLimits + "\n"
	case strings.HasPrefix(command, "module reload "):
		a.load(strings.TrimPrefix(command, "module reload "))
		return "Module '" + strings.TrimPrefix(command, "module reload ") + "' reloaded successfully.\n"
	}
	return ""
}

func (a *blockingAsterisk) holds() (acl, module bool, gaps []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.acl, a.module, slices.Clone(a.gaps)
}

func (a *blockingAsterisk) reloaded(name string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := 0
	for _, r := range a.reloads {
		if r == name {
			n++
		}
	}
	return n
}

func blockingHarness(t *testing.T, dir string) (*harness, *blockingAsterisk, *atomic.Int64) {
	t.Helper()
	ast := &blockingAsterisk{dir: dir}
	h := newHarnessIn(t, dir, func(o *Options) {
		ast.testLink = o.Link.(*testLink)
		o.Link = ast
	})
	h.control.reply = ast.reply
	h.src.edit(blocking("192.0.2.66/32"))
	moved := &atomic.Int64{}
	h.svc.SetBlocksMoved(func() { moved.Add(1) })
	return h, ast, moved
}

// blocking is the address list as security.Part writes it, for both.
func blocking(networks ...string) func(*Model) {
	return func(m *Model) {
		m.Asterisk.ACL = astconf.ACL{Deny: networks, Permit: []string{"192.0.2.67/32"}}
		m.Asterisk.Blocked = &astconf.Blocked{Networks: networks, Except: []string{"192.0.2.67/32"}}
	}
}

// settles lets the service's own changes go through until cond holds.
func (h *harness) settles(what string, cond func() bool) {
	h.t.Helper()
	h.eventually(what, func() bool { h.clk.Advance(100 * time.Millisecond); return cond() })
}

// TestTheAddressListMovesToTheModuleAndBackWithoutAGap: an Asterisk from
// before the module could hold the list gets the files as ever. One that can
// gets the list twice, and its own is emptied once the module confirmed it;
// a new block then reloads the module alone. A module that is gone after a
// start and an older build bring Asterisk's own list back.
func TestTheAddressListMovesToTheModuleAndBackWithoutAGap(t *testing.T) {
	h, ast, moved := blockingHarness(t, t.TempDir())
	started := testStart.Add(-time.Hour)
	ast.boot(LevelBlockedEmergency - 1)
	h.start()
	own := func() bool {
		acl, _, _ := ast.holds()
		return acl && !h.svc.ModuleHoldsBlocks() && strings.Contains(h.file(astconf.FilePJSIPACL), "deny = 192.0.2.66/32")
	}
	module := func() bool {
		acl, module, _ := ast.holds()
		return !acl && module && h.svc.ModuleHoldsBlocks()
	}
	h.connect(started)
	h.settles("the older Asterisk's own list", own)
	if astconf.HoldsBlocked([]byte(h.file(astconf.FileLimits))) || strings.Contains(h.file(astconf.FileExtensions), "remote_addr") {
		t.Error("an Asterisk from before it got the list for the module")
	}

	ast.boot(LevelBlockedEmergency)
	h.connect(started.Add(time.Minute))
	h.settles("the module's list", module)
	if moved.Load() != 1 || strings.Contains(h.file(astconf.FilePJSIPACL), "192.0.2") ||
		!strings.Contains(h.file(astconf.FileLimits), "except = 192.0.2.67/32") || !strings.Contains(h.file(astconf.FileExtensions), "Stasis(neopbx,device,${CHANNEL(pjsip,remote_addr)})") {
		t.Errorf("moved %d times, pjsip_acl.conf:\n%s", moved.Load(), h.file(astconf.FilePJSIPACL))
	}
	before := ast.reloaded("res_pjsip.so")
	limits := ast.reloaded(astconf.ModuleLimits)
	h.change(blocking("192.0.2.66/32", "203.0.113.0/24"))
	h.settles("the new block", func() bool {
		return strings.Contains(h.file(astconf.FileLimits), "network = 203.0.113.0/24") && ast.reloaded(astconf.ModuleLimits) > limits
	})
	if n := ast.reloaded("res_pjsip.so"); n != before {
		t.Errorf("a new block reloaded res_pjsip.so %d times", n-before)
	}

	ast.boot(LevelBlockedEmergency, "No such module 'res_pjsip_neopbx_limits.so'\n")
	h.connect(started.Add(2 * time.Minute))
	h.settles("Asterisk's own list without the module", own)

	ast.boot(LevelBlockedEmergency)
	h.connect(started.Add(3 * time.Minute))
	h.settles("the module's list again", module)
	ast.boot(LevelBlockedEmergency - 1)
	h.connect(started.Add(4 * time.Minute))
	h.settles("the older Asterisk's own list again", func() bool {
		return own() && !astconf.HoldsBlocked([]byte(h.file(astconf.FileLimits)))
	})
	if _, _, gaps := ast.holds(); len(gaps) > 0 || moved.Load() != 4 {
		t.Errorf("moved %d times, nobody held the list after a reload of %v", moved.Load(), gaps)
	}
}

// TestTheModuleHoldsTheAddressListOnceAsteriskConfirmsIt: a reload that waits
// until Asterisk has started is no answer yet, and a module that reports a
// failure never gets the list alone.
func TestTheModuleHoldsTheAddressListOnceAsteriskConfirmsIt(t *testing.T) {
	h, ast, _ := blockingHarness(t, t.TempDir())
	queued := "Asterisk cannot reload a module yet; request queued\n"
	ast.boot(LevelBlockedEmergency, queued, queued)
	h.start()
	h.connect(testStart.Add(-time.Hour))
	h.settles("the module's list", h.svc.ModuleHoldsBlocks)

	h, ast, moved := blockingHarness(t, t.TempDir())
	ast.boot(LevelBlockedEmergency, "The module 'res_pjsip_neopbx_limits.so' reported a reload failure\n")
	h.start()
	h.connect(testStart.Add(-time.Hour))
	h.settles("the list for the module", func() bool { return astconf.HoldsBlocked([]byte(h.file(astconf.FileLimits))) })
	asked := func() int {
		n := 0
		for _, c := range h.control.got() {
			if c == "module reload "+astconf.ModuleLimits {
				n++
			}
		}
		return n
	}
	h.settles("the question", func() bool { return asked() > 0 })
	for range 20 {
		h.clk.Advance(100 * time.Millisecond)
		time.Sleep(time.Millisecond)
	}
	if h.svc.ModuleHoldsBlocks() || moved.Load() != 0 || !strings.Contains(h.file(astconf.FilePJSIPACL), "deny = 192.0.2.66/32") {
		t.Error("a module that failed holds the list")
	}
}

// TestAModuleThatAsteriskStartedWithoutIsLoaded: when it does not load at once,
// Asterisk's own list is back before the next try, and after a few tries it
// stays there.
func TestAModuleThatAsteriskStartedWithoutIsLoaded(t *testing.T) {
	h, ast, _ := blockingHarness(t, t.TempDir())
	ast.boot(LevelBlockedEmergency)
	h.start()
	started := testStart.Add(-time.Hour)
	h.connect(started)
	h.settles("the module's list", h.svc.ModuleHoldsBlocks)
	own := func() bool { acl, _, _ := ast.holds(); return acl && !h.svc.ModuleHoldsBlocks() }
	tries := func() int { ast.mu.Lock(); defer ast.mu.Unlock(); return ast.loads }

	const without = "The module 'res_pjsip_neopbx_limits.so' was not properly initialized.\n"
	ast.loadsAfter = 2
	ast.boot(LevelBlockedEmergency, without)
	h.connect(started.Add(time.Minute))
	h.settles("Asterisk's own list", own)
	h.settles("the module's list again", h.svc.ModuleHoldsBlocks)

	ast.mu.Lock()
	ast.loadsAfter, ast.loads = 0, 0
	ast.mu.Unlock()
	ast.boot(LevelBlockedEmergency, without)
	h.connect(started.Add(2 * time.Minute))
	h.settles("the last try", func() bool { return own() && tries() >= blocksLoads })
	time.Sleep(4 * blocksLoadPause)
	// The apply that brought the list back asked once more
	if n := tries(); n > 2*blocksLoads {
		t.Errorf("%d tries to load the module", n)
	}
}

// TestARestartOfTheServerLeavesTheAddressListWhereItIs: the next server finds
// the module's list in the files, before it reaches Asterisk and after.
func TestARestartOfTheServerLeavesTheAddressListWhereItIs(t *testing.T) {
	dir := t.TempDir()
	h, ast, _ := blockingHarness(t, dir)
	ast.boot(LevelBlockedEmergency)
	h.start()
	h.connect(testStart.Add(-time.Hour))
	h.settles("the module's list", func() bool {
		acl, _, _ := ast.holds()
		p, err := astconf.ReadPending(dir)
		return h.svc.ModuleHoldsBlocks() && !acl && err == nil && len(p.Reload) == 0
	})
	h.svc.Stop()
	acl, limits := h.file(astconf.FilePJSIPACL), h.file(astconf.FileLimits)

	h, ast, moved := blockingHarness(t, dir)
	ast.boot(LevelBlockedEmergency)
	h.start()
	if !h.svc.ModuleHoldsBlocks() || h.file(astconf.FilePJSIPACL) != acl || h.file(astconf.FileLimits) != limits {
		t.Fatal("the next server moved the list before it reached Asterisk")
	}
	h.connect(testStart.Add(-time.Hour))
	h.settles("the question", func() bool { return slices.Contains(h.control.got(), "module reload "+astconf.ModuleLimits) })
	if n := ast.reloaded("res_pjsip.so"); !h.svc.ModuleHoldsBlocks() || moved.Load() != 0 || n != 0 {
		t.Errorf("the next server moved the list %d times, %d reloads of res_pjsip.so", moved.Load(), n)
	}
}
