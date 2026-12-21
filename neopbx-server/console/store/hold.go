package store

import (
	"context"
	"database/sql"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// On SQLite the server writes through one connection, and the file has
// one writer at a time: while a statement or transaction holds it, every
// other write waits. A hold longer than holdWarnAfter is logged with the
// code that started it, once when it passes the limit and once when it
// ends. The log tells apart the time the hold waited for the file's write
// lock, which another connection to the file held (another process, or a
// tool on the same file), from the time its own statements ran (#2462).
var holdWarnAfter = 5 * time.Second

// storePackage prefixes the functions of this package in a stack.
const storePackage = "github.com/neodeskapp/neopbx/neopbx-server/console/store."

// hold is a watched hold of the write connection.
type hold struct {
	what, caller string
	start        time.Time
	timer        *time.Timer

	mu sync.Mutex
	// waiting is set while the hold waits for the file's write lock;
	// lockWait is how long it waited.
	waiting  bool
	lockWait time.Duration
}

// watchHold starts watching a hold of the write connection; end ends it.
// what names the kind of hold (a transaction, a statement). A hold that
// takes the file's write lock first calls lockStarts before and locked
// after. It returns nil on PostgreSQL; the methods take nil.
func (d *DB) watchHold(what string) *hold {
	if d.dialect != SQLite {
		return nil
	}
	var pcs [16]uintptr
	n := runtime.Callers(2, pcs[:])
	h := &hold{what: what, caller: holdCaller(pcs[:n]), start: time.Now()}
	h.timer = time.AfterFunc(holdWarnAfter, func() {
		h.mu.Lock()
		waiting := h.waiting
		h.mu.Unlock()
		if waiting {
			logging.Logf(logComponent, "WARN: %s from %s has waited %s for the database file's write lock, which another connection to the file holds; the other writes wait",
				h.what, h.caller, holdWarnAfter)
			return
		}
		logging.Logf(logComponent, "WARN: %s from %s has held the write connection for %s; the other writes wait",
			h.what, h.caller, holdWarnAfter)
	})
	return h
}

func (h *hold) lockStarts() {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.waiting = true
	h.mu.Unlock()
}

func (h *hold) locked(since time.Time) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.waiting, h.lockWait = false, time.Since(since)
	h.mu.Unlock()
}

func (h *hold) end() {
	if h == nil || h.timer.Stop() {
		return
	}
	total := time.Since(h.start)
	h.mu.Lock()
	wait := h.lockWait
	h.mu.Unlock()
	if wait < time.Millisecond {
		logging.Logf(logComponent, "WARN: %s from %s held the write connection for %s",
			h.what, h.caller, total.Round(time.Millisecond))
		return
	}
	logging.Logf(logComponent, "WARN: %s from %s held the write connection for %s: %s waiting for the database file's write lock, which another connection to the file held, and %s running",
		h.what, h.caller, total.Round(time.Millisecond), wait.Round(time.Millisecond), (total - wait).Round(time.Millisecond))
}

// beginWrite begins a transaction on conn, a connection of the SQLite
// write handle, whose BEGIN IMMEDIATE waits for the file's write lock,
// and tells h how long it waited.
func beginWrite(ctx context.Context, conn *sql.Conn, h *hold) (*sql.Tx, error) {
	h.lockStarts()
	start := time.Now()
	tx, err := conn.BeginTx(ctx, nil)
	h.locked(start)
	return tx, err
}

// inWrite runs fn in a transaction of its own on a connection of the
// SQLite write handle, watched as what: a single write that would
// otherwise wait for the file's lock inside its own run.
func (d *DB) inWrite(ctx context.Context, what string, fn func(tx *sql.Tx) error) error {
	conn, err := d.write.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	h := d.watchHold(what)
	defer h.end()
	tx, err := beginWrite(ctx, conn, h)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// isWrite reports whether query is a plain INSERT, UPDATE, DELETE or
// REPLACE, which runs the same in a transaction of its own. Others
// (PRAGMA, VACUUM, CREATE) run as they are.
func isWrite(query string) bool {
	q := strings.TrimSpace(query)
	for _, k := range []string{"INSERT", "UPDATE", "DELETE", "REPLACE"} {
		if len(q) > len(k) && strings.EqualFold(q[:len(k)], k) && (q[len(k)] == ' ' || q[len(k)] == '\n' || q[len(k)] == '\t') {
			return true
		}
	}
	return false
}

// holdCaller names the first function outside this package in pcs, with
// its file and line.
func holdCaller(pcs []uintptr) string {
	frames := runtime.CallersFrames(pcs)
	for {
		f, more := frames.Next()
		if !strings.HasPrefix(f.Function, storePackage) || strings.HasSuffix(f.File, "_test.go") {
			return shortFunction(f.Function) + " (" + shortFile(f.File) + ":" + strconv.Itoa(f.Line) + ")"
		}
		if !more {
			return "an unknown caller"
		}
	}
}

// shortFunction drops the module path: console/routes/extensions.(*Store).Save.
func shortFunction(name string) string {
	return strings.TrimPrefix(name, "github.com/neodeskapp/neopbx/neopbx-server/")
}

// shortFile keeps the folder and the name of a source file.
func shortFile(path string) string {
	if i := strings.LastIndexByte(path, '/'); i > 0 {
		if j := strings.LastIndexByte(path[:i], '/'); j >= 0 {
			return path[j+1:]
		}
	}
	return path
}
