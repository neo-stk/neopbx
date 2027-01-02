package supervisor

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/monitor"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// The reasons MayListen refuses.
var (
	ErrEmergency  = errors.New("supervisor: an emergency call is never listened to")
	ErrNotAllowed = errors.New("supervisor: not allowed to listen to this call")
)

// MayListen decides whether the extension supervisorExt may listen to the
// party of a call: never on an emergency call; with call.listen in the
// department of the party's extension; or as a supervisor of a queue the
// call went through when the party is an agent of that queue. g are the
// grants of the person who asks; nil loads those of the account the
// extension belongs to (a dial code).
func MayListen(ctx context.Context, q store.Querier, g *access.Grants, supervisorExt int64, t engine.Target) error {
	if t.Emergency {
		return ErrEmergency
	}
	party, err := strconv.ParseInt(t.Party.ExtensionID, 10, 64)
	if err != nil {
		return ErrNotAllowed
	}
	var dept int64
	err = q.QueryRow(ctx, `SELECT department_id FROM extensions WHERE id = ?`, party).Scan(&dept)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotAllowed
	}
	if err != nil {
		return err
	}
	if g == nil {
		var account sql.NullInt64
		err := q.QueryRow(ctx, `SELECT account_id FROM extensions WHERE id = ?`, supervisorExt).Scan(&account)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if account.Valid {
			if g, err = access.Load(ctx, q, account.Int64); err != nil && !errors.Is(err, access.ErrNoAccount) {
				return err
			}
		}
	}
	if g != nil && g.HasIn("call.listen", dept) {
		return nil
	}
	for _, qs := range t.Queues {
		queue, err := strconv.ParseInt(qs, 10, 64)
		if err != nil {
			continue
		}
		sup, err := Supervises(ctx, q, supervisorExt, queue)
		if err != nil {
			return err
		}
		if !sup {
			continue
		}
		agent, err := IsAgent(ctx, q, party, queue)
		if err != nil {
			return err
		}
		if agent {
			return nil
		}
	}
	return ErrNotAllowed
}

// Service ties the listen-in sessions to the store: it answers the
// engine's permission checks, plays the prompts, reads the tone setting
// and writes an audit entry for every session that starts, changes, ends
// or is refused.
type Service struct {
	DB      *store.DB
	Monitor *monitor.Service

	changes chan monitor.Change
	tone    chan bool
	toneNow bool
}

// New makes the service. voice may be nil: refusals then only hang up.
// language gives the server's default language.
func New(db *store.DB, voice *prompts.Library, language func() string) *Service {
	s := &Service{DB: db, changes: make(chan monitor.Change, 1024), tone: make(chan bool, 1)}
	opts := monitor.Options{
		Authorize: func(ctx context.Context, sup string, t engine.Target) error {
			id, err := strconv.ParseInt(sup, 10, 64)
			if err != nil {
				return ErrNotAllowed
			}
			return MayListen(ctx, db, nil, id, t)
		},
		Record: s.record,
		Tone:   s.Tone,
	}
	if voice != nil {
		opts.Media = func(c *engine.Call, key string) []string {
			p := prompts.Player{Library: voice, Languages: prompts.Languages(c.StringValue(engine.ValueLanguage), "", "", language()),
				Department: c.DepartmentID()}
			media, err := p.Media(prompts.Say(key, nil))
			if err != nil {
				return nil
			}
			return media
		}
	}
	s.Monitor = monitor.New(opts)
	if set, err := LoadSettings(context.Background(), db); err == nil {
		s.toneNow = set.Tone
	}
	return s
}

// Tone reports whether the parties hear a tone. It answers from memory,
// because the engine asks from its loop.
func (s *Service) Tone() bool {
	select {
	case v := <-s.tone:
		s.toneNow = v
	default:
	}
	return s.toneNow
}

// SetTone tells the service the tone setting changed.
func (s *Service) SetTone(on bool) {
	select {
	case <-s.tone:
	default:
	}
	s.tone <- on
}

// record queues a change for Run. It never blocks.
func (s *Service) record(c monitor.Change) {
	select {
	case s.changes <- c:
	default:
		logging.Logf("monitor", "WARN: dropped the audit entry of a listen-in session %s", c.Session.CallID)
	}
}

// Run writes the audit entries until ctx ends.
func (s *Service) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case c := <-s.changes:
			if err := s.write(ctx, c); err != nil {
				logging.Logf("monitor", "WARN: could not write the audit entry of a listen-in session: %v", err)
			}
		}
	}
}

// Flush writes what is queued now, for tests.
func (s *Service) Flush(ctx context.Context) error {
	for {
		select {
		case c := <-s.changes:
			if err := s.write(ctx, c); err != nil {
				return err
			}
		default:
			return nil
		}
	}
}

func (s *Service) write(ctx context.Context, c monitor.Change) error {
	actor := auditlog.Actor{Via: auditlog.ViaSystem}
	if ext, err := strconv.ParseInt(c.Session.SupervisorExtensionID, 10, 64); err == nil {
		var id sql.NullInt64
		var name sql.NullString
		err := s.DB.QueryRow(ctx, `SELECT a.id, a.username FROM extensions e JOIN accounts a ON a.id = e.account_id WHERE e.id = ?`, ext).Scan(&id, &name)
		if err == nil && id.Valid {
			actor.ID, actor.Name = id.Int64, name.String
		}
	}
	dept, _ := strconv.ParseInt(c.Session.DepartmentID, 10, 64)
	details := map[string]any{
		"supervisor_extension_id": c.Session.SupervisorExtensionID,
		"extension_id":            c.Session.TargetExtensionID,
		"monitor_call_id":         c.Session.CallID,
		"mode":                    string(c.Session.Mode),
		"source":                  c.Session.Source,
		"at":                      c.At.UTC().Format(time.RFC3339Nano),
	}
	e := auditlog.Entry{TargetType: "call", TargetID: c.Session.TargetCallID, DepartmentID: dept, Details: details}
	switch c.Kind {
	case "started":
		e.Action = "call.monitor_started"
	case "mode_changed":
		e.Action = "call.monitor_mode_changed"
		details["from"] = string(c.From)
	case "ended":
		e.Action = "call.monitor_ended"
	case "refused":
		e.Action = "call.monitor_refused"
		details["reason"] = c.Reason
	default:
		return nil
	}
	return s.DB.InTx(ctx, func(tx *store.Tx) error { return auditlog.Write(ctx, tx, actor, e) })
}
