package reports

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/reports"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

// scheduleBody is what a create or a change sends; a member left out
// keeps its value on a change.
type scheduleBody struct {
	Name         *string           `json:"name"`
	ReportID     *string           `json:"report_id"`
	Params       map[string]string `json:"params"`
	Format       *string           `json:"format"`
	Frequency    *string           `json:"frequency"`
	Hour         *int              `json:"hour"`
	Weekday      *int              `json:"weekday"`
	MonthDay     *int              `json:"month_day"`
	TimeZone     *string           `json:"time_zone"`
	Enabled      *bool             `json:"enabled"`
	DepartmentID *string           `json:"department_id"`
	RecipientIDs []string          `json:"recipient_ids"`
}

func (b scheduleBody) apply(s *reports.Schedule) {
	if b.Name != nil {
		s.Name = *b.Name
	}
	if b.ReportID != nil {
		s.ReportID = *b.ReportID
	}
	if b.Params != nil {
		s.Params = b.Params
	}
	if b.Format != nil {
		s.Format = *b.Format
	}
	if b.Frequency != nil {
		s.Frequency = *b.Frequency
	}
	if b.Hour != nil {
		s.Hour = *b.Hour
	}
	if b.Weekday != nil {
		s.Weekday = *b.Weekday
	}
	if b.MonthDay != nil {
		s.MonthDay = *b.MonthDay
	}
	if b.TimeZone != nil {
		s.TimeZone = *b.TimeZone
	}
	if b.Enabled != nil {
		s.Enabled = *b.Enabled
	}
}

// scheduleFail answers a schedule that does not check out.
func scheduleFail(w http.ResponseWriter, r *http.Request, err error) {
	var se *reports.ScheduleError
	if errors.As(err, &se) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors."+se.Code, se.Code)
		return
	}
	var pe *reports.ParamError
	if errors.As(err, &pe) {
		paramFail(w, r, err)
		return
	}
	routeutil.Internal(w, r, "report schedule", err)
}

// scheduleOf reads the schedule of the path, or answers 404 when there is
// none or report.schedule does not reach its department.
func (h *handlers) scheduleOf(w http.ResponseWriter, r *http.Request) (reports.Schedule, bool) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.report_schedule_not_found", "report_schedule_not_found")
	if !ok {
		return reports.Schedule{}, false
	}
	s, err := reports.GetSchedule(r.Context(), h.d.Store, id)
	if errors.Is(err, reports.ErrScheduleNotFound) || (err == nil && !authn.Grants(r).HasIn("report.schedule", s.DepartmentID)) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.report_schedule_not_found", "report_schedule_not_found")
		return s, false
	}
	if err != nil {
		routeutil.Internal(w, r, "read schedule", err)
		return s, false
	}
	return s, true
}

func (h *handlers) listSchedules(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	cond, args := authn.Grants(r).Scope("report.schedule").SQL("s.department_id")
	list, total, err := reports.ListSchedules(r.Context(), h.d.Store, cond, args, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list schedules", err)
		return
	}
	kit.OK(w, r, kit.Page[reports.Schedule]{Items: list, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) getSchedule(w http.ResponseWriter, r *http.Request) {
	if s, ok := h.scheduleOf(w, r); ok {
		kit.OK(w, r, s)
	}
}

// check checks a schedule against the request: the department, the
// report, its parameters and the recipients. It fills the recipients and
// writes the parameters in their checked form.
func (h *handlers) check(w http.ResponseWriter, r *http.Request, s *reports.Schedule, body scheduleBody) bool {
	ctx := r.Context()
	g := authn.Grants(r)
	if body.DepartmentID != nil {
		id, ok := routeutil.ParseID(*body.DepartmentID)
		if !ok {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.department_invalid", "department_invalid")
			return false
		}
		s.DepartmentID = id
	}
	multi, err := access.MultiCompany(ctx, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "multi-company mode", err)
		return false
	}
	// A report about one department belongs to it. In multi-company mode one
	// that belongs to another company would find nothing there
	if id, ok := routeutil.ParseID(s.Params["department_id"]); ok && body.DepartmentID == nil && (s.DepartmentID == 0 || multi) &&
		g.HasIn("report.schedule", id) {
		s.DepartmentID = id
	}
	if s.DepartmentID == 0 {
		scope := g.Scope("report.schedule")
		if len(scope.IDs) > 0 {
			s.DepartmentID = scope.IDs[0]
		} else if def, err := access.DefaultDepartment(ctx, h.d.Store); err == nil {
			s.DepartmentID = def
		}
	}
	if _, found, err := access.GetDepartment(ctx, h.d.Store, s.DepartmentID); err != nil || !found || !g.HasIn("report.schedule", s.DepartmentID) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.department_invalid", "department_invalid")
		return false
	}
	if body.RecipientIDs != nil {
		s.Recipients = nil
		seen := map[int64]bool{}
		for _, raw := range body.RecipientIDs {
			id, ok := routeutil.ParseID(raw)
			if !ok || seen[id] {
				routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.report_schedule_recipients_invalid", "report_schedule_recipients_invalid")
				return false
			}
			seen[id] = true
			s.Recipients = append(s.Recipients, reports.Recipient{AccountID: id})
		}
	}
	if err := s.Check(); err != nil {
		scheduleFail(w, r, err)
		return false
	}
	def, _ := reports.Get(s.ReportID)
	if !mayRun(r, def) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.report_not_found", "report_not_found")
		return false
	}
	p, err := reports.Parse(def, func(k string) string { return s.Params[k] }, h.now(), serverzone.Location())
	if err != nil {
		paramFail(w, r, err)
		return false
	}
	s.Params = p.Values(def)
	for _, rc := range s.Recipients {
		if !h.mayReceive(r, g, rc.AccountID, s.DepartmentID, multi) {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.report_schedule_recipients_invalid", "report_schedule_recipients_invalid")
			return false
		}
	}
	return true
}

// mayReceive reports whether an account may get a schedule's mails: an
// active account report.schedule reaches; in multi-company mode a member
// of the schedule's department, so no report leaves its company.
func (h *handlers) mayReceive(r *http.Request, g *access.Grants, account, department int64, multi bool) bool {
	ctx := r.Context()
	var status, systemRole string
	if err := h.d.Store.QueryRow(ctx, `SELECT status, system_role FROM accounts WHERE id = ?`, account).Scan(&status, &systemRole); err != nil {
		return false
	}
	if status != access.StatusActive {
		return false
	}
	if ok, err := routeutil.Reaches(ctx, h.d.Store, g, "report.schedule", account); err != nil || !ok {
		return false
	}
	if multi {
		var n int
		if err := h.d.Store.QueryRow(ctx, `SELECT COUNT(*) FROM memberships WHERE account_id = ? AND department_id = ?`, account, department).Scan(&n); err != nil {
			return false
		}
		return n > 0 || systemRole != ""
	}
	return true
}

func scheduleDetails(s reports.Schedule) map[string]any {
	ids := make([]string, len(s.Recipients))
	for i, rc := range s.Recipients {
		ids[i] = strconv.FormatInt(rc.AccountID, 10)
	}
	return map[string]any{"name": s.Name, "report_id": s.ReportID, "format": s.Format, "frequency": s.Frequency, "hour": s.Hour,
		"enabled": s.Enabled, "recipient_ids": strings.Join(ids, ","), "params": s.Params}
}

func (h *handlers) createSchedule(w http.ResponseWriter, r *http.Request) {
	var body scheduleBody
	if !kit.Bind(w, r, &body) {
		return
	}
	s := reports.Schedule{Enabled: true, Hour: 7}
	body.apply(&s)
	if !h.check(w, r, &s, body) {
		return
	}
	ctx := r.Context()
	owner := authn.From(r).Account.ID
	var id int64
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if id, err = reports.SaveSchedule(ctx, tx, s, owner, h.now(), serverzone.Location()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "report_schedule.created", TargetType: "report_schedule",
			TargetID: strconv.FormatInt(id, 10), DepartmentID: s.DepartmentID, Details: scheduleDetails(s)})
	})
	if err != nil {
		scheduleFail(w, r, err)
		return
	}
	saved, err := reports.GetSchedule(ctx, h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read schedule", err)
		return
	}
	kit.Created(w, r, saved)
}

func (h *handlers) updateSchedule(w http.ResponseWriter, r *http.Request) {
	s, ok := h.scheduleOf(w, r)
	if !ok {
		return
	}
	var body scheduleBody
	if !kit.Bind(w, r, &body) {
		return
	}
	body.apply(&s)
	if !h.check(w, r, &s, body) {
		return
	}
	ctx := r.Context()
	// Whoever changes a schedule owns it from then on: the report runs
	// with what they may see, so a change cannot borrow a wider scope from
	// the account that made it.
	owner := authn.From(r).Account.ID
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if _, err := reports.SaveSchedule(ctx, tx, s, owner, h.now(), serverzone.Location()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "report_schedule.updated", TargetType: "report_schedule",
			TargetID: strconv.FormatInt(s.ID, 10), DepartmentID: s.DepartmentID, Details: scheduleDetails(s)})
	})
	if err != nil {
		scheduleFail(w, r, err)
		return
	}
	saved, err := reports.GetSchedule(ctx, h.d.Store, s.ID)
	if err != nil {
		routeutil.Internal(w, r, "read schedule", err)
		return
	}
	kit.OK(w, r, saved)
}

func (h *handlers) deleteSchedule(w http.ResponseWriter, r *http.Request) {
	s, ok := h.scheduleOf(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := reports.DeleteSchedule(ctx, tx, s.ID); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "report_schedule.deleted", TargetType: "report_schedule",
			TargetID: strconv.FormatInt(s.ID, 10), DepartmentID: s.DepartmentID, Details: map[string]any{"name": s.Name, "report_id": s.ReportID}})
	})
	if err != nil {
		routeutil.Internal(w, r, "delete schedule", err)
		return
	}
	kit.OK(w, r, nil)
}

// sendSchedule runs a schedule now, for the period its next run would
// cover, and answers the run. A schedule sent by hand too often in a
// short time gets 429 (reports.ManualSendMax).
func (h *handlers) sendSchedule(w http.ResponseWriter, r *http.Request) {
	s, ok := h.scheduleOf(w, r)
	if !ok {
		return
	}
	// One manual send at a time, so two at once cannot both pass the count.
	h.sendMu.Lock()
	defer h.sendMu.Unlock()
	wait, err := reports.ManualSendWait(r.Context(), h.d.Store, s.ID, h.now())
	if err != nil {
		routeutil.Internal(w, r, "count manual sends", err)
		return
	}
	if wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Round(time.Second).Seconds())))
		routeutil.Fail(w, r, http.StatusTooManyRequests, "api_errors.report_send_rate_limited", "report_send_rate_limited")
		return
	}
	run, err := h.scheduler().Send(r.Context(), s, "manual")
	if err != nil {
		routeutil.Internal(w, r, "send schedule", err)
		return
	}
	kit.OK(w, r, run)
}

func (h *handlers) runs(w http.ResponseWriter, r *http.Request) {
	s, ok := h.scheduleOf(w, r)
	if !ok {
		return
	}
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	list, total, err := reports.ListRuns(r.Context(), h.d.Store, s.ID, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list runs", err)
		return
	}
	kit.OK(w, r, kit.Page[reports.ScheduleRun]{Items: list, Total: total, Limit: limit, Offset: offset})
}
