package discord

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/disgoorg/godave"
	davesession "github.com/thomas-vilte/dave-go/session"
)

// errDAVEOutOfStep ends a voice connection whose end-to-end encryption
// could not be brought back into step; the link leaves the channel and
// joins it again.
var errDAVEOutOfStep = errors.New("discord: end-to-end encryption (DAVE) out of step with the voice server")

// How the guard judges a DAVE session (Discord's DAVE protocol: the voice
// gateway executes a transition when every member is ready or after about
// two seconds).
const (
	daveCheckEvery = 200 * time.Millisecond
	// daveExecuteWait: a transition the bot said it was ready for is
	// executed by then, or it fell out of step.
	daveExecuteWait = 3 * time.Second
	// daveCommitWait: an execution that came before its commit or
	// welcome gets that long for them.
	daveCommitWait = time.Second
	// daveReadyWait: a session not ready for that long (the first
	// handshake gets daveFirstReadyWait) fell out of step.
	daveReadyWait      = 3 * time.Second
	daveFirstReadyWait = 5 * time.Second
	// daveDecryptWait: frames from the channel that none can be
	// decrypted for that long, while the session is ready.
	daveDecryptWait = time.Second
	// daveResyncWait: how long a resync gets before the next step.
	daveResyncWait = 2500 * time.Millisecond
	// daveAloneWait: a voice server that names nobody else for that long
	// has nobody else in the channel.
	daveAloneWait = time.Second
	// daveResyncs: resyncs in one episode before the link leaves and
	// joins again.
	daveResyncs = 2
	// daveHealthy: in step for that long ends an episode.
	daveHealthy = 500 * time.Millisecond
	// daveRetainPrevious: how long a replaced session still decrypts
	// (Discord's DAVE protocol: receivers retain the keys of previous
	// epochs for up to ten seconds, for media in flight).
	daveRetainPrevious = 10 * time.Second
)

// dave runs a voice connection's DAVE session and keeps it in step with
// the voice gateway. On top of the session (dave-go) it:
//
//   - starts a fresh session whenever the group is re-created
//     (prepare_epoch with epoch 1) or the bot resyncs, so no key of the
//     old group is used to send;
//   - drops a commit or welcome that comes twice for one transition;
//   - holds an execute_transition that came before its commit or welcome
//     and executes it once they came;
//   - watches, while somebody else is in the channel, for a transition
//     never executed, a session that stays not ready and frames from the channel that cannot be decrypted, and
//     then resyncs as the protocol's "Recovery from Invalid Commit or
//     Welcome" says: invalid_commit_welcome to the gateway, a local reset
//     and a new key package, so the gateway removes the bot and adds it
//     again. When resyncs do not help, the voice connection ends with
//     errDAVEOutOfStep and the link leaves and joins again.
//
// What it did goes to the link's report (daveReport); it never logs key
// material or audio.
type dave struct {
	v   *voiceConn
	log *slog.Logger
	rep *daveReport

	sess atomic.Pointer[davesession.Session]
	// prev is the session fresh replaced, kept for daveRetainPrevious to
	// decrypt frames still sent with the old group's keys.
	prev atomic.Pointer[davesession.Session]
	gen  atomic.Int64

	mu        sync.Mutex
	version   uint16
	extSender []byte
	users     map[string]bool
	lastTID   uint16
	seen      map[uint16]bool
	early     map[uint16]time.Time
	readyFor  map[uint16]time.Time
	since     time.Time // the connection's start
	// alone is since when nobody else is in the channel and the voice server
	// told its part, zero while somebody is.
	alone     time.Time
	everReady bool
	epoch     uint64 // the session's epoch at the last check
	notReady  time.Time
	failing   time.Time
	resyncs   int
	// decryptResyncs counts the resyncs for frames that could not be
	// decrypted since a frame last could; decryptGaveUp is set once they
	// did not help.
	decryptResyncs int
	decryptGaveUp  bool
	resynced       time.Time
	healthy        time.Time
	ep             *daveEpisode
}

func newDave(v *voiceConn, log *slog.Logger, rep *daveReport) *dave {
	if rep == nil {
		rep = &daveReport{}
	}
	d := &dave{v: v, log: log, rep: rep, users: map[string]bool{}, seen: map[uint16]bool{}, early: map[uint16]time.Time{},
		readyFor: map[uint16]time.Time{}, since: time.Now()}
	d.fresh()
	return d
}

// session is the current session.
func (d *dave) session() *davesession.Session { return d.sess.Load() }

// fresh replaces the session with a new one that knows the channel, the
// bot's SSRC, the people in the channel and the external sender. The old
// one is closed; its callbacks send nothing any more.
func (d *dave) fresh() *davesession.Session {
	gen := d.gen.Add(1)
	s := davesession.New(godave.UserID(d.v.p.UserID), daveCallbacks{d: d, gen: gen}, davesession.WithLogger(slog.New(noDebug{d.log.Handler()})),
		// Switch the send key at execute_transition: a member the
		// transition removed must not decrypt the callers' voice after it.
		davesession.WithSendRetention(0))
	if id, err := parseSnowflake(d.v.p.ChannelID); err == nil {
		s.SetChannelID(godave.ChannelID(id))
	}
	d.mu.Lock()
	users := make([]string, 0, len(d.users))
	for u := range d.users {
		users = append(users, u)
	}
	d.mu.Unlock()
	for _, u := range users {
		s.AddUser(godave.UserID(u))
	}
	if d.v.ssrc != 0 {
		s.AssignSsrcToCodec(d.v.ssrc, godave.CodecOpus)
	}
	if old := d.sess.Swap(s); old != nil {
		// The old session sends nothing any more (its callbacks are of
		// an old generation) but decrypts what is still in flight.
		if gone := d.prev.Swap(old); gone != nil {
			d.retire(gone)
		}
		time.AfterFunc(daveRetainPrevious, func() {
			if d.prev.CompareAndSwap(old, nil) {
				d.retire(old)
			}
		})
	}
	return s
}

// retire closes a session that no longer decrypts.
func (d *dave) retire(s *davesession.Session) {
	d.rep.addStats(s.Stats())
	_ = s.Close()
}

// decrypt decrypts a frame from the channel with the current session, or
// with the replaced one when the frame was sent with the old group's keys.
func (d *dave) decrypt(user godave.UserID, payload []byte) (int, []byte, error) {
	s := d.session()
	out := make([]byte, s.MaxDecryptedFrameSize(user, len(payload)))
	n, err := s.Decrypt(user, payload, out)
	if err != nil {
		if p := d.prev.Load(); p != nil {
			if pn, perr := p.Decrypt(user, payload, out); perr == nil {
				return pn, out, nil
			}
		}
	}
	return n, out, err
}

// reset starts a fresh session for a new group and sends its key
// package; the cached external sender lets it create its local group and
// check a welcome.
func (d *dave) reset(version uint16) {
	s := d.fresh()
	s.OnDavePrepareEpoch(1, version)
	d.mu.Lock()
	ext := d.extSender
	d.seen, d.early, d.readyFor = map[uint16]bool{}, map[uint16]time.Time{}, map[uint16]time.Time{}
	d.failing = time.Time{}
	d.mu.Unlock()
	if ext != nil {
		s.OnDaveMLSExternalSenderPackage(ext)
	}
}

func (d *dave) close() {
	if s := d.sess.Load(); s != nil {
		d.retire(s)
	}
	if p := d.prev.Swap(nil); p != nil {
		d.retire(p)
	}
	d.mu.Lock()
	if d.ep != nil {
		d.ep.end(false, "the connection ended")
		d.rep.add(d.ep)
		d.ep = nil
	}
	d.mu.Unlock()
}

// selectProtocolAck: a new voice connection with its protocol version.
func (d *dave) selectProtocolAck(ssrc uint32, version uint16) {
	d.mu.Lock()
	d.version = version
	d.mu.Unlock()
	s := d.session()
	s.AssignSsrcToCodec(ssrc, godave.CodecOpus)
	s.OnSelectProtocolAck(version)
}

func (d *dave) addUsers(ids []string) {
	d.mu.Lock()
	for _, id := range ids {
		d.users[id] = true
	}
	d.mu.Unlock()
	s := d.session()
	for _, id := range ids {
		s.AddUser(godave.UserID(id))
	}
}

func (d *dave) removeUser(id string) {
	d.mu.Lock()
	delete(d.users, id)
	d.mu.Unlock()
	d.session().RemoveUser(godave.UserID(id))
}

func (d *dave) prepareTransition(tid, version uint16) {
	d.mu.Lock()
	d.lastTID, d.version = tid, version
	d.mu.Unlock()
	d.session().OnDavePrepareTransition(tid, version)
}

// executeTransition executes a transition, or holds it until its commit
// or welcome came.
func (d *dave) executeTransition(tid uint16) {
	d.mu.Lock()
	delete(d.readyFor, tid)
	if tid != 0 && !d.seen[tid] {
		d.early[tid] = time.Now()
		d.mu.Unlock()
		d.log.Debug("an execute_transition came before its commit or welcome; held", "transition_id", tid)
		return
	}
	d.mu.Unlock()
	d.session().OnDaveExecuteTransition(tid)
}

func (d *dave) prepareEpoch(epoch int, version uint16) {
	d.mu.Lock()
	d.version = version
	d.mu.Unlock()
	if epoch == 1 {
		// The group is re-created: a fresh session, so nothing of the old
		// group's keys is used to send.
		d.reset(version)
		return
	}
	d.session().OnDavePrepareEpoch(epoch, version)
}

func (d *dave) externalSender(pkg []byte) {
	d.mu.Lock()
	d.extSender = append([]byte(nil), pkg...)
	d.mu.Unlock()
	d.session().OnDaveMLSExternalSenderPackage(pkg)
}

func (d *dave) proposals(p []byte) { d.session().OnDaveMLSProposals(p) }

// commitOrWelcome hands an announced commit (welcome false) or a welcome
// to the session once per transition, and executes the transition when
// its execute_transition came first.
func (d *dave) commitOrWelcome(tid uint16, msg []byte, welcome bool) {
	d.mu.Lock()
	if tid != 0 && d.seen[tid] {
		d.mu.Unlock()
		d.log.Debug("a commit or welcome came twice; dropped", "transition_id", tid)
		return
	}
	d.seen[tid] = true
	d.lastTID = tid
	_, early := d.early[tid]
	delete(d.early, tid)
	d.mu.Unlock()
	s := d.session()
	if welcome {
		s.OnDaveMLSWelcome(tid, msg)
	} else {
		s.OnDaveMLSPrepareCommitTransition(tid, msg)
	}
	if early {
		s.OnDaveExecuteTransition(tid)
		d.mu.Lock()
		delete(d.readyFor, tid)
		d.mu.Unlock()
	}
}

// decrypted notes whether a frame from the channel could be decrypted.
func (d *dave) decrypted(ok bool) {
	if !ok {
		d.rep.notDecrypted.Add(1)
	}
	d.mu.Lock()
	if ok {
		d.failing = time.Time{}
		d.decryptResyncs, d.decryptGaveUp = 0, false
	} else if d.failing.IsZero() {
		d.failing = time.Now()
	}
	d.mu.Unlock()
}

// guard checks the session until the connection ends.
func (d *dave) guard() {
	t := time.NewTicker(daveCheckEvery)
	defer t.Stop()
	for {
		select {
		case <-d.v.ctx.Done():
			return
		case <-t.C:
		}
		if d.check(time.Now()) {
			d.v.shut(errDAVEOutOfStep)
			return
		}
	}
}

// check judges the session once; it resyncs when the session fell out of
// step and reports true when resyncs did not help.
func (d *dave) check(now time.Time) bool {
	st := d.session().State()
	d.mu.Lock()
	if st.ProtocolVersion == 0 && d.version == 0 {
		d.mu.Unlock()
		return false
	}
	if d.aloneNow(now) {
		d.mu.Unlock()
		return false
	}
	if st.Ready {
		d.everReady = true
		d.notReady = time.Time{}
	} else if d.notReady.IsZero() {
		d.notReady = now
	}
	// Frames that failed before the session had its current epoch say
	// nothing about that epoch: the decrypt watch starts again with it.
	if !st.Ready || st.EpochID != d.epoch {
		d.epoch = st.EpochID
		d.failing = time.Time{}
	}
	why, mayRejoin := "", true
	wait := daveReadyWait
	if !d.everReady {
		wait = daveFirstReadyWait
	}
	for tid, at := range d.early {
		if now.Sub(at) > daveCommitWait {
			why = fmt.Sprintf("transition %d was executed but its commit or welcome never came", tid)
		}
	}
	for tid, at := range d.readyFor {
		if now.Sub(at) > daveExecuteWait {
			why = fmt.Sprintf("transition %d was never executed", tid)
		}
	}
	switch {
	case why != "":
	case !st.Ready && now.Sub(d.notReady) > wait && now.Sub(d.since) > wait:
		why = fmt.Sprintf("not ready for %v", wait)
	case st.Ready && !d.failing.IsZero() && now.Sub(d.failing) > daveDecryptWait:
		why = "no frame from the channel could be decrypted"
		// Another member that is out of step or has a broken client looks
		// the same: leaving would end calls for someone else's fault, and
		// each resync costs the callers audio while Discord rebuilds the
		// group, so after daveResyncs the guard waits for a frame that
		// can be decrypted.
		mayRejoin = false
		if d.decryptResyncs >= daveResyncs {
			if !d.decryptGaveUp {
				d.decryptGaveUp = true
				if d.ep == nil {
					d.ep = &daveEpisode{start: now, offset: now.Sub(d.rep.start()), why: why}
				}
				d.ep.end(false, "resyncs did not help; waiting for a frame that can be decrypted")
				d.rep.add(d.ep)
				d.ep = nil
				d.log.Warn("frames from the Discord channel still cannot be decrypted after resyncing; waiting for one that can")
			}
			d.mu.Unlock()
			return false
		}
	}
	if why == "" {
		if d.ep != nil && st.Ready {
			if d.healthy.IsZero() {
				d.healthy = now
			}
			if now.Sub(d.healthy) >= daveHealthy {
				d.ep.end(true, "")
				d.log.Info("Discord's end-to-end encryption is back in step", "after", d.ep.took.Round(10*time.Millisecond).String())
				d.rep.add(d.ep)
				d.ep, d.resyncs = nil, 0
			}
		}
		d.mu.Unlock()
		return false
	}
	d.healthy = time.Time{}
	if d.ep == nil {
		d.ep = &daveEpisode{start: now, offset: now.Sub(d.rep.start()), why: why}
		d.log.Warn("Discord's end-to-end encryption fell out of step", "why", why)
	}
	if !d.resynced.IsZero() && now.Sub(d.resynced) < daveResyncWait {
		d.mu.Unlock()
		return false
	}
	if d.resyncs >= daveResyncs && mayRejoin {
		d.ep.end(false, "resyncs did not help; leaving and joining again")
		d.ep.rejoin = true
		d.rep.add(d.ep)
		d.ep = nil
		d.mu.Unlock()
		return true
	}
	if mayRejoin {
		d.resyncs++
	} else {
		d.decryptResyncs++
	}
	d.ep.resyncs++
	d.resynced = now
	tid, version := d.lastTID, d.version
	d.notReady = now
	d.mu.Unlock()
	d.resync(tid, version)
	return false
}

// aloneNow reports whether nobody else is in the channel. The group is made when
// the second member comes (Discord's DAVE protocol, "Initial Group Creation"): until
// then the voice server sends nothing and the session does not get ready, however
// long the callers wait there (#2704). What waits for an answer waits anew once
// somebody joins.
func (d *dave) aloneNow(now time.Time) bool {
	for u := range d.users {
		if u != d.v.p.UserID {
			d.alone = time.Time{}
			return false
		}
	}
	if d.alone.IsZero() && d.extSender != nil {
		d.alone = now
	}
	if d.ep != nil {
		d.ep.end(false, "everybody else left the channel")
		d.rep.add(d.ep)
		d.ep = nil
	}
	d.resyncs, d.decryptResyncs, d.decryptGaveUp = 0, 0, false
	d.notReady, d.failing, d.healthy = now, time.Time{}, time.Time{}
	for tid := range d.early {
		d.early[tid] = now
	}
	for tid := range d.readyFor {
		d.readyFor[tid] = now
	}
	return true
}

// waitsAlone reports whether the connection is up as far as it gets in a channel
// nobody else is in.
func (d *dave) waitsAlone() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return !d.alone.IsZero() && time.Since(d.alone) > daveAloneWait
}

// resync asks the gateway to remove the bot from the group and add it
// again with a new key package (Discord's DAVE protocol, "Recovery from
// Invalid Commit or Welcome").
func (d *dave) resync(tid, version uint16) {
	if version == 0 {
		version = 1
	}
	if err := d.v.writeJSON(d.v.ctx, vopDaveInvalidCommitWel, map[string]any{"transition_id": tid}); err != nil {
		d.log.Info("could not ask Discord to add the bot to the group again", "err", err)
		return
	}
	d.reset(version)
}

// noDebug keeps dave-go's debug lines out of the log, whatever
// NEOPBX_LOG_LEVEL says: they carry prefixes of the sender keys and whole
// MLS messages.
type noDebug struct{ slog.Handler }

func (h noDebug) Enabled(ctx context.Context, l slog.Level) bool {
	return l > slog.LevelDebug && h.Handler.Enabled(ctx, l)
}

func (h noDebug) Handle(ctx context.Context, r slog.Record) error {
	if r.Level <= slog.LevelDebug {
		return nil
	}
	return h.Handler.Handle(ctx, r)
}

func (h noDebug) WithAttrs(a []slog.Attr) slog.Handler { return noDebug{h.Handler.WithAttrs(a)} }
func (h noDebug) WithGroup(n string) slog.Handler      { return noDebug{h.Handler.WithGroup(n)} }

// daveCallbacks sends what the DAVE session asks for; a replaced
// session's callbacks send nothing.
type daveCallbacks struct {
	d   *dave
	gen int64
}

func (c daveCallbacks) current() bool { return c.d.gen.Load() == c.gen }

func (c daveCallbacks) SendMLSKeyPackage(kp []byte) error {
	if !c.current() {
		return nil
	}
	return c.d.v.writeWS(c.d.v.ctx, websocket.MessageBinary, append([]byte{vopDaveKeyPackage}, kp...))
}

func (c daveCallbacks) SendMLSCommitWelcome(cw []byte) error {
	if !c.current() {
		return nil
	}
	return c.d.v.writeWS(c.d.v.ctx, websocket.MessageBinary, append([]byte{vopDaveCommitWelcome}, cw...))
}

func (c daveCallbacks) SendReadyForTransition(id uint16) error {
	if !c.current() {
		return nil
	}
	if id != 0 {
		c.d.mu.Lock()
		c.d.readyFor[id] = time.Now()
		c.d.mu.Unlock()
	}
	return c.d.v.writeJSON(c.d.v.ctx, vopDaveTransitionReady, map[string]any{"transition_id": id})
}

func (c daveCallbacks) SendInvalidCommitWelcome(id uint16) error {
	if !c.current() {
		return nil
	}
	c.d.mu.Lock()
	if c.d.ep == nil {
		c.d.ep = &daveEpisode{start: time.Now(), offset: time.Since(c.d.rep.start()), why: fmt.Sprintf("a commit or welcome of transition %d could not be processed", id)}
	}
	c.d.ep.flagged++
	version := c.d.version
	c.d.mu.Unlock()
	err := c.d.v.writeJSON(c.d.v.ctx, vopDaveInvalidCommitWel, map[string]any{"transition_id": id})
	// The session resets itself next but keeps its old send key; a fresh
	// session takes over instead, and what this one still sends (its new
	// key package) is dropped. The session's lock is held here, so the
	// swap runs after it returns.
	c.d.gen.Add(1)
	go c.d.reset(version)
	return err
}

// daveEpisode is one time the encryption fell out of step.
type daveEpisode struct {
	start   time.Time
	offset  time.Duration // since the link started
	why     string
	resyncs int
	flagged int
	rejoin  bool
	ok      bool
	took    time.Duration
	note    string
}

func (e *daveEpisode) end(ok bool, note string) {
	e.ok, e.note, e.took = ok, note, time.Since(e.start)
}

func (e *daveEpisode) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "at %v: %s", e.offset.Round(100*time.Millisecond), e.why)
	if e.flagged > 0 {
		fmt.Fprintf(&b, ", told Discord %d times that a commit or welcome was invalid", e.flagged)
	}
	if e.resyncs > 0 {
		fmt.Fprintf(&b, ", resynced %d times", e.resyncs)
	}
	switch {
	case e.ok:
		fmt.Fprintf(&b, ", back in step after %v", e.took.Round(10*time.Millisecond))
	case e.note != "":
		fmt.Fprintf(&b, ", %s", e.note)
	}
	return b.String()
}

// daveReport is what the encryption did during one link, for the one line
// the link logs when it ends.
type daveReport struct {
	mu       sync.Mutex
	started  time.Time
	episodes []string
	rejoins  int
	failed   int // episodes that did not end in step
	stats    davesession.Stats
	// notDecrypted counts frames from the channel that neither the
	// session nor the one it replaced could decrypt.
	notDecrypted atomic.Uint64
	// flow counts each speaker's frames on the way to the callers.
	flow *flowStats
}

func newDaveReport() *daveReport { return &daveReport{started: time.Now(), flow: newFlowStats()} }

func parseSnowflake(s string) (uint64, error) { return strconv.ParseUint(s, 10, 64) }

func (r *daveReport) start() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.started.IsZero() {
		r.started = time.Now()
	}
	return r.started
}

func (r *daveReport) add(e *daveEpisode) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.episodes = append(r.episodes, e.String())
	if !e.ok {
		r.failed++
	}
	if e.rejoin {
		r.rejoins++
	}
}

func (r *daveReport) addStats(s davesession.Stats) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stats.CommitsFailed += s.CommitsFailed
	r.stats.WelcomesFailed += s.WelcomesFailed
	r.stats.RecoveryAttempts += s.RecoveryAttempts
}

// log writes the link's one line about the encryption when it fell out of
// step at least once.
func (r *daveReport) log(log *slog.Logger, guild, channel string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.episodes) == 0 {
		return
	}
	log.Warn("Discord's end-to-end encryption fell out of step during the call", "guild", guild, "channel", channel,
		"times", len(r.episodes), "recovered", len(r.episodes)-r.failed, "rejoins", r.rejoins,
		"what_happened", strings.Join(r.episodes, "; "),
		"commits_failed", r.stats.CommitsFailed, "welcomes_failed", r.stats.WelcomesFailed,
		"frames_not_decrypted", r.notDecrypted.Load())
}
