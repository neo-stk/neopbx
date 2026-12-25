package relay

import (
	"math"
	"net/netip"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/relay/protocol"
)

// Limits sets how many wakes the relay admits. Zero values take the default.
type Limits struct {
	// WakesPerSecond is the whole relay's budget. The burst is two seconds' worth.
	WakesPerSecond float64
	// SourceWakesPerSecond holds for each source address (an IPv4 address or an
	// IPv6 /64), whatever server ids send from it. The burst is four seconds' worth.
	SourceWakesPerSecond float64
	// ServerWakesPerSecond holds for each server id. The burst is four seconds' worth.
	ServerWakesPerSecond float64
	// SourceRegistrationsPerHour holds for each source address, with a burst of five.
	SourceRegistrationsPerHour float64
}

var DefaultLimits = Limits{WakesPerSecond: 300, SourceWakesPerSecond: 60, ServerWakesPerSecond: 30, SourceRegistrationsPerHour: 60}

func (l Limits) withDefaults() Limits {
	if l.WakesPerSecond <= 0 {
		l.WakesPerSecond = DefaultLimits.WakesPerSecond
	}
	if l.SourceWakesPerSecond <= 0 {
		l.SourceWakesPerSecond = DefaultLimits.SourceWakesPerSecond
	}
	if l.ServerWakesPerSecond <= 0 {
		l.ServerWakesPerSecond = DefaultLimits.ServerWakesPerSecond
	}
	if l.SourceRegistrationsPerHour <= 0 {
		l.SourceRegistrationsPerHour = DefaultLimits.SourceRegistrationsPerHour
	}
	return l
}

const (
	// fairWindow is the time constant of a network's recent wakes.
	fairWindow = 5 * time.Second
	// The whole relay's budget for new server ids. A registration costs one
	// HMAC and leaves nothing behind, so it is wide.
	registrationsPerSecond = 20.0
	registrationBurst      = 3600.0
	// registrationWindow is the time constant of a network's recent
	// registrations. A phone system registers once, so it is longer.
	registrationWindow = time.Minute
	// fairPart is the part of the relay's rate that networks share while it is
	// short. The rest refills the budget, so it never stays empty.
	fairPart = 0.5
	// failedWakeCost is what a wake the provider refuses or reports gone costs
	// its source and server on top of the one it already paid.
	failedWakeCost = 4
	mapCapacity    = 16384
	// evictSample is how many entries a full map looks at to pick one to drop.
	// Map iteration starts at a random entry, so this is a random sample.
	evictSample = 32
)

// admission decides on every authenticated wake under one lock, so the source,
// server and global budgets are checked together and charged together.
//
//   - Each source address and each server id has its own bucket. A source
//     cannot multiply its share by registering more ids.
//   - Calls may use a whole bucket. Chat and voicemail wakes leave a quarter of
//     a source's or server's bucket and half of the global one for calls.
//   - While the global bucket is below half, it is short: only calls are
//     admitted, and only from networks (IPv4 /24, IPv6 /48) whose recent use is
//     below an equal share of half the relay's rate.
//   - Maps are bounded. When one is full, the most idle entry of a random
//     sample goes, so a flood of new keys cannot lock out new honest senders.
type admission struct {
	mu        sync.Mutex
	limits    Limits
	global    bucket
	sources   buckets
	servers   buckets
	networks  uses
	swept     time.Time
	globalCap float64
}

// registrations admits new server ids. While the budget is below half, only
// networks below an equal share of half its rate get one, as with wakes. Below
// a quarter the same holds for the IPv6 /32 a network is in: a provider's
// customers share one, so it counts only once the shares by network are not
// enough.
type registrations struct {
	mu       sync.Mutex
	global   bucket
	networks uses
	blocks   uses
	swept    time.Time
}

func newRegistrations() *registrations {
	return &registrations{
		networks: uses{window: registrationWindow, by: make(map[string]use)},
		blocks:   uses{window: registrationWindow, by: make(map[string]use)},
	}
}

func (r *registrations) admit(source string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if now.Sub(r.swept) >= 10*time.Second {
		r.networks.sweep(now)
		r.blocks.sweep(now)
		r.swept = now
	}
	r.global = r.global.refill(now, registrationBurst, registrationsPerSecond)
	net, block := network(source), ipv6Block(source)
	if r.global.tokens < 1 ||
		r.global.tokens < registrationBurst/2 && r.networks.hadShare(net, registrationsPerSecond, now) ||
		r.global.tokens < registrationBurst/4 && block != "" && r.blocks.hadShare(block, registrationsPerSecond, now) {
		return false
	}
	r.global.tokens--
	r.networks.take(net, now)
	if block != "" {
		r.blocks.take(block, now)
	}
	return true
}

type use struct {
	amount float64
	at     time.Time
}

func (u use) value(now time.Time, window time.Duration) float64 {
	if !now.After(u.at) {
		return u.amount
	}
	return u.amount * math.Exp(-now.Sub(u.at).Seconds()/window.Seconds())
}

// uses are the recent uses of one budget by network, with their time constant.
type uses struct {
	window time.Duration
	by     map[string]use
}

// hadShare says whether net's recent use reached an equal share of fairPart
// of the budget's rate.
func (u uses) hadShare(net string, perSecond float64, now time.Time) bool {
	active := len(u.by)
	if _, ok := u.by[net]; !ok {
		active++
	}
	return u.by[net].value(now, u.window) >= fairPart*perSecond*u.window.Seconds()/float64(active)
}

func (u uses) take(net string, now time.Time) {
	used := u.by[net].value(now, u.window)
	if _, ok := u.by[net]; !ok && len(u.by) >= mapCapacity {
		u.evict(now)
	}
	u.by[net] = use{amount: used + 1, at: now}
}

func (u uses) evict(now time.Time) {
	var victim string
	least, seen := math.Inf(1), 0
	for k, e := range u.by {
		if v := e.value(now, u.window); v < least {
			victim, least = k, v
		}
		if seen++; seen == evictSample {
			break
		}
	}
	delete(u.by, victim)
}

func (u uses) sweep(now time.Time) {
	for k, e := range u.by {
		if e.value(now, u.window) < 0.05 {
			delete(u.by, k)
		}
	}
}

type buckets struct {
	entries   map[string]bucket
	burst     float64
	perSecond float64
}

func (b *buckets) get(key string, now time.Time) bucket {
	if b.entries == nil {
		b.entries = make(map[string]bucket)
	}
	e, ok := b.entries[key]
	if !ok {
		if len(b.entries) >= mapCapacity {
			b.evict(now)
		}
		return bucket{tokens: b.burst, at: now}
	}
	return e.refill(now, b.burst, b.perSecond)
}

func (b *buckets) evict(now time.Time) {
	var victim string
	best, seen := math.Inf(-1), 0
	for k, e := range b.entries {
		if t := e.refill(now, b.burst, b.perSecond).tokens; t > best {
			victim, best = k, t
		}
		if seen++; seen == evictSample {
			break
		}
	}
	delete(b.entries, victim)
}

func (b *buckets) sweep(now time.Time) {
	for k, e := range b.entries {
		if e.refill(now, b.burst, b.perSecond).tokens >= b.burst {
			delete(b.entries, k)
		}
	}
}

func (e bucket) refill(now time.Time, burst, perSecond float64) bucket {
	if now.After(e.at) {
		e.tokens = min(burst, e.tokens+now.Sub(e.at).Seconds()*perSecond)
		e.at = now
	}
	return e
}

func newAdmission(l Limits) *admission {
	g := 2 * l.WakesPerSecond
	return &admission{
		limits:    l,
		globalCap: g,
		global:    bucket{tokens: g},
		sources:   buckets{burst: 4 * l.SourceWakesPerSecond, perSecond: l.SourceWakesPerSecond},
		servers:   buckets{burst: 4 * l.ServerWakesPerSecond, perSecond: l.ServerWakesPerSecond},
		networks:  uses{window: fairWindow, by: make(map[string]use)},
	}
}

// network groups a source key into the block one party usually holds.
func network(source string) string {
	if p, err := netip.ParsePrefix(source); err == nil {
		return netip.PrefixFrom(p.Addr(), 48).Masked().String()
	}
	if a, err := netip.ParseAddr(source); err == nil {
		return netip.PrefixFrom(a, 24).Masked().String()
	}
	return source
}

// ipv6Block is the /32 of an IPv6 source, what one provider usually holds;
// "" for IPv4.
func ipv6Block(source string) string {
	if p, err := netip.ParsePrefix(source); err == nil {
		return netip.PrefixFrom(p.Addr(), 32).Masked().String()
	}
	return ""
}

func (a *admission) admit(source, server string, call bool, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if now.Sub(a.swept) >= 10*time.Second {
		a.sweep(now)
	}
	if a.global.at.IsZero() {
		a.global.at = now
	}
	a.global = a.global.refill(now, a.globalCap, a.limits.WakesPerSecond)
	src, srv := a.sources.get(source, now), a.servers.get(server, now)
	needSource, needServer, needGlobal := 1.0, 1.0, 1.0
	if !call {
		needSource += a.sources.burst / 4
		needServer += a.servers.burst / 4
		needGlobal += a.globalCap / 2
	}
	if src.tokens < needSource || srv.tokens < needServer || a.global.tokens < needGlobal {
		a.keep(source, server, src, srv)
		return false
	}
	net := network(source)
	if a.global.tokens < a.globalCap/2 && a.networks.hadShare(net, a.limits.WakesPerSecond, now) {
		a.keep(source, server, src, srv)
		return false
	}
	src.tokens--
	srv.tokens--
	a.global.tokens--
	a.keep(source, server, src, srv)
	a.networks.take(net, now)
	return true
}

func (a *admission) keep(source, server string, src, srv bucket) {
	a.sources.entries[source] = src
	a.servers.entries[server] = srv
}

// charge takes the extra cost of a wake that reached no device.
func (a *admission) charge(source, server string, cost float64, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	src, srv := a.sources.get(source, now), a.servers.get(server, now)
	src.tokens = max(-a.sources.burst, src.tokens-cost)
	srv.tokens = max(-a.servers.burst, srv.tokens-cost)
	a.keep(source, server, src, srv)
}

func (a *admission) sweep(now time.Time) {
	a.sources.sweep(now)
	a.servers.sweep(now)
	a.networks.sweep(now)
	a.swept = now
}

// isCall says whether a wake belongs to a ringing call. Those go first when
// capacity is short.
func isCall(k protocol.Kind) bool {
	return k == protocol.IncomingCall || k == protocol.EndedElsewhere
}
