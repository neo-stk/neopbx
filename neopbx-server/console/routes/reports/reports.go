// Package reports is the API of the reports (docs/reports.md): the
// catalogue, a report's rows as JSON, CSV and PDF, the names its filters
// offer, and the scheduled reports with their runs. Every report reads
// the departments report.view reaches (the audit report those of
// audit.view), so a manager sees their own departments only.
package reports

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/exportfile"
	"github.com/neodeskapp/neopbx/neopbx-server/humanize"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/reports"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

type handlers struct {
	d *kit.Deps
	a *authn.Service
	// now is the clock; tests set it.
	now func() time.Time
	// sendMu holds manual sends of schedules one after the other.
	sendMu sync.Mutex
}

// Register adds the routes, the scheduler and the agent state tracker.
func Register(d *kit.Deps, a *authn.Service) {
	h := &handlers{d: d, a: a, now: time.Now}
	view := d.RequirePermission("report.view")
	sched := d.RequirePermission("report.schedule")
	d.Router.Get("/api/reports", h.list, view)
	d.Router.Get("/api/reports/filters", h.filters, view)
	d.Router.Get("/api/reports/{id}", h.run, view)
	d.Router.Get("/api/reports/{id}/export", h.export, view)
	d.Router.Get("/api/report-schedules", h.listSchedules, sched)
	d.Router.Post("/api/report-schedules", h.createSchedule, sched, a.NotSignedInAs)
	d.Router.Get("/api/report-schedules/{id}", h.getSchedule, sched)
	d.Router.Patch("/api/report-schedules/{id}", h.updateSchedule, sched, a.NotSignedInAs)
	d.Router.Delete("/api/report-schedules/{id}", h.deleteSchedule, sched)
	d.Router.Post("/api/report-schedules/{id}/send", h.sendSchedule, sched, a.NotSignedInAs)
	d.Router.Get("/api/report-schedules/{id}/runs", h.runs, sched)
	if d.Store == nil || d.Jobs == nil {
		return
	}
	s := h.scheduler()
	d.Job("scheduled reports", s.Run)
	tracker := reports.NewStateTracker(d.Store)
	if d.Bus != nil {
		d.Job("queue agent states", func(ctx context.Context) {
			if err := tracker.Start(ctx, time.Now()); err != nil {
				routeutilLog("agent states: %v", err)
			}
			tracker.Run(ctx, d.Bus)
		})
	}
}

// scheduler is the scheduler of the server's scheduled reports.
func (h *handlers) scheduler() *reports.Scheduler {
	return &reports.Scheduler{DB: h.d.Store, Mail: h.d.Mail, I18n: h.d.I18n, DefaultLanguage: h.d.DefaultLanguage, Zone: serverzone.Location,
		Now: h.now,
		PublicURL: func(ctx context.Context) string {
			if h.a == nil {
				return ""
			}
			set, err := h.a.Settings(ctx)
			if err != nil {
				return ""
			}
			return h.d.ConsoleURL(set.PublicURL, "")
		}}
}

// texts writes for the person of the request.
func texts(r *http.Request) reports.Texts {
	lang := kit.Lang(r)
	acc := humanize.Account{Language: lang, AcceptLanguage: r.Header.Get("Accept-Language")}
	if p := authn.From(r); p != nil {
		acc.TimeZone, acc.Formats, acc.Clock = p.Account.TimeZone, p.Account.Formats, p.Account.Clock
	}
	return reports.Texts{T: func(key string, vars i18n.Vars) string { return kit.T(r, key, vars) }, H: humanize.ForAccount(acc), Lang: lang,
		RTL: rtl(lang)}
}

func rtl(code string) bool {
	for _, l := range i18n.Languages {
		if l.Code == code {
			return l.RTL
		}
	}
	return false
}

// zone is the reader's time zone: the account's, else the server's.
func zone(r *http.Request) *time.Location {
	if p := authn.From(r); p != nil {
		return humanize.AccountZone(p.Account.TimeZone)
	}
	return serverzone.Location()
}

type column struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Type  string `json:"type"`
}

type choice struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type param struct {
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Choices []choice `json:"choices"`
}

type definition struct {
	ID        string   `json:"id"`
	Group     string   `json:"group"`
	GroupName string   `json:"group_name"`
	Name      string   `json:"name"`
	List      bool     `json:"list"`
	Params    []param  `json:"params"`
	Columns   []column `json:"columns"`
}

// mayRun reports whether the request may run a report: the report's own
// permission besides report.view.
func mayRun(r *http.Request, def *reports.Definition) bool {
	g := authn.Grants(r)
	return g.Has("report.view") && g.Has(def.ScopePermission())
}

func describe(x reports.Texts, def *reports.Definition) definition {
	out := definition{ID: def.ID, Group: def.Group, GroupName: x.Group(def.Group), Name: x.Name(def), List: def.List,
		Params: []param{}, Columns: []column{}}
	for _, p := range reports.AllParams {
		if p == reports.ParamFrom || p == reports.ParamTo || p == reports.ParamTimeZone || !def.Takes(p) {
			continue
		}
		pi := param{Name: string(p), Label: x.Param(p), Choices: []choice{}}
		var values []string
		switch p {
		case reports.ParamDirection:
			values = reports.Directions
		case reports.ParamOutcomeFilter:
			values = reports.Outcomes
		case reports.ParamGroupBy:
			for _, g := range def.GroupBy {
				pi.Choices = append(pi.Choices, choice{Value: g, Label: x.Word("group_" + g)})
			}
		}
		for _, v := range values {
			pi.Choices = append(pi.Choices, choice{Value: v, Label: x.Word(v)})
		}
		out.Params = append(out.Params, pi)
	}
	for _, c := range def.Visible() {
		out.Columns = append(out.Columns, column{Key: c.Key, Label: x.Column(c), Type: string(c.Type)})
	}
	return out
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 100, 100)
	if !ok {
		return
	}
	x := texts(r)
	var all []definition
	for _, def := range reports.All() {
		if mayRun(r, def) {
			all = append(all, describe(x, def))
		}
	}
	page := kit.Page[definition]{Total: len(all), Limit: limit, Offset: offset}
	if offset < len(all) {
		page.Items = all[offset:min(len(all), offset+limit)]
	}
	kit.OK(w, r, page)
}

// report reads the report of the path and its parameters, or answers why
// not.
func (h *handlers) report(w http.ResponseWriter, r *http.Request) (*reports.Definition, reports.Params, access.Scope, bool) {
	def, found := reports.Get(r.PathValue("id"))
	if !found || !mayRun(r, def) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.report_not_found", "report_not_found")
		return nil, reports.Params{}, access.Scope{}, false
	}
	q := r.URL.Query()
	p, err := reports.Parse(def, q.Get, h.now(), zone(r))
	if err != nil {
		paramFail(w, r, err)
		return nil, p, access.Scope{}, false
	}
	return def, p, authn.Grants(r).Scope(def.ScopePermission()), true
}

func paramFail(w http.ResponseWriter, r *http.Request, err error) {
	var pe *reports.ParamError
	if errors.As(err, &pe) {
		kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors."+pe.Code, kit.Vars{"param": string(pe.Param)}), pe.Code)
		return
	}
	routeutil.Internal(w, r, "report parameters", err)
}

type runAnswer struct {
	Report   string            `json:"report"`
	Name     string            `json:"name"`
	From     string            `json:"from"`
	To       string            `json:"to"`
	TimeZone string            `json:"time_zone"`
	Note     string            `json:"note"`
	Columns  []column          `json:"columns"`
	Items    []reports.Row     `json:"items"`
	Totals   reports.Row       `json:"totals"`
	Words    map[string]string `json:"words"`
	Total    int               `json:"total"`
	Limit    int               `json:"limit"`
	Offset   int               `json:"offset"`
}

func (h *handlers) run(w http.ResponseWriter, r *http.Request) {
	def, p, scope, ok := h.report(w, r)
	if !ok {
		return
	}
	limit, offset, ok := kit.PageParams(w, r, 100, 1000)
	if !ok {
		return
	}
	res, err := reports.Run(r.Context(), h.d.Store, def, p, scope, limit, offset, h.now())
	if err != nil {
		routeutil.Internal(w, r, "run report", err)
		return
	}
	x := texts(r)
	desc := describe(x, res.Def)
	out := runAnswer{Report: def.ID, Name: desc.Name, From: p.FromDay.Format("2006-01-02"), To: p.ToDay.Format("2006-01-02"),
		TimeZone: p.Location.String(), Columns: desc.Columns, Items: res.Rows, Totals: res.Totals, Total: res.Total, Limit: limit, Offset: offset}
	if out.Items == nil {
		out.Items = []reports.Row{}
	}
	out.Words = words(x, res.Def, res)
	if def.ID == "call_minutes_by_destination" {
		out.Note = x.T("server.reports.no_prices", nil)
	}
	if def.ID == "queue_sentiment" {
		out.Note = x.T("server.reports.sentiment_average", nil)
	}
	kit.OK(w, r, out)
}

// words names the values of the word columns of a page in the request
// language, and "Help line" in a number column, so the console needs no
// texts of its own for them.
func words(x reports.Texts, def *reports.Definition, res *reports.Result) map[string]string {
	out := map[string]string{}
	add := func(r reports.Row) {
		for _, c := range def.Visible() {
			w, ok := r[c.Key].(string)
			if c.Type == reports.TypeWord && ok && w != "" || c.Type == reports.TypeNumber && w == reports.HelpLine {
				out[w] = x.Word(w)
			}
		}
	}
	for _, r := range res.Rows {
		add(r)
	}
	if res.Totals != nil {
		add(res.Totals)
	}
	return out
}

// export answers a report as a CSV or PDF file, with at most
// reports.MaxRows rows, and writes the export to the audit log.
func (h *handlers) export(w http.ResponseWriter, r *http.Request) {
	format := r.URL.Query().Get("format")
	if format == "" {
		format = reports.FormatCSV
	}
	if format != reports.FormatCSV && format != reports.FormatPDF {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.export_format_invalid", "export_format_invalid")
		return
	}
	def, p, scope, ok := h.report(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	now := h.now()
	res, err := reports.Run(ctx, h.d.Store, def, p, scope, reports.MaxRows(format), 0, now)
	if err != nil {
		routeutil.Internal(w, r, "export report", err)
		return
	}
	x := texts(r)
	var body []byte
	contentType := "text/csv; charset=utf-8"
	if format == reports.FormatPDF {
		body, err = x.PDF(res, x.Filters(def, p, func(kind string, id int64) string { return h.nameOf(r, kind, id) }), now)
		contentType = "application/pdf"
	} else {
		body, err = x.CSV(res)
	}
	if err != nil {
		routeutil.Internal(w, r, "write report", err)
		return
	}
	details := map[string]any{"report_id": def.ID, "format": format, "rows": len(res.Rows), "from": p.FromDay.Format("2006-01-02"),
		"to": p.ToDay.Format("2006-01-02"), "time_zone": p.Location.String()}
	for k, v := range p.Values(def) {
		details[k] = v
	}
	if err := auditlog.Write(ctx, h.d.Store, authn.Actor(r), auditlog.Entry{Action: "report.exported", TargetType: "report", TargetID: def.ID,
		Details: details}); err != nil {
		routeutil.Internal(w, r, "audit export", err)
		return
	}
	name := exportfile.PeriodName("report-"+strings.ReplaceAll(def.ID, "_", "-"), format, p.FromDay, p.ToDay, p.Location)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Report-Rows", strconv.Itoa(len(res.Rows)))
	_, _ = w.Write(body)
}

// nameOf names a record a report filters by, "" when there is none or
// when report.view does not reach it, so a filter cannot be used to read
// the names of other departments' records.
func (h *handlers) nameOf(r *http.Request, kind string, id int64) string {
	ctx := r.Context()
	scope := authn.Grants(r).Scope("report.view")
	if kind == "trunk" {
		list, err := h.trunkChoices(r, scope)
		if err != nil {
			return ""
		}
		for _, t := range list {
			if t.ID == strconv.FormatInt(id, 10) {
				return t.Name
			}
		}
		return ""
	}
	var sqlText, dept string
	switch kind {
	case "department":
		sqlText, dept = `SELECT name FROM departments WHERE id = ?`, "id"
	case "extension":
		sqlText, dept = `SELECT number || ' ' || name FROM extensions WHERE id = ?`, "department_id"
	case "inbound_rule":
		sqlText, dept = `SELECT CASE WHEN name = '' THEN caller_pattern ELSE name END FROM inbound_rules WHERE id = ?`, "department_id"
	case "queue":
		sqlText, dept = `SELECT number || ' ' || name FROM queues WHERE id = ?`, "department_id"
	case "ring_group":
		sqlText, dept = `SELECT number || ' ' || name FROM ring_groups WHERE id = ?`, "department_id"
	case "ivr_menu":
		sqlText, dept = `SELECT number || ' ' || name FROM ivr_menus WHERE id = ?`, "department_id"
	default:
		return ""
	}
	cond, args := scope.SQL(dept)
	var name string
	if err := h.d.Store.QueryRow(ctx, sqlText+` AND `+cond, append([]any{id}, args...)...).Scan(&name); err != nil {
		return ""
	}
	return name
}

type named struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Number string `json:"number"`
}

type filterChoices struct {
	Departments []named `json:"departments"`
	Extensions  []named `json:"extensions"`
	Queues      []named `json:"queues"`
	Trunks      []named `json:"trunks"`
	RingGroups  []named `json:"ring_groups"`
	IVRMenus    []named `json:"ivr_menus"`
	// InboundRules are named by their name, else their caller pattern,
	// with the number they belong to
	InboundRules []named `json:"inbound_rules"`
	// Tags are those call flows gave calls of these departments
	Tags []string `json:"tags"`
}

// filterMax bounds each list of choices.
const filterMax = 1000

// filters answers what the reports' filters offer: the departments,
// extensions, queues, ring groups and IVR menus report.view reaches, and
// the trunks those departments may use.
func (h *handlers) filters(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope := authn.Grants(r).Scope("report.view")
	out := filterChoices{}
	read := func(sqlText, dept string) ([]named, error) {
		cond, args := scope.SQL(dept)
		rows, err := h.d.Store.Query(ctx, sqlText+` WHERE `+cond+` ORDER BY 2, 3 LIMIT `+strconv.Itoa(filterMax), args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		list := []named{}
		for rows.Next() {
			var id int64
			var n named
			if err := rows.Scan(&id, &n.Name, &n.Number); err != nil {
				return nil, err
			}
			n.ID = strconv.FormatInt(id, 10)
			list = append(list, n)
		}
		return list, rows.Err()
	}
	var err error
	if out.Departments, err = read(`SELECT id, name, '' FROM departments`, "id"); err == nil {
		if out.Extensions, err = read(`SELECT id, name, number FROM extensions`, "department_id"); err == nil {
			if out.Queues, err = read(`SELECT id, name, number FROM queues`, "department_id"); err == nil {
				if out.RingGroups, err = read(`SELECT id, name, number FROM ring_groups`, "department_id"); err == nil {
					if out.IVRMenus, err = read(`SELECT id, name, number FROM ivr_menus`, "department_id"); err == nil {
						out.InboundRules, err = read(`SELECT r.id, CASE WHEN r.name = '' THEN r.caller_pattern ELSE r.name END, d.number
							FROM inbound_rules r JOIN dids d ON d.id = r.did_id`, "r.department_id")
					}
					if err == nil {
						if out.Tags, err = reports.Tags(ctx, h.d.Store, scope, filterMax); err != nil {
							routeutil.Internal(w, r, "report filters", err)
							return
						}
						out.Trunks = []named{}
						if !scope.None() {
							out.Trunks, err = h.trunkChoices(r, scope)
						}
					}
				}
			}
		}
	}
	if err != nil {
		routeutil.Internal(w, r, "report filters", err)
		return
	}
	kit.OK(w, r, out)
}

// trunkChoices are the trunks the departments of scope may use, as the
// trunk list shows them: a department role sees the trunks assigned to
// its departments and, outside multi-company mode, the trunks assigned to
// none; a system role sees all.
func (h *handlers) trunkChoices(r *http.Request, scope access.Scope) ([]named, error) {
	ctx := r.Context()
	cond, args := "1=1", []any(nil)
	if !scope.All {
		c, a := scope.SQL("td.department_id")
		cond, args = `EXISTS (SELECT 1 FROM trunk_departments td WHERE td.trunk_id = t.id AND `+c+`)`, a
		multi, err := access.MultiCompany(ctx, h.d.Store)
		if err != nil {
			return nil, err
		}
		if !multi {
			cond = `(` + cond + ` OR NOT EXISTS (SELECT 1 FROM trunk_departments td WHERE td.trunk_id = t.id))`
		}
	}
	rows, err := h.d.Store.Query(ctx, `SELECT t.id, t.name FROM trunks t WHERE `+cond+` ORDER BY t.name, t.id LIMIT `+strconv.Itoa(filterMax), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []named{}
	for rows.Next() {
		var id int64
		var n named
		if err := rows.Scan(&id, &n.Name); err != nil {
			return nil, err
		}
		n.ID = strconv.FormatInt(id, 10)
		list = append(list, n)
	}
	return list, rows.Err()
}

func routeutilLog(format string, args ...any) {
	logging.Logf("reports", "WARN: "+format, args...)
}
