package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// The adoption snapshots live in Asterisk's global variables, one per
// channel (SnapshotVar), not in channel variables: Asterisk carries out a
// channel's variable writes in the channel's own queue, after a playback
// on that channel ends (a menu's greeting, a queue's prompt), and a global
// one at once (#2016).
//
// A snapshot holds what a fresh engine needs to take a call over: ids,
// numbers and names of the parties, times, counters and the state of the
// call's application. It holds no secret (no password, PIN, token or key)
// and must not: every dialplan context could read it with GLOBAL(). The
// generated dialplan reads none of them, and a phone runs no dialplan
// function of its own.
//
// Global variables do not outlive Asterisk, as the channels do not. They
// do outlive their channels: the engine removes a channel's snapshot when
// its call leaves the state the snapshot describes or ends, and a started
// engine removes those of channels that ended while no engine ran. For
// that it keeps an index of the channels that have one, spread over
// snapIndexShards global variables, as ARI cannot list global variables.

const (
	snapshotPrefix  = "NPBX_ADOPT_"
	snapIndexPrefix = "NPBX_ADOPTIDX_"
	snapIndexShards = 32
)

// SnapshotVar is the global variable that holds the adoption snapshot of
// a channel.
func SnapshotVar(id asterisk.ChannelID) string { return snapshotPrefix + string(id) }

func snapIndexVar(n int) string { return fmt.Sprintf("%s%02d", snapIndexPrefix, n) }

func snapShard(id asterisk.ChannelID) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	return int(h.Sum32() % snapIndexShards)
}

// snapKey is the form of the channel ids a snapshot is kept for: the ids
// Asterisk gives channels ("1765432100.12", with a system name in front
// when one is set) and those the engine gives the channels it makes
// ("c3-2"). Nothing a phone sends goes into the name.
var snapKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,149}$`)

// snapMarkerVar is set by an engine that keeps the snapshots in globals.
// While it is not set, no such engine ran since Asterisk started, and the
// snapshots of a version up to 0.0.531 may still be in the channels'
// AdoptVar: only then does a started engine read those.
const snapMarkerVar = "NPBX_ADOPTIDX_V"

// snapRetry is how soon the store tries again what Asterisk did not take.
const snapRetry = 5 * time.Second

// snapStore writes the snapshots and their index outside the engine's
// loop, one batch at a time. While a batch is out the next values wait per
// channel, the latest of each channel winning, so a removal is never
// dropped for a write that does not name that channel. A batch writes the
// index shards with the new channels first, then the snapshots; a channel
// leaves the index only once its snapshot is gone, so a crash between the
// two never leaves a snapshot no index names. A shard whose contents the
// engine does not know (not read yet, or its read failed) is never
// written, so the former engine's entries in it are kept. What Asterisk
// did not take is tried again after snapRetry. Its fields belong to the
// loop.
type snapStore struct {
	// dropping are the gone channels whose snapshot is still read (drop).
	dropping map[asterisk.ChannelID]bool
	e        *Engine
	queued   map[asterisk.ChannelID]snapEntry
	order    []asterisk.ChannelID
	writing  bool
	// index holds the channels whose snapshot may exist; dirty the shards
	// to write; known the shards whose contents the engine knows.
	index map[asterisk.ChannelID]bool
	dirty map[int]bool
	known map[int]bool
	// legacy: snapshots may still be in the channels (snapMarkerVar).
	legacy bool
	// begun is the connect at which begin had its answers (Engine.connects).
	begun int
	// loaded is set once the shards were read, or tried.
	loaded bool
	// stuck are the removals Asterisk did not take, for the retry.
	stuck []snapWrite
	retry *timer
	// logged notes the warnings given once.
	loggedKey, loggedShard bool
}

type snapEntry struct {
	value string
	// call wrote it; nil for a removal of the store's own clean-up.
	call *Call
}

type snapWrite struct {
	id asterisk.ChannelID
	snapEntry
}

// put sets the snapshot of a channel; "" removes it. It goes out with the
// next batch: call next after the puts of one change.
func (st *snapStore) put(c *Call, id asterisk.ChannelID, value string) {
	if !snapKey.MatchString(string(id)) {
		if !st.loggedKey {
			st.loggedKey = true
			st.e.log.Warn("a channel id has a form the adoption snapshots are not kept for; its calls end at a restart", "channel", id)
		}
		return
	}
	if st.queued == nil {
		st.queued = map[asterisk.ChannelID]snapEntry{}
	}
	if _, waits := st.queued[id]; !waits {
		st.order = append(st.order, id)
	}
	st.queued[id] = snapEntry{value: value, call: c}
}

// shard is the value of an index shard: its channels, sorted.
func (st *snapStore) shard(n int) string {
	var ids []string
	for id := range st.index {
		if snapShard(id) == n {
			ids = append(ids, string(id))
		}
	}
	slices.Sort(ids)
	return strings.Join(ids, ",")
}

func (st *snapStore) init() {
	if st.index == nil {
		st.index, st.dirty, st.known = map[asterisk.ChannelID]bool{}, map[int]bool{}, map[int]bool{}
	}
}

// mark notes that a channel's snapshot may exist.
func (st *snapStore) mark(id asterisk.ChannelID) {
	st.init()
	if !st.index[id] {
		st.index[id] = true
		st.dirty[snapShard(id)] = true
	}
}

func (st *snapStore) next() {
	st.init()
	if st.writing || !st.e.connected {
		// A batch is out, or the writes wait for the reconnect
		// (ConnectionRestored)
		return
	}
	if !st.loaded {
		// An engine that did not adopt at its first connect learns the
		// index now
		st.loadShards(nil)
		if st.writing {
			return
		}
	}
	batch := make([]snapWrite, 0, len(st.order))
	for _, id := range st.order {
		w := snapWrite{id: id, snapEntry: st.queued[id]}
		batch = append(batch, w)
		if w.value != "" {
			st.mark(id)
		}
	}
	type shardWrite struct {
		n     int
		value string
	}
	var shards []shardWrite
	for n := range st.dirty {
		if st.known[n] {
			shards = append(shards, shardWrite{n: n, value: st.shard(n)})
			delete(st.dirty, n)
		}
	}
	if len(st.dirty) > 0 {
		// Shards whose contents are not known yet: read them later
		st.later()
	}
	if len(batch) == 0 && len(shards) == 0 {
		return
	}
	st.order, st.queued, st.writing = nil, nil, true
	e := st.e
	e.writesOut.Add(1)
	port, parent, timeout := e.port, e.runCtx, e.cfg.CommandTimeout
	go func() {
		// The index first: it names every snapshot that may exist
		var unwritten []int
		var shardErr error
		for _, sh := range shards {
			ctx, cancel := context.WithTimeout(parent, timeout)
			if err := port.SetGlobalVariable(ctx, snapIndexVar(sh.n), sh.value); err != nil {
				unwritten, shardErr = append(unwritten, sh.n), err
			}
			cancel()
		}
		var failed, removed, stuck []snapWrite
		var last error
		for _, w := range batch {
			ctx, cancel := context.WithTimeout(parent, timeout)
			err := port.SetGlobalVariable(ctx, SnapshotVar(w.id), w.value)
			cancel()
			switch {
			case err != nil && w.value != "":
				failed, last = append(failed, w), err
			case err != nil:
				stuck = append(stuck, w)
			case w.value == "":
				removed = append(removed, w)
			}
		}
		if !e.post(func() {
			defer e.writesOut.Add(-1)
			for _, n := range unwritten {
				st.dirty[n] = true
			}
			if shardErr != nil && !st.loggedShard {
				st.loggedShard = true
				e.log.Warn("could not write the index of the adoption snapshots; it is tried again", "err", shardErr)
			}
			// A channel leaves the index once its snapshot is gone
			for _, w := range removed {
				if _, newer := st.queued[w.id]; !newer && st.index[w.id] {
					delete(st.index, w.id)
					st.dirty[snapShard(w.id)] = true
				}
			}
			// A removal Asterisk did not take is tried again later
			st.stuck = append(st.stuck, stuck...)
			st.failed(failed, last)
			st.writing = false
			if len(unwritten) > 0 || len(stuck) > 0 {
				st.later()
			}
			st.next()
			if !st.writing && len(st.order) == 0 && len(st.dirty) == 0 && len(st.stuck) == 0 && st.retry != nil {
				// Nothing left to try again
				e.cancel(st.retry)
				st.retry = nil
			}
		}) {
			e.writesOut.Add(-1)
		}
	}()
}

// later tries again after snapRetry what Asterisk did not take: writes,
// and shards whose contents are not known yet.
func (st *snapStore) later() {
	if st.retry != nil {
		return
	}
	st.retry = st.e.after(snapRetry, func() {
		st.retry = nil
		for _, w := range st.stuck {
			if _, newer := st.queued[w.id]; !newer {
				st.put(w.call, w.id, "")
			}
		}
		st.stuck = nil
		st.loadShards(nil)
		st.next()
	})
}

// failed takes a snapshot that could not be written off every channel it
// went to or waits for, unless a newer value waits there: a fresh engine
// must never take an old one. The call's next save writes anew.
func (st *snapStore) failed(failed []snapWrite, err error) {
	for _, f := range failed {
		c := f.call
		if c == nil || c.adoptWritten != f.value {
			continue
		}
		c.adoptWritten = ""
		for _, id := range c.adoptOn {
			if q, waits := st.queued[id]; !waits || q.value == f.value {
				st.put(c, id, "")
			}
		}
		if !c.adoptFailed {
			c.adoptFailed = true
			c.Logger().Warn("could not keep the call's adoption snapshot; a restart now ends the call", "bytes", len(f.value), "err", err)
		}
	}
}

// begin runs first at the first connect: it learns whether a version that
// kept the snapshots in the channels may have run since Asterisk started
// (snapMarkerVar), and sets the marker.
func (st *snapStore) begin() {
	st.init()
	e := st.e
	if st.begun == e.connects {
		return // adopt runs again
	}
	ctx, cancel := e.command()
	v, err := e.port.GlobalVariable(ctx, snapMarkerVar)
	cancel()
	st.legacy = st.legacy || err == nil && v == ""
	told := err == nil
	ctx, cancel = e.command()
	if err = e.port.SetGlobalVariable(ctx, snapMarkerVar, "1"); err != nil {
		e.log.Warn("could not mark the adoption snapshots as kept in globals", "err", err)
	}
	cancel()
	if told && err == nil {
		st.begun = e.connects
	}
}

// loadShards reads the index shards whose contents are not known yet, up
// to the first that cannot be read: the channels named there that are not
// in alive lose their snapshot. alive nil lists the application's
// channels first.
func (st *snapStore) loadShards(alive []asterisk.ChannelID) {
	st.init()
	e := st.e
	if len(st.known) == snapIndexShards || !e.connected {
		return
	}
	st.loaded = true
	if alive == nil {
		ctx, cancel := e.command()
		app, err := e.port.Application(ctx)
		cancel()
		if err != nil {
			st.later()
			return
		}
		alive = app.Channels
	}
	var gone []asterisk.ChannelID
	for n := range snapIndexShards {
		if st.known[n] {
			continue
		}
		ctx, cancel := e.command()
		v, err := e.port.GlobalVariable(ctx, snapIndexVar(n))
		cancel()
		if err != nil {
			e.log.Warn("could not read the index of the adoption snapshots; it is read again later", "shard", n, "err", err)
			st.later()
			break
		}
		st.known[n] = true
		for _, id := range strings.Split(v, ",") {
			ch := asterisk.ChannelID(id)
			if id == "" || !snapKey.MatchString(id) {
				continue
			}
			if !st.index[ch] {
				st.index[ch] = true
			}
			if !slices.Contains(alive, ch) {
				gone = append(gone, ch)
			}
		}
	}
	st.next()
	st.drop(gone)
}

// drop removes the snapshots of channels that are gone, and the bridges those
// name that are empty now: everybody hung up while no server ran. Asterisk
// lists no empty bridge for the application, so no other clean-up finds them
// (#3324). A snapshot Asterisk does not tell goes unread.
func (st *snapStore) drop(gone []asterisk.ChannelID) {
	e := st.e
	forget := func() {
		for _, id := range gone {
			delete(st.dropping, id)
			st.put(nil, id, "")
		}
		st.next()
	}
	if len(gone) == 0 || e.theirs {
		// Another client had the application: the bridges may be its calls'
		forget()
		return
	}
	if st.dropping == nil {
		st.dropping = map[asterisk.ChannelID]bool{}
	}
	for _, id := range gone {
		st.dropping[id] = true
	}
	calls, timeout := map[asterisk.BridgeID]string{}, e.cfg.CommandTimeout
	e.besideFor(dropTime, func(ctx context.Context, p asterisk.Port) error {
		// Each question has the time of any other, and the first one without an
		// answer is the last
		for _, id := range gone {
			ctx, cancel := context.WithTimeout(ctx, timeout)
			v, err := p.GlobalVariable(ctx, SnapshotVar(id))
			cancel()
			if silence(err) {
				return err
			}
			var s adoptSnapshot
			if err != nil || v == "" || json.Unmarshal([]byte(v), &s) != nil {
				continue
			}
			for _, b := range append([]string{s.Bridge, s.HoldBridge}, s.Bridges...) {
				if b != "" {
					calls[asterisk.BridgeID(b)] = s.Call
				}
			}
		}
		for b := range calls {
			ctx, cancel := context.WithTimeout(ctx, timeout)
			br, err := p.Bridge(ctx, b)
			cancel()
			if silence(err) {
				return err
			}
			if err != nil || len(br.Channels) > 0 {
				delete(calls, b)
			}
		}
		return nil
	}, func(err error) {
		forget()
		if err == nil && len(calls) > 0 {
			e.after(e.cfg.OrphanGrace, func() { e.endEmpty(calls) })
		}
	})
}

// dropTime is how long the snapshots of gone channels may take to read.
const dropTime = 30 * time.Second

// endEmpty destroys bridges of calls that are over, unless somebody has them
// or is in them again. Asterisk is asked beside the loop, so no call waits for
// it, and the first question without an answer is the last.
func (e *Engine) endEmpty(calls map[asterisk.BridgeID]string) {
	if !e.connected || e.theirs {
		return
	}
	var empty []asterisk.BridgeID
	for id, call := range calls {
		if _, ok := e.bridges[id]; ok || e.calls[call] != nil || e.heldBridges[id] || e.confBridge(id) || e.discordBridge(id) {
			continue
		}
		empty = append(empty, id)
	}
	if len(empty) == 0 {
		return
	}
	timeout := e.cfg.CommandTimeout
	e.besideFor(dropTime, func(ctx context.Context, p asterisk.Port) error {
		for _, id := range empty {
			ctx, cancel := context.WithTimeout(ctx, timeout)
			br, err := p.Bridge(ctx, id)
			if err == nil && len(br.Channels) == 0 {
				err = p.DestroyBridge(ctx, id)
			}
			cancel()
			if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
				return fmt.Errorf("bridge %s: %w", id, err)
			}
		}
		return nil
	}, func(err error) {
		if err != nil {
			e.log.Warn("could not remove the empty bridges of calls that are over", "err", err)
		}
	})
}

// read returns the snapshot kept for a channel: the global variable, or,
// when an older version may have run (legacy), the channel variable it
// wrote, which is cleared then. A channel whose read found a value is in
// the index from now on. The error is that Asterisk gave no answer.
func (st *snapStore) read(id asterisk.ChannelID) (string, error) {
	e := st.e
	ctx, cancel := e.command()
	v, err := e.port.GlobalVariable(ctx, SnapshotVar(id))
	cancel()
	if silence(err) {
		return "", err
	}
	if err == nil && v != "" {
		st.mark(id)
		return v, nil
	}
	if !st.legacy {
		return "", nil
	}
	ctx, cancel = e.command()
	v, err = e.port.Variable(ctx, id, AdoptVar)
	cancel()
	if silence(err) {
		return "", err
	}
	if err != nil || v == "" {
		return "", nil
	}
	e.writesOut.Add(1)
	port, parent, timeout := e.port, e.runCtx, e.cfg.CommandTimeout
	go func() {
		defer e.writesOut.Add(-1)
		ctx, cancel := context.WithTimeout(parent, timeout)
		defer cancel()
		if err := port.SetVariable(ctx, id, AdoptVar, ""); err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			e.log.Warn("could not clear an old adoption snapshot", "channel", id, "err", err)
		}
	}()
	return v, nil
}

// sweep removes the snapshots of channels that are there and that no call
// took over or holds, after the adoption. One that may still turn out to be an
// ordinary call's keeps its own.
func (st *snapStore) sweep() {
	for id := range st.index {
		if st.e.unknownChannel(id) && !st.e.unmarked[id] && !st.dropping[id] {
			st.put(nil, id, "")
		}
	}
	st.next()
}
