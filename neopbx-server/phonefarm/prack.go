package phonefarm

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
)

// Provisional responses with an SDP (early media) and reliable ones, which
// the far side confirms with PRACK (RFC 3262).

// prackState is what a call remembers about reliable provisional responses.
// The call's mu guards it.
type prackState struct {
	// sent is the number of PRACKs this phone sent, last the RSeq of the
	// newest response it confirmed.
	sent uint32
	last uint32
	// rseq is the RSeq of the response this phone sent, and got is closed
	// when its PRACK comes.
	rseq uint32
	got  chan struct{}
	// answer is the far side's SDP from a reliable response. The 200 OK
	// need not repeat it.
	answer *sdpAudio
}

// hasToken tells whether a header with a comma-separated list, such as
// Supported or Require, names a token.
func hasToken(msg interface{ GetHeaders(string) []sip.Header }, name, token string) bool {
	for _, h := range msg.GetHeaders(name) {
		for _, v := range strings.Split(h.Value(), ",") {
			if strings.EqualFold(strings.TrimSpace(v), token) {
				return true
			}
		}
	}
	return false
}

// provisional takes a provisional response to this phone's INVITE: its
// SDP, if it has one, opens the early media, and a reliable one gets its
// PRACK.
func (c *Call) provisional(res *sip.Response, offer *sdpAudio) {
	if !res.IsProvisional() || res.StatusCode == sip.StatusTrying {
		return
	}
	reliable := hasToken(res, "Require", "100rel")
	if len(res.Body()) > 0 {
		remote, err := parseSDP(res.Body())
		if err == nil && c.p.mediaProblem(remote) != "" {
			err = errors.New(c.p.mediaProblem(remote))
		}
		if err == nil {
			err = c.media.apply(remote, offer, c.p.cfg.EarlyMedia && c.canSend(remote))
		}
		if err == nil && reliable {
			c.mu.Lock()
			c.prack.answer = remote
			c.mu.Unlock()
		}
		if err != nil {
			c.logf("early media: %v", err)
		}
	}
	h := res.GetHeader("RSeq")
	if h == nil || !reliable {
		return
	}
	rseq, err := strconv.ParseUint(strings.TrimSpace(h.Value()), 10, 32)
	if err != nil {
		c.logf("bad RSeq %q", h.Value())
		return
	}
	c.mu.Lock()
	if uint32(rseq) <= c.prack.last {
		c.mu.Unlock()
		return // a repetition: its PRACK is under way
	}
	c.prack.last = uint32(rseq)
	c.prack.sent++
	cseq := res.CSeq().SeqNo + c.prack.sent
	c.mu.Unlock()
	c.p.goTracked(func() { c.sendPrack(res, uint32(rseq), cseq) })
}

// sendPrack confirms a reliable provisional response. sipgo's dialog
// session would count the PRACK's CSeq into the ACK of the INVITE, so the
// request is built here, in the early dialog the response made.
func (c *Call) sendPrack(res *sip.Response, rseq, cseq uint32) {
	target := c.invite.Recipient
	if ct := res.Contact(); ct != nil {
		target = ct.Address
	}
	req := sip.NewRequest(sip.PRACK, target)
	req.AppendHeader(sip.HeaderClone(res.From()))
	req.AppendHeader(sip.HeaderClone(res.To()))
	req.AppendHeader(sip.HeaderClone(res.CallID()))
	req.AppendHeader(&sip.CSeqHeader{SeqNo: cseq, MethodName: sip.PRACK})
	req.AppendHeader(sip.NewHeader("RAck", fmt.Sprintf("%d %d INVITE", rseq, res.CSeq().SeqNo)))
	req.SetTransport(strings.ToUpper(c.p.network))
	c.p.bind(req)
	ctx, cancel := context.WithTimeout(c.p.ctx, 5*time.Second)
	defer cancel()
	answer, err := c.p.client.Do(ctx, req)
	switch {
	case err != nil:
		c.logf("PRACK failed: %v", err)
	case !answer.IsSuccess():
		c.logf("PRACK got %d %s", answer.StatusCode, answer.Reason)
	}
}

// dropped is a transaction requester that sends nothing.
type dropped struct{}

var errDropped = errors.New("phonefarm: not sent")

func (dropped) Request(context.Context, *sip.Request) (sip.ClientTransaction, error) {
	return nil, errDropped
}

// skipPrackCSeqs moves the CSeq of sipgo's dialog session past the PRACKs
// this phone sent, so the next request in the call has a higher one. The
// session has no way to set it, so it builds a request for each that goes
// nowhere. Only waitAnswer calls it, before the call counts as answered:
// nothing else uses the session then.
func (c *Call) skipPrackCSeqs() {
	c.mu.Lock()
	n := c.prack.sent
	c.mu.Unlock()
	if n == 0 {
		return
	}
	nowhere := *c.cs.UA
	nowhere.Client = &sipgo.Client{UserAgent: c.p.ua, TxRequester: dropped{}}
	ua := c.cs.UA
	c.cs.UA = &nowhere
	for range n {
		_, _ = c.cs.TransactionRequest(context.Background(), sip.NewRequest(sip.OPTIONS, c.invite.Recipient))
	}
	c.cs.UA = ua
}

// respondProvisional sends a provisional response to an incoming call. A
// phone with PRACK whose caller takes reliable ones repeats it until the
// PRACK comes, and returns then.
func (c *Call) respondProvisional(ctx context.Context, code int, reason string, sdp []byte) error {
	var headers []sip.Header
	if sdp != nil {
		headers = append(headers, sip.NewHeader("Content-Type", "application/sdp"))
	}
	if c.p.cfg.Updates {
		headers = append(headers, sip.NewHeader("Allow", "INVITE, ACK, CANCEL, BYE, REFER, NOTIFY, INFO, OPTIONS, UPDATE"))
	}
	if !c.p.cfg.PRACK || !(hasToken(c.invite, "Supported", "100rel") || hasToken(c.invite, "Require", "100rel")) {
		return c.ss.Respond(code, reason, sdp, headers...)
	}
	c.mu.Lock()
	if c.prack.rseq == 0 {
		c.prack.rseq = uint32(rand.IntN(1000))
	}
	c.prack.rseq++
	got := make(chan struct{})
	c.prack.got = got
	headers = append(headers, sip.NewHeader("Require", "100rel"), sip.NewHeader("RSeq", strconv.Itoa(int(c.prack.rseq))))
	c.mu.Unlock()
	for wait := sip.T1; ; wait *= 2 {
		if err := c.ss.Respond(code, reason, sdp, headers...); err != nil {
			return err
		}
		repeat := time.NewTimer(wait)
		select {
		case <-got:
			repeat.Stop()
			return nil
		case <-ctx.Done():
			repeat.Stop()
			return fmt.Errorf("no PRACK for the %d: %w", code, ctx.Err())
		case <-c.p.ctx.Done():
			repeat.Stop()
			return errors.New("phone closed")
		case <-repeat.C:
		}
	}
}

// handlePrack takes the far side's PRACK of a provisional response.
func (p *Phone) handlePrack(req *sip.Request, tx sip.ServerTransaction) {
	c := p.findCall(req)
	h := req.GetHeader("RAck")
	if c == nil || h == nil {
		respond(tx, req, sip.StatusCallTransactionDoesNotExists, "Call/Transaction Does Not Exist")
		return
	}
	c.mu.Lock()
	want := fmt.Sprintf("%d %d INVITE", c.prack.rseq, c.invite.CSeq().SeqNo)
	ok := c.prack.got != nil && strings.Join(strings.Fields(h.Value()), " ") == want
	if ok {
		select {
		case <-c.prack.got:
		default:
			close(c.prack.got)
		}
	}
	c.mu.Unlock()
	if !ok {
		respond(tx, req, sip.StatusCallTransactionDoesNotExists, "Call/Transaction Does Not Exist")
		return
	}
	c.logf("the caller confirmed the provisional response")
	respond(tx, req, sip.StatusOK, "OK")
}
