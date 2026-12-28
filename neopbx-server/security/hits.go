package security

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
)

// Whom a block keeps out (Admin Home). The list also holds many thousand
// addresses of scanners and feeds nobody misses: a block counts only when a
// phone was registered from its address last, or somebody signed in tried from
// there. A phone's own tries can't be told apart, since Asterisk refuses them
// before it reads who calls.

// keyDevices is the server_config row with the address each phone registered
// from last: a JSON object of device ids with the address and when, in Unix
// seconds.
const keyDevices = "security.device_addresses"

const (
	// deviceFor is how long a phone that is away counts as one that may come
	// back. A removed one goes at once (forgetDevices).
	deviceFor = 90 * 24 * time.Hour
	// triedFor is how long a try of somebody signed in counts, and maxTried how
	// many people are kept.
	triedFor = 7 * 24 * time.Hour
	maxTried = 1000
)

type lastSeen struct {
	Address netip.Addr
	At      time.Time
}

type lastSeenRow struct {
	Address string `json:"a"`
	At      int64  `json:"t"`
}

// Hit is a blocked address that keeps somebody out.
type Hit struct {
	// Address is the one they come from. EntryID is the entry that blocks it,
	// or FeedID the feed.
	Address         string
	EntryID, FeedID string
	// Devices and Accounts are the ids of the phones and of the people.
	Devices, Accounts []string
}

// sawDevices notes where phones are registered from now: contacts are
// Asterisk's by endpoint, those whose address comes from the connection.
func (s *Service) sawDevices(contacts map[string][]netip.Addr, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for endpoint, addrs := range contacts {
		id, ok := strings.CutPrefix(endpoint, astconf.DeviceEndpoint(""))
		if !ok || len(addrs) == 0 {
			continue
		}
		a := addrs[len(addrs)-1].Unmap().WithZone("")
		if !a.IsValid() || a.IsLoopback() {
			continue
		}
		if s.deviceAt[id].Address != a {
			s.devicesSaved = time.Time{}
		}
		s.deviceAt[id] = lastSeen{a, now}
	}
	for id, l := range s.deviceAt {
		if now.Sub(l.At) > deviceFor {
			delete(s.deviceAt, id)
		}
	}
}

// saveDevices keeps where the phones registered from in the store.
func (s *Service) saveDevices(ctx context.Context) {
	if s.o.DB == nil {
		return
	}
	gone := s.devicesChanged.Swap(false) && s.forgetDevices(ctx)
	now := s.now()
	s.mu.Lock()
	if !gone && (len(s.deviceAt) == 0 || now.Sub(s.devicesSaved) < savePhonesEvery) {
		s.mu.Unlock()
		return
	}
	s.devicesSaved = now
	row := make(map[string]lastSeenRow, len(s.deviceAt))
	for id, l := range s.deviceAt {
		row[id] = lastSeenRow{l.Address.String(), l.At.Unix()}
	}
	s.mu.Unlock()
	text, err := json.Marshal(row)
	if err == nil {
		err = s.o.DB.SetConfig(ctx, keyDevices, string(text))
	}
	if err != nil && ctx.Err() == nil {
		s.log.Warn("security: keep where the phones registered from", "err", err)
	}
}

// forgetDevices drops the phones that were removed, and reports whether there
// were any.
func (s *Service) forgetDevices(ctx context.Context) (gone bool) {
	there := map[string]bool{}
	rows, err := s.o.DB.Query(ctx, `SELECT id FROM devices`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id int64
			if err = rows.Scan(&id); err != nil {
				break
			}
			there[strconv.FormatInt(id, 10)] = true
		}
		err = errors.Join(err, rows.Err())
	}
	if err != nil {
		s.devicesChanged.Store(true)
		if ctx.Err() == nil {
			s.log.Warn("security: look for removed phones", "err", err)
		}
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.deviceAt {
		if !there[id] {
			delete(s.deviceAt, id)
			gone = true
		}
	}
	return gone
}

// rememberDevices takes that from the store; s.mu is held.
func (s *Service) rememberDevices(text string, now time.Time) {
	if text == "" {
		return
	}
	row := map[string]lastSeenRow{}
	if err := json.Unmarshal([]byte(text), &row); err != nil {
		s.log.Warn("security: read where the phones registered from", "err", err)
	}
	for id, r := range row {
		a, err := netip.ParseAddr(r.Address)
		if at := time.Unix(r.At, 0); err == nil && now.Sub(at) <= deviceFor && s.deviceAt[id].At.Before(at) {
			s.deviceAt[id] = lastSeen{a, at}
		}
	}
}

// Tried notes that somebody signed in sent a request from a blocked address.
func (s *Service) Tried(accountID, address string) {
	a, ok := ParseIP(address)
	if !ok || accountID == "" {
		return
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, had := s.tried[accountID]; had || len(s.tried) < maxTried {
		s.tried[accountID] = lastSeen{a.Unmap().WithZone(""), now}
	}
}

// Hits are the blocks that keep somebody out now, those with the most first.
func (s *Service) Hits() []Hit {
	if s == nil {
		return nil
	}
	now := s.now()
	hits := map[string]*Hit{}
	hit := func(a netip.Addr, v Verdict) *Hit {
		// An entry may hold a whole network; an address of a feed is let through alone
		key := "entry " + v.EntryID
		if v.EntryID == "" {
			key = a.String()
		}
		if hits[key] == nil {
			hits[key] = &Hit{Address: a.String(), EntryID: v.EntryID, FeedID: v.FeedID}
		}
		return hits[key]
	}
	all, asterisk := s.Matcher(), s.moduleList.Load()
	s.mu.Lock()
	for id, l := range s.deviceAt {
		// Asterisk spares a phone's address for a day after it was there last
		if v := all.Check(l.Address); v.Blocked() && asterisk != nil && asterisk.matcher.Check(l.Address).Blocked() {
			h := hit(l.Address, v)
			h.Devices = append(h.Devices, id)
		}
	}
	for id, l := range s.tried {
		if now.Sub(l.At) > triedFor {
			delete(s.tried, id)
		} else if v := all.CheckConsole(l.Address); v.Blocked() && v.Reach == ReachAll {
			h := hit(l.Address, v)
			h.Accounts = append(h.Accounts, id)
		}
	}
	s.mu.Unlock()
	out := make([]Hit, 0, len(hits))
	for _, h := range hits {
		slices.Sort(h.Devices)
		slices.Sort(h.Accounts)
		out = append(out, *h)
	}
	slices.SortFunc(out, func(a, b Hit) int {
		return cmp.Or(len(b.Devices)+len(b.Accounts)-len(a.Devices)-len(a.Accounts), strings.Compare(a.Address, b.Address))
	})
	return out
}
