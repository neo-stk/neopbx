package phonefarm

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
)

// Notification is one NOTIFY a phone received.
type Notification struct {
	// Event is the event package, such as message-summary.
	Event string
	// EventHeader is the whole Event header, with its parameters, such as
	// "check-sync;reboot=false".
	EventHeader string
	// ContentType is the body's media type.
	ContentType string
	// State is the Subscription-State header, such as "active;expires=600".
	State string
	// Body is the raw body.
	Body []byte
	// At is when the phone received it.
	At time.Time
}

var (
	mwiWaiting = regexp.MustCompile(`(?im)^\s*Messages-Waiting\s*:\s*(yes|no)\s*$`)
	mwiVoice   = regexp.MustCompile(`(?im)^\s*Voice-Message\s*:\s*(\d+)\s*/\s*(\d+)`)
	dialogStat = regexp.MustCompile(`(?is)<state[^>]*>\s*([a-z-]+)\s*</state>`)
	basicStat  = regexp.MustCompile(`(?is)<basic>\s*([a-z]+)\s*</basic>`)
)

// MessagesWaiting reads a message-summary body (RFC 3842): whether
// messages wait, and the counts of new and old voice messages. ok is false
// when the body says nothing about it.
func (n Notification) MessagesWaiting() (waiting bool, newMessages, oldMessages int, ok bool) {
	m := mwiWaiting.FindSubmatch(n.Body)
	if m == nil {
		return false, 0, 0, false
	}
	waiting = strings.EqualFold(string(m[1]), "yes")
	if v := mwiVoice.FindSubmatch(n.Body); v != nil {
		newMessages, _ = strconv.Atoi(string(v[1]))
		oldMessages, _ = strconv.Atoi(string(v[2]))
	}
	return waiting, newMessages, oldMessages, true
}

// DialogState reads the first dialog state of a dialog-info body (RFC
// 4235), such as "early", "confirmed" or "terminated". An empty body
// state means no dialog: "".
func (n Notification) DialogState() string {
	if m := dialogStat.FindSubmatch(n.Body); m != nil {
		return strings.ToLower(string(m[1]))
	}
	return ""
}

// PresenceBasic reads the basic status of a PIDF body (RFC 3863): "open"
// or "closed", or "".
func (n Notification) PresenceBasic() string {
	if m := basicStat.FindSubmatch(n.Body); m != nil {
		return strings.ToLower(string(m[1]))
	}
	return ""
}

// Subscription is a SUBSCRIBE dialog of a phone.
type Subscription struct {
	p       *Phone
	event   string
	accept  string
	ruri    sip.Uri
	callID  string
	fromTag string

	mu      sync.Mutex
	changed chan struct{}
	toTag   string
	remote  sip.Uri
	cseq    uint32
	notes   []Notification
	fresh   refresher
}

// Subscribe subscribes to an event package for target (a number at the
// registrar or a sip: URI) and returns once the subscription is accepted.
// accept is the body type to ask for.
func (p *Phone) Subscribe(ctx context.Context, event, target, accept string) (*Subscription, error) {
	ruri, err := p.targetURI(target)
	if err != nil {
		return nil, err
	}
	s := &Subscription{
		p: p, event: event, accept: accept, ruri: ruri,
		callID:  sip.GenerateTagN(24),
		fromTag: sip.GenerateTagN(16),
		changed: make(chan struct{}),
		remote:  ruri,
	}
	p.mu.Lock()
	p.subs[s.callID] = s
	p.mu.Unlock()
	if err := s.send(ctx, p.cfg.SubscribeExpires); err != nil {
		p.mu.Lock()
		delete(p.subs, s.callID)
		p.mu.Unlock()
		return nil, err
	}
	return s, nil
}

// SubscribeMWI subscribes to this phone's own message-waiting state.
func (p *Phone) SubscribeMWI(ctx context.Context) (*Subscription, error) {
	return p.Subscribe(ctx, "message-summary", p.cfg.User, "application/simple-message-summary")
}

// SubscribeDialog subscribes to the call state of an extension (BLF).
func (p *Phone) SubscribeDialog(ctx context.Context, extension string) (*Subscription, error) {
	return p.Subscribe(ctx, "dialog", extension, "application/dialog-info+xml")
}

// SubscribePresence subscribes to the presence of an extension.
func (p *Phone) SubscribePresence(ctx context.Context, extension string) (*Subscription, error) {
	return p.Subscribe(ctx, "presence", extension, "application/pidf+xml")
}

// Unsubscribe ends the subscription (SUBSCRIBE with Expires 0).
func (s *Subscription) Unsubscribe(ctx context.Context) error {
	err := s.send(ctx, 0)
	s.p.mu.Lock()
	delete(s.p.subs, s.callID)
	s.p.mu.Unlock()
	return err
}

// send asks for the subscription and keeps it renewed from then on.
func (s *Subscription) send(ctx context.Context, expires time.Duration) error {
	s.fresh.stop()
	granted, err := s.sendOnce(ctx, expires)
	if err != nil || expires == 0 || s.p.cfg.NoRefresh {
		return err
	}
	s.fresh.start(s.p, "subscription to "+s.event, granted, func(ctx context.Context) (time.Duration, error) { return s.sendOnce(ctx, expires) })
	return nil
}

// sendOnce sends a SUBSCRIBE and returns how long it was granted.
func (s *Subscription) sendOnce(ctx context.Context, expires time.Duration) (time.Duration, error) {
	p := s.p
	s.mu.Lock()
	s.cseq++
	cseq := s.cseq
	toTag := s.toTag
	ruri := s.remote
	s.mu.Unlock()
	req := sip.NewRequest(sip.SUBSCRIBE, ruri)
	from := &sip.FromHeader{DisplayName: p.cfg.DisplayName, Address: p.aor, Params: sip.NewParams()}
	from.Params.Add("tag", s.fromTag)
	to := &sip.ToHeader{Address: sip.Uri{Scheme: "sip", User: s.ruri.User, Host: s.ruri.Host, Port: s.ruri.Port}, Params: sip.NewParams()}
	if toTag != "" {
		to.Params.Add("tag", toTag)
	}
	callID := sip.CallIDHeader(s.callID)
	req.AppendHeader(from)
	req.AppendHeader(to)
	req.AppendHeader(&callID)
	req.AppendHeader(&sip.CSeqHeader{SeqNo: cseq, MethodName: sip.SUBSCRIBE})
	contact := p.contact
	req.AppendHeader(&contact)
	req.AppendHeader(sip.NewHeader("Event", s.event))
	req.AppendHeader(sip.NewHeader("Accept", s.accept))
	req.AppendHeader(sip.NewHeader("Expires", strconv.Itoa(int(expires/time.Second))))
	p.prepare(req)
	res, err := p.client.Do(ctx, req)
	if err != nil {
		return 0, fmt.Errorf("phonefarm: SUBSCRIBE %s: %w", s.event, err)
	}
	if (res.StatusCode == 401 || res.StatusCode == 407) && p.cfg.Password != "" {
		res, err = p.client.DoDigestAuth(ctx, req, res, sipgo.DigestAuth{Username: p.authUser(), Password: p.cfg.Password})
		if err != nil {
			return 0, fmt.Errorf("phonefarm: SUBSCRIBE %s: %w", s.event, err)
		}
		s.mu.Lock()
		s.cseq = max(s.cseq, req.CSeq().SeqNo)
		s.mu.Unlock()
	}
	if !res.IsSuccess() {
		return 0, &StatusError{Method: "SUBSCRIBE", Code: res.StatusCode, Reason: res.Reason}
	}
	s.mu.Lock()
	if t, ok := res.To().Params.Get("tag"); ok && s.toTag == "" {
		s.toTag = t
	}
	if ct := res.Contact(); ct != nil && s.toTag != "" {
		s.remote = ct.Address
	}
	s.mu.Unlock()
	granted := time.Duration(0)
	if expires > 0 {
		granted = p.grantedFor(res, expires)
	}
	p.logf("subscribed to %s of %s for %v", s.event, s.ruri.User, granted)
	return granted, nil
}

func (s *Subscription) add(n Notification, req *sip.Request) {
	if strings.HasPrefix(strings.ToLower(n.State), "terminated") {
		s.fresh.stop()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.toTag == "" {
		if t, ok := req.From().Params.Get("tag"); ok {
			s.toTag = t
		}
		if ct := req.Contact(); ct != nil {
			s.remote = ct.Address
		}
	}
	s.notes = append(s.notes, n)
	close(s.changed)
	s.changed = make(chan struct{})
}

// Notifications returns the NOTIFY requests received so far.
func (s *Subscription) Notifications() []Notification {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Notification(nil), s.notes...)
}

// Wait waits for a NOTIFY that match accepts, looking at the ones already
// received first, and returns it.
func (s *Subscription) Wait(ctx context.Context, match func(Notification) bool) (Notification, error) {
	seen := 0
	for {
		s.mu.Lock()
		notes := s.notes
		ch := s.changed
		s.mu.Unlock()
		for ; seen < len(notes); seen++ {
			if match == nil || match(notes[seen]) {
				return notes[seen], nil
			}
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return Notification{}, fmt.Errorf("phonefarm: %s: no matching %s NOTIFY: %w", s.p.cfg.User, s.event, ctx.Err())
		}
	}
}

// Notifications returns NOTIFY requests that arrived without a
// subscription, such as unsolicited message-waiting notices.
func (p *Phone) Notifications() []Notification {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Notification(nil), p.unsolicit...)
}

// WaitNotification waits for an unsolicited NOTIFY that match accepts.
func (p *Phone) WaitNotification(ctx context.Context, match func(Notification) bool) (Notification, error) {
	seen := 0
	for {
		p.mu.Lock()
		notes := p.unsolicit
		ch := p.changed
		closed := p.closed
		p.mu.Unlock()
		for ; seen < len(notes); seen++ {
			if match == nil || match(notes[seen]) {
				return notes[seen], nil
			}
		}
		if closed {
			return Notification{}, errors.New("phonefarm: phone is closed")
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return Notification{}, fmt.Errorf("phonefarm: %s: no matching NOTIFY: %w", p.cfg.User, ctx.Err())
		}
	}
}
