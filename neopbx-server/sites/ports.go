package sites

import (
	"cmp"
	"context"
	"encoding/json"
	"log"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

// Asterisk calls a phone of a site at the port the relay registered it from,
// and keeps that registration over a restart, of its own as well. So the relay
// keeps the ports too: after a restart, and when a gateway comes back after the
// grace time, each phone gets the port it had, and rings.

// KeyPorts is the server_config row with the ports.
const KeyPorts = "sites.phone_ports"

const (
	// portsSaveAfter collects the phones that register at the same time.
	portsSaveAfter = 2 * time.Second
	// portsSaveAgain is the pause after a write that failed.
	portsSaveAgain = time.Minute
	// portsAhead is how much longer than its registration a port is kept in
	// the row, so that a phone that only registers again writes nothing for
	// that long.
	portsAhead = 2 * time.Hour
	// longestRegistration bounds what is believed of an answer; Asterisk's own
	// limit is 2 hours.
	longestRegistration = 24 * time.Hour
)

// keptPort is a port Asterisk has a phone's registration at.
type keptPort struct {
	Flow  string `json:"flow"`
	User  string `json:"user"`
	Until int64  `json:"until"` // Unix seconds
	saved int64  // Until in the row
	fresh bool   // registered since the start, so Until is what Asterisk said
}

// ports are the kept ports of all sites.
type ports struct {
	write func(ctx context.Context, row string) error // nil keeps them in memory only
	now   func() time.Time

	mu      sync.Mutex
	sites   map[int64]map[uint16]keptPort
	pending *time.Timer

	wmu sync.Mutex // one write at a time
}

func newPorts(row string, write func(context.Context, string) error, now func() time.Time) *ports {
	p := &ports{write: write, now: now, sites: map[int64]map[uint16]keptPort{}}
	if row == "" {
		return p
	}
	if err := json.Unmarshal([]byte(row), &p.sites); err != nil {
		log.Printf("WARN: sites: read the phones' ports: %v; phones of remote sites ring again once they registered", err)
		p.sites = map[int64]map[uint16]keptPort{}
	}
	for _, site := range p.sites {
		for port, k := range site {
			k.saved = k.Until
			site[port] = k
		}
	}
	return p
}

// registered notes that Asterisk took a registration from a flow.
func (p *ports) registered(site int64, port uint16, flow, user string, lasts time.Duration) {
	if port == 0 || lasts <= 0 {
		return
	}
	now := p.now()
	until := now.Add(min(lasts, longestRegistration)).Unix()
	p.mu.Lock()
	defer p.mu.Unlock()
	kept := p.sites[site]
	if kept == nil {
		kept = map[uint16]keptPort{}
		p.sites[site] = kept
	}
	k, had := kept[port]
	if !had {
		makeRoom(kept, user, now.Unix())
		if len(kept) >= maxFlows {
			return
		}
	}
	if k.Flow != flow {
		k = keptPort{Flow: flow}
	}
	// Several devices of one phone share its flow, so the longest counts
	k.User, k.Until, k.fresh = user, max(k.Until, until), true
	kept[port] = k
	if k.Until > k.saved {
		p.saveIn(portsSaveAfter)
	}
}

// makeRoom drops what is over, and the oldest of a user that has its share:
// Asterisk keeps fewer registrations of one device than that.
func makeRoom(kept map[uint16]keptPort, user string, now int64) {
	var own []uint16
	for port, k := range kept {
		if k.Until <= now {
			delete(kept, port)
		} else if k.User == user {
			own = append(own, port)
		}
	}
	if len(own) >= userFlows {
		delete(kept, slices.MinFunc(own, func(a, b uint16) int { return cmp.Compare(kept[a].Until, kept[b].Until) }))
	}
}

// of returns the port of each flow of a site; of several the newest.
func (p *ports) of(site int64) map[string]uint16 {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := map[string]uint16{}
	for port, k := range p.sites[site] {
		if k.Until <= p.now().Unix() {
			continue
		}
		if had, ok := out[k.Flow]; !ok || k.Until > p.sites[site][had].Until {
			out[k.Flow] = port
		}
	}
	return out
}

// holder is the flow a port is kept for, and its user; "" when nobody's.
func (p *ports) holder(site int64, port uint16) (flow, user string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if k, ok := p.sites[site][port]; ok && k.Until > p.now().Unix() {
		return k.Flow, k.User
	}
	return "", ""
}

// held reports whether Asterisk may have a registration at the port that is the
// flow's own.
func (p *ports) held(site int64, port uint16, flow string) bool {
	of, _ := p.holder(site, port)
	return of != "" && of == flow
}

// saveIn has the ports written after a moment; p.mu is held.
func (p *ports) saveIn(d time.Duration) {
	if p.pending != nil || p.write == nil {
		return
	}
	p.pending = time.AfterFunc(d, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		p.save(ctx)
	})
}

// flush writes what is still to be written.
func (p *ports) flush(ctx context.Context) {
	p.mu.Lock()
	due := p.pending != nil
	p.mu.Unlock()
	if due {
		p.save(ctx)
	}
}

func (p *ports) save(ctx context.Context) {
	p.wmu.Lock()
	defer p.wmu.Unlock()
	now := p.now().Unix()
	ahead := int64(portsAhead / time.Second)
	row := map[int64]map[uint16]keptPort{}
	p.mu.Lock()
	if p.pending != nil {
		p.pending.Stop()
		p.pending = nil
	}
	for id, site := range p.sites {
		out := map[uint16]keptPort{}
		for port, k := range site {
			if k.Until <= now {
				delete(site, port)
				continue
			}
			if k.fresh {
				k.Until += ahead
			}
			out[port] = keptPort{Flow: k.Flow, User: k.User, Until: k.Until}
		}
		if len(site) == 0 {
			delete(p.sites, id)
			continue
		}
		row[id] = out
	}
	p.mu.Unlock()
	text, err := json.Marshal(row)
	if err == nil {
		err = p.write(ctx, string(text))
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil {
		log.Printf("WARN: sites: keep the phones' ports: %v", err)
		p.saveIn(portsSaveAgain)
		return
	}
	for id, site := range row {
		for port, k := range site {
			if had, ok := p.sites[id][port]; ok && had.Flow == k.Flow {
				had.saved = k.Until
				p.sites[id][port] = had
			}
		}
	}
}

// registrationLasts reads how long a registration Asterisk took lasts: the
// longest of the ones it lists, 0 when it lists none.
func registrationLasts(msg *sbc.Message) time.Duration {
	longest := 0
	for _, h := range msg.Headers("Contact") {
		for _, part := range strings.FieldsFunc(strings.ToLower(h), func(r rune) bool { return r == ';' || r == ',' }) {
			if v, ok := strings.CutPrefix(strings.ReplaceAll(part, " ", ""), "expires="); ok {
				if n, err := strconv.Atoi(v); err == nil {
					longest = max(longest, n)
				}
			}
		}
	}
	return time.Duration(min(longest, int(longestRegistration/time.Second))) * time.Second
}

// reopen opens the kept ports of a site's phones before anything else can take
// one; sc.mu is held. A port that is taken stays with nobody until the phone
// registers again.
func (sc *siteConn) reopen() {
	taken := 0
	for id, port := range sc.s.ports.of(sc.id) {
		if sc.flows[id] != nil || len(sc.flows) >= maxFlows {
			continue
		}
		conn, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(sc.bind, port)))
		if err != nil {
			taken++
			continue
		}
		_, user := sc.s.ports.holder(sc.id, port)
		sc.newFlow(id, conn).user = user
	}
	if taken > 0 {
		log.Printf("WARN: sites: %d ports of phones at %q are in use by another program; these phones ring once they registered again", taken, sc.name)
	}
}

// listen opens a port for a flow: the one kept for it, otherwise any that is
// kept for nobody.
func (sc *siteConn) listen(id string) (*net.UDPConn, error) {
	open := func(port uint16) (*net.UDPConn, error) {
		return net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(sc.bind, port)))
	}
	if port := sc.s.ports.of(sc.id)[id]; port != 0 {
		if conn, err := open(port); err == nil {
			return conn, nil
		}
	}
	for {
		conn, err := open(0)
		if err != nil {
			return nil, err
		}
		if of, _ := sc.s.ports.holder(sc.id, portOf(conn)); of == "" || of == id {
			return conn, nil
		}
		defer conn.Close() // held until another one is found
	}
}

func portOf(c *net.UDPConn) uint16 { return uint16(c.LocalAddr().(*net.UDPAddr).Port) }
