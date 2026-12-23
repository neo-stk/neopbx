package schedules

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The dial codes of a schedule with a code: a person whose role may
// switch office hours by hand (officehours.override in the schedule's
// department) dials one and the schedule's code from their own phone.
// They are rows of the dial code table (#395, P121), with these features
// and defaults.
const (
	FeatureOpen   = "officehours.open"   // open now, until taken back
	FeatureClosed = "officehours.closed" // closed now, until taken back
	FeatureResume = "officehours.resume" // follow the schedule again

	DefaultCodeOpen   = "*51*"
	DefaultCodeClosed = "*52*"
	DefaultCodeResume = "*53*"
)

// OverrideCodes are the dial codes of office hours that are switched on;
// "" is a code that is off.
type OverrideCodes struct {
	Open, Closed, Resume string
}

// ReadOverrideCodes reads the codes of office hours from the dial code
// table.
func ReadOverrideCodes(ctx context.Context, q store.Querier) (OverrideCodes, error) {
	var out OverrideCodes
	rows, err := q.Query(ctx, `SELECT feature, code FROM feature_codes WHERE enabled = 1 AND feature IN (?, ?, ?)`,
		FeatureOpen, FeatureClosed, FeatureResume)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var feature, code string
		if err := rows.Scan(&feature, &code); err != nil {
			return out, err
		}
		switch feature {
		case FeatureOpen:
			out.Open = code
		case FeatureClosed:
			out.Closed = code
		case FeatureResume:
			out.Resume = code
		}
	}
	return out, rows.Err()
}

// KindOverride is the destination kind of a feature code. Its id is
// "<schedule id>:<open|closed|resume>".
const KindOverride engine.DestinationKind = "schedule_override"

// SegmentOverride is the journal segment of a feature code: its target
// is the schedule, its result what it did or "refused".
const SegmentOverride = "schedule_override"

// CodeNumbers returns the numbers of the dial codes of the schedules that
// have a code, for the engine's directory.
func CodeNumbers(list []Schedule, codes OverrideCodes) map[string]engine.Ref {
	out := map[string]engine.Ref{}
	for _, x := range list {
		if x.Code == "" {
			continue
		}
		id := strconv.FormatInt(x.ID, 10)
		for _, c := range []struct{ code, action string }{{codes.Open, "open"}, {codes.Closed, "closed"}, {codes.Resume, "resume"}} {
			if c.code != "" {
				out[c.code+x.Code] = engine.Ref{Kind: KindOverride, ID: id + ":" + c.action}
			}
		}
	}
	return out
}

// OverrideResolver is the engine's resolver of KindOverride.
type OverrideResolver struct {
	DB    *store.DB
	Store *Store
	// Changed runs after an override was saved (calling.Store.Changed).
	Changed func()
	// last is closed once the last code dialled for a schedule, and all
	// before it, are done with the database. Only the engine's step touches it.
	last map[int64]chan struct{}
}

// inOrder makes saves of one schedule run one after the other, in the order
// the codes were dialled: the last one dialled is the one that holds. It is
// called in the engine's step; what it returns runs save beside it.
func (r *OverrideResolver) inOrder(id int64, save func(ctx context.Context) error) func(ctx context.Context) error {
	before, mine := r.last[id], make(chan struct{})
	if r.last == nil {
		r.last = map[int64]chan struct{}{}
	}
	r.last[id] = mine
	return func(ctx context.Context) error {
		if before != nil {
			select {
			case <-before:
			case <-ctx.Done():
				// Whoever comes next waits for the earlier ones all the same
				go func() { <-before; close(mine) }()
				return ctx.Err()
			}
		}
		defer close(mine)
		return save(ctx)
	}
}

// Resolve makes the application of a feature code.
func (r *OverrideResolver) Resolve(_ *engine.Call, ref engine.Ref) (engine.Application, error) {
	id, action, ok := strings.Cut(ref.ID, ":")
	n, err := strconv.ParseInt(id, 10, 64)
	if !ok || err != nil || (action != "open" && action != "closed" && action != "resume") {
		return nil, ErrNotFound
	}
	return &overrideApp{r: r, id: n, action: action}, nil
}

type overrideApp struct {
	r      *OverrideResolver
	id     int64
	action string
	// left: another application has the call now
	left bool
}

func (a *overrideApp) Name() string { return "schedule_override" }

// saveTimeout bounds how long a feature code waits for the database.
const saveTimeout = 5 * time.Second

// Enter checks who called, saves the override and ends the call: answered
// when it was done, refused (cause 21) when the caller may not. The database
// is asked beside the engine's step, so a slow disk holds up no other call
// (#2835); the code answers once the change is saved.
func (a *overrideApp) Enter(c *engine.Call) {
	c.OpenSegment(SegmentOverride, engine.Ref{Kind: engine.DestinationSchedule, ID: strconv.FormatInt(a.id, 10)})
	if c.HandedOn() {
		// Someone else put the call here: nothing changes (P147a).
		c.CloseSegmentWith("refused", "")
		c.RefuseNotFromThisCall()
		return
	}
	// The extension whose own phone dialled the code, on a call that
	// came here directly (P147a)
	ext, err := strconv.ParseInt(c.DialledBy(), 10, 64)
	if err != nil || c.Record().Direction != engine.DirectionInternal {
		a.done(c, errNotAllowed)
		return
	}
	c.Background(saveTimeout, a.r.inOrder(a.id, func(ctx context.Context) error {
		if err := a.save(ctx, ext); err != nil {
			return err
		}
		// Also when the caller hung up before the change was saved
		if a.r.Changed != nil {
			a.r.Changed()
		}
		return nil
	}), a.done)
}

// done answers the call, or refuses it when the change was not saved.
func (a *overrideApp) done(c *engine.Call, err error) {
	if a.left {
		return
	}
	if err != nil {
		c.Logger().Warn("a feature code of office hours was refused", "schedule", a.id, "err", err)
		c.CloseSegmentWith("refused", "")
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseRejected)
		return
	}
	c.CloseSegmentWith(a.action, "")
	if err := c.Answer(); err != nil {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	c.End(engine.OutcomeAnswered, engine.EndedBySystem, asterisk.CauseNormal)
}

var errNotAllowed = errors.New("the caller may not switch these office hours")

// save checks what the person of the extension may do and saves the change.
func (a *overrideApp) save(ctx context.Context, ext int64) error {
	x, err := Get(ctx, a.r.DB, a.id)
	if err != nil {
		return err
	}
	var account sql.NullInt64
	var number string
	if err := a.r.DB.QueryRow(ctx, `SELECT account_id, number FROM extensions WHERE id = ?`, ext).Scan(&account, &number); err != nil {
		return err
	}
	if !account.Valid {
		return errNotAllowed
	}
	g, err := access.Load(ctx, a.r.DB, account.Int64)
	if err != nil {
		return err
	}
	if !g.HasIn("officehours.override", x.DepartmentID) {
		return errNotAllowed
	}
	var username string
	if err := a.r.DB.QueryRow(ctx, `SELECT username FROM accounts WHERE id = ?`, account.Int64).Scan(&username); err != nil {
		return err
	}
	actor := auditlog.Actor{ID: account.Int64, Name: username, Via: "feature_code"}
	by := "extension " + number
	return a.r.DB.InTx(ctx, func(tx *store.Tx) error {
		if a.action == "resume" {
			if err := a.r.Store.ClearOverride(ctx, tx, a.id); err != nil {
				return err
			}
			return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "schedule.override_cleared", TargetType: "schedule",
				TargetID: strconv.FormatInt(a.id, 10), DepartmentID: x.DepartmentID, Details: map[string]any{"extension": number}})
		}
		if err := a.r.Store.SetOverride(ctx, tx, a.id, engine.HoursState(a.action), nil, by); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "schedule.override_set", TargetType: "schedule",
			TargetID: strconv.FormatInt(a.id, 10), DepartmentID: x.DepartmentID,
			Details: map[string]any{"state": a.action, "extension": number}})
	})
}

func (a *overrideApp) Event(*engine.Call, *engine.Leg, asterisk.Event) {}
func (a *overrideApp) Timer(*engine.Call, string)                      {}
func (a *overrideApp) Leave(*engine.Call)                              { a.left = true }
