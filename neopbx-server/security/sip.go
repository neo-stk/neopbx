package security

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// SecurityEvent is one of Asterisk's security events as the manager
// interface reports it (class "security"): its name, the service that
// raised it, the account the request named and the address it came from
// ("IPV4/UDP/203.0.113.7/5060", "IPV6/TCP/2001:db8::7/5060").
type SecurityEvent struct {
	Name          string
	Service       string
	AccountID     string
	RemoteAddress string
}

// eventFields are the fields Asterisk writes into each of its security
// events.
var eventFields = []string{"EventTV", "Severity", "Service", "EventVersion", "AccountID", "SessionID", "LocalAddress", "RemoteAddress"}

// EventOf is the security event in the fields of a manager event. ok is
// false when a field every security event has is missing.
func EventOf(fields map[string]string) (ev SecurityEvent, ok bool) {
	for _, name := range eventFields {
		if _, ok := fields[name]; !ok {
			return SecurityEvent{}, false
		}
	}
	return SecurityEvent{Name: fields["Event"], Service: fields["Service"], AccountID: fields["AccountID"],
		RemoteAddress: fields["RemoteAddress"]}, true
}

// HandleManagerEvent counts the security event in the fields of a manager
// event (HandleSecurityEvent). One of a kind that counts is left out when it
// is incomplete, and the log says so at most once a minute: an Asterisk that
// writes other fields must not turn the automatic blocks off unnoticed.
func (s *Service) HandleManagerEvent(ctx context.Context, fields map[string]string) bool {
	if ev, ok := EventOf(fields); ok {
		return s.HandleSecurityEvent(ctx, ev)
	}
	name, service := fields["Event"], fields["Service"]
	if _, counts := sipKinds[name]; !counts && name != "SuccessfulAuth" || service != "" && !strings.EqualFold(service, "PJSIP") {
		return false
	}
	now := s.now()
	s.mu.Lock()
	s.incomplete++
	n, told := s.incomplete, now.Sub(s.incompleteTold) < incompleteLogEvery
	if !told {
		s.incomplete, s.incompleteTold = 0, now
	}
	s.mu.Unlock()
	if !told {
		missing := slices.DeleteFunc(slices.Clone(eventFields), func(f string) bool { _, ok := fields[f]; return ok })
		s.log.Warn("security: Asterisk's security events lack fields and do not count for the automatic blocks", "event", name, "missing", strings.Join(missing, ", "), "events", n)
	}
	return false
}

// incompleteLogEvery is how often the log says that events are incomplete.
const incompleteLogEvery = time.Minute

// sipKinds maps the events of PJSIP to what they count as. FailedACL is a
// request the ACL refused already; ChallengeSent is the first answer to
// every request that needs a password; neither counts.
var sipKinds = map[string]string{
	"InvalidAccountID":        SourceSIPUnknownUser,
	"ChallengeResponseFailed": SourceSIPPassword,
	"InvalidPassword":         SourceSIPPassword,
	"RequestBadFormat":        SourceSIPBadRequest,
	"RequestNotAllowed":       SourceSIPBadRequest,
	"AuthMethodNotAllowed":    SourceSIPBadRequest,
	"UnexpectedAddress":       SourceSIPBadRequest,
	"InvalidTransport":        SourceSIPBadRequest,
}

// RemoteIP is the address of a security event's RemoteAddress, "" when
// it does not read.
func RemoteIP(remote string) string {
	parts := strings.Split(remote, "/")
	if len(parts) < 3 {
		return ""
	}
	if a, ok := ParseIP(parts[2]); ok {
		return a.String()
	}
	return ""
}

// proven reports whether a security event's RemoteAddress is proven: the
// request came over a connection (TCP, TLS or WebSocket), whose handshake
// the address answered. A failed request over UDP proves nothing about it.
func proven(remote string) bool {
	parts := strings.Split(remote, "/")
	return len(parts) == 4 && slices.Contains([]string{"TCP", "TLS", "WS", "WSS"}, parts[1])
}

// HandleSecurityEvent counts one of Asterisk's security events: a failed
// SIP request counts against its address, a successful authentication
// makes the address known, over UDP too, since it takes an answer to a
// challenge Asterisk made for that address. Events of other services than
// PJSIP are left alone. It reports whether the address was blocked.
func (s *Service) HandleSecurityEvent(ctx context.Context, ev SecurityEvent) bool {
	if !strings.EqualFold(ev.Service, "PJSIP") {
		return false
	}
	ip := RemoteIP(ev.RemoteAddress)
	if ip == "" {
		return false
	}
	if ev.Name == "SuccessfulAuth" {
		s.Succeeded(ip)
		return false
	}
	kind, ok := sipKinds[ev.Name]
	if !ok {
		return false
	}
	return s.Failed(ctx, Attempt{Kind: kind, Address: ip, Username: strings.Trim(ev.AccountID, `"`), Unproven: !proven(ev.RemoteAddress)})
}

// HandleSignIn counts a sign-in attempt of the console: the address of a
// failed one counts towards a web block, a successful one makes it known.
// address is the address authn counts under, an IPv6 address as its /64.
func (s *Service) HandleSignIn(ctx context.Context, username, address string, ok bool) {
	a, valid := signInAddress(address)
	if !valid {
		return
	}
	if ok {
		s.Succeeded(a.String())
		return
	}
	s.Failed(ctx, Attempt{Kind: SourceWebSignIn, Address: a.String(), Username: username})
}

// signInAddress is an address as authn counts sign-ins under it, an IPv6
// address as its /64.
func signInAddress(address string) (netip.Addr, bool) {
	ip, _, _ := strings.Cut(address, "/")
	return ParseIP(ip)
}
