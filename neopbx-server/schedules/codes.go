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

// The feature codes of a schedule with a code: a person whose role may
// switch office hours by hand (officehours.override in the schedule's
// department) dials them from their own phone.
const (
	CodeOpen   = "*31*" // open now, until taken back
	CodeClosed = "*32*" // closed now, until taken back
	CodeResume = "*33*" // follow the schedule again
)

// KindOverride is the destination kind of a feature code. Its id is
// "<schedule id>:<open|closed|resume>".
const KindOverride engine.DestinationKind = "schedule_override"

// SegmentOverride is the journal segment of a feature code: its target
// is the schedule, its result what it did or "refused".
const SegmentOverride = "schedule_override"

// CodeNumbers returns the numbers of the feature codes of the schedules
// that have a code, for the engine's directory.
func CodeNumbers(list []Schedule) map[string]engine.Ref {
	out := map[string]engine.Ref{}
	for _, x := range list {
		if x.Code == "" {
			continue
		}
		id := strconv.FormatInt(x.ID, 10)
		out[CodeOpen+x.Code] = engine.Ref{Kind: KindOverride, ID: id + ":open"}
		out[CodeClosed+x.Code] = engine.Ref{Kind: KindOverride, ID: id + ":closed"}
		out[CodeResume+x.Code] = engine.Ref{Kind: KindOverride, ID: id + ":resume"}
	}
	return out
}

// OverrideResolver is the engine's resolver of KindOverride.
type OverrideResolver struct {
	DB    *store.DB
	Store *Store
	// Changed runs after an override was saved (calling.Store.Changed).
	Changed func()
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
}

func (a *overrideApp) Name() string { return "schedule_override" }

// Enter checks who called, saves the override and ends the call: answered
// when it was done, refused (cause 21) when the caller may not.
func (a *overrideApp) Enter(c *engine.Call) {
	c.OpenSegment(SegmentOverride, engine.Ref{Kind: engine.DestinationSchedule, ID: strconv.FormatInt(a.id, 10)})
	if c.HandedOn() {
		// Someone else put the call here: nothing changes (P147a).
		c.CloseSegmentWith("refused", "")
		c.RefuseNotFromThisCall()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.save(ctx, c); err != nil {
		c.Logger().Warn("a feature code of office hours was refused", "schedule", a.id, "err", err)
		c.CloseSegmentWith("refused", "")
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseRejected)
		return
	}
	if a.r.Changed != nil {
		a.r.Changed()
	}
	c.CloseSegmentWith(a.action, "")
	if err := c.Answer(); err != nil {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	c.End(engine.OutcomeAnswered, engine.EndedBySystem, asterisk.CauseNormal)
}

var errNotAllowed = errors.New("the caller may not switch these office hours")

func (a *overrideApp) save(ctx context.Context, c *engine.Call) error {
	rec := c.Record()
	// The extension whose own phone dialled the code, on a call that
	// came here directly (P147a)
	ext, err := strconv.ParseInt(c.DialledBy(), 10, 64)
	if err != nil || rec.Direction != engine.DirectionInternal {
		return errNotAllowed
	}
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
func (a *overrideApp) Leave(*engine.Call)                              {}
