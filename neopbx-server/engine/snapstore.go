package engine

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"regexp"
	"slices"
	"strings"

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
// Asterisk gives channels ("1765432100.12") and those the engine gives the
// channels it makes ("c3-2"). Nothing a phone sends goes into the name.
var snapKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// snapStore writes the snapshots and their index outside the engine's
// loop, one batch at a time. While a batch is out the next values wait per
// channel, the latest of each channel winning, so a removal is never
// dropped for a write that does not name that channel. Its fields belong
// to the loop.
type snapStore struct {
	e       *Engine
	queued  map[asterisk.ChannelID]snapEntry
	order   []asterisk.ChannelID
	writing bool
	// index holds the channels that have a snapshot, as written; dirty
	// its shards to write again.
	index map[asterisk.ChannelID]bool
	dirty map[int]bool
}

type snapEntry struct {
	value string
	// call wrote it; nil for a removal of the start's clean-up.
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

func (st *snapStore) next() {
	if st.writing || (len(st.order) == 0 && len(st.dirty) == 0) {
		return
	}
	if !st.e.connected {
		// They wait for the reconnect (ConnectionRestored)
		return
	}
	if st.index == nil {
		st.index = map[asterisk.ChannelID]bool{}
	}
	if st.dirty == nil {
		st.dirty = map[int]bool{}
	}
	batch := make([]snapWrite, 0, len(st.order))
	for _, id := range st.order {
		w := snapWrite{id: id, snapEntry: st.queued[id]}
		batch = append(batch, w)
		if has := w.value != ""; st.index[id] != has {
			if has {
				st.index[id] = true
			} else {
				delete(st.index, id)
			}
			st.dirty[snapShard(id)] = true
		}
	}
	type shardWrite struct {
		n     int
		value string
	}
	var shards []shardWrite
	for n := range st.dirty {
		shards = append(shards, shardWrite{n: n, value: st.shard(n)})
	}
	st.order, st.queued, st.dirty, st.writing = nil, nil, nil, true
	e := st.e
	e.writesOut.Add(1)
	port, parent, timeout := e.port, e.runCtx, e.cfg.CommandTimeout
	go func() {
		var failed []snapWrite
		var last error
		for _, w := range batch {
			ctx, cancel := context.WithTimeout(parent, timeout)
			err := port.SetGlobalVariable(ctx, SnapshotVar(w.id), w.value)
			cancel()
			if err != nil && w.value != "" {
				failed, last = append(failed, w), err
			}
		}
		var unwritten []int
		for _, sh := range shards {
			ctx, cancel := context.WithTimeout(parent, timeout)
			if err := port.SetGlobalVariable(ctx, snapIndexVar(sh.n), sh.value); err != nil {
				unwritten = append(unwritten, sh.n)
			}
			cancel()
		}
		if !e.post(func() {
			defer e.writesOut.Add(-1)
			for _, n := range unwritten {
				if st.dirty == nil {
					st.dirty = map[int]bool{}
				}
				st.dirty[n] = true
			}
			// Still writing: what failed waits for the next batch
			st.failed(failed, last)
			st.writing = false
			st.next()
		}) {
			e.writesOut.Add(-1)
		}
	}()
}

// failed takes a snapshot that could not be written off every channel it
// went to, unless a newer value waits there: a fresh engine must never
// take an old one. The call's next save writes anew.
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

// load reads the index a former engine left, at the first connect: the
// channels that have a snapshot. Those whose channels are gone lose it
// now.
func (st *snapStore) load(alive []asterisk.ChannelID) {
	e := st.e
	st.index = map[asterisk.ChannelID]bool{}
	for n := range snapIndexShards {
		ctx, cancel := e.command()
		v, err := e.port.GlobalVariable(ctx, snapIndexVar(n))
		cancel()
		if err != nil {
			e.log.Warn("could not read the index of the adoption snapshots", "shard", n, "err", err)
			continue
		}
		for _, id := range strings.Split(v, ",") {
			if id != "" {
				st.index[asterisk.ChannelID(id)] = true
			}
		}
	}
	for id := range st.index {
		if !slices.Contains(alive, id) {
			st.put(nil, id, "")
		}
	}
	st.next()
}

// read returns the snapshot kept for a channel: the global variable, or
// the channel variable a version up to 0.0.531 wrote, which is cleared
// then so it never comes back.
func (st *snapStore) read(id asterisk.ChannelID) string {
	e := st.e
	ctx, cancel := e.command()
	v, err := e.port.GlobalVariable(ctx, SnapshotVar(id))
	cancel()
	if err == nil && v != "" {
		return v
	}
	ctx, cancel = e.command()
	v, err = e.port.Variable(ctx, id, AdoptVar)
	cancel()
	if err != nil || v == "" {
		return ""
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
	return v
}

// sweep removes the snapshots of channels that are there and that no call
// took over or holds, after the adoption.
func (st *snapStore) sweep() {
	for id := range st.index {
		if st.e.unknownChannel(id) {
			st.put(nil, id, "")
		}
	}
	st.next()
}
