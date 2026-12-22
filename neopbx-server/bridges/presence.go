package bridges

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
)

// Presence shares whether extensions are free, ringing or busy across the
// bridges (#445, docs/bridges.md). The sharing server sends the states of
// the extensions the bridge reaches as SIP MESSAGEs over the bridge's own
// connection; the other server cannot ask for anything, so nothing it
// sends makes this one work. The receiving server sets a device state per
// number, which the hints of its phones' keys follow
// (astconf.BridgeHint).
//
// Every text proves that it comes from the other server: it carries that
// server's id, the time and an HMAC made with the bridge's password
// (sign), whatever the bridge's mode and transport, because in two of the
// three modes Asterisk knows the other side by its address only (#2716).
type Presence struct {
	source PresenceSource
	port   func() asterisk.Port
	memory PresenceMemory // nil forgets with the process
	now    func() time.Time

	kick  chan struct{}
	inbox chan told

	mu      sync.Mutex
	entries []presence.Entry
	known   bool
	bridges map[string]Bridge // by trunk id
	sharing Sharing
	// heard are the times in the last texts of each bridge: a copy of one
	// does not count (fresh).
	heard map[string]*stamps
	// warned is when the log last said why a bridge's texts do not count.
	warned map[string]time.Time
	reload bool
	resync bool
	// reading is set while the bridges are read; held are the texts that
	// came meanwhile or before the first reading. The other server thinks
	// they arrived and says the same only a minute later.
	reading bool
	held    []asterisk.TextMessage
	// back is set when a bridge's line came or went: everything goes out
	// again, but not more often than presencePause.
	back bool
	// down are the bridges whose line went since the last round.
	down    map[string]bool
	budgets map[string]*budget

	// Only the loop uses these.
	sent map[string]map[string]string
	got  map[string]map[string]heard
	full time.Time
	// saved is what memory holds; nil until it was read.
	saved map[string]int64
	// stamp is the time in the last text sent, in milliseconds.
	stamp int64
}

type heard struct {
	state string
	at    time.Time
	// stamp is the time in the text that said so, in milliseconds.
	stamp int64
}

// stamps are the times in the texts of a bridge, in milliseconds.
type stamps struct {
	newest int64
	seen   map[int64]bool
	// before is the newest time a former run of the server took.
	before int64
}

// fresh reports whether a text with this time is no copy, and keeps the
// time. The network may bring a text again or after a later one, which is
// why one a little older than the newest still counts once.
func (s *stamps) fresh(stamp int64) bool {
	if turnedBack(max(s.newest, s.before), stamp) {
		*s = stamps{seen: map[int64]bool{}}
	}
	oldest := max(s.newest, stamp) - presenceLate.Milliseconds()
	if stamp <= oldest || stamp <= s.before || s.seen[stamp] {
		return false
	}
	s.newest = max(s.newest, stamp)
	s.seen[stamp] = true
	maps.DeleteFunc(s.seen, func(old int64, _ bool) bool { return old <= oldest })
	return true
}

// turnedBack reports whether the clocks of both servers were set back since
// the text with the time newest: it is further ahead of stamp than two texts
// that counted can be. Without this no text would count until the clocks are
// there again.
func turnedBack(newest, stamp int64) bool { return newest-stamp > 2*presenceSkew.Milliseconds() }

// told is a text the other server of a bridge made: its lines, and the time
// in it.
type told struct {
	endpoint string
	lines    string
	stamp    int64
}

// The limits of a bridge.
const (
	// MaxSharedNumbers is how many extensions a bridge shares and takes.
	MaxSharedNumbers = 500
	// presenceBurst and presenceRate are how many states a bridge may send
	// at once and per second; more is dropped unread.
	presenceBurst = 3 * MaxSharedNumbers
	presenceRate  = 50
	// presenceEvery is how often every state is sent again, and
	// presenceExpiry how long one holds without.
	presenceEvery  = time.Minute
	presencePause  = 10 * time.Second
	presenceExpiry = 3 * presenceEvery
	// maxPresenceBody is the longest text sent; Asterisk takes 1024 bytes.
	maxPresenceBody = 900
	presenceHeader  = "neopbx-presence 2 "
	// maxPresenceHead is the longest first line of a text.
	maxPresenceHead = 110
	// maxHeld is how many texts of one bridge wait for the bridges to be
	// read, about 64 KB: a full round of the other server is a dozen.
	maxHeld = 64
	// presenceSkew is how far the clocks of two servers may differ.
	presenceSkew = 5 * time.Minute
	// presenceLate is how much older than the newest a text may be: longer
	// than SIP takes to send one again over a line that loses some.
	presenceLate = 10 * time.Second
)

// The states as they go across. gone takes a number back.
const (
	stateFree    = "free"
	stateRinging = "ringing"
	stateBusy    = "busy"
	stateGone    = "-"
)

var deviceStates = map[string]asterisk.DeviceState{
	stateFree: asterisk.DeviceNotInUse, stateRinging: asterisk.DeviceRinging, stateBusy: asterisk.DeviceInUse,
}

// budget is a token bucket of states a bridge may send.
type budget struct {
	left float64
	at   time.Time
	told time.Time
}

// Sharing is what Presence works with.
type Sharing struct {
	Bridges []Bridge
	// Passwords are the bridges' passwords by trunk id. One without shares
	// and takes nothing.
	Passwords map[string]string
	// ServerID is this server's id.
	ServerID     string
	MultiCompany bool
}

// PresenceMemory keeps the time in the newest text taken over each bridge,
// by trunk id in milliseconds, so a copy of one does not count after a
// restart of the server either (#2726).
type PresenceMemory interface {
	Load(ctx context.Context) (map[string]int64, error)
	Save(ctx context.Context, newest map[string]int64) error
}

// keyPresenceHeard is the server_config key of PresenceMemory's times, a
// JSON object.
const keyPresenceHeard = "bridges.presence_heard"

type storeMemory struct{ db *store.DB }

// MemoryInStore keeps them in the store.
func MemoryInStore(db *store.DB) PresenceMemory { return storeMemory{db} }

func (m storeMemory) Load(ctx context.Context) (map[string]int64, error) {
	out := map[string]int64{}
	v, ok, err := m.db.GetConfig(ctx, keyPresenceHeard)
	if err != nil || !ok {
		return out, err
	}
	if err := json.Unmarshal([]byte(v), &out); err != nil {
		logging.Logf("bridges", "WARN: the setting %s does not read and starts again: %v", keyPresenceHeard, err)
		return map[string]int64{}, nil
	}
	return out, nil
}

func (m storeMemory) Save(ctx context.Context, newest map[string]int64) error {
	v, err := json.Marshal(newest)
	if err != nil {
		return err
	}
	return m.db.SetConfig(ctx, keyPresenceHeard, string(v))
}

// PresenceSource reads the bridges.
type PresenceSource func(ctx context.Context) (Sharing, error)

// PresenceFromStore reads them from the store.
func PresenceFromStore(db *store.DB, s Sealer) PresenceSource {
	return func(ctx context.Context) (out Sharing, err error) {
		if out.Bridges, _, err = List(ctx, db, 1000000, 0); err != nil {
			return out, err
		}
		if out.ServerID, err = ServerID(ctx, db); err != nil {
			return out, err
		}
		out.Passwords = map[string]string{}
		for _, b := range out.Bridges {
			// One that does not open is left out of Asterisk too (Part)
			if password, err := Password(s, b); err == nil && password != "" {
				out.Passwords[b.TrunkID()] = password
			}
		}
		out.MultiCompany, err = access.MultiCompany(ctx, db)
		return out, err
	}
}

// sign is the text that carries lines: the header with the sender's id, the
// time in milliseconds and the proof, then the lines.
func sign(password, serverID string, stamp int64, lines string) string {
	head := presenceHeader + serverID + " " + strconv.FormatInt(stamp, 10)
	mac := hmac.New(sha256.New, []byte(password))
	mac.Write([]byte(head + "\n" + lines))
	return head + " " + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)) + "\n" + lines
}

// proven answers the lines of a text the other server of the bridge made and
// the time in it, and why it does not count otherwise. p.mu is held.
func (p *Presence) proven(b Bridge, body string) (lines string, stamp int64, why string) {
	head, lines, _ := strings.Cut(body, "\n")
	parts := strings.Split(strings.TrimPrefix(head, presenceHeader), " ")
	id := b.TrunkID()
	password := p.sharing.Passwords[id]
	if password == "" {
		return "", 0, "it was made before its pairing code carried a password; pair the two servers again"
	}
	if len(parts) != 3 {
		return "", 0, "they are not in the known form"
	}
	stamp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || !hmac.Equal([]byte(sign(password, parts[0], stamp, lines)), []byte(body)) {
		return "", 0, "they are not made with the password of this bridge; pair the two servers again"
	}
	// This server's own text, sent back, and one of a third server
	if parts[0] == p.sharing.ServerID || b.PeerServerID != "" && parts[0] != b.PeerServerID {
		return "", 0, "they are not from the server this bridge was paired with"
	}
	if d := p.now().Sub(time.UnixMilli(stamp)); d > presenceSkew || d < -presenceSkew {
		return "", 0, "the clocks of the two servers differ by more than five minutes"
	}
	if p.heard[id] == nil {
		p.heard[id] = &stamps{seen: map[int64]bool{}}
	}
	if !p.heard[id].fresh(stamp) {
		return "", 0, "they came before, or are older than ones that did"
	}
	return lines, stamp, ""
}

// NewPresence returns the service; port answers nil while Asterisk is not
// connected.
func NewPresence(source PresenceSource, port func() asterisk.Port, memory PresenceMemory) *Presence {
	return &Presence{source: source, port: port, memory: memory, now: time.Now, kick: make(chan struct{}, 1), inbox: make(chan told, 64),
		reload: true, resync: true, heard: map[string]*stamps{}, warned: map[string]time.Time{}, down: map[string]bool{}, budgets: map[string]*budget{}, sent: map[string]map[string]string{}, got: map[string]map[string]heard{}}
}

func (p *Presence) poke() {
	select {
	case p.kick <- struct{}{}:
	default:
	}
}

// Reload reads the bridges again; the server calls it after every change.
func (p *Presence) Reload() {
	p.mu.Lock()
	p.reload = true
	p.mu.Unlock()
	p.poke()
}

// SetEntries takes the presence of every extension (presence.Service).
func (p *Presence) SetEntries(entries []presence.Entry) {
	p.mu.Lock()
	p.entries, p.known = entries, true
	p.mu.Unlock()
	p.poke()
}

// Observe takes the events of Asterisk. It never blocks: a text over a
// bridge's budget is dropped before anyone reads it.
func (p *Presence) Observe(ev asterisk.Event) {
	switch ev := ev.(type) {
	case asterisk.ConnectionRestored:
		p.mu.Lock()
		p.resync = true
		p.mu.Unlock()
		p.poke()
	case asterisk.EndpointStateChange:
		// The other side is back: it gets every state soon. When it went,
		// its lamps here go too
		if strings.HasPrefix(ev.Endpoint.Resource, astconf.TrunkEndpoint("b")) {
			p.mu.Lock()
			p.back = true
			if ev.Endpoint.State == asterisk.EndpointOffline {
				p.down[trunkOf(ev.Endpoint.Resource)] = true
			}
			p.mu.Unlock()
			p.poke()
		}
	case asterisk.TextMessage:
		text, ok := p.admit(ev)
		if !ok {
			return
		}
		select {
		case p.inbox <- text:
		default:
		}
	}
}

func trunkOf(endpoint string) string {
	return strings.TrimPrefix(endpoint, astconf.TrunkEndpoint(""))
}

// admit answers a text the other server of a bridge made, when it is within
// the bridge's budget.
func (p *Presence) admit(m asterisk.TextMessage) (told, bool) {
	if !strings.HasPrefix(m.Body, presenceHeader) || len(m.Body) > maxPresenceBody+maxPresenceHead {
		return told{}, false
	}
	if !strings.HasPrefix(m.Endpoint, astconf.TrunkEndpoint("b")) {
		return told{}, false // a phone or another line
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.reload || p.reading || len(p.held) > 0 {
		p.hold(m)
		return told{}, false
	}
	return p.judge(m)
}

// hold keeps a text until the bridges are read, behind those that wait
// already. p.mu is held.
func (p *Presence) hold(m asterisk.TextMessage) {
	if len(p.held) == 0 {
		p.poke()
	}
	waiting := 0
	for _, h := range p.held {
		if h.Endpoint == m.Endpoint {
			waiting++
		}
	}
	if waiting < maxHeld {
		p.held = append(p.held, m)
		return
	}
	id, now := trunkOf(m.Endpoint), p.now()
	if now.Sub(p.warned[id]) > time.Minute {
		p.warned[id] = now
		logging.Logf("bridges", "WARN: states of extensions that came over bridge %s are dropped: too many wait until the bridges are read", id)
	}
}

// judge is admit once the bridges are read. p.mu is held.
func (p *Presence) judge(m asterisk.TextMessage) (told, bool) {
	id := trunkOf(m.Endpoint)
	bridge, ok := p.bridges[id]
	if !ok || !bridge.Enabled || astconf.TrunkEndpoint(id) != m.Endpoint {
		return told{}, false
	}
	now := p.now()
	lines, stamp, why := p.proven(bridge, m.Body)
	if why != "" {
		if now.Sub(p.warned[id]) > time.Minute {
			p.warned[id] = now
			logging.Logf("bridges", "WARN: states of extensions that came over %s are dropped: %s", bridge, why)
		}
		return told{}, false
	}
	b := p.budgets[id]
	if b == nil {
		b = &budget{left: presenceBurst, at: now}
		p.budgets[id] = b
	}
	b.left, b.at = min(presenceBurst, b.left+now.Sub(b.at).Seconds()*presenceRate), now
	if cost := float64(strings.Count(lines, "\n") + 1); b.left >= cost {
		b.left -= cost
		return told{endpoint: m.Endpoint, lines: lines, stamp: stamp}, true
	}
	if now.Sub(b.told) > time.Minute {
		b.told = now
		logging.Logf("bridges", "WARN: bridge %s sends more states of its extensions than it may; the rest is dropped", id)
	}
	return told{}, false
}

// Run sends and takes states until ctx ends.
func (p *Presence) Run(ctx context.Context) {
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case m := <-p.inbox:
			p.takeAll(ctx, m)
			continue
		case <-p.kick:
			// One round for changes that come together
			select {
			case <-ctx.Done():
				return
			case <-time.After(100 * time.Millisecond):
			}
		case <-tick.C:
		}
		p.round(ctx)
	}
}

// round reads the bridges when they changed, sends what changed, or
// everything when it is time, and drops what expired.
func (p *Presence) round(ctx context.Context) {
	port := p.port()
	now := p.now()
	p.mu.Lock()
	reload := p.reload || now.Sub(p.full) >= presenceEvery
	p.reload, p.reading = false, reload
	p.mu.Unlock()
	read := !reload || p.read(ctx)
	sender, ok := port.(asterisk.MessageSender)
	p.mu.Lock()
	p.reload, p.reading = p.reload || !read, false
	if port == nil || !ok {
		p.mu.Unlock()
		return
	}
	down := p.down
	p.down = map[string]bool{}
	resync := p.resync
	p.resync = false
	entries, known, bridges, sharing := p.entries, p.known, p.bridges, p.sharing
	full := known && read && (resync || now.Sub(p.full) >= presenceEvery || p.back && now.Sub(p.full) >= presencePause)
	if full {
		p.full, p.back = now, false
	}
	p.mu.Unlock()
	if resync && !p.clean(ctx, port) {
		p.mu.Lock()
		p.resync = true
		p.mu.Unlock()
	}
	p.expire(ctx, port, bridges, down, now)
	p.takeHeld(ctx)
	if !known || !read {
		return
	}
	for id := range p.sent {
		if _, ok := bridges[id]; !ok {
			delete(p.sent, id)
		}
	}
	for id, b := range bridges {
		password := sharing.Passwords[id]
		if password == "" {
			continue // the other side takes no text without a proof
		}
		want := shared(b, sharing.MultiCompany, entries)
		lines := changes(p.sent[id], want, full)
		if len(lines) == 0 {
			continue
		}
		if err := p.send(ctx, sender, b, password, sharing.ServerID, lines); err != nil {
			// Not reachable now; the next full round tells everything
			if !errors.Is(err, asterisk.ErrNotFound) && ctx.Err() == nil {
				logging.Logf("bridges", "WARN: %s did not get the states of the extensions: %v", b, err)
			}
			continue
		}
		p.sent[id] = want
	}
}

func (p *Presence) read(ctx context.Context) bool {
	sharing, err := p.source(ctx)
	if err != nil {
		logging.Logf("bridges", "WARN: the bridges could not be read; no states are shared until they can: %v", err)
		return false
	}
	bridges := make(map[string]Bridge, len(sharing.Bridges))
	for _, b := range sharing.Bridges {
		bridges[b.TrunkID()] = b
	}
	var before map[string]int64
	if p.saved == nil && p.memory != nil {
		if before, err = p.memory.Load(ctx); err != nil {
			logging.Logf("bridges", "WARN: what came over the bridges before could not be read; no states are shared until it can: %v", err)
			return false
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.saved == nil {
		p.saved = map[string]int64{}
		for id, stamp := range before {
			p.saved[id], p.heard[id] = stamp, &stamps{seen: map[int64]bool{}, before: stamp}
		}
	}
	p.bridges, p.sharing = bridges, sharing
	return true
}

// shared is what the other side of a bridge may see: nothing until an
// administrator shares it, then the state of each extension a call over
// the bridge reaches, and of no other company. One hidden in the phonebook
// counts only when the bridge's list names its number by itself, not
// within a range. Only the three states go across, no status, name or
// call.
func shared(b Bridge, multi bool, entries []presence.Entry) map[string]string {
	if !b.Enabled || !b.SharePresence || !b.Inbound || (multi && b.DepartmentID == nil) {
		return nil
	}
	t := EngineTrunk(b, "")
	named := strings.Split(b.Exposed, ",")
	out := map[string]string{}
	for _, e := range entries {
		if len(out) == MaxSharedNumbers {
			break
		}
		if e.Hidden && !slices.Contains(named, e.Number) {
			continue
		}
		if t.ReachesExtension(e.Number, strconv.FormatInt(e.DepartmentID, 10)) {
			out[e.Number] = stateOf(e)
		}
	}
	return out
}

// stateOf is an entry as the other side sees it. Do not disturb is busy,
// as on the keys here; an extension without a registered phone is free,
// so the other side does not learn when someone's phone is off.
func stateOf(e presence.Entry) string {
	switch {
	case e.Line == presence.LineCalling || e.Line == presence.LineInCall || e.Line == presence.LineOnHold || e.Status == presence.StatusDND:
		return stateBusy
	case e.Line == presence.LineRinging || e.Ringing:
		return stateRinging
	}
	return stateFree
}

// changes are the lines that bring the other side from had to want, every
// number of want when full.
func changes(had, want map[string]string, full bool) []string {
	var out []string
	for n, s := range want {
		if full || had[n] != s {
			out = append(out, n+" "+s)
		}
	}
	for n := range had {
		if _, ok := want[n]; !ok {
			out = append(out, n+" "+stateGone)
		}
	}
	slices.Sort(out)
	return out
}

func (p *Presence) send(ctx context.Context, port asterisk.MessageSender, b Bridge, password, serverID string, lines []string) error {
	// The other server knows a registered one by the From user, as for
	// calls; elsewhere it must be nobody's name.
	user := "neopbx"
	if b.Mode == ModeRegister {
		user = b.Username
	}
	for len(lines) > 0 {
		n, size := 0, 0
		for n < len(lines) && size+len(lines[n])+1 <= maxPresenceBody {
			size += len(lines[n]) + 1
			n++
		}
		// Each text has a time of its own: the other side takes one once
		p.stamp = max(p.now().UnixMilli(), p.stamp+1)
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := port.SendMessage(cctx, astconf.TrunkEndpoint(b.TrunkID()), "sip:"+user+"@neopbx.invalid",
			sign(password, serverID, p.stamp, strings.Join(lines[:n], "\n")))
		cancel()
		if err != nil {
			return err
		}
		lines = lines[n:]
	}
	return nil
}

// takeAll takes a text and those that wait behind it, once their times are
// kept: a text whose time cannot be kept could count again after a restart.
func (p *Presence) takeAll(ctx context.Context, first told) {
	p.takeTexts(ctx, p.waiting([]told{first}))
}

// takeHeld takes the texts that waited for the bridges, after those in the
// inbox, which came before them.
func (p *Presence) takeHeld(ctx context.Context) {
	p.mu.Lock()
	if p.reload || len(p.held) == 0 {
		p.mu.Unlock()
		return // changed again, or not read: the next round
	}
	texts := p.waiting(nil)
	for _, m := range p.held {
		if text, ok := p.judge(m); ok {
			texts = append(texts, text)
		}
	}
	p.held = nil
	p.mu.Unlock()
	if len(texts) > 0 {
		p.takeTexts(ctx, texts)
	}
}

// waiting adds what is in the inbox now to texts.
func (p *Presence) waiting(texts []told) []told {
	for range cap(p.inbox) {
		select {
		case m := <-p.inbox:
			texts = append(texts, m)
		default:
			return texts
		}
	}
	return texts
}

func (p *Presence) takeTexts(ctx context.Context, texts []told) {
	if !p.keep(ctx, texts) {
		return
	}
	for _, m := range texts {
		p.take(ctx, m)
	}
}

// keep saves the newest time of each bridge when these texts bring one.
func (p *Presence) keep(ctx context.Context, texts []told) bool {
	if p.memory == nil {
		return true
	}
	p.mu.Lock()
	bridges := p.bridges
	p.mu.Unlock()
	newest := maps.Clone(p.saved)
	maps.DeleteFunc(newest, func(id string, _ int64) bool { _, ok := bridges[id]; return !ok })
	for _, m := range texts {
		id := trunkOf(m.endpoint)
		if turnedBack(newest[id], m.stamp) {
			newest[id] = 0
		}
		newest[id] = max(newest[id], m.stamp)
	}
	if maps.Equal(newest, p.saved) {
		return true
	}
	if err := p.memory.Save(ctx, newest); err != nil {
		if ctx.Err() == nil {
			logging.Logf("bridges", "WARN: states of extensions that came over a bridge are dropped, their time could not be saved: %v", err)
		}
		return false
	}
	p.saved = newest
	return true
}

// take sets the states a text carries, except where a later text said
// something else already.
func (p *Presence) take(ctx context.Context, m told) {
	port := p.port()
	id := trunkOf(m.endpoint)
	if port == nil {
		return
	}
	numbers := p.got[id]
	if numbers == nil {
		numbers = map[string]heard{}
		p.got[id] = numbers
	}
	for _, line := range strings.Split(m.lines, "\n") {
		n, state, _ := strings.Cut(strings.TrimSpace(line), " ")
		if n == "" || len(n) > 20 || strings.Trim(n, "0123456789") != "" {
			continue
		}
		had, ok := numbers[n]
		if m.stamp < had.stamp {
			continue
		}
		if state == stateGone {
			if ok {
				p.drop(ctx, port, id, n)
			}
			continue
		}
		want, valid := deviceStates[state]
		if !valid || !ok && len(numbers) >= MaxSharedNumbers {
			continue
		}
		if had.state != state {
			if err := port.SetDeviceState(ctx, astconf.BridgeStateName(id, n), want); err != nil {
				continue
			}
		}
		numbers[n] = heard{state: state, at: p.now(), stamp: m.stamp}
	}
}

func (p *Presence) drop(ctx context.Context, port asterisk.Port, id, number string) {
	if err := remove(ctx, port, astconf.BridgeStateName(id, number)); err == nil {
		delete(p.got[id], number)
	}
}

// remove deletes a device state. Asterisk tells the phones nothing about
// a deleted state and their lamps stay as they were, so it becomes not
// available first.
func remove(ctx context.Context, port asterisk.Port, name string) error {
	if err := port.SetDeviceState(ctx, name, asterisk.DeviceUnavailable); err != nil {
		return err
	}
	if err := port.DeleteDeviceState(ctx, name); err != nil && !errors.Is(err, asterisk.ErrNotFound) {
		return err
	}
	return nil
}

// expire drops the states of bridges that are gone, off or down, and
// those the other side has not sent again.
func (p *Presence) expire(ctx context.Context, port asterisk.Port, bridges map[string]Bridge, down map[string]bool, now time.Time) {
	for id, numbers := range p.got {
		b, ok := bridges[id]
		for n, h := range numbers {
			if !ok || !b.Enabled || down[id] || now.Sub(h.at) > presenceExpiry {
				p.drop(ctx, port, id, n)
			}
		}
		if len(numbers) == 0 {
			delete(p.got, id)
		}
	}
}

// clean runs after a new connection: Asterisk keeps states across its own
// restart, so those nobody sent since are removed, and the state that
// makes a key for an unknown number show as not available is set. It
// reports whether that worked; the next round tries again.
func (p *Presence) clean(ctx context.Context, port asterisk.Port) bool {
	if err := port.SetDeviceState(ctx, astconf.BridgeNoState, asterisk.DeviceUnavailable); err != nil {
		return false
	}
	lister, ok := port.(asterisk.StateLister)
	if !ok {
		return true
	}
	names, err := lister.DeviceStates(ctx)
	if err != nil {
		return false
	}
	have := map[string]bool{astconf.BridgeNoState: true}
	for id, numbers := range p.got {
		for n, h := range numbers {
			have[astconf.BridgeStateName(id, n)] = true
			_ = port.SetDeviceState(ctx, astconf.BridgeStateName(id, n), deviceStates[h.state])
		}
	}
	for _, name := range names {
		if strings.HasPrefix(name, astconf.BridgeStatePrefix) && !have[name] {
			if remove(ctx, port, name) != nil {
				return false
			}
		}
	}
	return true
}
