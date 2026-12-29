package phonefarm

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
)

// CallState is where a call stands.
type CallState int

// Call states.
const (
	// Calling: an outgoing call waits for an answer.
	Calling CallState = iota
	// Incoming: an incoming call waits for this phone to answer or reject.
	Incoming
	// Established: the call is answered.
	Established
	// Ended: the call is over, or never came about.
	Ended
)

func (s CallState) String() string {
	switch s {
	case Calling:
		return "calling"
	case Incoming:
		return "incoming"
	case Established:
		return "established"
	}
	return "ended"
}

// SIP status codes a test often rejects with.
const (
	Busy        = 486
	Decline     = 603
	Unavailable = 480
)

// Party is one end of a call as SIP names it.
type Party struct {
	DisplayName string
	User        string
	URI         string
}

// reasonPhrase is the usual reason phrase of a failure code.
func reasonPhrase(code int) string {
	switch code {
	case 403:
		return "Forbidden"
	case 404:
		return "Not Found"
	case 480:
		return "Temporarily Unavailable"
	case 486:
		return "Busy Here"
	case 487:
		return "Request Terminated"
	case 488:
		return "Not Acceptable Here"
	case 503:
		return "Service Unavailable"
	case 600:
		return "Busy Everywhere"
	case 603:
		return "Decline"
	}
	return "Rejected"
}

func partyFrom(display string, u sip.Uri) Party {
	return Party{DisplayName: display, User: u.User, URI: u.String()}
}

// dialog is what sipgo's client and server dialog sessions have in common.
type dialog interface {
	Do(ctx context.Context, req *sip.Request) (*sip.Response, error)
	WriteRequest(req *sip.Request) error
}

// Call is one call of a phone, incoming or outgoing.
type Call struct {
	p        *Phone
	incoming bool
	callID   string
	localTag string

	cs *sipgo.DialogClientSession
	ss *sipgo.DialogServerSession

	inviteCancel context.CancelFunc
	inviteDone   chan struct{}
	answerOnce   sync.Once

	// local SDP state
	sdpID      uint64
	sdpVersion uint64
	offer      *sdpAudio // the remote offer of an incoming call

	// Provisional responses: prack is what the reliable ones need, and
	// early is this phone's SDP once Progress sent it.
	prack prackState
	early *sdpAudio
	timer sessionTimer

	mu           sync.Mutex
	changed      chan struct{}
	state        CallState
	ringing      bool
	status       int
	reason       string
	endedRemote  bool
	invite       *sip.Request
	response     *sip.Response
	target       sip.Uri
	remoteSDP    *sdpAudio
	remoteHeld   bool // the far side's newest offer holds the call
	cancelReason string
	cancelled    bool // Hangup sent a CANCEL
	responding   bool // this phone is sending its final answer to the INVITE
	localHold    Direction
	media        *mediaSession
	referred     []*Call
	transferCode []int
	replaces     *Call
	reinviting   bool
	// identity is the far side's newest P-Asserted-Identity from a
	// re-INVITE (a connected line update), nil while none came.
	identity *Party
}

func (p *Phone) newCall(incoming bool, callID, localTag string) *Call {
	return &Call{
		p:          p,
		incoming:   incoming,
		callID:     callID,
		localTag:   localTag,
		inviteDone: make(chan struct{}),
		changed:    make(chan struct{}),
		sdpID:      rand.Uint64() >> 2,
		sdpVersion: 1,
		localHold:  SendRecv,
	}
}

func (c *Call) logf(format string, args ...any) {
	c.p.logf("call %s: "+format, append([]any{shortID(c.callID)}, args...)...)
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func (c *Call) notifyLocked() {
	close(c.changed)
	c.changed = make(chan struct{})
}

// waitFor waits until cond holds or ctx ends.
func (c *Call) waitFor(ctx context.Context, what string, cond func() (bool, error)) error {
	for {
		c.mu.Lock()
		ok, err := cond()
		ch := c.changed
		state := c.state
		c.mu.Unlock()
		if err != nil {
			return err
		}
		if ok {
			return nil
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return fmt.Errorf("phonefarm: %s: call %s %s: %w (state %s)", c.p.cfg.User, shortID(c.callID), what, ctx.Err(), state)
		}
	}
}

// Dial calls target and returns at once with the outgoing call. A target
// without "@" is a number or user at the registrar; "user@host" and full
// sip: URIs are called directly. Use WaitAnswered to wait for the answer.
func (p *Phone) Dial(ctx context.Context, target string) (*Call, error) {
	return p.dial(ctx, target)
}

// DialWithHeader is Dial with one more header on the INVITE.
func (p *Phone) DialWithHeader(ctx context.Context, target, name, value string) (*Call, error) {
	return p.dial(ctx, target, sip.NewHeader(name, value))
}

func (p *Phone) dial(ctx context.Context, target string, headers ...sip.Header) (*Call, error) {
	p.mu.Lock()
	closed := p.closed
	p.mu.Unlock()
	if closed {
		return nil, errors.New("phonefarm: phone is closed")
	}
	ruri, err := p.targetURI(target)
	if err != nil {
		return nil, err
	}
	media, err := p.newMedia()
	if err != nil {
		return nil, err
	}
	from := p.from()
	tag, _ := from.Params.Get("tag")
	callID := sip.CallIDHeader(sip.GenerateTagN(24))
	c := p.newCall(false, string(callID), tag)
	c.media = media
	offer := media.localSDP(p.codecs, SendRecv, c.sdpID, c.sdpVersion)

	req := sip.NewRequest(sip.INVITE, ruri)
	req.AppendHeader(from)
	req.AppendHeader(&sip.ToHeader{Address: sip.Uri{Scheme: ruri.Scheme, User: ruri.User, Host: ruri.Host, Port: ruri.Port}})
	req.AppendHeader(&callID)
	req.AppendHeader(&sip.CSeqHeader{SeqNo: 1, MethodName: sip.INVITE})
	contact := p.contact
	req.AppendHeader(&contact)
	req.AppendHeader(sip.NewHeader("Allow", "INVITE, ACK, CANCEL, BYE, REFER, NOTIFY, INFO, OPTIONS"))
	req.AppendHeader(sip.NewHeader("Supported", "replaces"))
	if p.cfg.PRACK {
		req.AppendHeader(sip.NewHeader("Require", "100rel"))
	}
	req.AppendHeader(sip.NewHeader("Content-Type", "application/sdp"))
	headers = append(headers, c.timerRequest()...)
	for _, h := range headers {
		req.AppendHeader(h)
	}
	req.SetBody(offer.marshal())
	p.prepare(req)
	c.invite = req
	c.state = Calling
	p.addCall(c)
	c.logf("dialing %s", ruri.String())

	inviteCtx, cancel := context.WithCancel(p.ctx)
	c.inviteCancel = cancel
	cs, err := p.dua.WriteInvite(inviteCtx, req)
	if err != nil {
		cancel()
		p.removeCall(c)
		media.close()
		return nil, fmt.Errorf("phonefarm: INVITE %s: %w", target, err)
	}
	c.cs = cs
	if !p.goTracked(func() {
		defer cancel()
		c.waitAnswer(inviteCtx, offer)
	}) {
		cancel()
		p.removeCall(c)
		media.close()
		return nil, errors.New("phonefarm: phone is closed")
	}
	return c, nil
}

// sipgoWaitAnswer is sipgo's WaitAnswer, safe from one fault of sipgo
// v1.7.4 and v1.7.5 (#74): when the phone closes while a CANCEL of the call
// waits for its answer, closing the transport ends the CANCEL's transaction,
// and ClientTx.Terminate marks it done before it sets the error. Do then
// returns no answer and no error, and inviteCancel reads the answer's
// status code. Only that panic is taken (a runtime error raised in
// inviteCancel itself) and only while the phone is stopping; the call ends
// as it does when Do sees the error. Any other panic, also one in our own
// OnResponse, goes on.
func (c *Call) sipgoWaitAnswer(ctx context.Context, opts sipgo.AnswerOptions) (err error) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		c.p.mu.Lock()
		stopping := c.p.stopping
		c.p.mu.Unlock()
		if !stopping || !sipgoCancelPanic(r) {
			panic(r)
		}
		c.logf("sipgo lost the answer to the CANCEL while the phone closed: %v", r)
		err = sip.ErrTransactionCanceled
	}()
	return c.cs.WaitAnswer(ctx, opts)
}

// sipgoCancelPanic tells whether the panic being recovered is a runtime
// error raised in sipgo's inviteCancel itself, not in code it calls. It
// must be called from the deferred function that recovers: the panicking
// frames are still on the stack then.
func sipgoCancelPanic(r any) bool {
	if _, ok := r.(runtime.Error); !ok {
		return false
	}
	pcs := make([]uintptr, 32)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(3, pcs)])
	for {
		f, more := frames.Next()
		if !strings.HasPrefix(f.Function, "runtime.") {
			return strings.HasSuffix(f.Function, "sipgo.(*DialogClientSession).inviteCancel")
		}
		if !more {
			return false
		}
	}
}

// newMedia opens the media of a call as the phone is configured.
func (p *Phone) newMedia() (*mediaSession, error) {
	m, err := newMediaSession(p.ip, p.cfg.Tone, p.window(), p.cfg.Media, p.cfg.DTLS, p.logf)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.symmetric = p.cfg.SymmetricRTP
	m.mu.Unlock()
	return m, nil
}

func (p *Phone) window() int {
	return int(p.cfg.StableWindow / (20 * time.Millisecond))
}

// waitAnswer follows an outgoing INVITE to its final response.
func (c *Call) waitAnswer(ctx context.Context, offer *sdpAudio) {
	defer close(c.inviteDone)
	err := c.sipgoWaitAnswer(ctx, sipgo.AnswerOptions{
		Username: c.p.authUser(),
		Password: c.p.cfg.Password,
		OnResponse: func(res *sip.Response) error {
			c.mu.Lock()
			c.response = res
			if res.StatusCode == 180 || res.StatusCode == 183 {
				c.ringing = true
			}
			c.notifyLocked()
			c.mu.Unlock()
			c.provisional(res, offer)
			return nil
		},
	})
	res := c.cs.InviteResponse
	// An answer that crossed the CANCEL stands: the call is up on the far side
	// and is taken and hung up (RFC 3261, 9.1)
	crossed := res != nil && res.IsSuccess() && c.p.ctx.Err() == nil
	if err != nil && !crossed {
		var de *sipgo.ErrDialogResponse
		code, reason := 0, err.Error()
		if errors.As(err, &de) {
			code, reason = de.Res.StatusCode, de.Res.Reason
		} else if res != nil && !res.IsProvisional() && !res.IsSuccess() {
			code, reason = res.StatusCode, res.Reason
		} else if errors.Is(err, context.Canceled) {
			code, reason = 487, "Request Terminated"
		}
		c.logf("call failed: %d %s", code, reason)
		c.endWith(code, reason, !errors.Is(err, context.Canceled))
		c.closeMedia()
		return
	}
	remote, perr := parseSDP(res.Body())
	c.mu.Lock()
	if len(res.Body()) == 0 && c.prack.answer != nil {
		remote, perr = c.prack.answer, nil
	}
	c.mu.Unlock()
	if perr == nil && c.p.mediaProblem(remote) != "" {
		perr = fmt.Errorf("phonefarm: answer uses %s", c.p.mediaProblem(remote))
	}
	if perr == nil {
		perr = c.media.apply(remote, offer, c.canSend(remote))
	}
	ackCtx, cancel := context.WithTimeout(c.p.ctx, 5*time.Second)
	defer cancel()
	if err := c.cs.Ack(ackCtx); err != nil {
		c.logf("ACK failed: %v", err)
	}
	c.skipPrackCSeqs()
	c.mu.Lock()
	c.response = res
	c.remoteSDP = remote
	if ct := res.Contact(); ct != nil {
		c.target = ct.Address
	}
	c.status = res.StatusCode
	c.reason = res.Reason
	if c.state != Ended {
		c.state = Established
	}
	cancelled := c.cancelled
	c.notifyLocked()
	c.mu.Unlock()
	c.logf("answered")
	if perr == nil {
		c.timerAgreed(res)
	}
	if perr != nil {
		c.logf("media: %v", perr)
		byeCtx, cancel := context.WithTimeout(c.p.ctx, 2*time.Second)
		defer cancel()
		_ = c.cs.Bye(byeCtx)
		c.endWith(488, perr.Error(), false)
		c.closeMedia()
	} else if cancelled {
		_ = c.Hangup(ackCtx)
	}
}

// canSend tells whether this side sends audio toward a remote SDP: only
// when it does not hold the call itself and the far side wants to receive.
func (c *Call) canSend(remote *sdpAudio) bool {
	c.mu.Lock()
	hold := c.localHold
	c.mu.Unlock()
	return hold == SendRecv && (remote.direction == SendRecv || remote.direction == RecvOnly)
}

// handleInvite takes a new incoming call, a re-INVITE in a call, or an
// INVITE that replaces a call.
func (p *Phone) handleInvite(req *sip.Request, tx sip.ServerTransaction) {
	if to := req.To(); to != nil && to.Params.Has("tag") {
		p.handleReInvite(req, tx)
		return
	}
	p.mu.Lock()
	closed := p.closed
	p.mu.Unlock()
	if closed {
		respond(tx, req, sip.StatusServiceUnavailable, "Service Unavailable")
		return
	}
	offer, err := parseSDP(req.Body())
	if err != nil || p.mediaProblem(offer) != "" {
		reason := "Not Acceptable Here"
		if err == nil {
			reason = "phonefarm does not take " + p.mediaProblem(offer)
		}
		respond(tx, req, 488, reason)
		return
	}
	if !p.supportsAny(offer) {
		respond(tx, req, 488, "Not Acceptable Here")
		return
	}
	var replaced *Call
	if h := req.GetHeader("Replaces"); h != nil {
		replaced = p.findReplaced(h.Value())
		if replaced == nil {
			respond(tx, req, sip.StatusCallTransactionDoesNotExists, "Call/Transaction Does Not Exist")
			return
		}
	}
	ss, err := p.dua.ReadInvite(req, tx)
	if err != nil {
		respond(tx, req, sip.StatusBadRequest, "Bad Request")
		return
	}
	tag, _ := ss.InviteRequest.To().Params.Get("tag")
	c := p.newCall(true, req.CallID().Value(), tag)
	c.ss = ss
	c.offer = offer
	c.invite = req
	c.remoteSDP = offer
	c.remoteHeld = offer.direction.held()
	c.target = req.Contact().Address
	c.state = Incoming
	c.replaces = replaced
	// The Reason of a CANCEL says why the call stopped ringing: "SIP;
	// cause=200" when another device answered it (RFC 3326).
	tx.OnCancel(func(r *sip.Request) {
		if h := r.GetHeader("Reason"); h != nil {
			c.mu.Lock()
			c.cancelReason = h.Value()
			c.mu.Unlock()
		}
	})
	// 100 Trying goes out before the call is listed: sipgo's dialog
	// session does not take two responses at once, and a listed call can
	// be rejected at once by a phone that closes.
	_ = ss.Respond(sip.StatusTrying, "Trying", nil)
	p.addCall(c)
	from := req.From()
	c.logf("incoming from %q <%s>", from.DisplayName, from.Address.String())

	if replaced != nil {
		// A transfer target answers the call that replaces one of its
		// calls at once and ends the replaced call.
		ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
		err := c.Answer(ctx)
		cancel()
		if err == nil {
			c.logf("replaces call %s", shortID(replaced.callID))
			p.goTracked(func() {
				ctx, cancel := context.WithTimeout(p.ctx, 5*time.Second)
				defer cancel()
				_ = replaced.Hangup(ctx)
			})
		}
	}
	p.mu.Lock()
	p.incoming = append(p.incoming, c)
	p.notifyLocked()
	p.mu.Unlock()

	select {
	case <-c.inviteDone:
	case <-ss.Context().Done():
		c.mu.Lock()
		responding := c.responding
		c.mu.Unlock()
		if responding {
			// The dialog ended because this phone rejected the call; Reject
			// records how.
			select {
			case <-c.inviteDone:
			case <-p.ctx.Done():
			}
			return
		}
		// CANCEL from the caller, or the transaction died.
		c.answerOnce.Do(func() { close(c.inviteDone) })
		c.logf("caller cancelled")
		c.endWith(487, "Request Terminated", true)
		c.closeMedia()
	case <-p.ctx.Done():
	}
}

// mediaProblem says why the phone cannot take an SDP, or "".
func (p *Phone) mediaProblem(s *sdpAudio) string {
	switch {
	case s.unsupported != "":
		return s.unsupported
	case p.cfg.Media == DTLSSRTP && !s.dtls():
		return s.profile + " (the phone asks for DTLS-SRTP)"
	case p.cfg.Media == DTLSSRTP:
		return s.dtlsProblem()
	case s.dtls():
		return "DTLS-SRTP"
	case p.cfg.Media == SDESSRTP && !s.srtp():
		return "plain RTP (the phone asks for SRTP)"
	case p.cfg.Media != SDESSRTP && s.srtp():
		return "SRTP (RTP/SAVP)"
	case p.cfg.Media == SDESSRTP:
		if _, ok := pickCrypto(s); !ok {
			return "SRTP without a " + sdesSuite + " key"
		}
	}
	return ""
}

// supportsAny tells whether the phone has a codec of the offer.
func (p *Phone) supportsAny(offer *sdpAudio) bool {
	for _, ac := range p.codecs {
		if _, ok := offer.find(string(ac.codec())); ok {
			return true
		}
	}
	return false
}

// findReplaced finds the call a Replaces header names: its Call-ID, to-tag
// (this phone's tag) and from-tag (the far side's tag).
func (p *Phone) findReplaced(value string) *Call {
	parts := strings.Split(value, ";")
	callID := strings.TrimSpace(parts[0])
	var toTag, fromTag string
	for _, part := range parts[1:] {
		k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch strings.ToLower(k) {
		case "to-tag":
			toTag = v
		case "from-tag":
			fromTag = v
		}
	}
	p.mu.Lock()
	c := p.calls[callKey(callID, toTag)]
	p.mu.Unlock()
	if c == nil || c.remoteTag() != fromTag {
		return nil
	}
	return c
}

// remoteTag is the far side's tag of the dialog.
func (c *Call) remoteTag() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.incoming {
		t, _ := c.invite.From().Params.Get("tag")
		return t
	}
	if c.response == nil || c.response.To() == nil {
		return ""
	}
	t, _ := c.response.To().Params.Get("tag")
	return t
}

// Ring sends 180 Ringing for an incoming call.
func (c *Call) Ring(ctx context.Context) error {
	if !c.incoming {
		return errors.New("phonefarm: Ring is for incoming calls")
	}
	if err := c.respondProvisional(ctx, sip.StatusRinging, "Ringing", nil); err != nil {
		return fmt.Errorf("phonefarm: ringing: %w", err)
	}
	c.logf("ringing")
	return nil
}

// Progress sends 183 Session Progress with the phone's SDP for an incoming
// call that is not answered yet. From then on the phone plays its tone and
// hears the caller, as a gateway or a door phone does (early media).
// Answer goes on with the same media.
func (c *Call) Progress(ctx context.Context) error {
	if !c.incoming {
		return errors.New("phonefarm: Progress is for incoming calls")
	}
	c.mu.Lock()
	state, responding := c.state, c.responding
	c.mu.Unlock()
	if state != Incoming || responding {
		return fmt.Errorf("phonefarm: no early media in a call that is %s", state)
	}
	sdp, err := c.openMedia()
	if err != nil {
		return err
	}
	if err := c.respondProvisional(ctx, 183, "Session Progress", sdp.marshal()); err != nil {
		return fmt.Errorf("phonefarm: progress: %w", err)
	}
	c.logf("early media")
	return nil
}

// openMedia opens the media of an incoming call and returns this phone's
// answer to the offer, once: what Progress opened, Answer goes on with.
func (c *Call) openMedia() (*sdpAudio, error) {
	c.mu.Lock()
	early := c.early
	c.mu.Unlock()
	if early != nil {
		return early, nil
	}
	media, err := c.p.newMedia()
	if err != nil {
		return nil, err
	}
	answer, err := c.answerSDP(media, c.offer)
	if err == nil {
		err = media.apply(c.offer, answer, c.canSend(c.offer))
	}
	if err != nil {
		media.close()
		return nil, err
	}
	c.mu.Lock()
	c.media, c.early = media, answer
	c.notifyLocked()
	c.mu.Unlock()
	return answer, nil
}

// Answer answers an incoming call and returns once the caller confirmed
// it (ACK). From then on the phone plays its tone.
func (c *Call) Answer(ctx context.Context) error {
	if !c.incoming {
		return errors.New("phonefarm: Answer is for incoming calls")
	}
	c.mu.Lock()
	if c.state != Incoming || c.responding {
		state := c.state
		c.mu.Unlock()
		return fmt.Errorf("phonefarm: cannot answer a call that is %s", state)
	}
	c.responding = true
	c.mu.Unlock()
	answer, err := c.openMedia()
	if err != nil {
		c.refuse(ctx, 488)
		return err
	}

	// The 200 OK goes out from a goroutine so that Answer can give up when
	// ctx ends; sipgo keeps sending it until the ACK comes. The phone waits
	// for the goroutine when it closes (shutdown ends the transaction, so
	// it returns at sipgo's next retransmission at the latest).
	errc := make(chan error, 1)
	headers := append([]sip.Header{sip.NewHeader("Content-Type", "application/sdp")}, c.timerAnswer(c.invite)...)
	if !c.p.goTracked(func() { errc <- c.ss.Respond(200, "OK", answer.marshal(), headers...) }) {
		errc <- errors.New("phonefarm: phone is closed")
	}
	select {
	case err = <-errc:
	case <-ctx.Done():
		err = ctx.Err()
	}
	c.answerOnce.Do(func() { close(c.inviteDone) })
	if err != nil {
		c.logf("answer failed: %v", err)
		c.endWith(0, err.Error(), false)
		c.closeMedia()
		return fmt.Errorf("phonefarm: answer: %w", err)
	}
	c.mu.Lock()
	c.response = c.ss.InviteResponse
	c.status = 200
	c.reason = "OK"
	if c.state == Incoming {
		c.state = Established
	}
	c.notifyLocked()
	c.mu.Unlock()
	c.logf("answered")
	return nil
}

// answerSDP builds the answer to an offer: the first offered codec this
// phone supports, and telephone-event when offered.
func (c *Call) answerSDP(media *mediaSession, offer *sdpAudio) (*sdpAudio, error) {
	var chosen audioCodec
	var pt uint8
	for _, f := range offer.formats {
		for _, ac := range c.p.codecs {
			if strings.EqualFold(f.name, string(ac.codec())) {
				chosen, pt = ac, f.pt
				break
			}
		}
		if chosen != nil {
			break
		}
	}
	if chosen == nil {
		return nil, errors.New("phonefarm: no codec of the offer is supported")
	}
	c.mu.Lock()
	hold := c.localHold
	c.sdpVersion++
	c.mu.Unlock()
	dir := offer.direction.reverse()
	if hold != SendRecv {
		dir = hold
		if offer.direction == SendOnly || offer.direction == Inactive {
			dir = Inactive
		}
	}
	if media.sdes {
		cr, ok := pickCrypto(offer)
		if !ok {
			return nil, fmt.Errorf("phonefarm: the offer has no usable %s key", sdesSuite)
		}
		media.useCryptoTag(cr.tag)
	}
	_, at := media.socket()
	s := &sdpAudio{sessionID: c.sdpID, version: c.sdpVersion, addr: at.IP, port: at.Port, direction: dir, ptime: 20}
	if media.dtls != nil {
		media.answerDTLS(offer)
	}
	media.secure(s, false)
	s.formats = append(s.formats, sdpFormat{pt: pt, name: string(chosen.codec()), clock: chosen.clockRate()})
	if ev, ok := offer.findEvent(chosen.clockRate()); ok {
		s.formats = append(s.formats, ev)
	}
	return s, nil
}

// refuse rejects a call whose answer failed half way.
func (c *Call) refuse(ctx context.Context, code int) {
	c.mu.Lock()
	c.responding = false
	c.mu.Unlock()
	_ = c.Reject(ctx, code)
}

// Reject refuses an incoming call with a SIP status code such as Busy (486)
// or Decline (603).
func (c *Call) Reject(ctx context.Context, code int) error {
	return c.reject(ctx, code)
}

// Redirect answers an incoming call that rings with 302 Moved Temporarily
// and a Contact of target, as a phone's forward or deflect key does.
func (c *Call) Redirect(ctx context.Context, target string) error {
	return c.reject(ctx, 302, sip.NewHeader("Contact", "<"+target+">"))
}

func (c *Call) reject(ctx context.Context, code int, headers ...sip.Header) error {
	if !c.incoming {
		return errors.New("phonefarm: Reject is for incoming calls")
	}
	if code < 300 || code > 699 {
		return fmt.Errorf("phonefarm: %d is not a failure code", code)
	}
	c.mu.Lock()
	if c.state != Incoming || c.responding {
		state := c.state
		c.mu.Unlock()
		return fmt.Errorf("phonefarm: cannot reject a call that is %s", state)
	}
	c.responding = true
	c.mu.Unlock()
	reason := reasonPhrase(code)
	errc := make(chan error, 1)
	if !c.p.goTracked(func() { errc <- c.ss.Respond(code, reason, nil, headers...) }) {
		errc <- errors.New("phonefarm: phone is closed")
	}
	var err error
	select {
	case err = <-errc:
	case <-ctx.Done():
		err = ctx.Err()
	}
	c.answerOnce.Do(func() { close(c.inviteDone) })
	c.logf("rejected with %d", code)
	c.endWith(code, reason, false)
	c.closeMedia()
	if err != nil {
		return fmt.Errorf("phonefarm: reject: %w", err)
	}
	return nil
}

// Hangup ends the call: CANCEL for an outgoing call that is not answered
// yet, 480 for an incoming one, BYE for an answered call. It returns when
// the call has ended. Hanging up an ended call does nothing.
func (c *Call) Hangup(ctx context.Context) error {
	c.mu.Lock()
	state := c.state
	c.cancelled = c.cancelled || state == Calling
	c.mu.Unlock()
	switch state {
	case Ended:
		return nil
	case Calling:
		c.logf("cancelling")
		c.inviteCancel()
		return c.WaitEnded(ctx)
	case Incoming:
		return c.Reject(ctx, Unavailable)
	}
	c.mu.Lock()
	target := c.target
	c.mu.Unlock()
	if target.Host == "" {
		// An answer without Contact: the BYE goes where the INVITE went.
		target = c.invite.Recipient
	}
	bye := sip.NewRequest(sip.BYE, target)
	err := c.writeBye(ctx, bye)
	var refused sipgo.ErrDialogResponse
	if errors.As(err, &refused) {
		if auth := c.p.credentials(bye, refused.Res); auth != nil {
			bye = sip.NewRequest(sip.BYE, target)
			bye.AppendHeader(auth)
			err = c.writeBye(ctx, bye)
		}
	}
	c.logf("hung up")
	c.endWith(0, "hung up", false)
	c.closeMedia()
	if err != nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("phonefarm: BYE: %w", err)
	}
	return nil
}

func (c *Call) writeBye(ctx context.Context, bye *sip.Request) error {
	c.p.bind(bye)
	if c.cs != nil {
		return c.cs.WriteBye(ctx, bye)
	}
	return c.ss.WriteBye(ctx, bye)
}

// endWith marks the call ended, once. code is the final status of a call
// that was not answered.
func (c *Call) endWith(code int, reason string, remote bool) {
	c.mu.Lock()
	if c.state == Ended {
		c.mu.Unlock()
		return
	}
	if c.state != Established {
		c.status = code
		c.reason = reason
	}
	c.state = Ended
	c.endedRemote = remote
	if c.timer.cancel != nil {
		c.timer.cancel()
	}
	c.notifyLocked()
	c.mu.Unlock()
}

func (c *Call) closeMedia() {
	c.mu.Lock()
	m := c.media
	c.mu.Unlock()
	if m != nil {
		m.close()
	}
}

// ID is the call's SIP Call-ID.
func (c *Call) ID() string { return c.callID }

// Incoming tells whether the far side placed the call.
func (c *Call) Incoming() bool { return c.incoming }

// State is where the call stands now.
func (c *Call) State() CallState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// Status is the final SIP status code of the call's INVITE: 200 for an
// answered call, the failure code (such as 486) for one that failed, 0
// while it is undecided.
func (c *Call) Status() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status
}

// EndedByRemote tells whether the far side ended the call.
func (c *Call) EndedByRemote() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.endedRemote
}

// Remote is the far side: for an incoming call the caller from the From
// header (the caller ID), for an outgoing call the callee from the To
// header of the newest response.
func (c *Call) Remote() Party {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.incoming {
		f := c.invite.From()
		return partyFrom(f.DisplayName, f.Address)
	}
	if c.response != nil && c.response.To() != nil {
		t := c.response.To()
		return partyFrom(t.DisplayName, t.Address)
	}
	t := c.invite.To()
	return partyFrom(t.DisplayName, t.Address)
}

// CancelReason is the Reason header of the CANCEL that stopped an incoming
// call ringing, "" when none came or it had none.
func (c *Call) CancelReason() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cancelReason
}

// OfferSDP is the SDP of the INVITE an incoming call came with: what the
// server offered this phone, every media line included. "" for a call the
// phone placed.
func (c *Call) OfferSDP() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.invite == nil || !c.incoming {
		return ""
	}
	return string(c.invite.Body())
}

// Header returns the first value of a SIP header: from the INVITE for an
// incoming call, from the newest response for an outgoing call.
func (c *Call) Header(name string) string {
	h := c.Headers(name)
	if len(h) == 0 {
		return ""
	}
	return h[0]
}

// Headers returns every value of a SIP header, like Header.
func (c *Call) Headers(name string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var msg interface{ GetHeaders(string) []sip.Header }
	if c.incoming {
		msg = c.invite
	} else if c.response != nil {
		msg = c.response
	} else {
		return nil
	}
	var out []string
	for _, h := range msg.GetHeaders(name) {
		out = append(out, h.Value())
	}
	return out
}

// WaitRinging waits until an outgoing call gets 180 Ringing or 183
// Session Progress.
func (c *Call) WaitRinging(ctx context.Context) error {
	return c.waitFor(ctx, "did not ring", func() (bool, error) {
		if c.ringing {
			return true, nil
		}
		if c.state == Ended {
			return false, c.failedLocked()
		}
		return false, nil
	})
}

// WaitAnswered waits until the call is answered. A call that fails instead
// returns a *StatusError with the final status code.
func (c *Call) WaitAnswered(ctx context.Context) error {
	return c.waitFor(ctx, "was not answered", func() (bool, error) {
		switch c.state {
		case Established:
			return true, nil
		case Ended:
			if c.status == 200 {
				return true, nil
			}
			return false, c.failedLocked()
		}
		return false, nil
	})
}

func (c *Call) failedLocked() error {
	return &StatusError{Method: "INVITE", Code: c.status, Reason: c.reason}
}

// WaitEnded waits until the call is over.
func (c *Call) WaitEnded(ctx context.Context) error {
	return c.waitFor(ctx, "did not end", func() (bool, error) { return c.state == Ended, nil })
}

// WaitFailed waits until the call fails and returns its final status code.
// It is an error when the call is answered instead.
func (c *Call) WaitFailed(ctx context.Context) (int, error) {
	var code int
	err := c.waitFor(ctx, "did not fail", func() (bool, error) {
		switch {
		case c.state == Established || (c.state == Ended && c.status == 200):
			return false, errors.New("phonefarm: the call was answered")
		case c.state == Ended:
			code = c.status
			return true, nil
		}
		return false, nil
	})
	return code, err
}

func (c *Call) dialog() dialog {
	if c.cs != nil {
		return c.cs
	}
	return c.ss
}

func (c *Call) established() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state != Established {
		return fmt.Errorf("phonefarm: call is %s, not established", c.state)
	}
	return nil
}

// Hold puts the call on hold with a re-INVITE that offers sendonly, as
// most desk phones do. While holding, this phone sends no audio.
func (c *Call) Hold(ctx context.Context) error { return c.reinvite(ctx, SendOnly) }

// HoldInactive puts the call on hold with a re-INVITE that offers inactive.
func (c *Call) HoldInactive(ctx context.Context) error { return c.reinvite(ctx, Inactive) }

// Resume takes the call off hold with a re-INVITE that offers sendrecv.
func (c *Call) Resume(ctx context.Context) error { return c.reinvite(ctx, SendRecv) }

func (c *Call) reinvite(ctx context.Context, dir Direction) error {
	// Both sides may send a re-INVITE at once, as when Asterisk updates
	// the connected line just as the phone holds; the far side then
	// answers 491. A phone tries again after a random pause (RFC 3261
	// section 14.1): 2.1 to 4 s when it made the dialog, else up to 2 s.
	for attempt := 0; ; attempt++ {
		err := c.reinviteOnce(ctx, dir)
		var se *StatusError
		if attempt >= 3 || !errors.As(err, &se) || se.Code != 491 {
			return err
		}
		pause := time.Duration(rand.Int64N(int64(2 * time.Second)))
		if !c.incoming {
			pause += 2100 * time.Millisecond
		}
		c.logf("re-INVITE got 491, again in %v", pause.Round(time.Millisecond))
		select {
		case <-ctx.Done():
			return err
		case <-time.After(pause):
		}
	}
}

func (c *Call) reinviteOnce(ctx context.Context, dir Direction) error {
	if err := c.established(); err != nil {
		return err
	}
	// sipgo sends the request before it looks at the context, so with an
	// ended context the far side could still get the re-INVITE and answer
	// it while this phone reports a failure.
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("phonefarm: re-INVITE: %w", err)
	}
	c.mu.Lock()
	for c.reinviting {
		// The session timer's re-INVITE, or a test's, goes first.
		c.mu.Unlock()
		if err := c.waitFor(ctx, "still has a re-INVITE under way", func() (bool, error) { return !c.reinviting, nil }); err != nil {
			return err
		}
		c.mu.Lock()
	}
	if c.state != Established {
		state := c.state
		c.mu.Unlock()
		return fmt.Errorf("phonefarm: call is %s, not established", state)
	}
	c.reinviting = true
	prevHold := c.localHold
	c.localHold = dir
	c.sdpVersion++
	version := c.sdpVersion
	media := c.media
	target := c.target
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.reinviting = false
		c.notifyLocked()
		c.mu.Unlock()
	}()
	wasSending := media.setSending(false)
	// A re-INVITE that fails leaves the session as it was (RFC 3261
	// section 14.1): the phone keeps its hold state and its audio.
	restore := func() {
		c.mu.Lock()
		c.localHold = prevHold
		c.mu.Unlock()
		media.setSending(wasSending)
	}
	offer := media.localSDP(c.p.codecs, dir, c.sdpID, version)
	c.logf("re-INVITE %s", dir)
	// A context that has ended fails the request before it leaves: on a
	// fast link the answer could otherwise beat sipgo's look at ctx.
	if err := ctx.Err(); err != nil {
		restore()
		return fmt.Errorf("phonefarm: re-INVITE: %w", err)
	}
	res, auth, err := c.request(ctx, func() *sip.Request {
		req := sip.NewRequest(sip.INVITE, target)
		req.AppendHeader(sip.NewHeader("Content-Type", "application/sdp"))
		for _, h := range c.timerRequest() {
			req.AppendHeader(h)
		}
		req.SetBody(offer.marshal())
		return req
	})
	if err != nil {
		restore()
		return fmt.Errorf("phonefarm: re-INVITE: %w", err)
	}
	if !res.IsSuccess() {
		restore()
		return &StatusError{Method: "re-INVITE", Code: res.StatusCode, Reason: res.Reason}
	}
	ack := sip.NewRequest(sip.ACK, target)
	if auth != nil { // RFC 3261 section 22.1
		ack.AppendHeader(auth)
	}
	c.p.bind(ack)
	if err := c.dialog().WriteRequest(ack); err != nil {
		c.logf("ACK failed: %v", err)
	}
	c.timerAgreed(res)
	remote, err := parseSDP(res.Body())
	if err != nil {
		return err
	}
	if err := media.apply(remote, offer, c.canSend(remote)); err != nil {
		return err
	}
	c.mu.Lock()
	if dir == SendRecv {
		// An answer that refuses to receive our audio holds the call.
		c.remoteHeld = remote.direction.held()
	}
	c.remoteSDP = remote
	c.notifyLocked()
	c.mu.Unlock()
	return nil
}

// handleReInvite answers a re-INVITE from the far side, such as its hold.
func (p *Phone) handleReInvite(req *sip.Request, tx sip.ServerTransaction) {
	c := p.findCall(req)
	if c == nil {
		respond(tx, req, sip.StatusCallTransactionDoesNotExists, "Call/Transaction Does Not Exist")
		return
	}
	c.mu.Lock()
	media := c.media
	busy := c.reinviting
	if p.pending.Add(-1) >= 0 {
		busy = true
	} else {
		p.pending.Store(0)
	}
	c.mu.Unlock()
	if busy {
		respond(tx, req, 491, "Request Pending")
		return
	}
	if media == nil {
		respond(tx, req, 488, "Not Acceptable Here")
		return
	}
	var body []byte
	if len(req.Body()) == 0 {
		// An offer-less re-INVITE: offer what is in use now. The answer in
		// the ACK is not read; the farm keeps its current media.
		c.mu.Lock()
		c.sdpVersion++
		body = media.localSDP(p.codecs, c.localHold, c.sdpID, c.sdpVersion).marshal()
		c.mu.Unlock()
	} else {
		offer, err := parseSDP(req.Body())
		if err != nil || p.mediaProblem(offer) != "" {
			respond(tx, req, 488, "Not Acceptable Here")
			return
		}
		answer, err := c.answerSDP(media, offer)
		if err != nil {
			respond(tx, req, 488, "Not Acceptable Here")
			return
		}
		if err := media.apply(offer, answer, c.canSend(offer)); err != nil {
			respond(tx, req, 488, "Not Acceptable Here")
			return
		}
		c.mu.Lock()
		c.remoteSDP = offer
		c.remoteHeld = offer.direction.held()
		c.notifyLocked()
		c.mu.Unlock()
		c.logf("far side sent re-INVITE %s", offer.direction)
		body = answer.marshal()
	}
	if ct := req.Contact(); ct != nil {
		c.mu.Lock()
		c.target = ct.Address
		c.mu.Unlock()
	}
	c.readIdentity(req)
	res := sip.NewSDPResponseFromRequest(req, body)
	contact := p.contact
	res.AppendHeader(&contact)
	if h := req.GetHeader("Session-Expires"); h != nil && p.cfg.SessionExpires > 0 {
		c.mu.Lock()
		c.timer.received++
		c.mu.Unlock()
		for _, h := range c.timerAnswer(req) {
			res.AppendHeader(h)
		}
	}
	_ = tx.Respond(res)
}

// readIdentity keeps the P-Asserted-Identity of a request in the call.
func (c *Call) readIdentity(req *sip.Request) {
	h := req.GetHeader("P-Asserted-Identity")
	if h == nil {
		return
	}
	var uri sip.Uri
	params := sip.NewParams()
	name, err := sip.ParseAddressValue(h.Value(), &uri, &params)
	if err != nil {
		return
	}
	id := partyFrom(name, uri)
	c.mu.Lock()
	c.identity = &id
	c.notifyLocked()
	c.mu.Unlock()
	c.logf("far side identity %s %q", id.User, id.DisplayName)
}

// handleUpdate takes an UPDATE without a session description, which
// changes who the far side says it is (Config.Updates).
func (p *Phone) handleUpdate(req *sip.Request, tx sip.ServerTransaction) {
	if !p.cfg.Updates {
		respond(tx, req, sip.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	c := p.findCall(req)
	if c == nil {
		respond(tx, req, sip.StatusCallTransactionDoesNotExists, "Call/Transaction Does Not Exist")
		return
	}
	if len(req.Body()) > 0 {
		respond(tx, req, 488, "Not Acceptable Here")
		return
	}
	c.readIdentity(req)
	res := sip.NewResponseFromRequest(req, sip.StatusOK, "OK", nil)
	contact := p.contact
	res.AppendHeader(&contact)
	_ = tx.Respond(res)
}

// RemoteHold tells whether the far side holds the call: its newest SDP
// says sendonly or inactive.
func (c *Call) RemoteHold() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.remoteHeld
}

// WaitRemoteHold waits until the far side holds the call (held true) or
// resumed it (held false).
func (c *Call) WaitRemoteHold(ctx context.Context, held bool) error {
	return c.waitFor(ctx, fmt.Sprintf("remote hold did not become %v", held), func() (bool, error) {
		return c.remoteHeld == held, nil
	})
}

// mediaWait waits until the call has media (an incoming call gets it when
// answered).
func (c *Call) mediaWait(ctx context.Context) (*mediaSession, error) {
	var m *mediaSession
	err := c.waitFor(ctx, "has no media", func() (bool, error) {
		m = c.media
		if m == nil && c.state == Ended {
			return false, errors.New("phonefarm: call ended without media")
		}
		return m != nil, nil
	})
	return m, err
}

func (c *Call) who() string { return c.p.cfg.User }

// Hears waits until the phone hears freq in the call: the tone is a clear
// part (at least a quarter of the energy) of every 20 ms block for the
// stable window. It also passes when other tones are mixed in, as in a
// conference; use HearsOnly to rule that out.
func (c *Call) Hears(ctx context.Context, freq float64) error {
	m, err := c.mediaWait(ctx)
	if err != nil {
		return err
	}
	return m.an.hears(ctx, c.who(), freq)
}

// HearsOnly waits until the phone hears freq and no other table tone for
// the stable window. It fails as soon as another table tone is heard
// together with freq for a whole window: audio is mixed or crossed.
func (c *Call) HearsOnly(ctx context.Context, freq float64) error {
	m, err := c.mediaWait(ctx)
	if err != nil {
		return err
	}
	return m.an.hearsOnly(ctx, c.who(), freq)
}

// StopsHearing waits until the phone has not heard freq for the stable
// window, counted from the call: a party that left is no longer heard.
func (c *Call) StopsHearing(ctx context.Context, freq float64) error {
	m, err := c.mediaWait(ctx)
	if err != nil {
		return err
	}
	return m.an.stopsHearing(ctx, c.who(), freq)
}

// HearsSilence waits until the phone hears nothing (no packets, or only
// silent ones) for the stable window. It always takes at least that long.
func (c *Call) HearsSilence(ctx context.Context) error {
	m, err := c.mediaWait(ctx)
	if err != nil {
		return err
	}
	return m.an.hearsSilence(ctx, c.who())
}

// HearsOtherAudio waits until the phone hears audio that is not one of the
// farm's tones in at least half of a doubled stable window: music on hold,
// a prompt or a ring-back tone.
func (c *Call) HearsOtherAudio(ctx context.Context) error {
	m, err := c.mediaWait(ctx)
	if err != nil {
		return err
	}
	return m.an.hearsUnknown(ctx, c.who())
}

// Level is the loudness of one 20 ms block the phone received.
type Level struct {
	At time.Time
	// RMS is the block's root mean square in 16-bit sample units.
	RMS float64
}

// Levels returns the level of every 20 ms block of the last five seconds
// the phone received in this call, oldest first. A test compares them with
// the file a prompt was played from.
func (c *Call) Levels() []Level {
	m := c.currentMedia()
	if m == nil {
		return nil
	}
	m.an.mu.Lock()
	defer m.an.mu.Unlock()
	out := make([]Level, len(m.an.frames))
	for i, f := range m.an.frames {
		out[i] = Level{At: f.at, RMS: f.level}
	}
	return out
}

// Block is one 20 ms block of audio the phone received, decoded.
type Block struct {
	At      time.Time
	Samples []int16
}

// Received returns the blocks of the last five seconds the phone received in
// this call, oldest first, and their sample rate. A test keeps them to show
// what the phone heard when a check failed.
func (c *Call) Received() ([]Block, int) {
	m := c.currentMedia()
	if m == nil {
		return nil, 0
	}
	m.an.mu.Lock()
	defer m.an.mu.Unlock()
	out := make([]Block, len(m.an.frames))
	for i, f := range m.an.frames {
		out[i] = Block{At: f.at, Samples: append([]int16(nil), f.samples...)}
	}
	return out, int(m.an.rate)
}

// SetTone changes the frequency this phone plays in this call.
func (c *Call) SetTone(freq float64) { c.PlayTones(freq) }

// PlayTones makes the phone play a mix of frequencies in this call, each
// at an equal share of the level. No frequency plays silence.
func (c *Call) PlayTones(freqs ...float64) {
	if m := c.currentMedia(); m != nil {
		m.setTones(freqs...)
	}
}

// Mute makes the phone send silence instead of its tone (packets keep
// flowing).
func (c *Call) Mute(on bool) {
	if m := c.currentMedia(); m != nil {
		m.setMuted(on)
	}
}

// PauseRTP stops (or restarts) sending RTP packets at all, without telling
// the far side. Tests use it to break one direction of audio.
func (c *Call) PauseRTP(on bool) {
	if m := c.currentMedia(); m != nil {
		m.setPaused(on)
	}
}

// MoveMedia sends and receives the call's media at another address from now
// on, without telling the far side, as behind a NAT that gives out a new
// port.
func (c *Call) MoveMedia() error {
	m := c.currentMedia()
	if m == nil {
		return errors.New("phonefarm: the call has no media")
	}
	return m.move(false)
}

// ChangeNetwork moves the call's media to another address and agrees it with
// a re-INVITE that restarts ICE, as a web phone does that goes from Wi-Fi to
// mobile data. The SRTP keys stay.
func (c *Call) ChangeNetwork(ctx context.Context) error {
	m := c.currentMedia()
	if m == nil || m.dtls == nil {
		return errors.New("phonefarm: only a call with ICE can restart it")
	}
	if err := m.move(true); err != nil {
		return err
	}
	return c.reinvite(ctx, SendRecv)
}

// SendMediaWith has f send every media packet instead of this phone: the
// packet as it goes over the network, the phone's socket and the address it
// goes to. Tests use it to send packets from another address as well, or in
// another order. nil ends it.
func (c *Call) SendMediaWith(f func(pkt []byte, from *net.UDPConn, to *net.UDPAddr)) {
	if m := c.currentMedia(); m != nil {
		m.mu.Lock()
		m.sendWith = f
		m.mu.Unlock()
	}
}

func (c *Call) currentMedia() *mediaSession {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.media
}

// Stats returns the call's RTP counters.
func (c *Call) Stats() RTPStats {
	if m := c.currentMedia(); m != nil {
		return m.snapshot()
	}
	return RTPStats{}
}

// SendDTMF sends keys (0-9, *, #, A-D) the way the phone is configured to
// (RFC 4733 events by default) and returns when they are sent.
func (c *Call) SendDTMF(ctx context.Context, keys string) error {
	return c.sendDTMF(ctx, keys, c.p.cfg.DTMF, dtmfOnTicks)
}

// HoldDTMF presses one key as SendDTMF does and holds it for a time, up to
// eight seconds at 8 kHz.
func (c *Call) HoldDTMF(ctx context.Context, key string, held time.Duration) error {
	return c.sendDTMF(ctx, key, c.p.cfg.DTMF, int(held/(20*time.Millisecond)))
}

// SendDTMFInband sends keys as dual tones in the audio.
func (c *Call) SendDTMFInband(ctx context.Context, keys string) error {
	return c.sendDTMF(ctx, keys, DTMFInband, dtmfOnTicks)
}

func (c *Call) sendDTMF(ctx context.Context, keys string, mode DTMFMode, on int) error {
	if err := c.established(); err != nil {
		return err
	}
	c.logf("sending DTMF %q", keys)
	if mode == DTMFInfo {
		return c.sendInfo(ctx, keys)
	}
	return c.currentMedia().queueDTMF(ctx, keys, mode, on)
}

// sendInfo sends each key as a SIP INFO request.
func (c *Call) sendInfo(ctx context.Context, keys string) error {
	c.mu.Lock()
	target := c.target
	c.mu.Unlock()
	for _, k := range keys {
		if _, err := dtmfEventCode(k); err != nil {
			return err
		}
		res, _, err := c.request(ctx, func() *sip.Request {
			req := sip.NewRequest(sip.INFO, target)
			req.AppendHeader(sip.NewHeader("Content-Type", "application/dtmf-relay"))
			req.SetBody([]byte("Signal=" + string(k) + "\r\nDuration=160\r\n"))
			return req
		})
		if err != nil {
			return fmt.Errorf("phonefarm: INFO: %w", err)
		}
		if !res.IsSuccess() {
			return &StatusError{Method: "INFO", Code: res.StatusCode, Reason: res.Reason}
		}
	}
	return nil
}

// DTMF returns the keys received so far, in order: RFC 4733 events,
// in-band tones and SIP INFO.
func (c *Call) DTMF() string {
	if m := c.currentMedia(); m != nil {
		return m.receivedDTMF()
	}
	return ""
}

func (c *Call) addInfoDigit(k rune) {
	m := c.currentMedia()
	c.logf("received DTMF %c (SIP INFO)", k)
	if m != nil {
		m.mu.Lock()
		m.digits = append(m.digits, k)
		m.notifyLocked()
		m.mu.Unlock()
	}
}

// DTMFLengths returns how long each key received as an RFC 4733 event at
// 8 kHz was, in order.
func (c *Call) DTMFLengths() []time.Duration {
	m := c.currentMedia()
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.keyLengths)
}

// WaitDTMF waits until the keys received end with keys.
func (c *Call) WaitDTMF(ctx context.Context, keys string) error {
	m, err := c.mediaWait(ctx)
	if err != nil {
		return err
	}
	return m.waitDTMF(ctx, c.who(), keys)
}

// Identity is who the far side says it is now: the P-Asserted-Identity of
// its newest re-INVITE or UPDATE (a connected line update after a transfer
// or a lookup), else Remote.
func (c *Call) Identity() Party {
	c.mu.Lock()
	id := c.identity
	c.mu.Unlock()
	if id != nil {
		return *id
	}
	return c.Remote()
}

// WaitIdentity waits until the far side's identity has user part user,
// as a connected line update after a transfer sets it.
func (c *Call) WaitIdentity(ctx context.Context, user string) error {
	return c.waitFor(ctx, "far side identity is not "+user, func() (bool, error) {
		return c.identity != nil && c.identity.User == user, nil
	})
}

// WaitShows waits until the phone shows the far side under name: from the
// call's start, or from an update since.
func (c *Call) WaitShows(ctx context.Context, name string) error {
	first := c.Remote().DisplayName
	return c.waitFor(ctx, "does not show the name "+name, func() (bool, error) {
		if c.identity != nil {
			return c.identity.DisplayName == name, nil
		}
		return first == name, nil
	})
}
