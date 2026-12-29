// Package officehours holds the routes of office hours: schedules with
// their hours, breaks, holidays, public holiday sets and open days, the override
// that opens or closes them by hand, and the public holiday sets
// themselves. docs/office-hours.md describes the model.
//
// A schedule belongs to a department: officehours.view and
// officehours.edit reach the schedules of the departments they hold
// there, officehours.override switches them by hand. A schedule the
// permission does not reach answers 404.
package officehours

import (
	"errors"
	"net/http"
	"reflect"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/humanize"
	"github.com/neodeskapp/neopbx/neopbx-server/schedules"
)

type handlers struct {
	d   *kit.Deps
	a   *authn.Service
	s   *schedules.Store
	now func() time.Time
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service) {
	if d.Calling == nil {
		return
	}
	h := &handlers{d: d, a: a, s: d.Calling.Schedules(), now: time.Now}
	d.Router.Get("/api/schedules", h.list, d.RequirePermission("officehours.view"))
	d.Router.Post("/api/schedules", h.create, d.RequirePermission("officehours.edit"))
	d.Router.Get("/api/schedules/{id}", h.get, d.RequirePermission("officehours.view"))
	d.Router.Patch("/api/schedules/{id}", h.update, d.RequirePermission("officehours.edit"))
	d.Router.Delete("/api/schedules/{id}", h.delete, d.RequirePermission("officehours.edit"))
	d.Router.Get("/api/schedules/{id}/holidays", h.holidays, d.RequirePermission("officehours.view"))
	d.Router.Put("/api/schedules/{id}/override", h.setOverride, d.RequirePermission("officehours.override"))
	d.Router.Delete("/api/schedules/{id}/override", h.clearOverride, d.RequirePermission("officehours.override"))
	d.Router.Get("/api/holiday-sets", h.sets, d.RequirePermission("officehours.view"))
	d.Router.Get("/api/holiday-sets/{id}", h.set, d.RequirePermission("officehours.view"))
}

// fail answers a refusal of the store with its code, anything else 500.
func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := schedules.AsProblem(err); ok {
		var vars kit.Vars
		var meet *schedules.OpenDaysMeet
		if errors.As(err, &meet) {
			vars = kit.Vars{"name": meet.Name, "other": meet.Other, "date": dateText(r, meet.Date)}
		}
		kit.FailCode(w, r, p.Status, kit.T(r, "api_errors."+p.Code, vars), p.Code)
		return
	}
	if p, ok := calling.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

// dateText writes a date (midnight UTC) as the person reads dates.
func dateText(r *http.Request, day time.Time) string {
	a := humanize.Account{Language: kit.Lang(r), AcceptLanguage: r.Header.Get("Accept-Language"), TimeZone: "UTC"}
	if p := authn.From(r); p != nil {
		a.Formats = p.Account.Formats
	}
	return humanize.ForAccount(a).Date(day)
}

// changedMembers names the members a change touched, for the audit entry.
func changedMembers(before, after schedules.Schedule) []string {
	out := []string{}
	for _, m := range []struct {
		name string
		a, b any
	}{
		{"name", before.Name, after.Name},
		{"department_id", before.DepartmentID, after.DepartmentID},
		{"time_zone", before.TimeZone, after.TimeZone},
		{"department_hours", before.DepartmentHours, after.DepartmentHours},
		{"code", before.Code, after.Code},
		{"hours", before.Hours, after.Hours},
		{"breaks", before.Breaks, after.Breaks},
		{"holidays", before.Holidays, after.Holidays},
		{"holiday_sets", before.HolidaySets, after.HolidaySets},
		{"open_days", before.OpenDays, after.OpenDays},
	} {
		if !reflect.DeepEqual(m.a, m.b) {
			out = append(out, m.name)
		}
	}
	return out
}

// View is a schedule as the API answers it: with its state now and, for
// one schedule, what follows it.
type View struct {
	schedules.Schedule
	State  schedules.State `json:"state"`
	UsedBy []schedules.Use `json:"used_by,omitempty"`
}

func (h *handlers) view(r *http.Request, x schedules.Schedule) View {
	loc := schedules.Location(r.Context(), h.d.Store, x)
	return View{Schedule: x, State: x.StateAt(h.now(), loc, kit.Lang(r))}
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	var dept int64
	if v := r.URL.Query().Get("department_id"); v != "" {
		if dept, ok = routeutil.ParseID(v); !ok {
			routeutil.BadFilter(w, r, "department_id")
			return
		}
	}
	items, total, err := schedules.List(r.Context(), h.d.Store, authn.Grants(r).Scope("officehours.view"), dept, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	out := make([]View, len(items))
	for i, x := range items {
		out[i] = h.view(r, x)
	}
	kit.OK(w, r, kit.Page[View]{Items: out, Total: total, Limit: limit, Offset: offset})
}

// fields are the members a create or a PATCH sends.
type fields struct {
	Name            *string              `json:"name"`
	DepartmentID    *string              `json:"department_id"`
	TimeZone        *string              `json:"time_zone"`
	DepartmentHours *bool                `json:"department_hours"`
	Code            *string              `json:"code"`
	Hours           *[]schedules.Range   `json:"hours"`
	Breaks          *[]schedules.Range   `json:"breaks"`
	Holidays        *[]schedules.Holiday `json:"holidays"`
	HolidaySets     *[]string            `json:"holiday_sets"`
	OpenDays        *[]schedules.OpenDay `json:"open_days"`
}

func (f fields) apply(x *schedules.Schedule) error {
	if f.Name != nil {
		x.Name = *f.Name
	}
	if f.DepartmentID != nil {
		id, ok := routeutil.ParseID(*f.DepartmentID)
		if !ok {
			return schedules.ErrDepartment
		}
		x.DepartmentID = id
	}
	if f.TimeZone != nil {
		x.TimeZone = *f.TimeZone
	}
	if f.DepartmentHours != nil {
		x.DepartmentHours = *f.DepartmentHours
	}
	if f.Code != nil {
		x.Code = *f.Code
	}
	if f.Hours != nil {
		x.Hours = *f.Hours
	}
	if f.Breaks != nil {
		x.Breaks = *f.Breaks
	}
	if f.Holidays != nil {
		x.Holidays = *f.Holidays
	}
	if f.HolidaySets != nil {
		x.HolidaySets = *f.HolidaySets
	}
	if f.OpenDays != nil {
		x.OpenDays = *f.OpenDays
	}
	for _, l := range []*[]schedules.Range{&x.Hours, &x.Breaks} {
		if *l == nil {
			*l = []schedules.Range{}
		}
	}
	if x.Holidays == nil {
		x.Holidays = []schedules.Holiday{}
	}
	if x.HolidaySets == nil {
		x.HolidaySets = []string{}
	}
	if x.OpenDays == nil {
		x.OpenDays = []schedules.OpenDay{}
	}
	return nil
}

// reach checks a schedule's department: one the view permission does not
// reach answers 404, one it reaches but need does not 403.
func reach(w http.ResponseWriter, r *http.Request, need string, department int64) bool {
	g := authn.Grants(r)
	if !g.HasIn("officehours.view", department) && !g.HasIn(need, department) {
		fail(w, r, "", schedules.ErrNotFound)
		return false
	}
	if !g.HasIn(need, department) {
		routeutil.Forbidden(w, r, need)
		return false
	}
	return true
}

func (h *handlers) schedule(w http.ResponseWriter, r *http.Request, need string) (schedules.Schedule, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, r, "", schedules.ErrNotFound)
		return schedules.Schedule{}, false
	}
	x, err := schedules.Get(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return x, false
	}
	return x, reach(w, r, need, x.DepartmentID)
}

func (h *handlers) write(w http.ResponseWriter, r *http.Request, where string, fn func(tx *store.Tx) error) bool {
	if err := h.d.Store.InTx(r.Context(), fn); err != nil {
		fail(w, r, where, err)
		return false
	}
	h.d.Calling.Changed()
	return true
}

func audit(r *http.Request, tx *store.Tx, e auditlog.Entry) error {
	return auditlog.Write(r.Context(), tx, authn.Actor(r), e)
}

func (h *handlers) answer(w http.ResponseWriter, r *http.Request, id int64, created bool) {
	x, err := schedules.Get(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	v := h.view(r, x)
	if v.UsedBy, err = schedules.Uses(r.Context(), h.d.Store, id); err != nil {
		routeutil.Internal(w, r, "uses", err)
		return
	}
	if created {
		kit.Created(w, r, v)
		return
	}
	kit.OK(w, r, v)
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var in fields
	if !kit.Bind(w, r, &in) {
		return
	}
	var x schedules.Schedule
	if err := in.apply(&x); err != nil {
		fail(w, r, "", err)
		return
	}
	if in.HolidaySets == nil {
		// New office hours keep the public holidays of the server's
		// country, its nationwide set.
		x.HolidaySets = h.homeSets(r)
	}
	if x.DepartmentID == 0 {
		dept, err := access.DefaultDepartment(r.Context(), h.d.Store)
		if err != nil {
			routeutil.Internal(w, r, "department", err)
			return
		}
		x.DepartmentID = dept
	}
	if !authn.Grants(r).HasIn("officehours.edit", x.DepartmentID) {
		routeutil.Forbidden(w, r, "officehours.edit")
		return
	}
	var id int64
	if !h.write(w, r, "create", func(tx *store.Tx) error {
		var err error
		if id, err = h.s.Create(r.Context(), tx, x); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "schedule.created", TargetType: "schedule", TargetID: routeutil.IDText(id),
			DepartmentID: x.DepartmentID, Details: map[string]any{"name": x.Name}})
	}) {
		return
	}
	h.answer(w, r, id, true)
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	if x, ok := h.schedule(w, r, "officehours.view"); ok {
		h.answer(w, r, x.ID, false)
	}
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	x, ok := h.schedule(w, r, "officehours.edit")
	if !ok {
		return
	}
	var in fields
	if !kit.Bind(w, r, &in) {
		return
	}
	before := x
	if err := in.apply(&x); err != nil {
		fail(w, r, "", err)
		return
	}
	// A schedule that moves needs the permission in both departments.
	if x.DepartmentID != before.DepartmentID && !authn.Grants(r).HasIn("officehours.edit", x.DepartmentID) {
		routeutil.Forbidden(w, r, "officehours.edit")
		return
	}
	if !h.write(w, r, "update", func(tx *store.Tx) error {
		if err := routeutil.StillUnchanged(r.Context(), tx, r, "schedules", x.ID); err != nil {
			return err
		}
		if err := h.s.Update(r.Context(), tx, x); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "schedule.updated", TargetType: "schedule", TargetID: routeutil.IDText(x.ID),
			DepartmentID: x.DepartmentID, Details: map[string]any{"name": x.Name, "changed": changedMembers(before, x)}})
	}) {
		return
	}
	h.answer(w, r, x.ID, false)
}

func (h *handlers) delete(w http.ResponseWriter, r *http.Request) {
	x, ok := h.schedule(w, r, "officehours.edit")
	if !ok {
		return
	}
	if !h.write(w, r, "delete", func(tx *store.Tx) error {
		if err := h.s.Delete(r.Context(), tx, x.ID); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "schedule.deleted", TargetType: "schedule", TargetID: routeutil.IDText(x.ID),
			DepartmentID: x.DepartmentID, Details: map[string]any{"name": x.Name}})
	}) {
		return
	}
	kit.OK(w, r, nil)
}

// holidays lists the holidays of a schedule in a year: its own and those
// of its public sets.
func (h *handlers) holidays(w http.ResponseWriter, r *http.Request) {
	x, ok := h.schedule(w, r, "officehours.view")
	if !ok {
		return
	}
	year, ok := yearParam(w, r, schedules.Location(r.Context(), h.d.Store, x), h.now())
	if !ok {
		return
	}
	limit, offset, ok := kit.PageParams(w, r, 500, 1000)
	if !ok {
		return
	}
	all := x.Calendar(year, kit.Lang(r))
	kit.OK(w, r, kit.Page[schedules.Date]{Items: pageOf(all, limit, offset), Total: len(all), Limit: limit, Offset: offset})
}

func pageOf[T any](all []T, limit, offset int) []T {
	if offset >= len(all) {
		return []T{}
	}
	end := min(offset+limit, len(all))
	return all[offset:end]
}

// yearParam reads ?year=, the current year in loc when it is missing.
func yearParam(w http.ResponseWriter, r *http.Request, loc *time.Location, now time.Time) (int, bool) {
	v := r.URL.Query().Get("year")
	if v == "" {
		return now.In(loc).Year(), true
	}
	y, err := strconv.Atoi(v)
	if err != nil || y < 1900 || y > 2200 {
		routeutil.BadFilter(w, r, "year")
		return 0, false
	}
	return y, true
}

type overrideFields struct {
	State engine.HoursState `json:"state"`
	Until *httpx.Time       `json:"until"`
}

func (h *handlers) setOverride(w http.ResponseWriter, r *http.Request) {
	x, ok := h.schedule(w, r, "officehours.override")
	if !ok {
		return
	}
	var in overrideFields
	if !kit.Bind(w, r, &in) {
		return
	}
	var until *time.Time
	if in.Until != nil {
		u := in.Until.Time
		until = &u
	}
	by := "api"
	if p := authn.From(r); p != nil {
		by = p.Account.Username
	}
	if !h.write(w, r, "override", func(tx *store.Tx) error {
		if err := h.s.SetOverride(r.Context(), tx, x.ID, in.State, until, by); err != nil {
			return err
		}
		details := map[string]any{"state": string(in.State)}
		if until != nil {
			details["until"] = httpx.ISOTime(*until)
		}
		return audit(r, tx, auditlog.Entry{Action: "schedule.override_set", TargetType: "schedule", TargetID: routeutil.IDText(x.ID),
			DepartmentID: x.DepartmentID, Details: details})
	}) {
		return
	}
	h.answer(w, r, x.ID, false)
}

func (h *handlers) clearOverride(w http.ResponseWriter, r *http.Request) {
	x, ok := h.schedule(w, r, "officehours.override")
	if !ok {
		return
	}
	if !h.write(w, r, "override", func(tx *store.Tx) error {
		if err := h.s.ClearOverride(r.Context(), tx, x.ID); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "schedule.override_cleared", TargetType: "schedule",
			TargetID: routeutil.IDText(x.ID), DepartmentID: x.DepartmentID})
	}) {
		return
	}
	h.answer(w, r, x.ID, false)
}

// SetView is a public holiday set in a list.
type SetView struct {
	ID       string   `json:"id"`
	Country  string   `json:"country"`
	Region   string   `json:"region"`
	Name     string   `json:"name"`
	Include  []string `json:"include"`
	Sources  []string `json:"sources"`
	Holidays int      `json:"holidays"`
}

func setView(r *http.Request, s *schedules.Set) SetView {
	inc := s.Include
	if inc == nil {
		inc = []string{}
	}
	return SetView{ID: s.ID, Country: s.Country, Region: s.Region, Name: schedules.NameIn(s.Name, kit.Lang(r)),
		Include: inc, Sources: s.Sources, Holidays: len(s.Holidays)}
}

func (h *handlers) sets(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 100, 500)
	if !ok {
		return
	}
	country := r.URL.Query().Get("country")
	var all []SetView
	for _, s := range schedules.Sets() {
		if country == "" || s.Country == country {
			all = append(all, setView(r, s))
		}
	}
	if all == nil {
		all = []SetView{}
	}
	kit.OK(w, r, setPage{Items: pageOf(all, limit, offset), Total: len(all), Limit: limit, Offset: offset, Country: h.homeCountry(r)})
}

// homeCountry is the server's country.
func (h *handlers) homeCountry(r *http.Request) string {
	if h.d.Store != nil {
		if plan, err := calling.Plan(r.Context(), h.d.Store); err == nil {
			return plan.Country
		}
	}
	return calling.DefaultCountry
}

// homeSets is the nationwide holiday set of the server's country, when
// there is one.
func (h *handlers) homeSets(r *http.Request) []string {
	country := h.homeCountry(r)
	for _, s := range schedules.Sets() {
		if s.Country == country && s.Region == "" {
			return []string{s.ID}
		}
	}
	return []string{}
}

// setPage is a page of holiday sets with the server's country, whose sets
// the console shows first.
type setPage struct {
	Items   []SetView `json:"items"`
	Total   int       `json:"total"`
	Limit   int       `json:"limit"`
	Offset  int       `json:"offset"`
	Country string    `json:"country"`
}

// SetDetail is a public holiday set with its days in a year.
type SetDetail struct {
	SetView
	Year int              `json:"year"`
	Days []schedules.Date `json:"days"`
}

func (h *handlers) set(w http.ResponseWriter, r *http.Request) {
	s, ok := schedules.GetSet(r.PathValue("id"))
	if !ok {
		fail(w, r, "", schedules.ErrSetNotFound)
		return
	}
	year, ok := yearParam(w, r, time.UTC, h.now())
	if !ok {
		return
	}
	days, err := schedules.SetDates(s.ID, year, kit.Lang(r))
	if err != nil {
		fail(w, r, "dates", err)
		return
	}
	kit.OK(w, r, SetDetail{SetView: setView(r, s), Year: year, Days: days})
}
