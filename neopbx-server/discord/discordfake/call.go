package discordfake

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/thomas-vilte/mls-go/ciphersuite"
	"github.com/thomas-vilte/mls-go/credentials"
	"github.com/thomas-vilte/mls-go/framing"
	"github.com/thomas-vilte/mls-go/group"
	"github.com/thomas-vilte/mls-go/keypackages"
)

// member is someone in a call: the bot's connection or a fake speaker.
type member interface {
	userID() string
	sendJSON(op int, d any)
	sendBinary(op int, payload []byte)
}

// call is one voice channel on a voice server. The fake plays the voice
// gateway's part in DAVE (docs: Discord's DAVE protocol, "Voice gateway
// responsibilities"): it is the MLS group's only external sender, sends
// Add and Remove proposals, picks the first commit of an epoch and
// announces it, hands out welcomes, and executes a transition when every
// member is ready. Joins and leaves are handled one at a time.
type call struct {
	v       *voiceServer
	guild   string
	channel string

	events chan func()
	quit   chan struct{}
	once   sync.Once

	mu       sync.Mutex
	members  map[string]member
	speakers map[string]*Speaker
	// listeners left the call but still get the bot's frames
	// (Speaker.LeaveButListen).
	listeners []*Speaker
	botc      *botConn

	// The group, owned by the loop.
	groupID []byte
	ext     *ecdsa.PrivateKey
	extPkg  []byte
	inGroup map[string]bool
	leaves  map[string]uint32
	epoch   uint64
	kps     map[string][]byte
	queue   []string
	// removals are members to remove once no transition is in flight.
	removals []string
	pending  *transition
	// ahead holds proposals for the next epoch sent while pending, an
	// announced transition, waits for its execution (Fake.ProposeEarly).
	ahead   *transition
	nextTID uint16
	// Transitions counts the executed transitions, for tests.
	transitions int
}

type transition struct {
	id        uint16
	adds      []string
	removes   []string
	refs      [][]byte
	committed bool
	waiting   map[string]bool
	timer     *time.Timer
	// founding: the group is not established yet. Each of adds has a group of
	// its own and got the others' add proposals (founders: the references each
	// one got); whose commit wins founds the group.
	founding bool
	founders map[string][]byte
}

func newCall(v *voiceServer, guild, channel string) *call {
	ext, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	pub, _ := ext.PublicKey.ECDH()
	id, _ := strconv.ParseUint(channel, 10, 64)
	gid := make([]byte, 8)
	binary.BigEndian.PutUint64(gid, id)
	c := &call{v: v, guild: guild, channel: channel, events: make(chan func(), 1024), quit: make(chan struct{}),
		members: map[string]member{}, speakers: map[string]*Speaker{}, groupID: gid, ext: ext,
		inGroup: map[string]bool{}, leaves: map[string]uint32{}, kps: map[string][]byte{}, nextTID: 1}
	c.extPkg = append(vl(pub.Bytes()), credentials.NewBasicCredentialFromUint64(1).Marshal()...)
	go c.loop()
	return c
}

// vl writes an MLS variable-length vector.
func vl(b []byte) []byte {
	n := len(b)
	var h []byte
	switch {
	case n < 1<<6:
		h = []byte{byte(n)}
	case n < 1<<14:
		h = []byte{0x40 | byte(n>>8), byte(n)}
	default:
		h = []byte{0x80 | byte(n>>24), byte(n >> 16), byte(n >> 8), byte(n)}
	}
	return append(h, b...)
}

func (c *call) loop() {
	for {
		select {
		case <-c.quit:
			return
		case fn := <-c.events:
			fn()
		}
	}
}

func (c *call) post(fn func()) {
	select {
	case c.events <- fn:
	case <-c.quit:
	}
}

func (c *call) stop() { c.once.Do(func() { close(c.quit) }) }

func (c *call) bot() *botConn {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.botc
}

func (c *call) speakerList() []*Speaker {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]*Speaker, 0, len(c.speakers))
	for _, s := range c.speakers {
		out = append(out, s)
	}
	return out
}

func (c *call) member(u string) member {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.members[u]
}

func (c *call) others(u string) []member {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []member
	for id, m := range c.members {
		if id != u {
			out = append(out, m)
		}
	}
	return out
}

// join adds a member; the external sender package follows, and the
// member answers with its key package.
func (c *call) join(m member) {
	c.post(func() {
		u := m.userID()
		c.mu.Lock()
		c.members[u] = m
		if b, ok := m.(*botConn); ok {
			c.botc = b
		}
		if s, ok := m.(*Speaker); ok {
			c.speakers[u] = s
		}
		var others []string
		for id := range c.members {
			if id != u {
				others = append(others, id)
			}
		}
		speakers := make([]*Speaker, 0, len(c.speakers))
		for _, s := range c.speakers {
			speakers = append(speakers, s)
		}
		bot := c.botc
		c.mu.Unlock()
		for _, o := range c.others(u) {
			o.sendJSON(11, map[string]any{"user_ids": []string{u}})
		}
		if len(others) > 0 {
			m.sendJSON(11, map[string]any{"user_ids": others})
		}
		if bot != nil {
			for _, s := range speakers {
				if s.UserID == u || m == member(bot) {
					bot.sendJSON(5, map[string]any{"user_id": s.UserID, "ssrc": s.ssrc, "speaking": 1})
				}
			}
		}
		m.sendBinary(25, c.extPkg)
		if c.kps[u] != nil && !contains(c.queue, u) {
			c.queue = append(c.queue, u)
		}
		c.process()
	})
}

// leave takes a member out.
func (c *call) leave(u string) {
	c.post(func() { c.leaveNow(u) })
}

// leaveNow takes a member out of the call. A member of the group is
// removed with a Remove proposal once the transition in flight is done: a
// transition the gateway announced is always executed (when every member
// is ready or after a timeout), and the next proposals wait for it
// (Discord's DAVE protocol, "Commit Handling", "Member Remove").
func (c *call) leaveNow(u string) {
	c.dbg("leave", "user", u, "in_group", c.inGroup[u])
	c.mu.Lock()
	_, was := c.members[u]
	delete(c.members, u)
	delete(c.speakers, u)
	if c.botc != nil && u == BotUserID {
		c.botc = nil
	}
	c.mu.Unlock()
	if !was {
		return
	}
	for _, o := range c.others(u) {
		o.sendJSON(13, map[string]any{"user_id": u})
	}
	delete(c.kps, u)
	c.unqueue(u)
	c.dropFromGroup(u)
}

// unqueue takes u out of the members waiting to be added.
func (c *call) unqueue(u string) {
	for i, q := range c.queue {
		if q == u {
			c.queue = append(c.queue[:i], c.queue[i+1:]...)
			return
		}
	}
}

// dropFromGroup has u removed from the group: it no longer holds up the
// transition in flight, and its removal follows that transition.
func (c *call) dropFromGroup(u string) {
	if c.inGroup[u] && !contains(c.removals, u) {
		c.removals = append(c.removals, u)
	}
	if t := c.pending; t != nil && t.waiting != nil && t.waiting[u] {
		delete(t.waiting, u)
		if len(t.waiting) == 0 {
			c.execute()
			return
		}
	}
	if t := c.pending; t != nil && !t.committed && len(c.staying()) == 0 {
		// Nobody is left who could commit the proposals in flight.
		c.dbg("transition abandoned: no member left to commit it", "adds", t.adds, "removes", t.removes)
		c.abandon(t)
	}
	c.process()
}

// staying are the group's members that stay in it: connected and not to
// be removed.
func (c *call) staying() []string {
	var out []string
	for id := range c.inGroup {
		if c.member(id) != nil && !contains(c.removals, id) && (c.pending == nil || !contains(c.pending.removes, id)) {
			out = append(out, id)
		}
	}
	return out
}

func (c *call) keyPackage(u string, kp []byte) {
	c.post(func() {
		c.dbg("key package", "user", u, "member", c.member(u) != nil, "in_group", c.inGroup[u])
		c.kps[u] = append([]byte(nil), kp...)
		if c.member(u) == nil {
			// A speaker's key package can overtake its join; join
			// queues it.
			return
		}
		if !contains(c.queue, u) {
			c.queue = append(c.queue, u)
		}
		c.process()
	})
}

// process starts the next transition when none is in flight: the
// removals first, then the next member to add.
func (c *call) process() {
	c.dbg("process", "queue", c.queue, "removals", c.removals, "pending", c.pending != nil, "in_group", c.inGroup, "epoch", c.epoch)
	if c.v.f.held.Load() {
		return
	}
	if cur := c.pending; cur != nil {
		if !c.v.f.early.Load() || !cur.committed || c.ahead != nil || len(c.staying()) < 2 {
			return
		}
		// Discord may send the next epoch's proposals before the
		// announced transition is executed; the members queue them.
		c.pending = nil
		c.propose(false)
		c.ahead, c.pending = c.pending, cur
		if c.ahead != nil {
			c.dbg("proposals for the next epoch sent early", "adds", c.ahead.adds, "removes", c.ahead.removes)
			if c.ahead.timer != nil {
				c.ahead.timer.Stop()
				c.ahead.timer = nil
			}
		}
		return
	}
	c.propose(true)
}

// propose sends the next proposals: the removals first, then the next
// member to add. mayReset allows the sole member reset when one member
// would be left.
func (c *call) propose(mayReset bool) {
	var rm []string
	for _, u := range c.removals {
		if c.inGroup[u] {
			rm = append(rm, u)
		}
	}
	c.removals = nil
	if len(rm) > 0 {
		stay := c.staying()
		var gone []string
		for id := range c.inGroup {
			if !contains(stay, id) && !contains(rm, id) {
				gone = append(gone, id)
			}
		}
		rm = append(rm, gone...)
		if len(stay) <= 1 && !mayReset {
			c.removals = rm
			return
		}
		if len(stay) <= 1 {
			c.resetGroup(stay)
		} else {
			var batch []byte
			t := &transition{removes: rm}
			for _, u := range rm {
				prop, ref := c.proposal(group.NewRemoveProposal(group.LeafNodeIndex(c.leaves[u])))
				if prop == nil {
					continue
				}
				batch = append(batch, prop...)
				t.refs = append(t.refs, ref)
			}
			c.dbg("remove proposal", "users", rm, "epoch", c.epoch)
			c.pending = t
			c.armTimeout(t)
			c.toMembers(stay, 27, append([]byte{0}, vl(batch)...))
			return
		}
	}
	for c.pending == nil && len(c.queue) > 0 {
		u := c.queue[0]
		m, kp := c.member(u), c.kps[u]
		if m == nil || kp == nil {
			c.queue = c.queue[1:]
			continue
		}
		c.queue = c.queue[1:]
		if c.inGroup[u] {
			// Already in the group with another key package.
			continue
		}
		if len(c.inGroup) == 0 {
			if !c.found(u) {
				// Alone: there is no group until somebody else is there, and
				// Discord says nothing (#2704).
				c.queue = append([]string{u}, c.queue...)
				return
			}
			continue
		}
		key, err := keypackages.UnmarshalKeyPackage(kp)
		if err != nil {
			c.dbg("bad key package", "err", err)
			continue
		}
		prop, ref := c.proposal(group.NewAddProposal(key))
		if prop == nil {
			c.dbg("no proposal")
			continue
		}
		c.dbg("add proposal", "user", u, "epoch", c.epoch)
		t := &transition{adds: []string{u}, refs: [][]byte{ref}}
		c.pending = t
		c.armTimeout(t)
		c.toMembers(c.staying(), 27, append([]byte{0}, vl(prop)...))
	}
}

// found proposes the group's first two members to each other (Discord's DAVE
// protocol, "Initial Group Creation"): u and the next one who waits. It reports
// false when nobody else waits.
func (c *call) found(u string) bool {
	c.epoch = 0
	var with string
	for _, q := range c.queue {
		if q != u && c.member(q) != nil && c.kps[q] != nil {
			with = q
			break
		}
	}
	if with == "" {
		return false
	}
	t := &transition{adds: []string{u, with}, founding: true, founders: map[string][]byte{}}
	props := map[string][]byte{}
	for _, id := range t.adds {
		key, err := keypackages.UnmarshalKeyPackage(c.kps[id])
		if err != nil {
			c.dbg("bad key package", "user", id, "err", err)
			delete(c.kps, id)
			return false
		}
		other := u
		if id == u {
			other = with
		}
		props[other], t.founders[other] = c.proposal(group.NewAddProposal(key))
	}
	c.unqueue(with)
	c.dbg("the first two are proposed to each other", "users", t.adds)
	c.pending = t
	c.armTimeout(t)
	for id, prop := range props {
		c.toMembers([]string{id}, 27, append([]byte{0}, vl(prop)...))
	}
	return true
}

// resetGroup replaces the group with a new, unestablished one; the one
// member left gets the sole member reset (Discord's DAVE protocol, "Sole
// member reset") and waits with its next key package for somebody to join.
func (c *call) resetGroup(stay []string) {
	c.inGroup, c.leaves, c.epoch, c.removals = map[string]bool{}, map[string]uint32{}, 0, nil
	for _, last := range stay {
		c.dbg("sole member reset", "user", last)
		delete(c.kps, last)
		c.unqueue(last)
		if m := c.member(last); m != nil {
			m.sendJSON(24, map[string]any{"epoch": 1, "protocol_version": 1})
			m.sendBinary(25, c.extPkg)
			m.sendJSON(21, map[string]any{"transition_id": 0, "protocol_version": 1})
		}
	}
}

// toMembers sends a binary DAVE message to the members named.
func (c *call) toMembers(ids []string, op int, payload []byte) {
	for _, id := range ids {
		if m := c.member(id); m != nil {
			m.sendBinary(op, payload)
		}
	}
}

// The fake's patience: members get readyTimeout to say they are ready for
// an announced transition (Discord's voice gateway waits about two
// seconds), and commitTimeout to commit proposals.
const (
	readyTimeout  = 2 * time.Second
	commitTimeout = 5 * time.Second
)

// armTimeout ends a transition that stalls: one the gateway announced is
// executed, proposals nobody committed are revoked and proposed again.
func (c *call) armTimeout(t *transition) {
	d := commitTimeout
	if t.committed {
		d = readyTimeout
	}
	t.timer = time.AfterFunc(d, func() {
		c.post(func() {
			if c.pending != t {
				return
			}
			c.dbg("transition timed out", "committed", t.committed, "tid", t.id, "waiting", t.waiting)
			if t.committed {
				c.execute()
				return
			}
			c.abandon(t)
			c.process()
		})
	})
}

// abandon gives up proposals nobody committed: the members are told to
// revoke them, the members to add queue again and the members to remove
// are removed with the next proposals.
func (c *call) abandon(t *transition) {
	if t.timer != nil {
		t.timer.Stop()
	}
	if len(t.refs) > 0 {
		var refs []byte
		for _, r := range t.refs {
			refs = append(refs, r...)
		}
		c.toMembers(c.staying(), 27, append([]byte{1}, vl(refs)...))
	}
	for id, ref := range t.founders {
		c.toMembers([]string{id}, 27, append([]byte{1}, vl(ref)...))
	}
	c.pending = nil
	for _, a := range t.adds {
		if c.member(a) != nil && c.kps[a] != nil && !contains(c.queue, a) {
			c.queue = append([]string{a}, c.queue...)
		}
	}
	for _, r := range t.removes {
		if !contains(c.removals, r) {
			c.removals = append(c.removals, r)
		}
	}
}

// proposal signs a proposal as the external sender for the current epoch
// and returns it with its reference (RFC 9420, 5.2), for a revoke.
func (c *call) proposal(p *group.Proposal) ([]byte, []byte) {
	content := framing.FramedContent{
		GroupID:           c.groupID,
		Epoch:             c.epoch,
		Sender:            framing.Sender{Type: framing.SenderTypeExternal, SenderIndex: 0},
		AuthenticatedData: []byte{},
		Body:              framing.ProposalBody{Data: group.ProposalMarshal(p)},
	}
	pm, err := framing.NewPublicMessage(content, ciphersuite.NewSignaturePrivateKey(c.ext), nil, nil, ciphersuite.MLS128DHKEMP256)
	if err != nil {
		return nil, nil
	}
	ac := &framing.AuthenticatedContent{WireFormat: framing.WireFormatPublicMessage, Content: pm.Content, Auth: pm.Auth}
	return framing.NewMLSMessagePublic(pm).Marshal(), group.ComputeProposalRef(ac.Marshal(), ciphersuite.MLS128DHKEMP256)
}

// commitWelcome takes a member's commit (and welcome); the first for the
// current epoch wins (Discord's DAVE protocol, "Commit Ordering").
func (c *call) commitWelcome(u string, payload []byte) {
	payload = append([]byte(nil), payload...)
	c.post(func() {
		t := c.pending
		c.dbg("commit in", "from", u, "pending", t != nil, "committed", t != nil && t.committed, "in", c.inGroup[u], "len", len(payload))
		founder := t != nil && t.founding && contains(t.adds, u)
		if t == nil || t.committed || !c.inGroup[u] && !founder || contains(t.removes, u) || contains(c.removals, u) {
			return
		}
		msg, commit := splitCommit(payload)
		if msg == nil || msg.PublicMessage == nil || msg.PublicMessage.Content.Epoch != c.epoch {
			c.dbg("commit refused", "epoch", c.epoch)
			return
		}
		welcome := payload[len(commit):]
		if len(t.adds) > 0 && len(welcome) == 0 {
			c.dbg("commit refused: no welcome", "from", u)
			return
		}
		if founder {
			c.inGroup[u], c.leaves[u] = true, 0
			delete(c.kps, u)
			t.adds, t.founders = without(t.adds, u), nil
		}
		t.committed = true
		if t.timer != nil {
			t.timer.Stop()
		}
		c.armTimeout(t)
		t.id = c.nextTID
		c.nextTID++
		if c.nextTID == 0 {
			c.nextTID = 1
		}
		tid := make([]byte, 2)
		binary.BigEndian.PutUint16(tid, t.id)
		c.epoch++
		c.dbg("commit announced", "from", u, "tid", t.id, "epoch", c.epoch, "adds", t.adds, "removes", t.removes)
		for _, r := range t.removes {
			delete(c.inGroup, r)
			delete(c.leaves, r)
		}
		c.toMembers(c.staying(), 29, append(append([]byte(nil), tid...), commit...))
		for _, a := range t.adds {
			c.inGroup[a] = true
			c.leaves[a] = c.freeLeaf(a)
			if m := c.member(a); m != nil {
				m.sendBinary(30, append(append([]byte(nil), tid...), welcome...))
			}
		}
		t.waiting = map[string]bool{}
		for _, id := range c.staying() {
			t.waiting[id] = true
		}
		if len(t.waiting) == 0 {
			c.execute()
			return
		}
		if c.v.f.early.Load() {
			c.process()
		}
	})
}

func without(list []string, x string) []string {
	return slices.DeleteFunc(slices.Clone(list), func(s string) bool { return s == x })
}

func (c *call) freeLeaf(self string) uint32 {
	used := map[uint32]bool{}
	for id, l := range c.leaves {
		if id != self {
			used[l] = true
		}
	}
	for i := uint32(0); ; i++ {
		if !used[i] {
			return i
		}
	}
}

func (c *call) transitionReady(u string, tid uint16) {
	c.post(func() {
		c.dbg("ready", "user", u, "tid", tid)
		t := c.pending
		if t == nil || !t.committed || t.id != tid {
			return
		}
		delete(t.waiting, u)
		if len(t.waiting) == 0 {
			c.execute()
		}
	})
}

func (c *call) execute() {
	t := c.pending
	if t == nil {
		return
	}
	if t.timer != nil {
		t.timer.Stop()
	}
	c.dbg("execute transition", "tid", t.id, "epoch", c.epoch, "not_ready", t.waiting)
	for _, id := range c.staying() {
		if m := c.member(id); m != nil {
			m.sendJSON(22, map[string]any{"transition_id": t.id})
		}
	}
	c.pending = nil
	c.transitions++
	if t := c.ahead; t != nil {
		// Its proposals are out already; the members commit them now.
		c.ahead, c.pending = nil, t
		c.armTimeout(t)
		return
	}
	c.process()
}

// invalid: a member could not process a commit or welcome. It is removed
// from the group and added again with its next key package (Discord's
// DAVE protocol, "Recovery from Invalid Commit or Welcome").
func (c *call) invalid(u string, tid uint16) {
	c.post(func() {
		c.dbg("invalid commit or welcome", "user", u, "tid", tid)
		delete(c.kps, u)
		c.unqueue(u)
		c.dropFromGroup(u)
	})
}

// recreate makes every member start a new group, as Discord does when the
// protocol version changes (Discord's DAVE protocol, "Protocol Version
// Changes"): an epoch of 1 for everyone, new key packages, the first
// becomes the group, the others are added.
//
// The speakers hear of it lag after the bot; until then they go on
// sending with the old group's keys, as members on a slower path do.
func (c *call) recreate(lag time.Duration) {
	c.post(func() {
		c.dbg("recreate the group")
		if t := c.pending; t != nil && t.timer != nil {
			t.timer.Stop()
		}
		c.pending, c.ahead, c.removals, c.queue = nil, nil, nil, nil
		c.inGroup, c.leaves, c.epoch, c.kps = map[string]bool{}, map[string]uint32{}, 0, map[string][]byte{}
		c.mu.Lock()
		ms := make([]member, 0, len(c.members))
		for _, m := range c.members {
			ms = append(ms, m)
		}
		c.mu.Unlock()
		for _, m := range ms {
			reset := func() {
				m.sendJSON(24, map[string]any{"epoch": 1, "protocol_version": 1})
				m.sendBinary(25, c.extPkg)
			}
			if _, speaker := m.(*Speaker); speaker && lag > 0 {
				time.AfterFunc(lag, reset)
				continue
			}
			reset()
		}
	})
}

// botGone runs when the bot's websocket closed; without a resume within
// five seconds that session leaves the call. Like Discord's voice server it
// goes by the session: when the bot has joined again with a new session in
// the meantime, the new one stays.
func (c *call) botGone(b *botConn, ws any) {
	time.AfterFunc(5*time.Second, func() {
		b.mu.Lock()
		same := any(b.ws) == ws
		b.mu.Unlock()
		if same {
			c.leaveSession(b)
		}
	})
}

// leaveSession takes the bot out when b is still its session in the call.
func (c *call) leaveSession(b *botConn) {
	c.post(func() {
		if c.bot() != b {
			c.dbg("an old session of the bot is gone; the bot stays")
			return
		}
		c.leaveNow(BotUserID)
	})
}

// botAudio hands a frame the bot sent to every speaker.
func (c *call) botAudio(frame []byte) {
	c.mu.Lock()
	listeners := append([]*Speaker(nil), c.listeners...)
	c.mu.Unlock()
	for _, s := range append(c.speakerList(), listeners...) {
		s.receive(frame)
	}
}

// splitCommit finds the commit at the start of a commit-and-welcome
// message. The parser does not accept the welcome behind the commit, so
// the welcome is found from its shape instead: the cipher suite (2) and
// two vectors (the secrets and the encrypted group info) that end exactly
// at the end of the message. The commit before it must then parse.
func splitCommit(payload []byte) (*framing.MLSMessage, []byte) {
	if msg, err := framing.UnmarshalMLSMessage(payload); err == nil && len(msg.Marshal()) == len(payload) {
		return msg, payload
	}
	for p := 16; p+2 < len(payload); p++ {
		if payload[p] != 0 || payload[p+1] != 2 {
			continue
		}
		q, ok := skipVL(payload, p+2)
		if !ok {
			continue
		}
		if q, ok = skipVL(payload, q); !ok || q != len(payload) {
			continue
		}
		if msg, err := framing.UnmarshalMLSMessage(payload[:p]); err == nil {
			return msg, payload[:p]
		}
	}
	return nil, nil
}

// skipVL returns the offset after the variable-length vector at i.
func skipVL(b []byte, i int) (int, bool) {
	if i >= len(b) {
		return 0, false
	}
	var n, h int
	switch b[i] >> 6 {
	case 0:
		n, h = int(b[i]&0x3f), 1
	case 1:
		if i+2 > len(b) {
			return 0, false
		}
		n, h = int(b[i]&0x3f)<<8|int(b[i+1]), 2
	case 2:
		if i+4 > len(b) {
			return 0, false
		}
		n, h = int(b[i]&0x3f)<<24|int(b[i+1])<<16|int(b[i+2])<<8|int(b[i+3]), 4
	default:
		return 0, false
	}
	if i+h+n > len(b) {
		return 0, false
	}
	return i + h + n, true
}

// dbg logs a step of the call's group to the fake's log.
func (c *call) dbg(msg string, args ...any) {
	c.v.f.o.Log.Info("discordfake: "+msg, append([]any{"voice", c.v.idx, "channel", c.channel}, args...)...)
}

// Debug describes the calls' groups, for test failures.
func (f *Fake) Debug() string {
	var out []string
	for _, v := range f.voices {
		v.mu.Lock()
		calls := make([]*call, 0, len(v.calls))
		for _, c := range v.calls {
			calls = append(calls, c)
		}
		v.mu.Unlock()
		for _, c := range calls {
			done := make(chan string, 1)
			c.post(func() {
				done <- fmt.Sprintf("voice %d channel %s: epoch %d, members %v, queue %v, pending %v, transitions %d", v.idx, c.channel, c.epoch, c.inGroup, c.queue, c.pending != nil, c.transitions)
			})
			select {
			case s := <-done:
				out = append(out, s)
			case <-time.After(time.Second):
				out = append(out, "call loop stuck")
			}
		}
	}
	return strings.Join(out, "; ")
}
