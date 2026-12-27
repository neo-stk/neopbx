package pbx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Where the address list keeps blocked addresses out of SIP (#3205).
//
// Asterisk's own list (pjsip_acl.conf) and the firewall set refuse a blocked
// address before anything reads the number it dials. From LevelBlockedEmergency
// on NeoPBX's own module can hold the list instead, and lets emergency calls
// through. There must be no moment in which nobody holds it, so the list
// moves in steps:
//
//  1. The level is known: neopbx_limits.conf gets the list too. Asterisk's
//     own list and the firewall still refuse everything.
//  2. Asterisk confirms that the module loaded the file: its own list and the
//     firewall set are emptied.
//
// Asterisk is asked again after each of its starts. An older build, a module
// that is not there or one that doesn't confirm brings the other two back,
// and everything is as before the module could do it. A module that Asterisk
// has but did not load, for a file it could not open at its start, is loaded
// here: without it SIP requests have no limit either.

// blockState is how far that is. It starts with what the files say that the
// server before this one left, so a restart of the server moves nothing.
type blockState struct {
	read bool
	// section: neopbx_limits.conf has the list. held: the module confirmed
	// it, and Asterisk's own list is empty.
	section, held bool
	// said is why the module does not hold it, as the log last had it
	said string
}

// How long the module gets to confirm, and how long between two questions.
// Tests shorten them.
var (
	blocksPatience = 20 * time.Second
	blocksPause    = time.Second
	// blocksLoads is how often in a row the module is loaded when it is not
	// there, blocksLoadPause the time between.
	blocksLoads     = 5
	blocksLoadPause = 30 * time.Second
)

// errNotLoaded: Asterisk runs without the module and could not load it.
var errNotLoaded = errors.New("the module is not loaded, so SIP requests have no limit either")

// ModuleHoldsBlocks reports whether NeoPBX's module in Asterisk keeps blocked
// addresses out now, and lets their emergency calls through.
func (s *Service) ModuleHoldsBlocks() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.blocks.held
}

// SetBlocksMoved names what runs after the list moved between Asterisk's own
// list and the module (ModuleHoldsBlocks).
func (s *Service) SetBlocksMoved(fn func()) {
	s.mu.Lock()
	s.blocksMoved = fn
	s.mu.Unlock()
}

// placeBlocks leaves the address list in the configuration only where it
// belongs now.
func (s *Service) placeBlocks(cfg *astconf.Config) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := &s.st.blocks
	if !b.read {
		b.read = true
		*b = blocksOnDisk(s.o.ConfigDir)
	}
	switch {
	case s.o.Control == nil:
		b.section = false
	case s.st.build.Read:
		b.section = s.st.build.Level >= LevelBlockedEmergency
	}
	b.held = b.held && b.section
	switch {
	case !b.section:
		cfg.Blocked = nil
	case b.held && cfg.Blocked != nil:
		cfg.ACL = astconf.ACL{}
	}
}

// blocksOnDisk reads the state from the files as they are.
func blocksOnDisk(dir string) blockState {
	b := blockState{read: true}
	limits, err := os.ReadFile(filepath.Join(dir, astconf.FileLimits))
	if err != nil {
		return b
	}
	b.section = astconf.HoldsBlocked(limits)
	acl, err := os.ReadFile(filepath.Join(dir, astconf.FilePJSIPACL))
	if err == nil {
		deny, _ := aclLists(acl)
		b.held = b.section && len(deny) == 0
	}
	return b
}

// askBlocks has the module asked soon whether it holds the list.
func (s *Service) askBlocks() {
	select {
	case s.blocksAsk <- struct{}{}:
	default:
	}
}

func (s *Service) watchBlocks(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.blocksAsk:
			s.settleBlocks(ctx)
		}
	}
}

// settleBlocks asks until the answer is clear or the time is over, and moves
// the list accordingly. For a module that could not be loaded it asks some more
// times after that.
func (s *Service) settleBlocks(ctx context.Context) {
	if s.o.Control == nil {
		return
	}
	end, loads := time.Now().Add(blocksPatience), 0
	for {
		err, clear := s.confirmBlocks(ctx)
		if ctx.Err() != nil || errors.Is(err, ErrNotRunning) {
			// The next connect asks again
			return
		}
		pause := blocksPause
		if clear || time.Now().After(end) {
			s.moveBlocks(err)
			if loads++; !errors.Is(err, errNotLoaded) || loads >= blocksLoads {
				return
			}
			pause = blocksLoadPause
		}
		select {
		case <-ctx.Done():
			return
		case <-s.blocksAsk:
			// Asterisk may have started again
			end, loads = time.Now().Add(blocksPatience), 0
		case <-time.After(pause):
		}
	}
}

// confirmBlocks answers nil when the running Asterisk's module has the
// address list of neopbx_limits.conf. A reload tells: once Asterisk has
// started, it says that one is done only for a module that runs and read its
// file, or knows it already (toBeRead). clear is false for an answer that may
// be another one soon.
func (s *Service) confirmBlocks(ctx context.Context) (err error, clear bool) {
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	build, err := s.AsteriskBuild(cctx)
	if err != nil {
		return err, false
	}
	if build.Level < LevelBlockedEmergency {
		return fmt.Errorf("level %d is from before it could", build.Level), true
	}
	if _, err := s.o.Control.Command(cctx, "core waitfullybooted"); err != nil {
		return err, false
	}
	if !s.lockFiles(cctx) {
		return cctx.Err(), false
	}
	defer s.unlockFiles()
	if !blocksOnDisk(s.o.ConfigDir).section {
		return errors.New("its file has no address list"), true
	}
	if err := toBeRead(filepath.Join(s.o.ConfigDir, astconf.FileLimits)); err != nil {
		return err, true
	}
	out, err := s.o.Control.Command(cctx, "module reload "+astconf.ModuleLimits)
	if err != nil {
		return err, false
	}
	if strings.Contains(out, "reloaded successfully") {
		return nil, true
	}
	if strings.Contains(out, "No such module") || strings.Contains(out, "not properly initialized") {
		// It loads only with a file that it read
		out, err := s.o.Control.Command(cctx, "module load "+astconf.ModuleLimits)
		if err == nil && strings.Contains(out, "Loaded ") {
			logging.Logf("pbx", "Asterisk ran without its module %s; it is loaded now", astconf.ModuleLimits)
			return nil, true
		}
		return fmt.Errorf("%w: Asterisk said %q", errNotLoaded, strings.TrimSpace(out)), true
	}
	busy := strings.Contains(out, "queued") || strings.Contains(out, "in progress")
	return fmt.Errorf("Asterisk said %q", strings.TrimSpace(out)), !busy
}

// toBeRead has Asterisk read a file at the next reload. It skips one whose size
// and modification time it has seen, and it notes them before it reads: after
// a file that it could not read, the next reload would be a success too. The
// time moves by seconds, since not every file system keeps less.
func toBeRead(path string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	at := time.Now()
	if next := fi.ModTime().Add(2 * time.Second); at.Before(next) {
		at = next
	}
	return os.Chtimes(path, at, at)
}

// moveBlocks takes what confirmBlocks found: the list goes to the module, or
// back to Asterisk's own list and the firewall.
func (s *Service) moveBlocks(err error) {
	s.mu.Lock()
	b := &s.st.blocks
	was, moved, said := b.held, s.blocksMoved, b.said
	b.held, b.said = err == nil, ""
	if err != nil {
		b.said = err.Error()
	}
	s.mu.Unlock()
	switch {
	case was == (err == nil):
		if err != nil && err.Error() != said {
			logging.Logf("pbx", "Blocked addresses: Asterisk's own list and the firewall refuse them, emergency calls included; the module %s does not hold the list: %v", astconf.ModuleLimits, err)
		}
		return
	case err == nil:
		logging.Logf("pbx", "Blocked addresses: Asterisk's module %s holds the list now and lets emergency calls through", astconf.ModuleLimits)
	default:
		logging.Logf("pbx", "WARN: blocked addresses: Asterisk's module %s does not hold the list any more (%v); Asterisk's own list and the firewall refuse them again, emergency calls included", astconf.ModuleLimits, err)
	}
	s.Changed()
	if moved != nil {
		moved()
	}
}

// blocksAfterConnect looks after each connect whether the list is where the
// running Asterisk can hold it: it may be another build than before, or have
// started again.
func (s *Service) blocksAfterConnect() {
	s.mu.Lock()
	build, b := s.st.build, s.st.blocks
	s.mu.Unlock()
	if b.section || !build.Read {
		s.askBlocks()
	} else if build.Level >= LevelBlockedEmergency {
		// The apply writes the list for the module and asks then
		s.Changed()
	}
}
