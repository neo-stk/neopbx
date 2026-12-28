package security

import (
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The addresses the phone system works with. The automatic protection never
// blocks one, whatever fails from there: those of the lines, of phones that
// registered within a day, of the remote sites' gateways and of the server
// itself.

// keyPhones is the server_config row that keeps the phones' addresses over
// a restart: a JSON object with when each was seen last, in Unix seconds.
const keyPhones = "security.phone_addresses"

// savePhonesEvery is how often the row is written while no address is new.
const savePhonesEvery = 10 * time.Minute

// SetGateways names the function that gives the addresses the remote sites'
// gateways connect from.
func (s *Service) SetGateways(f func(context.Context) ([]netip.Addr, error)) { s.gateways.Store(&f) }

// inUse reports whether a network holds an address the phone system works
// with. A phone's keeps failed sign-ins from blocking it only while
// Settings.TrustKnownAddresses is on.
func (s *Service) inUse(ctx context.Context, kind string, key netip.Prefix) (bool, error) {
	var nets []netip.Prefix
	if m := lastSIP.Load(); m != nil {
		nets = append(nets, m.trunkNetworks...)
		for _, a := range m.own {
			if a = a.Unmap().WithZone(""); a.IsValid() {
				nets = append(nets, netip.PrefixFrom(a, a.BitLen()))
			}
		}
	}
	nets = append(nets, s.sipBlocker.Load().TrunkAddresses()...)
	if kind != SourceWebSignIn || s.Settings().TrustKnownAddresses {
		nets = append(nets, s.phonePrefixes(s.now())...)
	}
	if slices.ContainsFunc(nets, key.Overlaps) {
		return true, nil
	}
	f := s.gateways.Load()
	if f == nil {
		return false, nil
	}
	addrs, err := (*f)(ctx)
	return slices.ContainsFunc(addrs, func(a netip.Addr) bool { return key.Contains(a.Unmap().WithZone("")) }), err
}

// sawPhones notes the addresses phones are registered from now, as Asterisk
// took them from the connection.
func (s *Service) sawPhones(addrs []netip.Addr, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range addrs {
		if a = a.Unmap().WithZone(""); a.IsValid() {
			if _, had := s.phones[a]; !had {
				s.phonesSaved = time.Time{}
			}
			s.phones[a] = now
		}
	}
	for a, at := range s.phones {
		if now.Sub(at) > seenFor {
			delete(s.phones, a)
		}
	}
}

// savePhones keeps the phones' addresses in the store.
func (s *Service) savePhones(ctx context.Context) {
	now := s.now()
	s.mu.Lock()
	if s.o.DB == nil || len(s.phones) == 0 || now.Sub(s.phonesSaved) < savePhonesEvery {
		s.mu.Unlock()
		return
	}
	s.phonesSaved = now
	row := make(map[netip.Addr]int64, len(s.phones))
	for a, at := range s.phones {
		row[a] = at.Unix()
	}
	s.mu.Unlock()
	text, err := json.Marshal(row)
	if err == nil {
		err = s.o.DB.SetConfig(ctx, keyPhones, string(text))
	}
	if err != nil && ctx.Err() == nil {
		s.log.Warn("security: keep the phones' addresses", "err", err)
	}
}

// phonePrefixes are the addresses a phone was registered from within
// seenFor, sorted.
func (s *Service) phonePrefixes(now time.Time) []netip.Prefix {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []netip.Prefix
	for a, at := range s.phones {
		if now.Sub(at) <= seenFor {
			out = append(out, netip.PrefixFrom(a, a.BitLen()))
		}
	}
	slices.SortFunc(out, func(x, y netip.Prefix) int { return x.Addr().Compare(y.Addr()) })
	return out
}

// remember takes the phones' addresses and the known ones of the last day
// from the store, once after a start. After an error it does so again.
func (s *Service) remember(ctx context.Context, saved map[string]string) error {
	s.mu.Lock()
	done := s.remembered
	s.mu.Unlock()
	if done {
		return nil
	}
	now := s.now()
	row := map[netip.Addr]int64{}
	if text := saved[keyPhones]; text != "" {
		if err := json.Unmarshal([]byte(text), &row); err != nil {
			s.log.Warn("security: read the phones' addresses", "err", err)
		}
	}
	signIns := map[netip.Prefix]time.Time{}
	rows, err := s.o.DB.Query(ctx, `SELECT ip, MAX(at) FROM sign_in_attempts WHERE success = 1 AND at > ? GROUP BY ip`,
		store.TimeValue(now.Add(-KnownAddressHours*time.Hour)))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var ip string
		var at httpx.Time
		if err := rows.Scan(&ip, &at); err != nil {
			return err
		}
		if a, ok := signInAddress(ip); ok {
			signIns[HostKey(a)] = at.Time
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for a, sec := range row {
		if at := time.Unix(sec, 0); now.Sub(at) <= seenFor {
			signIns[HostKey(a)] = laterOf(signIns[HostKey(a)], at)
			s.phones[a] = laterOf(s.phones[a], at)
		}
	}
	s.rememberDevices(saved[keyDevices], now)
	for key, at := range signIns {
		s.known[key] = laterOf(s.known[key], at)
	}
	s.remembered = true
	return nil
}

func laterOf(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
