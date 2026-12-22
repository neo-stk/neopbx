package phonefarm

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/emiago/sipgo/sip"
)

// Refresher is the side that refreshes a session with a timer (RFC 4028):
// the one that sends the request the timer is agreed in, or the other one.
type Refresher string

// The two refreshers.
const (
	RefresherUAC Refresher = "uac"
	RefresherUAS Refresher = "uas"
)

func (r Refresher) other() Refresher {
	if r == RefresherUAC {
		return RefresherUAS
	}
	return RefresherUAC
}

// sessionTimer is the session timer of a call. The call's mu guards it.
type sessionTimer struct {
	cancel context.CancelFunc
	// mine tells whether this phone refreshes; agreed whether a timer runs.
	mine, agreed   bool
	sent, received int
}

// parseSessionExpires reads "1800;refresher=uac".
func parseSessionExpires(v string) (time.Duration, Refresher, bool) {
	secs, params, _ := strings.Cut(v, ";")
	n, err := strconv.Atoi(strings.TrimSpace(secs))
	if err != nil || n <= 0 {
		return 0, "", false
	}
	var who Refresher
	for _, p := range strings.Split(params, ";") {
		if k, val, _ := strings.Cut(strings.TrimSpace(p), "="); strings.EqualFold(k, "refresher") {
			who = Refresher(strings.ToLower(val))
		}
	}
	return time.Duration(n) * time.Second, who, true
}

func sessionExpires(d time.Duration, who Refresher) sip.Header {
	v := strconv.Itoa(int(d / time.Second))
	if who != "" {
		v += ";refresher=" + string(who)
	}
	return sip.NewHeader("Session-Expires", v)
}

// timerRequest is what an INVITE or re-INVITE of this phone asks for.
func (c *Call) timerRequest() []sip.Header {
	if c.p.cfg.SessionExpires <= 0 {
		return nil
	}
	who := c.p.cfg.SessionRefresher
	c.mu.Lock()
	if c.timer.agreed {
		// The roles stay as they are, whoever sends the request.
		who = RefresherUAS
		if c.timer.mine {
			who = RefresherUAC
		}
	}
	c.mu.Unlock()
	return []sip.Header{sip.NewHeader("Supported", "timer"), sessionExpires(c.p.cfg.SessionExpires, who)}
}

// timerAnswer agrees to the timer an INVITE or re-INVITE of the far side
// asks for, and starts it. It returns the headers of the 200 OK.
func (c *Call) timerAnswer(req *sip.Request) []sip.Header {
	d := c.p.cfg.SessionExpires
	h := req.GetHeader("Session-Expires")
	if d <= 0 || (h == nil && !hasToken(req, "Supported", "timer")) {
		return nil
	}
	var who Refresher
	if h != nil {
		if asked, r, ok := parseSessionExpires(h.Value()); ok {
			d, who = asked, r
		}
	}
	if who == "" {
		who = c.p.cfg.SessionRefresher
	}
	if who == "" {
		who = RefresherUAC
	}
	c.startTimer(d, who == RefresherUAS)
	return []sip.Header{sip.NewHeader("Require", "timer"), sessionExpires(d, who)}
}

// timerAgreed starts the timer the far side's 200 OK agreed to.
func (c *Call) timerAgreed(res *sip.Response) {
	h := res.GetHeader("Session-Expires")
	if c.p.cfg.SessionExpires <= 0 || h == nil {
		return
	}
	if d, who, ok := parseSessionExpires(h.Value()); ok {
		c.startTimer(d, who != RefresherUAS)
	}
}

// startTimer starts the session timer again. The side that refreshes sends
// a re-INVITE at half of the time. The other side hangs up when none came
// shortly before the end, as RFC 4028 section 10 says.
func (c *Call) startTimer(d time.Duration, mine bool) {
	ctx, cancel := context.WithCancel(c.p.ctx)
	c.mu.Lock()
	if c.timer.cancel != nil {
		c.timer.cancel()
	}
	if c.state == Ended {
		c.mu.Unlock()
		cancel()
		return
	}
	c.timer.cancel, c.timer.mine, c.timer.agreed = cancel, mine, true
	c.mu.Unlock()
	wait := d - min(32*time.Second, d/3)
	if mine {
		wait = d / 2
	}
	c.logf("session timer of %v, this phone refreshes: %v", d, mine)
	c.p.goTracked(func() {
		defer cancel()
		t := time.NewTimer(wait)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		// The refresh starts the next timer, which ends ctx.
		req, done := context.WithTimeout(c.p.ctx, d/2)
		defer done()
		if !mine {
			c.logf("the far side did not refresh the session")
			_ = c.Hangup(req)
			return
		}
		c.mu.Lock()
		dir := c.localHold
		c.timer.sent++
		c.mu.Unlock()
		if err := c.reinvite(req, dir); err != nil {
			c.logf("session refresh failed: %v", err)
		}
	})
}

// SessionRefreshes counts the session timer's re-INVITEs of the call: the
// ones this phone sent, and the ones it received.
func (c *Call) SessionRefreshes() (sent, received int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.timer.sent, c.timer.received
}
