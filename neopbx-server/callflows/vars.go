package callflows

import (
	"context"
	"database/sql"
	"errors"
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
// without any of it in Asterisk. The values are JSON of the flow's
// variables; a store seals them.
type VarStore interface {
	SaveVars(ctx context.Context, callID string, vars []byte) error
	// LoadVars answers ok false when the call has none.
	LoadVars(ctx context.Context, callID string) (vars []byte, ok bool, err error)
	DeleteVars(ctx context.Context, callID string) error
	// CallsWithVars lists the calls that have variables kept.
	CallsWithVars(ctx context.Context) ([]string, error)
}

// VarsPurpose is the purpose of the key the variables are sealed with.
const VarsPurpose = "neopbx call flow variables"

// varsTimeout is how long a write or read of the variables may take; the
// engine's loop waits for it.
const varsTimeout = 2 * time.Second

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
		return nil, false, err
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

// SweepVars removes the variables of calls that are gone: live answers
// which calls the engine still has. The server runs it a while after a
// start, once the engine took over the calls it could.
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
// from the engine's first connect to Asterisk: the variables of calls that
// were in a flow when the server stopped and that the engine did not take
// over go then. It may be called from any goroutine.
func (r *Runtime) SweepVarsAfterStart(ctx context.Context, eng *engine.Engine, delay time.Duration) error {
	if r.Vars == nil {
		return nil
	}
	var once sync.Once
	return eng.Exec(ctx, func() {
		eng.OnConnect(func() {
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
				})
			})
		})
	})
}
