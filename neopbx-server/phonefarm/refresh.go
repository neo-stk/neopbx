package phonefarm

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emiago/sipgo/sip"
	"github.com/icholy/digest"
)

// refresher renews something the server grants for a while, a registration
// or a subscription, at half of the time granted, as desk phones do.
type refresher struct {
	mu     sync.Mutex
	cancel context.CancelFunc
}

// stop ends the refreshing, also a request of it that is under way.
func (r *refresher) stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
}

// start renews what was granted for a time once half of it is over, again
// and again. renew asks for it and says how long it was granted this time.
// A refusal ends the refreshing; when no answer comes, the phone tries again
// at half of the time that is left.
func (r *refresher) start(p *Phone, what string, granted time.Duration, renew func(context.Context) (time.Duration, error)) {
	r.stop()
	if granted <= 0 {
		return
	}
	ctx, cancel := context.WithCancel(p.ctx)
	r.mu.Lock()
	r.cancel = cancel
	r.mu.Unlock()
	if !p.goTracked(func() {
		end := time.Now().Add(granted)
		for {
			wait := time.NewTimer(max(time.Until(end)/2, 100*time.Millisecond))
			select {
			case <-ctx.Done():
				wait.Stop()
				return
			case <-wait.C:
			}
			try, done := context.WithTimeout(ctx, 10*time.Second)
			next, err := renew(try)
			done()
			if ctx.Err() != nil {
				return
			}
			if err == nil {
				end = time.Now().Add(next)
				continue
			}
			p.logf("%s was not renewed: %v", what, err)
			var refused *StatusError
			if errors.As(err, &refused) || time.Now().After(end) {
				return
			}
		}
	}) {
		cancel()
	}
}

// grantedFor is how long a REGISTER or SUBSCRIBE was granted: the expires of
// the answer's Contact that is this phone's, else its Expires header, else
// what was asked for.
func (p *Phone) grantedFor(res *sip.Response, asked time.Duration) time.Duration {
	for _, h := range res.GetHeaders("Contact") {
		c, ok := h.(*sip.ContactHeader)
		if !ok || c.Address.User != p.contact.Address.User || c.Address.HostPort() != p.contact.Address.HostPort() {
			continue
		}
		if v, ok := c.Params.Get("expires"); ok {
			if n, err := strconv.Atoi(v); err == nil {
				return time.Duration(n) * time.Second
			}
		}
	}
	if h := res.GetHeader("Expires"); h != nil {
		if n, err := strconv.Atoi(strings.TrimSpace(h.Value())); err == nil {
			return time.Duration(n) * time.Second
		}
	}
	return asked
}

// credentials answers the digest challenge of a 401 or 407 with the header
// to send the request with again; nil when the response is no challenge
// or the phone has no password.
func (p *Phone) credentials(req *sip.Request, res *sip.Response) sip.Header {
	asks, name := "WWW-Authenticate", "Authorization"
	switch res.StatusCode {
	case 401:
	case 407:
		asks, name = "Proxy-Authenticate", "Proxy-Authorization"
	default:
		return nil
	}
	h := res.GetHeader(asks)
	if h == nil || p.cfg.Password == "" {
		return nil
	}
	chal, err := digest.ParseChallenge(h.Value())
	if err != nil {
		p.logf("%s: bad challenge: %v", req.Method, err)
		return nil
	}
	chal.Algorithm = strings.ToUpper(chal.Algorithm)
	cred, err := digest.Digest(chal, digest.Options{Method: req.Method.String(), URI: req.Recipient.Addr(), Username: p.authUser(), Password: p.cfg.Password})
	if err != nil {
		p.logf("%s: cannot answer the challenge: %v", req.Method, err)
		return nil
	}
	return sip.NewHeader(name, cred.String())
}

// request sends a request inside the call and answers a digest challenge
// to it once. build makes the request; it is called again for the second
// try, because sipgo fills in the dialog's headers. The header is the
// credentials the request was accepted with, for the ACK of a re-INVITE, or
// nil.
func (c *Call) request(ctx context.Context, build func() *sip.Request) (*sip.Response, sip.Header, error) {
	req := build()
	c.p.addHeaders(req)
	c.p.bind(req)
	res, err := c.dialog().Do(ctx, req)
	if err != nil {
		return nil, nil, err
	}
	auth := c.p.credentials(req, res)
	if auth == nil {
		return res, nil, nil
	}
	req = build()
	req.AppendHeader(auth)
	c.p.addHeaders(req)
	c.p.bind(req)
	res, err = c.dialog().Do(ctx, req)
	return res, auth, err
}
