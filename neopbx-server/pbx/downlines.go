package pbx

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Asterisk checks a line (OPTIONS) every minute by default, and after a check that
// got no answer it refuses every call over the line until the next one. NeoPBX's
// Asterisk brings that one forward by itself (LevelLineChecks). An older one does
// not, so there the server has such a line checked sooner: calls go out over it
// again soon after its provider is back. Only one of the two does it. A provider may
// take many requests for an attack, and Asterisk repeats one without an answer for
// 32 seconds over UDP, up to 11 datagrams in all. So the lines at one address share
// the server's pauses: one of them is checked at a time, and the others follow at
// once when it answers. The pauses grow, and after half an hour only Asterisk's own
// checks go on. A line whose check is turned off is never unreachable, so it is not
// checked here either.

// downLook is how often the server looks for lines that are down.
const downLook = 5 * time.Second

// downPauses are the pauses between the checks, by how long a line is down.
var downPauses = []struct{ until, pause time.Duration }{
	{5 * time.Minute, 30 * time.Second},
	{30 * time.Minute, time.Minute},
}

// downPause is the pause for a line that is down for d, 0 when it is not checked
// any more.
func downPause(d time.Duration) time.Duration {
	for _, p := range downPauses {
		if d < p.until {
			return p.pause
		}
	}
	return 0
}

// lineCheck is what Asterisk's last checks said of a line's endpoint.
type lineCheck struct {
	// at is where its requests go (lineAddresses)
	at string
	// up says that a check was answered, down that none was
	up, down bool
	// held says that a connection test has the line
	held bool
}

// downLine is a line that is down since then.
type downLine struct {
	at             string
	since, checked time.Time
	// follows says that another line at its address answered
	follows bool
}

// downLines are the lines that are down, and when the next of those at an address
// may be checked.
type downLines struct {
	lines map[string]*downLine
	next  map[string]time.Time
}

func newDownLines() downLines {
	return downLines{lines: map[string]*downLine{}, next: map[string]time.Time{}}
}

// watchDownLines has the lines checked that Asterisk holds for unreachable, until
// ctx ends. It does nothing while the running Asterisk does that itself, or has not
// said which build it is.
func (s *Service) watchDownLines(ctx context.Context) {
	if s.o.Control == nil {
		return
	}
	down, failing := newDownLines(), false
	for s.wait(ctx, downLook) {
		if !s.checksDownLines(ctx) {
			// An older Asterisk that comes back later starts anew
			down = newDownLines()
			continue
		}
		for {
			name := down.due(s.lineChecks(), s.clock.Now())
			if name == "" {
				break
			}
			cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			_, err := s.o.Control.Command(cctx, "pjsip qualify "+name)
			cancel()
			if err != nil {
				// The next command would wait as long
				if !failing && ctx.Err() == nil {
					logging.Logf("pbx", "WARN: Asterisk did not check the line %s again: %v", name, err)
				}
				failing = true
				break
			}
			failing = false
		}
	}
}

// checksDownLines reports whether the server is the one to have lines that are down
// checked. It asks Asterisk for its build only while there is such a line.
func (s *Service) checksDownLines(ctx context.Context) bool {
	down := false
	for _, c := range s.lineChecks() {
		down = down || c.down
	}
	if !down {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	build, err := s.AsteriskBuild(ctx)
	return err == nil && build.Level < LevelLineChecks
}

// due takes what is known of the lines now and returns the line to check next, ""
// for none. The line counts as checked then.
func (d *downLines) due(now map[string]lineCheck, at time.Time) string {
	answered := map[string]bool{}
	for name, l := range d.lines {
		if c := now[name]; !c.down || c.at != l.at {
			answered[l.at] = answered[l.at] || c.up && c.at == l.at
			delete(d.lines, name)
		}
	}
	for name, c := range now {
		if c.down && d.lines[name] == nil {
			d.lines[name] = &downLine{at: c.at, since: at}
		}
	}
	maps.DeleteFunc(d.next, func(_ string, next time.Time) bool { return !at.Before(next) })

	found, pauses := "", map[string]time.Duration{}
	for _, name := range slices.Sorted(maps.Keys(d.lines)) {
		l := d.lines[name]
		pause := downPause(at.Sub(l.since))
		if pause == 0 || now[name].held {
			continue
		}
		// The line that went down last sets the pause of its address
		if p := pauses[l.at]; p == 0 || pause < p {
			pauses[l.at] = pause
		}
		if answered[l.at] && at.Sub(l.checked) >= pause {
			l.follows = true
		}
		if _, waits := d.next[l.at]; waits && !l.follows {
			continue
		}
		// In turn, so a line that stays down does not keep the others back
		if found == "" || l.checked.Before(d.lines[found].checked) {
			found = name
		}
	}
	if found != "" {
		l := d.lines[found]
		l.checked, l.follows = at, false
		d.next[l.at] = at.Add(pauses[l.at])
	}
	return found
}

// lineChecks is what Asterisk's checks said of the lines it has.
func (s *Service) lineChecks() map[string]lineCheck {
	s.mu.Lock()
	out := make(map[string]lineCheck, len(s.st.lineAt))
	for name, at := range s.st.lineAt {
		out[name] = lineCheck{at: at, up: s.st.contacts.Reachable(name), down: s.st.contacts.Refused(name)}
	}
	s.mu.Unlock()
	for name, c := range out {
		c.held = s.underTest(name)
		out[name] = c
	}
	return out
}

// noteLinesLocked takes the lines Asterisk has now. It says nothing of the contacts
// of a line that is gone. Called with s.mu held.
func (s *Service) noteLinesLocked(trunks []astconf.Trunk) {
	s.st.lineAt = lineAddresses(trunks)
	s.st.contacts.DropFunc(func(name string) bool {
		_, there := s.st.lineAt[name]
		return !there && strings.HasPrefix(name, engine.TrunkEndpointPrefix)
	})
}

// lineAddresses is the host each line's requests go to, by endpoint: its proxy, or
// its provider. The ports and transports of one host count as one, as a provider
// that blocks the server does so for all. A system that signs in here has an address
// of its own.
func lineAddresses(trunks []astconf.Trunk) map[string]string {
	out := map[string]string{}
	host := func(host, proxy string) string {
		if proxy != "" {
			host = proxy
		}
		return strings.ToLower(strings.TrimSuffix(host, "."))
	}
	for _, t := range trunks {
		name := astconf.TrunkEndpoint(t.ID)
		if t.Mode == astconf.TrunkPeer {
			out[name] = name
			continue
		}
		out[name] = host(t.Host, t.OutboundProxy)
		if t.Second != nil {
			out[astconf.SecondEndpoint(t.ID)] = host(t.Second.Host, t.Second.OutboundProxy)
		}
	}
	return out
}
