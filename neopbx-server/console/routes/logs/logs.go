// Package logs is the API of the event log and the retention of the logs
// (docs/reports.md): reading, exporting and purging the server's events,
// and how long the event log, the queue agents' states and the runs of
// scheduled reports are kept.
package logs

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/exportfile"
)

type handlers struct {
	d *kit.Deps
	a *authn.Service
}

// Register adds the routes, the housekeeping rules and the watcher that
// writes the server's events.
func Register(d *kit.Deps, a *authn.Service) {
	h := &handlers{d: d, a: a}
	view := d.RequirePermission("log.view")
	config := d.RequirePermission("server.config")
	d.Router.Get("/api/event-log", h.list, view)
	d.Router.Get("/api/event-log/export", h.export, view)
	d.Router.Delete("/api/event-log", h.purge, config, a.StepUpForSessions)
	d.Router.Get("/api/settings/logs", h.settings, view)
	d.Router.Put("/api/settings/logs", h.saveSettings, config, a.StepUpForSessions)
	if d.Store == nil {
		return
	}
	if d.Housekeeping != nil {
		for _, rule := range eventlog.Rules(d.Store) {
			d.Housekeeping.Add(rule)
		}
	}
	if d.Jobs != nil {
		w := &eventlog.Watcher{DB: d.Store, Bus: d.Bus, Certs: d.Certs, Version: d.Version,
			Authority: func(ctx context.Context) (string, time.Time, bool) {
				a, err := identity.DirectoryAuthority(ctx, d.Store)
				if err != nil || a == nil {
					return "", time.Time{}, false
				}
				return a.Host, a.NotAfter, true
			}}
		d.Job("event log", w.Run)
	}
}

// badLogFilter names the filter of f that does not read.
func badLogFilter(f eventlog.Filter) string {
	switch {
	case f.Level != "" && !slices.Contains(eventlog.Levels, f.Level):
		return "level"
	case f.Source != "" && !slices.Contains(eventlog.Sources, f.Source):
		return "source"
	case len(f.Search) > 100:
		return "search"
	}
	return ""
}

// filter reads the filters of the event log from the query.
func filter(w http.ResponseWriter, r *http.Request) (eventlog.Filter, bool) {
	q := r.URL.Query()
	f := eventlog.Filter{Level: q.Get("level"), Source: q.Get("source"), Search: q.Get("search")}
	if bad := badLogFilter(f); bad != "" {
		routeutil.BadFilter(w, r, bad)
		return f, false
	}
	for _, t := range []struct {
		name string
		to   *time.Time
	}{{"from", &f.From}, {"to", &f.To}} {
		if v := q.Get(t.name); v != "" {
			var at httpx.Time
			if err := at.UnmarshalText([]byte(v)); err != nil {
				routeutil.BadFilter(w, r, t.name)
				return f, false
			}
			*t.to = at.Time
		}
	}
	return f, true
}

// message is an event's sentence in the request language.
func message(r *http.Request, e eventlog.Event) string {
	vars := kit.Vars{}
	for k, v := range e.Details {
		vars[k] = v
	}
	return kit.T(r, eventlog.MessageKey(e.Code), vars)
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	f, ok := filter(w, r)
	if !ok {
		return
	}
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	list, total, err := eventlog.List(r.Context(), h.d.Store, f, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "event log", err)
		return
	}
	for i := range list {
		list[i].Message = message(r, list[i])
	}
	kit.OK(w, r, kit.Page[eventlog.Event]{Items: list, Total: total, Limit: limit, Offset: offset})
}

// ExportMax is the most events one export holds.
const ExportMax = 100_000

// export answers the events of the filters as a CSV file and writes the
// export to the audit log.
func (h *handlers) export(w http.ResponseWriter, r *http.Request) {
	f, ok := filter(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	list, total, err := eventlog.List(ctx, h.d.Store, f, ExportMax, 0)
	if err != nil {
		routeutil.Internal(w, r, "export event log", err)
		return
	}
	rows := make([][]string, len(list))
	for i, e := range list {
		rows[i] = []string{strconv.FormatInt(e.ID, 10), exportfile.Time(e.At.Time), e.Level, e.Source, e.Code, exportfile.Text(message(r, e))}
	}
	body, err := exportfile.CSV([]string{"id", "at", "level", "source", "code", "message"}, rows)
	if err != nil {
		routeutil.Internal(w, r, "export event log", err)
		return
	}
	if err := auditlog.Write(ctx, h.d.Store, authn.Actor(r), auditlog.Entry{Action: "event_log.exported", TargetType: "event_log",
		Details: map[string]any{"rows": len(rows), "matching": total, "level": f.Level, "source": f.Source}}); err != nil {
		routeutil.Internal(w, r, "audit export", err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+exportfile.Name("event-log", "csv", time.Now())+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}

type purged struct {
	Deleted int64 `json:"deleted"`
}

// purge deletes every event, with an audit entry that says how many.
func (h *handlers) purge(w http.ResponseWriter, r *http.Request) {
	keeping := h.a.Keeping()
	defer keeping.Done()
	if !keeping.MayKeepLess(w, r, authn.RetentionToken, authn.Keep{Name: "events", Less: true}) {
		return
	}
	ctx := r.Context()
	var n int64
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if n, err = eventlog.Purge(ctx, tx); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "event_log.purged", TargetType: "event_log",
			Details: map[string]any{"deleted": n}})
	})
	if err != nil {
		routeutil.Internal(w, r, "purge event log", err)
		return
	}
	kit.OK(w, r, purged{Deleted: n})
}

// settingsAnswer adds the bounds to the settings.
type settingsAnswer struct {
	eventlog.Settings
	MinDays int `json:"min_days"`
	MaxDays int `json:"max_days"`
}

func (h *handlers) settings(w http.ResponseWriter, r *http.Request) {
	s, err := eventlog.ReadSettings(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "log settings", err)
		return
	}
	kit.OK(w, r, settingsAnswer{Settings: s, MinDays: eventlog.MinRetentionDays, MaxDays: eventlog.MaxRetentionDays})
}

type settingsBody struct {
	EventDays      *int `json:"event_retention_days"`
	AgentStateDays *int `json:"agent_state_retention_days"`
	ReportRunDays  *int `json:"report_run_retention_days"`
}

func (h *handlers) saveSettings(w http.ResponseWriter, r *http.Request) {
	var body settingsBody
	if !kit.Bind(w, r, &body) {
		return
	}
	keeping := h.a.Keeping()
	defer keeping.Done()
	ctx := r.Context()
	cur, err := eventlog.ReadSettings(ctx, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "log settings", err)
		return
	}
	before := cur
	if body.EventDays != nil {
		cur.EventDays = *body.EventDays
	}
	if body.AgentStateDays != nil {
		cur.AgentStateDays = *body.AgentStateDays
	}
	if body.ReportRunDays != nil {
		cur.ReportRunDays = *body.ReportRunDays
	}
	if field, ok := cur.Valid(); !ok {
		kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.retention_invalid",
			kit.Vars{"field": field, "min": eventlog.MinRetentionDays, "max": eventlog.MaxRetentionDays}), "retention_invalid")
		return
	}
	keep := []authn.Keep{authn.KeepDays("event_retention_days", before.EventDays, cur.EventDays),
		authn.KeepDays("agent_state_retention_days", before.AgentStateDays, cur.AgentStateDays),
		authn.KeepDays("report_run_retention_days", before.ReportRunDays, cur.ReportRunDays)}
	if !keeping.MayKeepLess(w, r, authn.RetentionToken, keep...) {
		return
	}
	details := map[string]any{"event_retention_days": cur.EventDays, "agent_state_retention_days": cur.AgentStateDays,
		"report_run_retention_days": cur.ReportRunDays}
	authn.KeepAudit(details, keep...)
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		for key, v := range map[string]int{eventlog.KeyRetentionDays: cur.EventDays, eventlog.KeyAgentStateDays: cur.AgentStateDays,
			eventlog.KeyReportRunDays: cur.ReportRunDays} {
			if err := store.PutConfig(ctx, tx, key, strconv.Itoa(v), time.Now()); err != nil {
				return err
			}
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "logs.settings_updated", TargetType: "settings",
			TargetID: "logs", Details: details})
	})
	if err != nil {
		routeutil.Internal(w, r, "save log settings", err)
		return
	}
	kit.OK(w, r, settingsAnswer{Settings: cur, MinDays: eventlog.MinRetentionDays, MaxDays: eventlog.MaxRetentionDays})
}
