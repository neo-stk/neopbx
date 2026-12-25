package security

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
)

// Attempt is one failed request from an address: a wrong SIP password, a
// SIP user that does not exist, a malformed or refused SIP request, or a
// failed sign-in. Kind is the source an automatic block gets
// (SourceSIPPassword and the others).
type Attempt struct {
	Kind     string
	Address  string
	Username string
	// Unproven: nothing shows that the request came from Address. Such
	// failures are counted by themselves and block nobody.
	Unproven bool
}

type counterKey struct {
	kind     string
	net      netip.Prefix
	unproven bool
}

// attempts are the times of the last failures of one kind from one
// network, at most as many as the threshold.
type attempts struct {
	times    []time.Time
	username string
}

// threshold is the limit, window and block time of a kind.
func (set Settings) threshold(kind string) (limit int, window, block time.Duration) {
	switch kind {
	case SourceSIPPassword:
		limit = set.SIPPasswordFailures
	case SourceSIPUnknownUser:
		limit = set.SIPUnknownUsers
	case SourceSIPBadRequest:
		limit = set.SIPBadRequests
	case SourceWebSignIn:
		return set.WebFailures, time.Duration(set.WebWindowSeconds) * time.Second, time.Duration(set.WebBlockSeconds) * time.Second
	}
	return limit, time.Duration(set.SIPWindowSeconds) * time.Second, time.Duration(set.SIPBlockSeconds) * time.Second
}

// Succeeded says a device registered or an account signed in from the
// address: the address is known for KnownAddressHours.
func (s *Service) Succeeded(ip string) {
	a, ok := ParseIP(ip)
	if !ok {
		return
	}
	s.mu.Lock()
	s.known[HostKey(a)] = s.now()
	s.mu.Unlock()
}

// Known reports whether a device registered or an account signed in from
// the address within KnownAddressHours.
func (s *Service) Known(ip string) bool {
	a, ok := ParseIP(ip)
	if !ok {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	at, ok := s.known[HostKey(a)]
	return ok && s.now().Sub(at) < KnownAddressHours*time.Hour
}

// Failed counts a failed request. When the address reached the limit of
// its kind within the window, it is blocked for the block time, unless
// an allow entry holds it, it is a loopback address, it is known and
// Settings.TrustKnownAddresses is on, the phone system works with it
// (inUse), or the failures are Unproven. It reports whether it blocked.
func (s *Service) Failed(ctx context.Context, at Attempt) bool {
	a, ok := ParseIP(at.Address)
	if !ok || a.IsLoopback() || a.IsUnspecified() {
		return false
	}
	set := s.Settings()
	limit, window, block := set.threshold(at.Kind)
	if limit <= 0 {
		return false
	}
	v := s.matcher.Load().Check(a)
	if at.Kind == SourceWebSignIn {
		v = s.matcher.Load().CheckConsole(a)
	}
	if v.Action != "" {
		// Allowed, or blocked already (a request Asterisk's ACL refused).
		return false
	}
	key := HostKey(a)
	now := s.now()
	s.mu.Lock()
	ck := counterKey{at.Kind, key, at.Unproven}
	c := s.counters[ck]
	if c == nil {
		c = &attempts{}
		s.counters[ck] = c
	}
	c.times = append(c.times, now)
	if len(c.times) > limit {
		c.times = c.times[len(c.times)-limit:]
	}
	if at.Username != "" {
		c.username = at.Username
	}
	reached := len(c.times) >= limit && now.Sub(c.times[0]) <= window
	username := c.username
	count := len(c.times)
	known := false
	if reached {
		knownAt, ok := s.known[key]
		known = ok && set.TrustKnownAddresses && now.Sub(knownAt) < KnownAddressHours*time.Hour
		delete(s.counters, ck)
	}
	s.mu.Unlock()
	if !reached {
		return false
	}
	spare := ""
	switch {
	case known:
		spare = EventKindSpared
	case at.Unproven:
		spare = EventKindUnproven
	default:
		used, err := s.inUse(ctx, at.Kind, key)
		if err != nil {
			// The next failures are counted and ask again
			s.log.Warn("security: ask whether an address is in use", "address", key.String(), "err", err)
			return false
		}
		if used {
			spare = EventKindSpared
		}
	}
	if spare != "" && !s.tellsOf(key, spare, now, window) {
		return false
	}
	text := key.String()
	if key.Bits() == key.Addr().BitLen() {
		text = key.Addr().String()
	}
	if spare != "" {
		if s.o.DB != nil {
			_ = writeEvent(ctx, s.o.DB, now, eventIn{Kind: spare, Service: serviceOf(at.Kind), Address: text,
				Username: username, Attempts: count, Detail: at.Kind})
		}
		return false
	}
	var expires time.Time
	if block > 0 {
		expires = now.Add(block)
	}
	if s.o.DB == nil {
		return false
	}
	var id int64
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		var err error
		id, err = CreateEntry(ctx, tx, now, NewEntry{Action: ActionBlock, Address: text, Source: at.Kind, ExpiresAt: expires})
		if errors.Is(err, ErrExists) {
			id, err = widenEntry(ctx, tx, text, at.Kind, expires)
		}
		if err != nil {
			return err
		}
		if err := writeEvent(ctx, tx, now, eventIn{Kind: EventKindBlocked, Service: serviceOf(at.Kind), Address: text,
			Username: username, Attempts: count, EntryID: idText(id), Detail: at.Kind}); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, auditlog.Actor{Name: "attack protection", Via: auditlog.ViaSystem, IP: a.String()},
			auditlog.Entry{Action: "security.address_blocked", TargetType: "security_address", TargetID: idText(id),
				Details: map[string]any{"address": text, "source": at.Kind, "attempts": count, "username": username}})
	})
	if err != nil {
		s.log.Warn("security: block an address", "address", text, "err", err)
		return false
	}
	s.log.Warn("security: address blocked", "address", text, "source", at.Kind, "attempts", count, "username", username)
	if s.o.Bus != nil {
		s.o.Bus.Publish(events.Event{Type: EventAddressBlocked, Data: map[string]string{"address": text, "source": at.Kind, "entry_id": idText(id)}})
	}
	s.mu.Lock()
	s.noticeSeq++
	s.notices = append(s.notices, Notice{Address: text, Source: at.Kind, Attempts: count, Username: username, At: now, ExpiresAt: expires,
		seq: s.noticeSeq})
	if len(s.notices) > maxNotices {
		s.notices = s.notices[len(s.notices)-maxNotices:]
	}
	s.mu.Unlock()
	s.block(ctx, Rule{Action: ActionBlock, Prefix: key, Reach: reachOf(at.Kind), EntryID: idText(id)})
	return true
}

// tellsOf reports whether an address that reached a limit and is not blocked
// gets an event: one per window, and for unproven failures at most
// maxUnprovenEvents within unprovenOver, so many addresses do not fill the
// log.
func (s *Service) tellsOf(key netip.Prefix, kind string, now time.Time, window time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if last, told := s.spared[key]; told && now.Sub(last) < window {
		return false
	}
	s.spared[key] = now
	if kind != EventKindUnproven {
		return true
	}
	s.unprovenAt = slices.DeleteFunc(s.unprovenAt, func(t time.Time) bool { return now.Sub(t) > unprovenOver })
	if len(s.unprovenAt) >= maxUnprovenEvents {
		return false
	}
	s.unprovenAt = append(s.unprovenAt, now)
	return true
}

const (
	unprovenOver      = 10 * time.Minute
	maxUnprovenEvents = 50
)

// serviceOf names the service an attempt was made against.
func serviceOf(kind string) string {
	if kind == SourceWebSignIn {
		return "web"
	}
	return "sip"
}

// prune forgets counters, known addresses and spared marks that cannot
// matter any more.
func (s *Service) prune() {
	set := s.Settings()
	longest := time.Duration(max(set.SIPWindowSeconds, set.WebWindowSeconds)) * time.Second
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, c := range s.counters {
		if len(c.times) == 0 || now.Sub(c.times[len(c.times)-1]) > longest {
			delete(s.counters, k)
		}
	}
	for k, at := range s.known {
		if now.Sub(at) >= KnownAddressHours*time.Hour {
			delete(s.known, k)
		}
	}
	for k, at := range s.spared {
		if now.Sub(at) > longest {
			delete(s.spared, k)
		}
	}
	for k, l := range s.limited {
		if now.Sub(l.Last) > limitedOver {
			delete(s.limited, k)
		}
	}
}
