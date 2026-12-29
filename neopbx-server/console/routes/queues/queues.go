// Package queues holds the routes of the call queues: the queues with
// their agents and settings, their live state and counters, supervisors
// logging agents in and out, and the agents' own queues and break.
// docs/queues.md describes the model.
//
// A queue outside the departments a permission reaches answers 404.
package queues

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/music"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

type handlers struct {
	d *kit.Deps
	a *authn.Service
	s *queuestore.Service
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service) {
	if d.Queues == nil {
		return
	}
	h := &handlers{d: d, a: a, s: d.Queues}
	if d.Mail != nil {
		d.Queues.SetMailer(&queuestore.MailSender{Mail: d.Mail, I18n: d.I18n, DefaultLanguage: d.DefaultLanguage,
			BaseURL: func(ctx context.Context) string {
				if a == nil {
					return ""
				}
				set, err := a.Settings(ctx)
				if err != nil {
					return ""
				}
				return d.ConsoleURL(set.PublicURL, "")
			}})
	}
	d.Router.Get("/api/queues", h.list, d.RequirePermission("queue.view"))
	d.Router.Post("/api/queues", h.create, d.RequirePermission("queue.edit"))
	d.Router.Get("/api/queues/break-reasons", h.listBreakReasons, d.RequirePermission("queue.view"))
	d.Router.Post("/api/queues/break-reasons", h.createBreakReason, d.RequirePermission("queue.edit"))
	d.Router.Patch("/api/queues/break-reasons/{id}", h.updateBreakReason, d.RequirePermission("queue.edit"))
	d.Router.Delete("/api/queues/break-reasons/{id}", h.deleteBreakReason, d.RequirePermission("queue.edit"))
	d.Router.Get("/api/queues/{id}", h.get, d.RequirePermission("queue.view"))
	d.Router.Patch("/api/queues/{id}", h.update, d.RequirePermission("queue.edit"))
	d.Router.Delete("/api/queues/{id}", h.delete, d.RequirePermission("queue.edit"))
	d.Router.Get("/api/queues/{id}/live", h.live, d.RequirePermission("queue.view"))
	d.Router.Post("/api/queues/{id}/counters/reset", h.resetCounters, d.RequirePermission("queue.edit"))
	d.Router.Patch("/api/queues/{id}/agents/{extension_id}", h.setAgent, d.RequirePermission("queue.agents"))

	d.Router.Get("/api/me/queues", h.myQueues, d.RequireAuth)
	d.Router.Patch("/api/me/queues/{id}", h.setMyQueue, d.RequireAuth)
	d.Router.Get("/api/me/agent", h.myAgent, d.RequireAuth)
	d.Router.Patch("/api/me/agent", h.setMyAgent, d.RequireAuth)
	d.Router.Get("/api/me/agent/break-reasons", h.myBreakReasons, d.RequireAuth)
}

// fail answers a refusal of the store with its code, anything else as 500.
func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := calling.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

func idText(id int64) string { return strconv.FormatInt(id, 10) }

func pathID(w http.ResponseWriter, r *http.Request, name string, missing error) (int64, bool) {
	id, ok := routeutil.ParseID(r.PathValue(name))
	if !ok {
		fail(w, r, "", missing)
		return 0, false
	}
	return id, true
}

// reach checks a queue's department: one the view permission does not
// reach answers 404, one it reaches but need does not answers 403.
func reach(w http.ResponseWriter, r *http.Request, need string, department int64) bool {
	g := authn.Grants(r)
	if !g.HasIn("queue.view", department) && !g.HasIn(need, department) {
		fail(w, r, "", queuestore.ErrQueueNotFound)
		return false
	}
	if !g.HasIn(need, department) {
		routeutil.Forbidden(w, r, need)
		return false
	}
	return true
}

// load reads a queue the request may reach with need.
func (h *handlers) load(w http.ResponseWriter, r *http.Request, need string) (queuestore.Queue, bool) {
	id, ok := pathID(w, r, "id", queuestore.ErrQueueNotFound)
	if !ok {
		return queuestore.Queue{}, false
	}
	x, err := queuestore.Get(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return x, false
	}
	if !reach(w, r, need, x.DepartmentID) {
		return x, false
	}
	return x, true
}

func audit(r *http.Request, tx *store.Tx, e auditlog.Entry) error {
	return auditlog.Write(r.Context(), tx, authn.Actor(r), e)
}

// write runs a change and its audit entry in one transaction, and tells
// the engine after the commit.
func (h *handlers) write(w http.ResponseWriter, r *http.Request, where string, fn func(tx *store.Tx) error) bool {
	if err := h.d.Store.InTx(r.Context(), fn); err != nil {
		if !errors.Is(err, routeutil.ErrAnswered) {
			fail(w, r, where, err)
		}
		return false
	}
	h.s.Store.Changed()
	return true
}

// off answers a request that needs the call engine while it does not run.
func off(w http.ResponseWriter, r *http.Request) {
	kit.FailCode(w, r, http.StatusConflict, kit.T(r, "api_errors.pbx_asterisk_off", nil), "asterisk_off")
}

// Queues.

// listItem is a queue with its live numbers, null while the call engine
// does not run.
type listItem struct {
	queuestore.Queue
	Live *liveSummary `json:"live"`
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	f := queuestore.Filter{Search: r.URL.Query().Get("q")}
	if v := r.URL.Query().Get("department_id"); v != "" {
		id, ok := routeutil.ParseID(v)
		if !ok {
			routeutil.BadFilter(w, r, "department_id")
			return
		}
		f.DepartmentID = id
	}
	items, total, err := queuestore.List(r.Context(), h.d.Store, authn.Grants(r).Scope("queue.view"), f, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	live, _ := h.s.Manager.Summaries(r.Context())
	out := make([]listItem, 0, len(items))
	for _, x := range items {
		it := listItem{Queue: x}
		if s, ok := live[idText(x.ID)]; ok {
			ls := summary(s)
			it.Live = &ls
		}
		out = append(out, it)
	}
	kit.OK(w, r, kit.Page[listItem]{Items: out, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	x, ok := h.load(w, r, "queue.view")
	if !ok {
		return
	}
	kit.OK(w, r, x)
}

type agentIn struct {
	ExtensionID string `json:"extension_id"`
	Skill       *int   `json:"skill"`
	LoggedIn    *bool  `json:"logged_in"`
}

// fields are the members a create or a change may send.
type fields struct {
	Number                  *string   `json:"number"`
	DepartmentID            *string   `json:"department_id"`
	Name                    *string   `json:"name"`
	Strategy                *string   `json:"strategy"`
	Escalation              *string   `json:"escalation"`
	EscalationSeconds       *int      `json:"escalation_seconds"`
	RingSeconds             *int      `json:"ring_seconds"`
	MaxWaitSeconds          *int      `json:"max_wait_seconds"`
	MaxCallers              *int      `json:"max_callers"`
	WrapUpSeconds           *int      `json:"wrap_up_seconds"`
	Priority                *int      `json:"priority"`
	SLASeconds              *int      `json:"sla_seconds"`
	MissedCallsLogout       *int      `json:"missed_calls_logout"`
	MusicClass              *string   `json:"music_class"`
	Language                *string   `json:"language"`
	PromptSetID             *string   `json:"prompt_set_id"`
	IntroPrompt             *string   `json:"intro_prompt"`
	IntroFull               *bool     `json:"intro_full"`
	PositionIntervalSeconds *int      `json:"position_interval_seconds"`
	AnnounceWait            *bool     `json:"announce_wait"`
	ComfortPrompts          *[]string `json:"comfort_prompts"`
	ComfortIntervalSeconds  *int      `json:"comfort_interval_seconds"`
	ComfortRandom           *bool     `json:"comfort_random"`
	Callback                *string   `json:"callback"`
	CallbackAfterSeconds    *int      `json:"callback_after_seconds"`
	CallbackKey             *string   `json:"callback_key"`
	CallbackOnTimeout       *bool     `json:"callback_on_timeout"`
	LeavePrompts            *bool     `json:"leave_prompts"`
	FollowupDays            *int      `json:"followup_days"`
	ScheduleID              *string   `json:"schedule_id"`
	SupervisorMails         *[]string `json:"supervisor_mails"`
	RingMobiles             *bool     `json:"ring_mobiles"`
	ShowName                *string   `json:"show_name"`
	ChatLimit               *int      `json:"chat_limit"`
	ChatDuringCalls         *bool     `json:"chat_during_calls"`
	// RecordingTranscripts of an existing queue is saved by
	// calling.SetTranscripts
	RecordingTranscripts *string           `json:"recording_transcripts"`
	CallbackPrefix       *string           `json:"callback_prefix"`
	PriorityCallers      *[]string         `json:"priority_callers"`
	TimeoutDestination   calling.DestPatch `json:"timeout_destination"`
	FullDestination      calling.DestPatch `json:"full_destination"`
	NoAgentsDestination  calling.DestPatch `json:"no_agents_destination"`
	StatsReset           *string           `json:"stats_reset"`
	Agents               *[]agentIn        `json:"agents"`
}

func set[T any](dst *T, v *T) {
	if v != nil {
		*dst = *v
	}
}

// apply puts the sent members onto x. Agents keep their login state unless
// it is sent; new ones start logged in.
func (f fields) apply(x *queuestore.Queue) error {
	set(&x.Number, f.Number)
	if f.DepartmentID != nil {
		id, ok := routeutil.ParseID(*f.DepartmentID)
		if !ok {
			return calling.ErrDepartmentInvalid
		}
		x.DepartmentID = id
	}
	set(&x.Name, f.Name)
	set(&x.Strategy, f.Strategy)
	set(&x.Escalation, f.Escalation)
	set(&x.EscalationSeconds, f.EscalationSeconds)
	set(&x.RingSeconds, f.RingSeconds)
	set(&x.MaxWaitSeconds, f.MaxWaitSeconds)
	set(&x.MaxCallers, f.MaxCallers)
	set(&x.WrapUpSeconds, f.WrapUpSeconds)
	set(&x.Priority, f.Priority)
	set(&x.SLASeconds, f.SLASeconds)
	set(&x.MissedCallsLogout, f.MissedCallsLogout)
	set(&x.MusicClass, f.MusicClass)
	set(&x.Language, f.Language)
	set(&x.PromptSetID, f.PromptSetID)
	set(&x.IntroPrompt, f.IntroPrompt)
	set(&x.IntroFull, f.IntroFull)
	set(&x.PositionIntervalSeconds, f.PositionIntervalSeconds)
	set(&x.AnnounceWait, f.AnnounceWait)
	set(&x.ComfortPrompts, f.ComfortPrompts)
	set(&x.ComfortIntervalSeconds, f.ComfortIntervalSeconds)
	set(&x.ComfortRandom, f.ComfortRandom)
	set(&x.Callback, f.Callback)
	set(&x.CallbackAfterSeconds, f.CallbackAfterSeconds)
	set(&x.CallbackKey, f.CallbackKey)
	set(&x.CallbackOnTimeout, f.CallbackOnTimeout)
	set(&x.LeavePrompts, f.LeavePrompts)
	set(&x.FollowupDays, f.FollowupDays)
	set(&x.ScheduleID, f.ScheduleID)
	set(&x.SupervisorMails, f.SupervisorMails)
	set(&x.RingMobiles, f.RingMobiles)
	set(&x.ShowName, f.ShowName)
	set(&x.ChatLimit, f.ChatLimit)
	set(&x.ChatDuringCalls, f.ChatDuringCalls)
	set(&x.RecordingTranscripts, f.RecordingTranscripts)
	set(&x.CallbackPrefix, f.CallbackPrefix)
	set(&x.PriorityCallers, f.PriorityCallers)
	set(&x.StatsReset, f.StatsReset)
	for _, p := range []struct {
		in  calling.DestPatch
		out **calling.Destination
	}{{f.TimeoutDestination, &x.TimeoutDestination}, {f.FullDestination, &x.FullDestination}, {f.NoAgentsDestination, &x.NoAgentsDestination}} {
		if p.in.Set {
			*p.out = p.in.Value
		}
	}
	if x.ComfortPrompts == nil {
		x.ComfortPrompts = []string{}
	}
	if x.PriorityCallers == nil {
		x.PriorityCallers = []string{}
	}
	if f.Agents != nil {
		was := map[int64]queuestore.Agent{}
		for _, a := range x.Agents {
			was[a.ExtensionID] = a
		}
		list := []queuestore.Agent{}
		for _, in := range *f.Agents {
			id, ok := routeutil.ParseID(in.ExtensionID)
			if !ok {
				return queuestore.ErrAgentInvalid
			}
			a := queuestore.Agent{ExtensionID: id, Skill: 1, LoggedIn: true}
			if old, ok := was[id]; ok {
				a.Skill, a.LoggedIn = old.Skill, old.LoggedIn
			}
			set(&a.Skill, in.Skill)
			set(&a.LoggedIn, in.LoggedIn)
			list = append(list, a)
		}
		x.Agents = list
	}
	return nil
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var in fields
	if !kit.Bind(w, r, &in) {
		return
	}
	x := queuestore.Defaults()
	if in.DepartmentID == nil {
		dept, err := access.DefaultDepartment(r.Context(), h.d.Store)
		if err != nil {
			routeutil.Internal(w, r, "department", err)
			return
		}
		x.DepartmentID = dept
	}
	if err := in.apply(&x); err != nil {
		fail(w, r, "", err)
		return
	}
	if !authn.Grants(r).HasIn("queue.edit", x.DepartmentID) {
		routeutil.Forbidden(w, r, "queue.edit")
		return
	}
	if x.RecordingTranscripts == calling.TranscriptsOn {
		if err := routeutil.MayTurnTranscriptsOn(r, h.a); err != nil {
			fail(w, r, "", err)
			return
		}
	}
	var id int64
	if !h.write(w, r, "create", func(tx *store.Tx) error {
		if err := music.CheckClass(r.Context(), h.d.Store, h.d.Media, tx, x.MusicClass); err != nil {
			return err
		}
		if err := routeutil.MayNamePromptSet(r, tx, x.PromptSetID, ""); err != nil {
			return err
		}
		var err error
		if id, err = h.s.Store.Create(r.Context(), tx, x); err != nil {
			return err
		}
		details := map[string]any{"number": x.Number, "name": x.Name, "strategy": x.Strategy}
		if x.RecordingTranscripts != calling.TranscriptsServer {
			details["recording_transcripts"] = x.RecordingTranscripts
		}
		return audit(r, tx, auditlog.Entry{Action: "queue.created", TargetType: "queue", TargetID: idText(id),
			DepartmentID: x.DepartmentID, Details: details})
	}) {
		return
	}
	out, err := queuestore.Get(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	kit.Created(w, r, out)
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	x, ok := h.load(w, r, "queue.edit")
	if !ok {
		return
	}
	var in fields
	if !kit.Bind(w, r, &in) {
		return
	}
	old := x
	if err := in.apply(&x); err != nil {
		fail(w, r, "", err)
		return
	}
	if x.DepartmentID != old.DepartmentID && !authn.Grants(r).HasIn("queue.edit", x.DepartmentID) {
		routeutil.Forbidden(w, r, "queue.edit")
		return
	}
	keeping := h.a.Keeping()
	defer keeping.Done()
	if !h.write(w, r, "update", func(tx *store.Tx) error {
		if err := routeutil.StillUnchanged(r.Context(), tx, r, "queues", x.ID); err != nil {
			return err
		}
		// Agents sign in and out all the time, which is no change of the
		// queue: their logins as they are now, not as read before the lock
		var err error
		if x.Agents, err = queuestore.AgentsForUpdate(r.Context(), tx, x.ID); err != nil {
			return err
		}
		if err := (fields{Agents: in.Agents}).apply(&x); err != nil {
			return err
		}
		if x.MusicClass != old.MusicClass {
			if err := music.CheckClass(r.Context(), h.d.Store, h.d.Media, tx, x.MusicClass); err != nil {
				return err
			}
		}
		before, err := calling.Transcripts(r.Context(), tx, "queues", x.ID)
		if err != nil {
			return err
		}
		if err := routeutil.MayNamePromptSet(r, tx, x.PromptSetID, old.PromptSetID); err != nil {
			return err
		}
		rules, err := routeutil.BeforeMove(r.Context(), tx)
		if err != nil {
			return err
		}
		if err := h.s.Store.Update(r.Context(), tx, x); err != nil {
			return err
		}
		details := map[string]any{"number": x.Number, "name": x.Name}
		if x.DepartmentID != old.DepartmentID {
			keep, err := rules.Keep(r.Context(), tx, recording.Moved{QueueID: idText(x.ID), From: idText(old.DepartmentID), To: idText(x.DepartmentID)})
			if err != nil {
				return err
			}
			if !keeping.MayKeepLess(w, r, authn.RetentionToken, keep...) {
				return routeutil.ErrAnswered
			}
			authn.KeepAudit(details, keep...)
		}
		if in.RecordingTranscripts != nil {
			if err := calling.SetTranscripts(r.Context(), tx, "queues", x.ID, *in.RecordingTranscripts,
				func() error { return routeutil.MayTurnTranscriptsOn(r, h.a) }); err != nil {
				return err
			}
		}
		if err := calling.TranscriptsChanged(r.Context(), tx, "queues", x.ID, before, details); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "queue.updated", TargetType: "queue", TargetID: idText(x.ID),
			DepartmentID: x.DepartmentID, Details: details})
	}) {
		return
	}
	out, err := queuestore.Get(r.Context(), h.d.Store, x.ID)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	kit.OK(w, r, out)
}

func (h *handlers) delete(w http.ResponseWriter, r *http.Request) {
	x, ok := h.load(w, r, "queue.edit")
	if !ok {
		return
	}
	if !h.write(w, r, "delete", func(tx *store.Tx) error {
		if err := h.s.Store.Delete(r.Context(), tx, x.ID); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "queue.deleted", TargetType: "queue", TargetID: idText(x.ID),
			DepartmentID: x.DepartmentID, Details: map[string]any{"number": x.Number, "name": x.Name}})
	}) {
		return
	}
	// The number space changed for the directory and DIDs may have lost
	// their destination.
	if h.d.Calling != nil {
		h.d.Calling.Changed()
	}
	kit.OK(w, r, nil)
}

// Live state.

type agentCounts struct {
	Available int `json:"available"`
	Ringing   int `json:"ringing"`
	Busy      int `json:"busy"`
	WrapUp    int `json:"wrap_up"`
	OnBreak   int `json:"on_break"`
	LoggedOut int `json:"logged_out"`
}

type counters struct {
	Since             httpx.Time `json:"since"`
	Calls             int        `json:"calls"`
	Answered          int        `json:"answered"`
	AnsweredInSLA     int        `json:"answered_in_sla"`
	Abandoned         int        `json:"abandoned"`
	TimedOut          int        `json:"timed_out"`
	Full              int        `json:"full"`
	NoAgents          int        `json:"no_agents"`
	Missed            int        `json:"missed"`
	SLABreached       int        `json:"sla_breached"`
	CallbacksBooked   int        `json:"callbacks_booked"`
	CallbacksAnswered int        `json:"callbacks_answered"`
	CallbacksFailed   int        `json:"callbacks_failed"`
	WaitMS            int64      `json:"wait_ms"`
	TalkMS            int64      `json:"talk_ms"`
	AverageWaitMS     int64      `json:"average_wait_ms"`
	AverageTalkMS     int64      `json:"average_talk_ms"`
	// ServiceLevelPercent is the share of answered callers who waited no
	// longer than the SLA time; null without an SLA time or an answer.
	ServiceLevelPercent *int `json:"service_level_percent"`
}

type liveSummary struct {
	Waiting             int         `json:"waiting"`
	LongestWaitingSince *httpx.Time `json:"longest_waiting_since"`
	Agents              agentCounts `json:"agents"`
	Counters            counters    `json:"counters"`
}

func summary(s queues.LiveSummary) liveSummary {
	c := s.Counters
	out := liveSummary{
		Waiting: s.Waiting,
		Agents: agentCounts{
			Available: s.Agents[queues.AgentAvailable], Ringing: s.Agents[queues.AgentRinging],
			Busy: s.Agents[queues.AgentBusy], WrapUp: s.Agents[queues.AgentWrapUp],
			OnBreak: s.Agents[queues.AgentOnBreak], LoggedOut: s.Agents[queues.AgentLoggedOut],
		},
		Counters: counters{
			Since: httpx.Time{Time: c.Since}, Calls: c.Calls, Answered: c.Answered, AnsweredInSLA: c.AnsweredInSLA,
			Abandoned: c.Abandoned, TimedOut: c.TimedOut, Full: c.Full, NoAgents: c.NoAgents, Missed: c.Missed,
			SLABreached: c.SLABreached, CallbacksBooked: c.CallbacksBooked, CallbacksAnswered: c.CallbacksAnswered,
			CallbacksFailed: c.CallbacksFailed, WaitMS: c.WaitMS, TalkMS: c.TalkMS,
		},
	}
	if !s.LongestSince.IsZero() {
		t := httpx.Time{Time: s.LongestSince}
		out.LongestWaitingSince = &t
	}
	if c.Answered > 0 {
		out.Counters.AverageWaitMS = c.WaitMS / int64(c.Answered)
		if c.AnsweredInSLA > 0 || c.SLABreached > 0 {
			p := c.AnsweredInSLA * 100 / c.Answered
			out.Counters.ServiceLevelPercent = &p
		}
	}
	if c.Talked > 0 {
		out.Counters.AverageTalkMS = c.TalkMS / int64(c.Talked)
	}
	return out
}

type liveCaller struct {
	Position     int        `json:"position"`
	Number       string     `json:"number"`
	Name         string     `json:"name"`
	WaitingSince httpx.Time `json:"waiting_since"`
	Priority     bool       `json:"priority"`
	SLABreached  bool       `json:"sla_breached"`
	Callback     bool       `json:"callback"`
	Ringing      []string   `json:"ringing_extension_ids"`
}

type liveAgent struct {
	ExtensionID string      `json:"extension_id"`
	Number      string      `json:"number"`
	Name        string      `json:"name"`
	Skill       int         `json:"skill"`
	State       string      `json:"state"`
	WrapUpUntil *httpx.Time `json:"wrap_up_until"`
	Answered    int         `json:"answered"`
	TalkMS      int64       `json:"talk_ms"`
	MissedInRow int         `json:"missed_in_row"`
}

type liveQueue struct {
	QueueID string `json:"queue_id"`
	liveSummary
	Callers []liveCaller `json:"callers"`
	Agents  []liveAgent  `json:"agent_states"`
	// Chats are the queue's chat numbers, beside the calls' (#523).
	Chats chat.QueueChats `json:"chats"`
}

func (h *handlers) live(w http.ResponseWriter, r *http.Request) {
	x, ok := h.load(w, r, "queue.view")
	if !ok {
		return
	}
	l, err := h.s.Manager.Live(r.Context(), idText(x.ID))
	switch {
	case errors.Is(err, queues.ErrNotRunning), errors.Is(err, queues.ErrUnknownQueue):
		// The engine does not run, or has not loaded the queue yet.
		off(w, r)
		return
	case err != nil:
		routeutil.Internal(w, r, "live", err)
		return
	}
	names := map[string]queuestore.Agent{}
	for _, a := range x.Agents {
		names[idText(a.ExtensionID)] = a
	}
	out := liveQueue{QueueID: idText(x.ID), liveSummary: summary(l.LiveSummary), Callers: []liveCaller{}, Agents: []liveAgent{}}
	chats, err := chat.QueueChatNumbers(r.Context(), h.d.Store, map[string]chat.QueueWindow{
		out.QueueID: {Since: l.Counters.Since, SLASeconds: x.SLASeconds}})
	if err != nil {
		routeutil.Internal(w, r, "chats", err)
		return
	}
	out.Chats = chats[out.QueueID]
	for _, c := range l.Callers {
		out.Callers = append(out.Callers, liveCaller{Position: c.Position, Number: c.Number, Name: c.Name,
			WaitingSince: httpx.Time{Time: c.Since}, Priority: c.Priority, SLABreached: c.SLABreached, Callback: c.Callback,
			Ringing: c.Ringing})
	}
	for _, a := range l.Members {
		la := liveAgent{ExtensionID: a.ExtensionID, Number: names[a.ExtensionID].Number, Name: names[a.ExtensionID].Name,
			Skill: a.Skill, State: string(a.State), Answered: a.Answered, TalkMS: a.TalkMS, MissedInRow: a.MissedInRow}
		if !a.WrapUpUntil.IsZero() {
			t := httpx.Time{Time: a.WrapUpUntil}
			la.WrapUpUntil = &t
		}
		out.Agents = append(out.Agents, la)
	}
	kit.OK(w, r, out)
}

func (h *handlers) resetCounters(w http.ResponseWriter, r *http.Request) {
	x, ok := h.load(w, r, "queue.edit")
	if !ok {
		return
	}
	// The entry is written first and the counters reset inside its
	// transaction: a failed entry resets nothing, a refused reset writes
	// no entry (#362)
	var reset error
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if err := audit(r, tx, auditlog.Entry{Action: "queue.counters_reset", TargetType: "queue", TargetID: idText(x.ID),
			DepartmentID: x.DepartmentID}); err != nil {
			return err
		}
		reset = h.s.Manager.ResetCounters(r.Context(), idText(x.ID))
		return reset
	})
	if errors.Is(reset, queues.ErrNotRunning) || errors.Is(reset, queues.ErrUnknownQueue) {
		off(w, r)
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "reset", err)
		return
	}
	kit.OK(w, r, nil)
}

type loginIn struct {
	LoggedIn *bool `json:"logged_in"`
}

// setAgent logs an agent of a queue in or out on their behalf.
func (h *handlers) setAgent(w http.ResponseWriter, r *http.Request) {
	x, ok := h.load(w, r, "queue.agents")
	if !ok {
		return
	}
	ext, ok := pathID(w, r, "extension_id", queuestore.ErrNotAnAgent)
	if !ok {
		return
	}
	var in loginIn
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.LoggedIn == nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.invalid_body", "invalid_body")
		return
	}
	if !h.login(w, r, x.ID, ext, *in.LoggedIn, "supervisor") {
		return
	}
	out, err := queuestore.Get(r.Context(), h.d.Store, x.ID)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	for _, a := range out.Agents {
		if a.ExtensionID == ext {
			kit.OK(w, r, a)
			return
		}
	}
	fail(w, r, "", queuestore.ErrNotAnAgent)
}

// login writes a login or logout with an audit entry per queue that
// changed. queueID 0 means every queue of the extension.
func (h *handlers) login(w http.ResponseWriter, r *http.Request, queueID, ext int64, in bool, reason string) bool {
	return h.write(w, r, "login", func(tx *store.Tx) error { return h.loginTx(r, tx, queueID, ext, in, reason) })
}

func (h *handlers) loginTx(r *http.Request, tx *store.Tx, queueID, ext int64, in bool, reason string) error {
	changed, err := h.s.Store.SetLogin(r.Context(), tx, queueID, ext, in)
	if err != nil {
		return err
	}
	for _, q := range changed {
		x, err := queuestore.Get(r.Context(), tx, q)
		if err != nil {
			return err
		}
		e := auditlog.Entry{TargetType: "queue", TargetID: idText(q), DepartmentID: x.DepartmentID,
			Details: map[string]any{"extension_id": idText(ext), "reason": reason}}
		if in {
			e.Action = "queue.agent_logged_in"
		} else {
			e.Action = "queue.agent_logged_out"
		}
		if err := audit(r, tx, e); err != nil {
			return err
		}
	}
	return nil
}
