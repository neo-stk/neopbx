package phonefarm

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/emiago/sipgo/sip"
)

// Transfer hands the call to target with a blind transfer (REFER). target
// is a number at the registrar or a sip: URI, as for Dial. It returns when
// the far side accepted the REFER; WaitTransferResult tells how the transfer
// went. Unless KeepCallAfterTransfer is set, the phone hangs up once the
// transfer succeeded.
func (c *Call) Transfer(ctx context.Context, target string) error {
	u, err := c.p.targetURI(target)
	if err != nil {
		return err
	}
	return c.refer(ctx, "<"+u.String()+">")
}

// TransferWith is Transfer with a Refer-To of the test's own.
func (c *Call) TransferWith(ctx context.Context, referTo string) error { return c.refer(ctx, referTo) }

// AttendedTransfer joins the far side of this call with the far side of
// consult (a call this phone made or took while this one waited, usually
// on hold): a REFER whose Refer-To carries Replaces with consult's dialog.
// Refer-To names consult's remote target, which for a call through
// Asterisk is its Contact without a user part. Like Transfer it returns
// when the REFER is accepted.
func (c *Call) AttendedTransfer(ctx context.Context, consult *Call) error {
	return c.AttendedTransferTo(ctx, consult, "")
}

// AttendedTransferTo is AttendedTransfer with Refer-To naming target (a
// number at the registrar or a sip: URI, as for Dial) and carrying
// Replaces with consult's dialog, the way baresip, Linphone and desk
// phones do it (RFC 3891, RFC 5589). An empty target names consult's
// remote target. consult may still ring (an early dialog): it needs the
// far side's tag from 180 Ringing or 183.
func (c *Call) AttendedTransferTo(ctx context.Context, consult *Call, target string) error {
	if err := consult.established(); err != nil && (target == "" || consult.incoming || consult.remoteTag() == "") {
		return fmt.Errorf("phonefarm: consultation call: %w", err)
	}
	var t sip.Uri
	if target == "" {
		consult.mu.Lock()
		rt := consult.target
		consult.mu.Unlock()
		t = sip.Uri{Scheme: rt.Scheme, User: rt.User, Host: rt.Host, Port: rt.Port}
		if c.p.cfg.Transport != UDP {
			t.UriParams = sip.NewParams()
			t.UriParams.Add("transport", c.p.network)
		}
	} else {
		u, err := c.p.targetURI(target)
		if err != nil {
			return err
		}
		t = sip.Uri{Scheme: u.Scheme, User: u.User, Host: u.Host, Port: u.Port, UriParams: u.UriParams}
	}
	replaces := fmt.Sprintf("%s;to-tag=%s;from-tag=%s", consult.callID, consult.remoteTag(), consult.localTag)
	return c.refer(ctx, "<"+t.String()+"?Replaces="+url.QueryEscape(replaces)+">")
}

func (c *Call) refer(ctx context.Context, referTo string) error {
	if err := c.established(); err != nil {
		return err
	}
	c.mu.Lock()
	target := c.target
	c.transferCode = nil
	c.mu.Unlock()
	c.logf("REFER to %s", referTo)
	res, _, err := c.request(ctx, func() *sip.Request {
		req := sip.NewRequest(sip.REFER, target)
		req.AppendHeader(sip.NewHeader("Refer-To", referTo))
		req.AppendHeader(sip.NewHeader("Referred-By", "<"+c.p.aor.String()+">"))
		return req
	})
	if err != nil {
		return fmt.Errorf("phonefarm: REFER: %w", err)
	}
	if !res.IsSuccess() {
		return &StatusError{Method: "REFER", Code: res.StatusCode, Reason: res.Reason}
	}
	return nil
}

// WaitTransferResult waits for the final result of a transfer this phone
// started: the status code the transfer target answered with, as the far
// side reports it in NOTIFY (200 when the transfer worked).
func (c *Call) WaitTransferResult(ctx context.Context) (int, error) {
	var code int
	err := c.waitFor(ctx, "got no transfer result", func() (bool, error) {
		for _, k := range c.transferCode {
			if k >= 200 {
				code = k
				return true, nil
			}
		}
		return false, nil
	})
	return code, err
}

// WaitReferredCall waits until the far side transferred this call to
// someone else (it sent REFER) and returns the new outgoing call the phone
// placed to follow it.
func (c *Call) WaitReferredCall(ctx context.Context) (*Call, error) {
	var nc *Call
	err := c.waitFor(ctx, "was not transferred", func() (bool, error) {
		if len(c.referred) > 0 {
			nc = c.referred[0]
			return true, nil
		}
		return false, nil
	})
	return nc, err
}

// Replaces is the call this incoming call replaced (attended transfer), or
// nil.
func (c *Call) Replaces() *Call {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.replaces
}

// handleRefer follows a transfer: it accepts the REFER, calls the target
// and reports progress with NOTIFY, as RFC 3515 describes.
func (p *Phone) handleRefer(req *sip.Request, tx sip.ServerTransaction) {
	c := p.findCall(req)
	if c == nil {
		respond(tx, req, sip.StatusCallTransactionDoesNotExists, "Call/Transaction Does Not Exist")
		return
	}
	if p.cfg.RejectTransfers {
		respond(tx, req, Decline, "Decline")
		return
	}
	h := req.GetHeader("Refer-To")
	if h == nil {
		respond(tx, req, sip.StatusBadRequest, "Missing Refer-To")
		return
	}
	target, headers, err := parseReferTo(h.Value())
	if err != nil {
		respond(tx, req, sip.StatusBadRequest, "Bad Refer-To")
		return
	}
	respond(tx, req, 202, "Accepted")
	c.logf("transferred by the far side to %s", target)
	if rb := req.GetHeader("Referred-By"); rb != nil {
		headers = append(headers, sip.NewHeader("Referred-By", rb.Value()))
	}
	p.goTracked(func() {
		ctx, cancel := context.WithTimeout(p.ctx, 60*time.Second)
		defer cancel()
		c.notifyRefer(ctx, 100, "Trying", false)
		nc, err := p.dial(ctx, target, headers...)
		if err != nil {
			c.logf("transfer call failed: %v", err)
			c.notifyRefer(ctx, 503, "Service Unavailable", true)
			return
		}
		c.mu.Lock()
		c.referred = append(c.referred, nc)
		c.notifyLocked()
		c.mu.Unlock()
		if err := nc.WaitAnswered(ctx); err != nil {
			code, reason := 500, "Server Internal Error"
			var se *StatusError
			if errors.As(err, &se) && se.Code >= 300 {
				code, reason = se.Code, se.Reason
			}
			c.notifyRefer(ctx, code, reason, true)
			return
		}
		c.notifyRefer(ctx, 200, "OK", true)
	})
}

// parseReferTo splits a Refer-To value into the target URI and the
// headers it carries (such as Replaces).
func parseReferTo(v string) (string, []sip.Header, error) {
	v = strings.TrimSpace(v)
	if i := strings.Index(v, "<"); i >= 0 {
		j := strings.Index(v, ">")
		if j < i {
			return "", nil, errors.New("unbalanced <>")
		}
		v = v[i+1 : j]
	}
	target, query, _ := strings.Cut(v, "?")
	var headers []sip.Header
	if query != "" {
		for _, kv := range strings.Split(query, "&") {
			k, val, _ := strings.Cut(kv, "=")
			un, err := url.QueryUnescape(val)
			if err != nil {
				return "", nil, err
			}
			headers = append(headers, sip.NewHeader(k, un))
		}
	}
	return target, headers, nil
}

// notifyRefer reports the progress of a transfer this phone follows.
func (c *Call) notifyRefer(ctx context.Context, code int, reason string, final bool) {
	c.mu.Lock()
	target := c.target
	ended := c.state == Ended
	c.mu.Unlock()
	if ended {
		return
	}
	state := "active;expires=60"
	if final {
		state = "terminated;reason=noresource"
	}
	if _, _, err := c.request(ctx, func() *sip.Request {
		req := sip.NewRequest(sip.NOTIFY, target)
		req.AppendHeader(sip.NewHeader("Event", "refer"))
		req.AppendHeader(sip.NewHeader("Subscription-State", state))
		req.AppendHeader(sip.NewHeader("Content-Type", "message/sipfrag;version=2.0"))
		req.SetBody([]byte("SIP/2.0 " + strconv.Itoa(code) + " " + reason + "\r\n"))
		return req
	}); err != nil {
		c.logf("NOTIFY of transfer progress failed: %v", err)
	}
}

// handleNotify takes NOTIFY for a transfer this phone started, for its
// subscriptions, and unsolicited ones (message waiting).
func (p *Phone) handleNotify(req *sip.Request, tx sip.ServerTransaction) {
	event, header := "", ""
	if h := req.GetHeader("Event"); h != nil {
		header = strings.TrimSpace(h.Value())
		event = strings.TrimSpace(strings.SplitN(header, ";", 2)[0])
	}
	if strings.EqualFold(event, "refer") {
		c := p.findCall(req)
		if c == nil {
			respond(tx, req, sip.StatusCallTransactionDoesNotExists, "Call/Transaction Does Not Exist")
			return
		}
		respond(tx, req, sip.StatusOK, "OK")
		code := sipfragCode(req.Body())
		c.logf("transfer progress %d", code)
		c.mu.Lock()
		c.transferCode = append(c.transferCode, code)
		done := code >= 200 && code < 300 && c.state == Established && !p.cfg.KeepCallAfterTransfer
		c.notifyLocked()
		c.mu.Unlock()
		if done {
			p.goTracked(func() {
				ctx, cancel := context.WithTimeout(p.ctx, 5*time.Second)
				defer cancel()
				_ = c.Hangup(ctx)
			})
		}
		return
	}
	n := Notification{
		Event:       event,
		EventHeader: header,
		Body:        append([]byte(nil), req.Body()...),
		At:          time.Now().UTC(),
	}
	if ct := req.ContentType(); ct != nil {
		n.ContentType = ct.Value()
	}
	if h := req.GetHeader("Subscription-State"); h != nil {
		n.State = h.Value()
	}
	respond(tx, req, sip.StatusOK, "OK")
	p.mu.Lock()
	s := p.subs[req.CallID().Value()]
	if s == nil {
		p.unsolicit = append(p.unsolicit, n)
		p.notifyLocked()
	}
	p.mu.Unlock()
	if s != nil {
		s.add(n, req)
		p.logf("NOTIFY %s for subscription", event)
	} else {
		p.logf("NOTIFY %s without subscription", event)
	}
}

// sipfragCode reads the status code of a message/sipfrag body.
func sipfragCode(body []byte) int {
	line, _, _ := strings.Cut(string(body), "\n")
	f := strings.Fields(line)
	if len(f) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(f[1])
	return n
}

// SendText sends a text (MESSAGE) inside the call and returns the status
// code it was answered with.
func (c *Call) SendText(ctx context.Context, body string) (int, error) {
	if err := c.established(); err != nil {
		return 0, err
	}
	c.mu.Lock()
	target := c.target
	c.mu.Unlock()
	res, _, err := c.request(ctx, func() *sip.Request {
		req := sip.NewRequest(sip.MESSAGE, target)
		req.AppendHeader(sip.NewHeader("Content-Type", "text/plain"))
		req.SetBody([]byte(body))
		return req
	})
	if err != nil {
		return 0, fmt.Errorf("phonefarm: MESSAGE: %w", err)
	}
	return res.StatusCode, nil
}
