package callflows

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// VarStore keeps the variables of the calls in flows in the server's own
// database while they are in a flow, so a call that holds what the caller
// entered or what a request returned goes on across a restart (#2016)
// without any of it in Asterisk. A store seals what it keeps.
type VarStore interface {
	SaveVars(ctx context.Context, callID string, vars []byte) error
	// LoadVars answers ok false when the call has none, and an error
	// that is ErrVarsUnreadable when its row cannot be opened.
	LoadVars(ctx context.Context, callID string) (vars []byte, ok bool, err error)
	DeleteVars(ctx context.Context, callID string) error
	// CallsWithVars lists the calls that have variables kept.
	CallsWithVars(ctx context.Context) ([]string, error)
}

// ErrVarsUnreadable is a kept row that cannot be opened: its seal is
// broken, or it was sealed with another server secret.
var ErrVarsUnreadable = errors.New("the kept variables cannot be opened")

// VarsPurpose is the purpose of the key the variables are sealed with.
const VarsPurpose = "neopbx call flow variables"

// varsTimeout is how long a write, a removal or the reading of the rows
// may take. They run beside the engine loop.
const varsTimeout = 10 * time.Second

// takeoverMaxStored is the most the variables may take in the store: a
// flow that holds more is not handed over. Nothing is cut.
const takeoverMaxStored = 64 << 10

// DBVars is the VarStore of the server: table callflow_vars, each row
// sealed with the server secret as the flows' secrets are.
type DBVars struct {
	db     store.Querier
	sealer *auth.Sealer
}

// NewDBVars makes the VarStore on db.
func NewDBVars(db store.Querier, serverSecret string) (*DBVars, error) {
	s, err := auth.NewSealerFor(serverSecret, VarsPurpose)
	if err != nil {
		return nil, err
	}
	return &DBVars{db: db, sealer: s}, nil
}

// SaveVars writes a call's variables, sealed.
func (d *DBVars) SaveVars(ctx context.Context, callID string, vars []byte) error {
	sealed, err := d.sealer.Seal(string(vars))
	if err != nil {
		return err
	}
	_, err = d.db.Exec(ctx, `INSERT INTO callflow_vars (call_id, sealed, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (call_id) DO UPDATE SET sealed = excluded.sealed, updated_at = excluded.updated_at`,
		callID, sealed, store.TimeValue(time.Now()))
	return err
}

// LoadVars reads a call's variables.
func (d *DBVars) LoadVars(ctx context.Context, callID string) ([]byte, bool, error) {
	var sealed string
	err := d.db.QueryRow(ctx, `SELECT sealed FROM callflow_vars WHERE call_id = ?`, callID).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	plain, err := d.sealer.Open(sealed)
	if err != nil {
		return nil, false, fmt.Errorf("%w: %v", ErrVarsUnreadable, err)
	}
	return []byte(plain), true, nil
}

// DeleteVars removes a call's variables.
func (d *DBVars) DeleteVars(ctx context.Context, callID string) error {
	_, err := d.db.Exec(ctx, `DELETE FROM callflow_vars WHERE call_id = ?`, callID)
	return err
}

// CallsWithVars lists the calls whose variables are kept.
func (d *DBVars) CallsWithVars(ctx context.Context) ([]string, error) {
	rows, err := d.db.Query(ctx, `SELECT call_id FROM callflow_vars`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// keptVars is a row: the flow's variables and their version, which the
// call's snapshot names. A row whose version differs from the snapshot's
// is from another step and is not used.
type keptVars struct {
	Seq  int             `json:"seq"`
	Vars json.RawMessage `json:"vars"`
}

// varsRow is a row read at the start: what it holds, or why it cannot be
// used.
type varsRow struct {
	kept keptVars
	err  error
}

// varsState is the Runtime's side of Vars: the rows read once at the
// start for the takeovers, and the writes and removals that run beside
// the engine loop, one at a time per call, the latest winning.
type varsState struct {
	mu      sync.Mutex
	rows    map[string]varsRow
	loaded  bool
	loading bool
	ops     map[string]*varsOp
	busy    map[string]bool
	// out counts the writers and readers beside the loop; idle tells
	// waitVars when it is back at 0.
	out  int
	idle *sync.Cond
}

// varsOp is a queued write (data) or removal (data nil) of a call's row;
// done runs in the engine loop once it is through. A later op replaces
// one that has not started, whose done then never runs.
type varsOp struct {
	eng  *engine.Engine
	data []byte
	done func(err error)
}

// PreloadVars reads every kept row once, beside the engine loop, before
// the engine takes calls over: a takeover then finds its call's row
// without asking the database in the loop. The server calls it before
// the engine starts; a takeover that comes before the rows are read
// waits (ErrNotReady) while they are read.
func (r *Runtime) PreloadVars(ctx context.Context) error {
	if r.Vars == nil {
		return nil
	}
	rows, err := r.readVars(ctx)
	r.vs.mu.Lock()
	defer r.vs.mu.Unlock()
	if err != nil {
		return err
	}
	r.vs.rows, r.vs.loaded = rows, true
	return nil
}

func (r *Runtime) readVars(ctx context.Context) (map[string]varsRow, error) {
	ids, err := r.Vars.CallsWithVars(ctx)
	if err != nil {
		return nil, err
	}
	rows := map[string]varsRow{}
	for _, id := range ids {
		b, ok, err := r.Vars.LoadVars(ctx, id)
		switch {
		case errors.Is(err, ErrVarsUnreadable):
			rows[id] = varsRow{err: err}
			continue
		case err != nil:
			return nil, err
		case !ok:
			continue
		}
		var k keptVars
		if err := json.Unmarshal(b, &k); err != nil || k.Seq <= 0 {
			rows[id] = varsRow{err: fmt.Errorf("%w: not a row of this version", ErrVarsUnreadable)}
			continue
		}
		rows[id] = varsRow{kept: k}
	}
	return rows, nil
}

// varsReady reports whether the kept rows were read for the takeovers,
// and starts reading them when not.
func (r *Runtime) varsReady() bool {
	if r.Vars == nil {
		return true
	}
	r.vs.mu.Lock()
	defer r.vs.mu.Unlock()
	if r.vs.loaded {
		return true
	}
	if !r.vs.loading {
		r.vs.loading = true
		r.vs.out++
		go func() {
			defer r.varsDone()
			ctx, cancel := context.WithTimeout(context.Background(), varsTimeout)
			defer cancel()
			err := r.PreloadVars(ctx)
			r.vs.mu.Lock()
			r.vs.loading = false
			r.vs.mu.Unlock()
			if err != nil {
				slog.Warn("call flows: could not read the kept variables; the takeover tries again", "err", err)
			}
		}()
	}
	return false
}

// takeVars hands a takeover its call's row, once.
func (r *Runtime) takeVars(callID string) (varsRow, bool) {
	r.vs.mu.Lock()
	defer r.vs.mu.Unlock()
	row, ok := r.vs.rows[callID]
	delete(r.vs.rows, callID)
	return row, ok
}

// queueVars writes (data) or removes (nil) a call's row beside the engine
// loop. done, if any, runs in the loop once the store answered.
func (r *Runtime) queueVars(eng *engine.Engine, callID string, data []byte, done func(err error)) {
	r.vs.mu.Lock()
	if r.vs.ops == nil {
		r.vs.ops, r.vs.busy = map[string]*varsOp{}, map[string]bool{}
	}
	r.vs.ops[callID] = &varsOp{eng: eng, data: data, done: done}
	if r.vs.busy[callID] {
		r.vs.mu.Unlock()
		return
	}
	r.vs.busy[callID] = true
	r.vs.out++
	r.vs.mu.Unlock()
	go r.writeVars(callID)
}

func (r *Runtime) writeVars(callID string) {
	defer r.varsDone()
	for {
		r.vs.mu.Lock()
		op := r.vs.ops[callID]
		if op == nil {
			delete(r.vs.busy, callID)
			r.vs.mu.Unlock()
			return
		}
		delete(r.vs.ops, callID)
		r.vs.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), varsTimeout)
		var err error
		if op.data == nil {
			err = r.Vars.DeleteVars(ctx, callID)
		} else {
			err = r.Vars.SaveVars(ctx, callID, op.data)
		}
		cancel()
		if op.done != nil && op.eng != nil {
			done := op.done
			_ = op.eng.Exec(context.Background(), func() { done(err) })
		} else if err != nil {
			slog.Warn("call flows: could not write the kept variables", "err", err)
		}
	}
}

func (r *Runtime) varsDone() {
	r.vs.mu.Lock()
	defer r.vs.mu.Unlock()
	r.vs.out--
	if r.vs.out == 0 && r.vs.idle != nil {
		r.vs.idle.Broadcast()
	}
}

// waitVars waits until no write or read of the variables is out.
func (r *Runtime) waitVars() {
	r.vs.mu.Lock()
	defer r.vs.mu.Unlock()
	if r.vs.idle == nil {
		r.vs.idle = sync.NewCond(&r.vs.mu)
	}
	for r.vs.out > 0 {
		r.vs.idle.Wait()
	}
}

// SweepVars removes the variables of calls that are gone: live answers
// which calls the engine still has.
func (r *Runtime) SweepVars(ctx context.Context, live func(ctx context.Context) (map[string]bool, error)) error {
	if r.Vars == nil {
		return nil
	}
	ids, err := r.Vars.CallsWithVars(ctx)
	if err != nil || len(ids) == 0 {
		return err
	}
	calls, err := live(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if !calls[id] {
			if err := r.Vars.DeleteVars(ctx, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// VarsSweepDelay is how long after the engine's first connect the server
// sweeps the variables of calls it did not take over: longer than a
// takeover may wait for destinations that are not ready.
const VarsSweepDelay = time.Minute

// SweepVarsAfterStart arranges the sweep of SweepVars once, after delay
// from the engine's first connect to Asterisk, or from now when that was
// before: the variables of calls that were in a flow when the
// server stopped and that the engine did not take over go then. It may
// be called from any goroutine.
func (r *Runtime) SweepVarsAfterStart(ctx context.Context, eng *engine.Engine, delay time.Duration) error {
	if r.Vars == nil {
		return nil
	}
	var once sync.Once
	arm := func() {
		once.Do(func() {
			time.AfterFunc(delay, func() {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				err := r.SweepVars(ctx, func(ctx context.Context) (map[string]bool, error) {
					list, err := eng.Calls(ctx)
					if err != nil {
						return nil, err
					}
					live := map[string]bool{}
					for _, c := range list {
						live[c.ID] = true
					}
					return live, nil
				})
				if err != nil {
					slog.Warn("call flows: could not sweep the variables of ended calls", "err", err)
				}
				// Rows read at the start that no takeover took are gone now
				r.vs.mu.Lock()
				r.vs.rows = nil
				r.vs.mu.Unlock()
			})
		})
	}
	return eng.Exec(ctx, func() {
		eng.OnConnect(arm)
		if eng.Adopted() {
			arm()
		}
	})
}
