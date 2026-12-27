package security

import (
	"net/netip"
	"slices"
	"sort"
)

// The two actions of an entry.
const (
	ActionAllow = "allow"
	ActionBlock = "block"
)

// Reach is what a block shuts off.
type Reach int

const (
	// ReachAll: SIP and the console, for everybody (an admin's entry or a
	// feed's).
	ReachAll Reach = iota
	// ReachSignIn: the same, but whoever is signed in already goes on in
	// the console, the web caller and the apps (after failed sign-ins).
	ReachSignIn
	// ReachSIP: SIP alone (after failed SIP requests).
	ReachSIP
	reaches
)

// reachOf is what a block of a source shuts off.
func reachOf(source string) Reach {
	switch source {
	case SourceSIPPassword, SourceSIPUnknownUser, SourceSIPBadRequest:
		return ReachSIP
	case SourceWebSignIn:
		return ReachSignIn
	}
	return ReachAll
}

// Rule is one network of the list with what it does and where it came
// from.
type Rule struct {
	Action string
	Prefix netip.Prefix
	// Reach is what a block shuts off.
	Reach Reach
	// EntryID is the entry's id; FeedID the feed's for an address of a
	// feed (then EntryID is empty).
	EntryID string
	FeedID  string
}

// Verdict is what the list says about an address.
type Verdict struct {
	// Action is ActionAllow, ActionBlock or "" when no entry holds the
	// address.
	Action  string
	EntryID string
	FeedID  string
	// Reach is what the block shuts off.
	Reach Reach
}

// Blocked reports whether the address is blocked.
func (v Verdict) Blocked() bool { return v.Action == ActionBlock }

// table holds networks by their prefix and knows the prefix lengths it
// holds per address family, so a lookup costs one map read per length (at
// most 33 for IPv4, 129 for IPv6) however many networks a feed brings
// (#462). The longest prefix that holds an address wins.
type table struct {
	nets map[netip.Prefix]Rule
	// lens are the prefix lengths present, longest first: [0] IPv4, [1]
	// IPv6.
	lens [2][]int
}

func newTable() *table { return &table{nets: map[netip.Prefix]Rule{}} }

func family(a netip.Addr) int {
	if a.Is4() {
		return 0
	}
	return 1
}

// add puts a rule in. For a network held twice the first rule stays,
// except that an entry takes the place of a feed's address, so the
// verdict names the entry.
func (t *table) add(r Rule) {
	if have, ok := t.nets[r.Prefix]; ok {
		if have.EntryID == "" && r.EntryID != "" {
			t.nets[r.Prefix] = r
		}
		return
	}
	t.nets[r.Prefix] = r
	f := family(r.Prefix.Addr())
	bits := r.Prefix.Bits()
	i, found := slices.BinarySearchFunc(t.lens[f], bits, func(have, want int) int { return want - have })
	if !found {
		t.lens[f] = slices.Insert(t.lens[f], i, bits)
	}
}

// find returns the rule of the longest prefix that holds a.
func (t *table) find(a netip.Addr) (Rule, bool) {
	if t == nil {
		return Rule{}, false
	}
	for _, bits := range t.lens[family(a)] {
		p, err := a.Prefix(bits)
		if err != nil {
			continue
		}
		if r, ok := t.nets[p]; ok {
			return r, true
		}
	}
	return Rule{}, false
}

// covers reports whether a network of the table holds all of p.
func (t *table) covers(p netip.Prefix) bool {
	if t == nil {
		return false
	}
	for _, bits := range t.lens[family(p.Addr())] {
		if bits > p.Bits() {
			continue
		}
		q, err := p.Addr().Prefix(bits)
		if err != nil {
			continue
		}
		if _, ok := t.nets[q]; ok {
			return true
		}
	}
	return false
}

// clone copies the table.
func (t *table) clone() *table {
	c := &table{nets: make(map[netip.Prefix]Rule, len(t.nets)+1)}
	for p, r := range t.nets {
		c.nets[p] = r
	}
	c.lens[0], c.lens[1] = slices.Clone(t.lens[0]), slices.Clone(t.lens[1])
	return c
}

// Matcher answers for an address from a set of rules. An allow entry wins
// over every block entry. It is read-only after NewMatcher and safe for
// any number of readers; With makes a new one with a block more.
type Matcher struct {
	allow *table
	// block holds the blocks by their reach
	block [reaches]*table
	// added holds the blocks With added since NewMatcher, small tables
	// next to the large ones, so an automatic block during an attack does
	// not copy or read the whole list again (#462).
	added [reaches]*table
	// rules are every rule, masked, in the order given; extra those of
	// With.
	rules []Rule
	extra []Rule
}

// NewMatcher builds a matcher.
func NewMatcher(rules []Rule) *Matcher {
	m := &Matcher{allow: newTable()}
	for i := range m.block {
		m.block[i] = newTable()
	}
	for _, r := range rules {
		r.Prefix = r.Prefix.Masked()
		m.rules = append(m.rules, r)
		if r.Action == ActionAllow {
			m.allow.add(r)
		} else {
			m.block[r.Reach].add(r)
		}
	}
	return m
}

// With returns a matcher that also blocks r's network. The large tables
// are shared, only the blocks added since NewMatcher are copied.
func (m *Matcher) With(r Rule) *Matcher {
	if m == nil {
		m = NewMatcher(nil)
	}
	r.Action, r.Prefix = ActionBlock, r.Prefix.Masked()
	n := *m
	if m.added[r.Reach] == nil {
		n.added[r.Reach] = newTable()
	} else {
		n.added[r.Reach] = m.added[r.Reach].clone()
	}
	n.added[r.Reach].add(r)
	n.extra = append(slices.Clip(m.extra), r)
	return &n
}

// all is every rule, those of With last.
func (m *Matcher) all() []Rule {
	if len(m.extra) == 0 {
		return m.rules
	}
	return append(slices.Clip(m.rules), m.extra...)
}

// Check says what the list does with an address on SIP, which every block
// shuts off.
func (m *Matcher) Check(a netip.Addr) Verdict {
	return m.check(a, ReachAll, ReachSignIn, ReachSIP)
}

// CheckConsole says what the list does with an address in the console, the
// API, the web caller and the apps. A verdict of ReachSignIn lets whoever
// is signed in already go on.
func (m *Matcher) CheckConsole(a netip.Addr) Verdict {
	if v := m.check(a, ReachAll); v.Action != "" {
		return v
	}
	return m.check(a, ReachSignIn)
}

// check asks the allow entries and the blocks of the given reaches.
func (m *Matcher) check(a netip.Addr, of ...Reach) Verdict {
	if m == nil || !a.IsValid() {
		return Verdict{}
	}
	a = a.Unmap().WithZone("")
	if r, ok := m.allow.find(a); ok {
		return Verdict{Action: ActionAllow, EntryID: r.EntryID, FeedID: r.FeedID}
	}
	var r Rule
	ok := false
	for _, reach := range of {
		for _, t := range []*table{m.block[reach], m.added[reach]} {
			if x, found := t.find(a); found && (!ok || x.Prefix.Bits() > r.Prefix.Bits()) {
				r, ok = x, true
			}
		}
	}
	if ok {
		return Verdict{Action: ActionBlock, EntryID: r.EntryID, FeedID: r.FeedID, Reach: r.Reach}
	}
	return Verdict{}
}

// AllowsAll reports whether an allow entry holds the whole network p, so a
// block of p would change nothing.
func (m *Matcher) AllowsAll(p netip.Prefix) bool {
	if m == nil {
		return false
	}
	return m.allow.covers(p.Masked())
}

// Lists returns the blocked and the allowed networks, each sorted and
// without duplicates, for Asterisk's ACL.
func (m *Matcher) Lists() (blocked, allowed []netip.Prefix) {
	if m == nil {
		return nil, nil
	}
	collect := func(tables ...*table) []netip.Prefix {
		seen := map[netip.Prefix]bool{}
		var out []netip.Prefix
		for _, t := range tables {
			if t == nil {
				continue
			}
			for p := range t.nets {
				if !seen[p] {
					seen[p] = true
					out = append(out, p)
				}
			}
		}
		sort.Slice(out, func(i, j int) bool {
			if c := out[i].Addr().Compare(out[j].Addr()); c != 0 {
				return c < 0
			}
			return out[i].Bits() < out[j].Bits()
		})
		return out
	}
	return collect(append(m.block[:], m.added[:]...)...), collect(m.allow)
}

// Size is the number of networks in the matcher.
func (m *Matcher) Size() int {
	if m == nil {
		return 0
	}
	n := len(m.allow.nets)
	for _, t := range append(m.block[:], m.added[:]...) {
		if t != nil {
			n += len(t.nets)
		}
	}
	return n
}
