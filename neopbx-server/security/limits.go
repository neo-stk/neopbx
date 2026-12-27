package security

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/cleantext"
)

// The limit of SIP requests (#409). Asterisk counts them in a module of
// NeoPBX's own (docker/asterisk/res_pjsip_neopbx_limits.c) and says over
// the manager interface what it left out; this file writes what the module
// counts against and keeps who is over. What is left out never reaches the
// check of a password, so it counts toward no block.

// LimitEvent is the manager event of a source over a limit.
const LimitEvent = "NeoPBXRequestLimit"

// The limits a source can be over.
const (
	// LimitAddress: everyone at an address together (Settings.SIPAddressRequests).
	LimitAddress = "address"
	// LimitPhone: one user at an address (Settings.SIPPhoneRequests).
	LimitPhone = "phone"
)

const (
	// limitedOver is how long a source sends nothing too much before the
	// next time is a new event.
	limitedOver = 10 * time.Minute
	// limitedShown is how long it takes until Admin Home names a source,
	// and limitedQuiet how long after the last request left out it stops.
	limitedShown = time.Minute
	limitedQuiet = 2 * time.Minute
	// limitedSave is how often the count of an event is written.
	limitedSave = time.Minute
	// maxLimitedEvents is how many new sources get an event within
	// limitedOver: a flood from many addresses must not fill the log.
	maxLimitedEvents = 50
	// maxLimited is how many sources are kept.
	maxLimited = 2000
)

// LimitReport is one manager event: Dropped requests were left out since
// the report before.
type LimitReport struct {
	Address, User, Limit string
	// Registered: the requests came from where User registered. Without it
	// User is only what the sender calls itself.
	Registered bool
	Dropped    int
}

type limitedKey struct{ address, user, limit string }

// Limited is an address or a phone that sends more SIP requests than
// allowed.
type Limited struct {
	Address string
	// User is the SIP user of a phone over the limit per phone, "" for a
	// whole address. Unless it Registered, anybody may have sent it.
	User       string
	Registered bool
	// Since and Last are the first and the last report, Dropped how many
	// requests were left out in between.
	Since, Last time.Time
	Dropped     int
}

type limitedSource struct {
	Limited
	eventID int64
	saved   time.Time
}

// requestLimit is what Asterisk counts SIP requests against. The trunks'
// addresses are left out, since all calls of a provider come from one.
// Where many phones share an address by design, only the limit per phone
// counts: on the server itself (web phones and the gateways of remote
// sites, each on an address of 127.77.0.0/16) and at allowed addresses.
func (s *Service) requestLimit(trunks []astconf.Trunk, host []netip.Addr) astconf.RequestLimit {
	set := s.Settings()
	out := astconf.RequestLimit{AddressPerSecond: set.SIPAddressRequests, PhonePerSecond: set.SIPPhoneRequests}
	add := func(list *[]string, p netip.Prefix) {
		if t := p.String(); len(out.Exempt)+len(out.Shared) < astconf.MaxLimitNetworks && !slices.Contains(*list, t) {
			*list = append(*list, t)
		}
	}
	for _, p := range append(trunkNetworks(trunks), s.sipBlocker.Load().TrunkAddresses()...) {
		add(&out.Exempt, p)
	}
	add(&out.Shared, netip.MustParsePrefix("127.0.0.0/8"))
	add(&out.Shared, netip.MustParsePrefix("::1/128"))
	for _, a := range host {
		if a = a.Unmap().WithZone(""); a.IsValid() && !a.IsUnspecified() {
			add(&out.Shared, netip.PrefixFrom(a, a.BitLen()))
		}
	}
	for _, r := range s.Matcher().all() {
		if r.Action == ActionAllow {
			add(&out.Shared, r.Prefix)
		}
	}
	return out
}

// HandleRequestLimit takes a report of Asterisk's limit of SIP requests.
// The first of a source writes an event and publishes
// EventRequestsLimited; the ones after it add to that event's count.
func (s *Service) HandleRequestLimit(ctx context.Context, r LimitReport) {
	a, ok := ParseIP(r.Address)
	if !ok || r.Dropped <= 0 || r.Limit != LimitAddress && r.Limit != LimitPhone {
		return
	}
	// An address counts by itself, IPv6 by its /64
	address := a.String()
	if r.Limit == LimitAddress && a.Is6() {
		address = HostKey(a).String()
	}
	key := limitedKey{address, r.User, r.Limit}
	now := s.now()
	s.mu.Lock()
	l := s.limited[key]
	fresh := l == nil || now.Sub(l.Last) > limitedOver
	if fresh {
		s.limitedAt = slices.DeleteFunc(s.limitedAt, func(t time.Time) bool { return now.Sub(t) > limitedOver })
		if len(s.limitedAt) >= maxLimitedEvents || l == nil && len(s.limited) >= maxLimited {
			s.mu.Unlock()
			return
		}
		s.limitedAt = append(s.limitedAt, now)
		l = &limitedSource{Limited: Limited{Address: address, User: r.User, Since: now}, saved: now}
		s.limited[key] = l
	}
	l.Last = now
	l.Dropped += r.Dropped
	l.Registered = l.Registered || r.Registered
	total, id := l.Dropped, l.eventID
	save := !fresh && id != 0 && now.Sub(l.saved) >= limitedSave
	if save {
		l.saved = now
	}
	s.mu.Unlock()

	if fresh {
		s.log.Warn("security: more SIP requests than allowed", "address", address, "user", r.User, "limit", r.Limit)
		if s.o.Bus != nil {
			s.o.Bus.Publish(events.Event{Type: EventRequestsLimited, Data: map[string]string{"address": address, "user": r.User}})
		}
		if s.o.DB == nil {
			return
		}
		id, err := s.o.DB.Insert(ctx, `INSERT INTO security_events (at, kind, service, address, username, attempts, detail)
			VALUES (?, ?, 'sip', ?, ?, ?, ?)`, store.TimeValue(now), EventKindLimited, address, cleantext.Cut(r.User, 200), total, r.Limit)
		if err != nil {
			s.log.Warn("security: write an event", "err", err)
			return
		}
		s.mu.Lock()
		l.eventID = id
		s.mu.Unlock()
		return
	}
	if save && s.o.DB != nil {
		if _, err := s.o.DB.Exec(ctx, `UPDATE security_events SET attempts = ? WHERE id = ?`, total, id); err != nil {
			s.log.Warn("security: write an event", "err", err)
		}
	}
}

// LimitedNow lists who has been over a limit of SIP requests for a minute
// and still is, the longest first.
func (s *Service) LimitedNow() []Limited {
	if s == nil {
		return nil
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Limited
	for _, l := range s.limited {
		if l.Last.Sub(l.Since) >= limitedShown && now.Sub(l.Last) <= limitedQuiet {
			out = append(out, l.Limited)
		}
	}
	slices.SortFunc(out, func(a, b Limited) int {
		if c := a.Since.Compare(b.Since); c != 0 {
			return c
		}
		return strings.Compare(a.Address+" "+a.User, b.Address+" "+b.User)
	})
	return out
}
