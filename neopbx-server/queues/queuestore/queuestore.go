// Package queuestore keeps the call queues in the store: the queues with
// their settings, their agents with skill level and login state, and the
// extensions on a break. It checks every write, takes each queue's number
// in the number space, and turns the tables into the Snapshot the engine's
// queue Manager runs on. docs/queues.md describes the model.
package queuestore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/announcements"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

// The queue is a destination kind of core calling, and a queue's three
// destinations are references the delete of any destination releases.
func init() {
	calling.RegisterDestinationKind(calling.DestinationKind{Name: queues.Kind, Department: func(ctx context.Context, q store.Querier, id int64) (int64, error) {
		var dept int64
		err := q.QueryRow(ctx, `SELECT department_id FROM queues WHERE id = ?`, id).Scan(&dept)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, calling.ErrDestinationInvalid
		}
		return dept, err
	}, Departments: calling.DepartmentsIn("queues")})
	for _, c := range []string{"timeout", "full", "no_agents"} {
		calling.RegisterDestinationColumns(calling.DestinationColumns{Table: "queues", KindColumn: c + "_kind", IDColumn: c + "_id",
			OnRelease: calling.ReleaseClear, Department: "department_id", Owner: queues.Kind})
	}
	announcements.RegisterUse(func(ctx context.Context, q store.Querier, add func(string, announcements.Use)) error {
		all, _, err := List(ctx, q, access.Scope{All: true}, Filter{}, 1_000_000, 0)
		for _, x := range all {
			for _, key := range append([]string{x.IntroPrompt}, x.ComfortPrompts...) {
				add(key, announcements.Use{Kind: queues.Kind, ID: strconv.FormatInt(x.ID, 10), Name: x.Name, DepartmentID: x.DepartmentID})
			}
		}
		return err
	})
	// The number space names a queue's number by the queue.
	calling.RegisterNumberNames(queues.Kind, "queues")
}

// checkDestination checks that a destination exists and, in multi-company
// mode, that it lies in the queue's department.
func checkDestination(ctx context.Context, q store.Querier, d *calling.Destination, departmentID int64) error {
	dept, err := calling.DestinationDepartment(ctx, q, *d)
	if err != nil {
		return err
	}
	multi, err := access.MultiCompany(ctx, q)
	if err != nil || !multi {
		return err
	}
	if dept != departmentID {
		return calling.ErrDestinationInvalid
	}
	return nil
}

func problem(status int, code string) error { return &calling.Problem{Status: status, Code: code} }

// The refusals of the package, by code; each has the text api_errors.<code>.
var (
	ErrQueueNotFound   = problem(http.StatusNotFound, "queue_not_found")
	ErrStrategyInvalid = problem(http.StatusBadRequest, "queue_strategy_invalid")
	ErrTimingInvalid   = problem(http.StatusBadRequest, "queue_timing_invalid")
	ErrPromptInvalid   = problem(http.StatusBadRequest, "queue_prompt_invalid")
	ErrCallbackInvalid = problem(http.StatusBadRequest, "queue_callback_invalid")
	// ErrAnnouncementInvalid: a prompt names an announcement that is gone
	// or another company's (package announcements)
	ErrAnnouncementInvalid = problem(http.StatusBadRequest, announcements.ErrInvalid.Code)
	ErrPatternInvalid      = problem(http.StatusBadRequest, "queue_pattern_invalid")
	ErrAgentInvalid        = problem(http.StatusBadRequest, "queue_agent_invalid")
	ErrNotAnAgent          = problem(http.StatusNotFound, "queue_not_an_agent")
	// ErrQueueClosed: the queue is closed by its office hours, so no agent
	// logs in until they open (#308)
	ErrQueueClosed     = problem(http.StatusConflict, "queue_closed")
	ErrAgentSignedOut  = problem(http.StatusConflict, "queue_agent_signed_out")
	ErrQueueLoop       = problem(http.StatusBadRequest, "queue_loop")
	ErrMusicInvalid    = problem(http.StatusBadRequest, "queue_music_invalid")
	ErrLanguageInvalid = problem(http.StatusBadRequest, "queue_language_invalid")
	ErrNoExtension     = problem(http.StatusConflict, "queue_no_extension")
	// ErrSupervisorMailsInvalid: supervisor_mails names an event twice or
	// one that does not exist (#307)
	ErrSupervisorMailsInvalid = problem(http.StatusBadRequest, "queue_supervisor_mails_invalid")
	// ErrBreakOtherQueues: a break holds in every queue of the agent, and
	// the person may not change the agents of one of them (#567)
	ErrBreakOtherQueues = problem(http.StatusForbidden, "queue_break_other_queues")
	// ErrChatLimitInvalid: chat_limit is not 0 to MaxChatLimit (#523)
	ErrChatLimitInvalid = problem(http.StatusBadRequest, "queue_chat_limit_invalid")
)

// Refusals lists the refusals, so a test can check each has its text.
var Refusals = []error{
	ErrQueueNotFound, ErrStrategyInvalid, ErrTimingInvalid, ErrPromptInvalid, ErrCallbackInvalid,
	ErrPatternInvalid, ErrAgentInvalid, ErrNotAnAgent, ErrQueueLoop, ErrMusicInvalid, ErrLanguageInvalid,
	ErrNoExtension, ErrQueueClosed, ErrSupervisorMailsInvalid, ErrBreakOtherQueues, ErrChatLimitInvalid,
	ErrAnnouncementInvalid,
}

// Queue is a row of queues with its agents, as the API answers it.
type Queue struct {
	ID           int64  `json:"id,string"`
	Number       string `json:"number"`
	DepartmentID int64  `json:"department_id,string"`
	Name         string `json:"name"`

	Strategy          string `json:"strategy"`
	Escalation        string `json:"escalation"`
	EscalationSeconds int    `json:"escalation_seconds"`
	RingSeconds       int    `json:"ring_seconds"`
	MaxWaitSeconds    int    `json:"max_wait_seconds"`
	MaxCallers        int    `json:"max_callers"`
	WrapUpSeconds     int    `json:"wrap_up_seconds"`
	Priority          int    `json:"priority"`
	SLASeconds        int    `json:"sla_seconds"`
	MissedCallsLogout int    `json:"missed_calls_logout"`

	MusicClass              string   `json:"music_class"`
	Language                string   `json:"language"`
	PromptSetID             string   `json:"prompt_set_id"`
	IntroPrompt             string   `json:"intro_prompt"`
	IntroFull               bool     `json:"intro_full"`
	PositionIntervalSeconds int      `json:"position_interval_seconds"`
	AnnounceWait            bool     `json:"announce_wait"`
	ComfortPrompts          []string `json:"comfort_prompts"`
	ComfortIntervalSeconds  int      `json:"comfort_interval_seconds"`
	ComfortRandom           bool     `json:"comfort_random"`

	Callback             string `json:"callback"`
	CallbackAfterSeconds int    `json:"callback_after_seconds"`
	CallbackKey          string `json:"callback_key"`
	CallbackOnTimeout    bool   `json:"callback_on_timeout"`
	CallbackPrefix       string `json:"callback_prefix"`

	PriorityCallers []string `json:"priority_callers"`

	// LeavePrompts plays queue.full or queue.no_agents to a caller before
	// the queue sends them on or hangs up (#310).
	LeavePrompts bool `json:"leave_prompts"`
	// ScheduleID is the schedule whose office hours the queue follows
	// (#308): outside its open hours the agents are logged out. "" none.
	ScheduleID string `json:"schedule_id"`
	// HoursClosed is set while the office hours are closed: no agent logs
	// in until they open.
	HoursClosed bool `json:"-"`
	// FollowupDays is how many days the queue's abandoned calls stay on
	// its team's follow-up list (#309); 0 keeps no list.
	FollowupDays int `json:"followup_days"`
	// SupervisorMails are the events the queue's supervisors are mailed
	// about (#307), of queues.NoticeKinds.
	SupervisorMails []string `json:"supervisor_mails"`
	// RingMobiles rings an agent's mobile number with their devices while
	// the agent's status rings it (#313).
	RingMobiles bool `json:"ring_mobiles"`
	// ShowName puts the queue's name before or after the caller's name on
	// the agents' ringing devices (#2663): off, before or after.
	ShowName string `json:"show_name"`
	// ChatLimit is how many open chats an agent may hold before the queue
	// offers them no other (#523); 0 is no limit. ChatDuringCalls offers
	// chats to agents on a call or in wrap-up too.
	ChatLimit       int  `json:"chat_limit"`
	ChatDuringCalls bool `json:"chat_during_calls"`
	// RecordingTranscripts is whether the recordings of the queue's calls
	// get a transcript, one of calling.TranscriptChoices (#602).
	RecordingTranscripts string `json:"recording_transcripts"`

	TimeoutDestination  *calling.Destination `json:"timeout_destination"`
	FullDestination     *calling.Destination `json:"full_destination"`
	NoAgentsDestination *calling.Destination `json:"no_agents_destination"`

	StatsReset string `json:"stats_reset"`

	Agents []Agent `json:"agents"`

	CreatedAt httpx.Time `json:"created_at"`
	UpdatedAt httpx.Time `json:"updated_at"`
}

// Agent is an extension in a queue.
type Agent struct {
	ExtensionID int64  `json:"extension_id,string"`
	Number      string `json:"number"`
	Name        string `json:"name"`
	Skill       int    `json:"skill"`
	LoggedIn    bool   `json:"logged_in"`
	// changedAt is when the login last changed, for the engine (#362).
	changedAt httpx.Time
}

// Defaults returns a new queue's settings.
func Defaults() Queue {
	return Queue{
		Strategy: string(queues.RingAll), Escalation: string(queues.EscalateAvailability), EscalationSeconds: 30, ShowName: string(engine.ShowNameOff),
		RingSeconds: 20, Callback: string(queues.CallbackOff), CallbackAfterSeconds: 120, CallbackKey: "2",
		StatsReset: string(queues.ResetDaily), ComfortPrompts: []string{}, PriorityCallers: []string{}, Agents: []Agent{},
		LeavePrompts: true, FollowupDays: 7, ChatLimit: DefaultChatLimit, RecordingTranscripts: calling.TranscriptsServer,
		SupervisorMails: []string{string(queues.NoticeCallbackFailed), string(queues.NoticeAgentLoggedOut)},
	}
}

var (
	rePrompt   = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,79}$`)
	reMusic    = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)
	reLanguage = regexp.MustCompile(`^[a-z]{2}(-[A-Z]{2})?$`)
	rePattern  = regexp.MustCompile(`^(\*|\*?\+?[0-9]{1,15}\*?)$`)
	reKey      = regexp.MustCompile(`^[0-9*#]$`)
	rePrefix   = regexp.MustCompile(`^[0-9]{0,4}$`)
)

// DefaultChatLimit is how many open chats a new queue lets an agent hold
// before it offers them no other; MaxChatLimit is the most it may be.
const (
	DefaultChatLimit = 3
	MaxChatLimit     = 100
)

func inRange(v, lo, hi int) bool { return v >= lo && v <= hi }

// interval is zero (off) or between lo and hi.
func interval(v, lo, hi int) bool { return v == 0 || inRange(v, lo, hi) }

// check checks every field of a queue but its number, department and
// destinations.
func check(x *Queue) error {
	if x.Name != strings.TrimSpace(x.Name) || x.Name == "" || utf8.RuneCountInString(x.Name) > 80 ||
		strings.ContainsFunc(x.Name, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return calling.ErrNameInvalid
	}
	if !slices.Contains(queues.Strategies, queues.Strategy(x.Strategy)) ||
		!slices.Contains(queues.Escalations, queues.Escalation(x.Escalation)) ||
		!slices.Contains(queues.Resets, queues.Reset(x.StatsReset)) {
		return ErrStrategyInvalid
	}
	if !inRange(x.RingSeconds, 5, 600) || !inRange(x.EscalationSeconds, 5, 3600) || !inRange(x.MaxWaitSeconds, 0, 86400) ||
		!inRange(x.MaxCallers, 0, 1000) || !inRange(x.WrapUpSeconds, 0, 3600) || !inRange(x.Priority, 0, 100) ||
		!inRange(x.SLASeconds, 0, 3600) || !inRange(x.MissedCallsLogout, 0, 20) || !inRange(x.FollowupDays, 0, 365) ||
		!interval(x.PositionIntervalSeconds, 15, 3600) || !interval(x.ComfortIntervalSeconds, 10, 3600) {
		return ErrTimingInvalid
	}
	if !slices.Contains(engine.ShowNames, engine.ShowName(x.ShowName)) {
		return calling.ErrShowNameInvalid
	}
	if !inRange(x.ChatLimit, 0, MaxChatLimit) {
		return ErrChatLimitInvalid
	}
	if !slices.Contains(calling.TranscriptChoices, x.RecordingTranscripts) {
		return calling.ErrRecordingTranscriptsInvalid
	}
	if x.MusicClass != "" && !reMusic.MatchString(x.MusicClass) {
		return ErrMusicInvalid
	}
	if x.Language != "" && !reLanguage.MatchString(x.Language) {
		return ErrLanguageInvalid
	}
	if x.IntroPrompt != "" && !rePrompt.MatchString(x.IntroPrompt) {
		return ErrPromptInvalid
	}
	if len(x.ComfortPrompts) > 15 {
		return ErrPromptInvalid
	}
	if x.SupervisorMails == nil {
		x.SupervisorMails = []string{}
	}
	mails := map[string]bool{}
	for _, k := range x.SupervisorMails {
		if !slices.Contains(queues.NoticeKinds, queues.NoticeKind(k)) || mails[k] {
			return ErrSupervisorMailsInvalid
		}
		mails[k] = true
	}
	for _, p := range x.ComfortPrompts {
		if !rePrompt.MatchString(p) {
			return ErrPromptInvalid
		}
	}
	if x.Callback != string(queues.CallbackOff) && x.Callback != string(queues.CallbackOffer) {
		return ErrCallbackInvalid
	}
	if !inRange(x.CallbackAfterSeconds, 0, 3600) || !reKey.MatchString(x.CallbackKey) || !rePrefix.MatchString(x.CallbackPrefix) {
		return ErrCallbackInvalid
	}
	if len(x.PriorityCallers) > 100 {
		return ErrPatternInvalid
	}
	for _, p := range x.PriorityCallers {
		if !rePattern.MatchString(p) {
			return ErrPatternInvalid
		}
	}
	if len(x.Agents) > 500 {
		return ErrAgentInvalid
	}
	seen := map[int64]bool{}
	for _, a := range x.Agents {
		if seen[a.ExtensionID] || !inRange(a.Skill, 1, queues.MaxSkill) {
			return ErrAgentInvalid
		}
		seen[a.ExtensionID] = true
	}
	return nil
}

// Store is the queues' part of the store. Changed tells the engine.
type Store struct {
	db  *store.DB
	now func() time.Time
	// Changed runs after every committed write that the engine must know.
	onChange []func()
}

// New returns the store of the queues.
func New(db *store.DB) *Store { return &Store{db: db, now: time.Now} }

// SetClock sets the clock, for tests.
func (s *Store) SetClock(now func() time.Time) { s.now = now }

// OnChange adds a function that runs after Changed.
func (s *Store) OnChange(fn func()) { s.onChange = append(s.onChange, fn) }

// Changed says a write the engine must know was committed.
func (s *Store) Changed() {
	for _, fn := range s.onChange {
		fn()
	}
}

const columns = `q.id, q.number, q.department_id, q.name, q.strategy, q.escalation, q.escalation_seconds, q.ring_seconds,
	q.max_wait_seconds, q.max_callers, q.wrap_up_seconds, q.priority, q.sla_seconds, q.missed_calls_logout,
	q.music_class, q.language, q.intro_prompt, q.intro_full, q.position_interval_seconds, q.announce_wait,
	q.comfort_prompts, q.comfort_interval_seconds, q.comfort_random, q.callback, q.callback_after_seconds,
	q.callback_key, q.callback_on_timeout, q.callback_prefix, q.priority_callers, q.timeout_kind, q.timeout_id,
	q.full_kind, q.full_id, q.no_agents_kind, q.no_agents_id, q.leave_prompts, q.followup_days, q.schedule_id, q.hours_closed, q.supervisor_mails, q.ring_mobiles, q.show_name, q.chat_limit, q.chat_during_calls, q.recording_transcripts, COALESCE(q.prompt_set_id, 0), q.stats_reset, q.created_at, q.updated_at`

func scan(r interface{ Scan(...any) error }) (Queue, error) {
	var x Queue
	var introFull, announce, random, onTimeout, leave, closed, mobiles, chatCalls int
	var comfort, prio, mails string
	var set int64
	var tk, ti, fk, fi, nk, ni string
	err := r.Scan(&x.ID, &x.Number, &x.DepartmentID, &x.Name, &x.Strategy, &x.Escalation, &x.EscalationSeconds,
		&x.RingSeconds, &x.MaxWaitSeconds, &x.MaxCallers, &x.WrapUpSeconds, &x.Priority, &x.SLASeconds,
		&x.MissedCallsLogout, &x.MusicClass, &x.Language, &x.IntroPrompt, &introFull, &x.PositionIntervalSeconds,
		&announce, &comfort, &x.ComfortIntervalSeconds, &random, &x.Callback, &x.CallbackAfterSeconds,
		&x.CallbackKey, &onTimeout, &x.CallbackPrefix, &prio, &tk, &ti, &fk, &fi, &nk, &ni, &leave, &x.FollowupDays, &x.ScheduleID, &closed, &mails, &mobiles, &x.ShowName, &x.ChatLimit, &chatCalls, &x.RecordingTranscripts, &set, &x.StatsReset,
		&x.CreatedAt, &x.UpdatedAt)
	if err != nil {
		return x, err
	}
	x.IntroFull, x.AnnounceWait, x.ComfortRandom, x.CallbackOnTimeout = introFull == 1, announce == 1, random == 1, onTimeout == 1
	x.LeavePrompts, x.HoursClosed, x.RingMobiles, x.ChatDuringCalls = leave == 1, closed == 1, mobiles == 1, chatCalls == 1
	x.ComfortPrompts, x.PriorityCallers = []string{}, []string{}
	_ = json.Unmarshal([]byte(comfort), &x.ComfortPrompts)
	_ = json.Unmarshal([]byte(prio), &x.PriorityCallers)
	x.SupervisorMails = []string{}
	_ = json.Unmarshal([]byte(mails), &x.SupervisorMails)
	x.PromptSetID = access.PromptSetText(set)
	x.TimeoutDestination = dest(tk, ti)
	x.FullDestination = dest(fk, fi)
	x.NoAgentsDestination = dest(nk, ni)
	x.Agents = []Agent{}
	return x, nil
}

func dest(kind, id string) *calling.Destination {
	if kind == "" {
		return nil
	}
	return &calling.Destination{Kind: kind, ID: id}
}

func destCols(d *calling.Destination) (string, string) {
	if d == nil {
		return "", ""
	}
	return d.Kind, d.ID
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func jsonList(l []string) string {
	if l == nil {
		l = []string{}
	}
	b, _ := json.Marshal(l)
	return string(b)
}

// Filter narrows a list of queues.
type Filter struct {
	// Search matches the number or the name.
	Search       string
	DepartmentID int64
	// ExtensionID keeps the queues the extension is an agent of, in
	// multi-company mode those of its company (#766).
	ExtensionID int64
	// IDs, when not empty, keeps only these queues.
	IDs []int64
}

// List lists the queues in scope by number, with their agents.
func List(ctx context.Context, q store.Querier, scope access.Scope, f Filter, limit, offset int) ([]Queue, int, error) {
	cond, args := scope.SQL("q.department_id")
	if f.Search != "" {
		cond += ` AND (q.number LIKE ? ESCAPE '\' OR ` + store.LowerFor("q.name", f.Search) + ` LIKE ? ESCAPE '\')`
		like := "%" + store.EscapeLike(strings.ToLower(f.Search)) + "%"
		args = append(args, like, like)
	}
	if f.DepartmentID != 0 {
		cond += ` AND q.department_id = ?`
		args = append(args, f.DepartmentID)
	}
	if f.ExtensionID != 0 {
		cond += ` AND q.id IN (SELECT queue_id FROM queue_agents WHERE extension_id = ?) AND ` + access.ExtensionInCompanySQL("?", "q.department_id")
		args = append(args, f.ExtensionID, f.ExtensionID)
	}
	if len(f.IDs) > 0 {
		in, inArgs := store.In(f.IDs)
		cond += ` AND q.id IN ` + in
		args = append(args, inArgs...)
	}
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM queues q WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count queues: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+columns+` FROM queues q WHERE `+cond+
		` ORDER BY length(q.number), q.number LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list queues: %w", err)
	}
	out := []Queue{}
	for rows.Next() {
		x, err := scan(rows)
		if err != nil {
			rows.Close()
			return nil, 0, err
		}
		out = append(out, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if len(out) == 0 {
		return out, total, nil
	}
	ids := make([]int64, len(out))
	for i := range out {
		ids[i] = out[i].ID
	}
	byQueue, err := agentsOf(ctx, q, ids, "")
	if err != nil {
		return nil, 0, err
	}
	for i := range out {
		out[i].Agents = byQueue[out[i].ID]
	}
	return out, total, nil
}

func agents(ctx context.Context, q store.Querier, id int64) ([]Agent, error) {
	byQueue, err := agentsOf(ctx, q, []int64{id}, "")
	return byQueue[id], err
}

// AgentsForUpdate reads a queue's agents and holds their logins until the
// transaction ends.
func AgentsForUpdate(ctx context.Context, tx *store.Tx, id int64) ([]Agent, error) {
	byQueue, err := agentsOf(ctx, tx, []int64{id}, tx.Pick("", " FOR UPDATE OF a"))
	return byQueue[id], err
}

// agentsOf reads the agents of the queues with one query, by queue, each
// queue's in their order; a queue without agents has an empty list. lock is
// the clause that holds the rows, "" for none.
func agentsOf(ctx context.Context, q store.Querier, ids []int64, lock string) (map[int64][]Agent, error) {
	out := make(map[int64][]Agent, len(ids))
	for _, id := range ids {
		out[id] = []Agent{}
	}
	in, args := store.In(ids)
	rows, err := q.Query(ctx, `SELECT a.queue_id, a.extension_id, e.number, e.name, a.skill, a.logged_in, a.login_changed_at FROM queue_agents a
		JOIN extensions e ON e.id = a.extension_id WHERE a.queue_id IN `+in+` ORDER BY a.queue_id, a.position`+lock, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var queue int64
		var a Agent
		var loggedIn int
		if err := rows.Scan(&queue, &a.ExtensionID, &a.Number, &a.Name, &a.Skill, &loggedIn, &a.changedAt); err != nil {
			return nil, err
		}
		a.LoggedIn = loggedIn == 1
		out[queue] = append(out[queue], a)
	}
	return out, rows.Err()
}

// Get reads one queue with its agents.
func Get(ctx context.Context, q store.Querier, id int64) (Queue, error) {
	x, err := scan(q.QueryRow(ctx, `SELECT `+columns+` FROM queues q WHERE q.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrQueueNotFound
	}
	if err != nil {
		return x, err
	}
	x.Agents, err = agents(ctx, q, id)
	return x, err
}

// checkAll checks a queue against the store: its number, department,
// agents and destinations, and that its destinations lead into no loop
// of queues.
func checkAll(ctx context.Context, q store.Querier, x *Queue) error {
	if err := check(x); err != nil {
		return err
	}
	if err := calling.CheckInternalNumber(ctx, q, x.Number, x.DepartmentID); err != nil {
		return err
	}
	if err := (calling.OfficeHours{ScheduleID: x.ScheduleID}).Check(ctx, q, x.DepartmentID); err != nil {
		return err
	}
	var taken int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM numbers WHERE number = ? AND NOT (kind = ? AND owner_id = ?)`,
		x.Number, queues.Kind, x.ID).Scan(&taken); err != nil {
		return err
	}
	if taken > 0 {
		return calling.ErrNumberTaken
	}
	if _, found, err := access.GetDepartment(ctx, q, x.DepartmentID); err != nil {
		return err
	} else if !found {
		return calling.ErrDepartmentInvalid
	}
	if err := announcements.Check(ctx, q, x.DepartmentID, append([]string{x.IntroPrompt}, x.ComfortPrompts...)...); errors.Is(err, announcements.ErrInvalid) {
		return ErrAnnouncementInvalid
	} else if err != nil {
		return err
	}
	if _, err := access.CheckPromptSet(ctx, q, x.PromptSetID, x.DepartmentID); errors.Is(err, access.ErrPromptSet) {
		return calling.ErrPromptSetInvalid
	} else if err != nil {
		return err
	}
	multi, err := access.MultiCompany(ctx, q)
	if err != nil {
		return err
	}
	for _, a := range x.Agents {
		e, err := calling.GetExtension(ctx, q, a.ExtensionID)
		if err != nil {
			if errors.Is(err, calling.ErrExtensionNotFound) {
				return ErrAgentInvalid
			}
			return err
		}
		if multi && e.DepartmentID != x.DepartmentID {
			return ErrAgentInvalid
		}
	}
	for _, d := range []*calling.Destination{x.TimeoutDestination, x.FullDestination, x.NoAgentsDestination} {
		if d == nil {
			continue
		}
		if err := checkDestination(ctx, q, d, x.DepartmentID); err != nil {
			return err
		}
		if d.Kind == queues.Kind {
			if err := noLoop(ctx, q, x.ID, d.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// noLoop follows the queue destinations from next and refuses a chain
// that comes back to self.
func noLoop(ctx context.Context, q store.Querier, self int64, next string) error {
	seen := map[string]bool{}
	queue := []string{next}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if id == strconv.FormatInt(self, 10) {
			return ErrQueueLoop
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		var tk, ti, fk, fi, nk, ni string
		err := q.QueryRow(ctx, `SELECT timeout_kind, timeout_id, full_kind, full_id, no_agents_kind, no_agents_id
			FROM queues WHERE id = ?`, id).Scan(&tk, &ti, &fk, &fi, &nk, &ni)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		for _, p := range [][2]string{{tk, ti}, {fk, fi}, {nk, ni}} {
			if p[0] == queues.Kind {
				queue = append(queue, p[1])
			}
		}
	}
	return nil
}

// Create makes a queue and takes its number.
func (s *Store) Create(ctx context.Context, tx *store.Tx, x Queue) (int64, error) {
	if x.RecordingTranscripts == "" {
		x.RecordingTranscripts = calling.TranscriptsServer
	}
	if err := checkAll(ctx, tx, &x); err != nil {
		return 0, err
	}
	now := store.TimeValue(s.now())
	tk, ti := destCols(x.TimeoutDestination)
	fk, fi := destCols(x.FullDestination)
	nk, ni := destCols(x.NoAgentsDestination)
	id, err := tx.Insert(ctx, `INSERT INTO queues (number, department_id, name, strategy, escalation, escalation_seconds,
		ring_seconds, max_wait_seconds, max_callers, wrap_up_seconds, priority, sla_seconds, missed_calls_logout,
		music_class, language, intro_prompt, intro_full, position_interval_seconds, announce_wait, comfort_prompts,
		comfort_interval_seconds, comfort_random, callback, callback_after_seconds, callback_key, callback_on_timeout,
		callback_prefix, priority_callers, timeout_kind, timeout_id, full_kind, full_id, no_agents_kind, no_agents_id,
		leave_prompts, followup_days, schedule_id, supervisor_mails, ring_mobiles, show_name, chat_limit, chat_during_calls, recording_transcripts, prompt_set_id, stats_reset, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		x.Number, x.DepartmentID, x.Name, x.Strategy, x.Escalation, x.EscalationSeconds, x.RingSeconds,
		x.MaxWaitSeconds, x.MaxCallers, x.WrapUpSeconds, x.Priority, x.SLASeconds, x.MissedCallsLogout,
		x.MusicClass, x.Language, x.IntroPrompt, boolInt(x.IntroFull), x.PositionIntervalSeconds,
		boolInt(x.AnnounceWait), jsonList(x.ComfortPrompts), x.ComfortIntervalSeconds, boolInt(x.ComfortRandom),
		x.Callback, x.CallbackAfterSeconds, x.CallbackKey, boolInt(x.CallbackOnTimeout), x.CallbackPrefix,
		jsonList(x.PriorityCallers), tk, ti, fk, fi, nk, ni, boolInt(x.LeavePrompts), x.FollowupDays, x.ScheduleID, jsonList(x.SupervisorMails), boolInt(x.RingMobiles), x.ShowName, x.ChatLimit, boolInt(x.ChatDuringCalls), x.RecordingTranscripts, access.PromptSetValue(x.PromptSetID), x.StatsReset, now, now)
	if err != nil {
		return 0, err
	}
	if err := calling.Reserve(ctx, tx, x.Number, queues.Kind, id, x.DepartmentID, s.now); err != nil {
		return 0, err
	}
	if err := s.writeAgents(ctx, tx, id, x.Agents); err != nil {
		return 0, err
	}
	return id, nil
}

// Update saves a queue with its agents as they are given.
func (s *Store) Update(ctx context.Context, tx *store.Tx, x Queue) error {
	old, err := Get(ctx, tx, x.ID)
	if err != nil {
		return err
	}
	if x.DepartmentID != old.DepartmentID {
		multi, err := access.MultiCompany(ctx, tx)
		if err != nil {
			return err
		}
		if multi {
			if err := calling.TranscriptsLeaveCompany(ctx, tx, "queues", x.ID); err != nil {
				return err
			}
		}
	}
	if err := checkAll(ctx, tx, &x); err != nil {
		return err
	}
	tk, ti := destCols(x.TimeoutDestination)
	fk, fi := destCols(x.FullDestination)
	nk, ni := destCols(x.NoAgentsDestination)
	if _, err := tx.Exec(ctx, `UPDATE queues SET number = ?, department_id = ?, name = ?, strategy = ?, escalation = ?,
		escalation_seconds = ?, ring_seconds = ?, max_wait_seconds = ?, max_callers = ?, wrap_up_seconds = ?,
		priority = ?, sla_seconds = ?, missed_calls_logout = ?, music_class = ?, language = ?, intro_prompt = ?,
		intro_full = ?, position_interval_seconds = ?, announce_wait = ?, comfort_prompts = ?,
		comfort_interval_seconds = ?, comfort_random = ?, callback = ?, callback_after_seconds = ?, callback_key = ?,
		callback_on_timeout = ?, callback_prefix = ?, priority_callers = ?, timeout_kind = ?, timeout_id = ?,
		full_kind = ?, full_id = ?, no_agents_kind = ?, no_agents_id = ?, leave_prompts = ?, followup_days = ?, schedule_id = ?, supervisor_mails = ?, ring_mobiles = ?, show_name = ?, chat_limit = ?, chat_during_calls = ?, prompt_set_id = ?, stats_reset = ?, updated_at = ?
		WHERE id = ?`,
		x.Number, x.DepartmentID, x.Name, x.Strategy, x.Escalation, x.EscalationSeconds, x.RingSeconds,
		x.MaxWaitSeconds, x.MaxCallers, x.WrapUpSeconds, x.Priority, x.SLASeconds, x.MissedCallsLogout,
		x.MusicClass, x.Language, x.IntroPrompt, boolInt(x.IntroFull), x.PositionIntervalSeconds,
		boolInt(x.AnnounceWait), jsonList(x.ComfortPrompts), x.ComfortIntervalSeconds, boolInt(x.ComfortRandom),
		x.Callback, x.CallbackAfterSeconds, x.CallbackKey, boolInt(x.CallbackOnTimeout), x.CallbackPrefix,
		jsonList(x.PriorityCallers), tk, ti, fk, fi, nk, ni, boolInt(x.LeavePrompts), x.FollowupDays, x.ScheduleID, jsonList(x.SupervisorMails), boolInt(x.RingMobiles), x.ShowName, x.ChatLimit, boolInt(x.ChatDuringCalls), access.PromptSetValue(x.PromptSetID), x.StatsReset, store.TimeValue(s.now()), x.ID); err != nil {
		return err
	}
	if old.Number != x.Number || old.DepartmentID != x.DepartmentID {
		if err := calling.Move(ctx, tx, queues.Kind, x.ID, x.Number, x.DepartmentID); err != nil {
			return err
		}
	}
	return s.writeAgents(ctx, tx, x.ID, x.Agents)
}

func (s *Store) writeAgents(ctx context.Context, tx *store.Tx, id int64, list []Agent) error {
	// An agent who stays keeps the marks of a logout by status or by
	// office hours, so they still come back afterwards
	type marks struct{ status, hours int }
	kept := map[int64]marks{}
	rows, err := tx.Query(ctx, `SELECT extension_id, status_out, hours_out FROM queue_agents WHERE queue_id = ?`, id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var ext int64
		var m marks
		if err := rows.Scan(&ext, &m.status, &m.hours); err != nil {
			rows.Close()
			return err
		}
		kept[ext] = m
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM queue_agents WHERE queue_id = ?`, id); err != nil {
		return err
	}
	for i, a := range list {
		m := kept[a.ExtensionID]
		if a.LoggedIn {
			m = marks{}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO queue_agents (queue_id, extension_id, position, skill, logged_in, status_out, hours_out)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, id, a.ExtensionID, i, a.Skill, boolInt(a.LoggedIn), m.status, m.hours); err != nil {
			return err
		}
	}
	return nil
}

// Delete removes a queue, frees its number and clears every destination
// that pointed at it.
func (s *Store) Delete(ctx context.Context, tx *store.Tx, id int64) error {
	if _, err := Get(ctx, tx, id); err != nil {
		return err
	}
	if _, err := calling.ReleaseDestination(ctx, tx, calling.Destination{Kind: queues.Kind, ID: strconv.FormatInt(id, 10)}); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM queues WHERE id = ?`, id); err != nil {
		return err
	}
	return calling.Release(ctx, tx, queues.Kind, id)
}

// SetLogin logs an extension in or out of one queue (queueID > 0) or of
// every queue it is an agent of. It answers ErrNotAnAgent when there is no
// such membership, and reports which queues changed.
func (s *Store) SetLogin(ctx context.Context, tx *store.Tx, queueID, extensionID int64, in bool) ([]int64, error) {
	return s.SetLoginAt(ctx, tx, queueID, extensionID, in, time.Time{})
}

// SetLoginAt is SetLogin for a change the engine made at a time (#362): a
// queue whose login changed after it (the person's own login or logout
// meanwhile) keeps that change. A zero time changes every queue.
func (s *Store) SetLoginAt(ctx context.Context, tx *store.Tx, queueID, extensionID int64, in bool, at time.Time) ([]int64, error) {
	cond, args := `extension_id = ?`, []any{extensionID}
	if queueID > 0 {
		cond += ` AND queue_id = ?`
		args = append(args, queueID)
	}
	rows, err := tx.Query(ctx, `SELECT a.queue_id, a.logged_in, q.hours_closed, a.login_changed_at FROM queue_agents a JOIN queues q ON q.id = a.queue_id
		WHERE a.`+strings.ReplaceAll(cond, "AND queue_id", "AND a.queue_id")+` ORDER BY a.queue_id`, args...)
	if err != nil {
		return nil, err
	}
	var changed []int64
	found, open, later := false, false, 0
	for rows.Next() {
		var q int64
		var v, closed int
		var changedAt httpx.Time
		if err := rows.Scan(&q, &v, &closed, &changedAt); err != nil {
			rows.Close()
			return nil, err
		}
		found = true
		if !at.IsZero() && changedAt.Time.After(at) {
			later++
			open = true
			continue
		}
		// A queue closed by its office hours takes no login (#308)
		if in && closed == 1 {
			continue
		}
		open = true
		if (v == 1) != in {
			changed = append(changed, q)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrNotAnAgent
	}
	if !open {
		return nil, ErrQueueClosed
	}
	if later > 0 && len(changed) == 0 {
		// Every queue changed after the engine did: nothing of it stays
		return nil, nil
	}
	for _, q := range changed {
		if _, err := tx.Exec(ctx, `UPDATE queue_agents SET logged_in = ?, status_out = 0, login_changed_at = ? WHERE queue_id = ? AND extension_id = ?`,
			boolInt(in), store.TimeValue(s.now()), q, extensionID); err != nil {
			return nil, err
		}
	}
	// A login or logout by hand ends what the status did: a later status
	// does not log the agent in again where they chose otherwise
	if _, err := tx.Exec(ctx, `UPDATE queue_agents SET status_out = 0 WHERE `+cond, args...); err != nil {
		return nil, err
	}
	// and a logout by hand during closed hours keeps the agent out when
	// the queue opens
	if !in {
		if _, err := tx.Exec(ctx, `UPDATE queue_agents SET hours_out = 0 WHERE `+cond, args...); err != nil {
			return nil, err
		}
	}
	return changed, nil
}

// The status modes ApplyStatus knows; the forwarding package names them
// (forwarding.QueuesKeep, QueuesLogIn, QueuesLogOut).
const (
	statusKeep   = "keep"
	statusLogIn  = "log_in"
	statusLogOut = "log_out"
)

// ApplyStatus applies the queue mode of an extension's new status to its
// queue logins (#321) and reports which queues changed and how. log_out
// logs it out of every queue it is logged in to and marks those, so a
// later status that does not log out logs it in there again; keep logs
// in again only the marked ones; log_in logs it in to every queue. A
// manual login or logout (SetLogin) clears the mark.
func (s *Store) ApplyStatus(ctx context.Context, tx *store.Tx, extensionID int64, mode string) (in, out []int64, err error) {
	now := store.TimeValue(s.now())
	rows, err := tx.Query(ctx, `SELECT a.queue_id, a.logged_in, a.status_out, q.hours_closed FROM queue_agents a
		JOIN queues q ON q.id = a.queue_id WHERE a.extension_id = ? ORDER BY a.queue_id`, extensionID)
	if err != nil {
		return nil, nil, err
	}
	type member struct {
		queue                   int64
		loggedIn, marks, closed bool
	}
	var list []member
	for rows.Next() {
		var m member
		var li, so, hc int
		if err := rows.Scan(&m.queue, &li, &so, &hc); err != nil {
			rows.Close()
			return nil, nil, err
		}
		m.loggedIn, m.marks, m.closed = li == 1, so == 1, hc == 1
		list = append(list, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	for _, m := range list {
		switch {
		case mode == statusLogOut && m.loggedIn:
			_, err = tx.Exec(ctx, `UPDATE queue_agents SET logged_in = 0, status_out = 1, login_changed_at = ? WHERE queue_id = ? AND extension_id = ?`,
				now, m.queue, extensionID)
			out = append(out, m.queue)
		case mode != statusLogOut && m.closed && m.marks:
			// The queue closed by its office hours meanwhile: the agent
			// comes back when it opens (#308)
			_, err = tx.Exec(ctx, `UPDATE queue_agents SET status_out = 0, hours_out = 1 WHERE queue_id = ? AND extension_id = ?`, m.queue, extensionID)
		case mode != statusLogOut && m.closed:
		case mode != statusLogOut && !m.loggedIn && (m.marks || mode == statusLogIn):
			_, err = tx.Exec(ctx, `UPDATE queue_agents SET logged_in = 1, status_out = 0, login_changed_at = ? WHERE queue_id = ? AND extension_id = ?`,
				now, m.queue, extensionID)
			in = append(in, m.queue)
		case mode != statusLogOut && m.marks:
			_, err = tx.Exec(ctx, `UPDATE queue_agents SET status_out = 0 WHERE queue_id = ? AND extension_id = ?`, m.queue, extensionID)
		}
		if err != nil {
			return nil, nil, err
		}
	}
	return in, out, nil
}

// ApplyHours acts on a queue's office hours changing state (#308): at
// closing it logs out every agent logged in and marks them, at opening it
// logs the marked ones in again. It answers the agents logged in and out;
// nothing when the queue is already in that state.
func (s *Store) ApplyHours(ctx context.Context, tx *store.Tx, queueID int64, closed bool) (in, out []int64, err error) {
	var was int
	if err := tx.QueryRow(ctx, `SELECT hours_closed FROM queues WHERE id = ?`, queueID).Scan(&was); err != nil {
		return nil, nil, err
	}
	if (was == 1) == closed {
		return nil, nil, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE queues SET hours_closed = ? WHERE id = ?`, boolInt(closed), queueID); err != nil {
		return nil, nil, err
	}
	cond := `logged_in = 1`
	if !closed {
		cond = `hours_out = 1`
	}
	rows, err := tx.Query(ctx, `SELECT extension_id FROM queue_agents WHERE queue_id = ? AND `+cond+` ORDER BY extension_id`, queueID)
	if err != nil {
		return nil, nil, err
	}
	var list []int64
	for rows.Next() {
		var ext int64
		if err := rows.Scan(&ext); err != nil {
			rows.Close()
			return nil, nil, err
		}
		list = append(list, ext)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	now := store.TimeValue(s.now())
	for _, ext := range list {
		if _, err := tx.Exec(ctx, `UPDATE queue_agents SET logged_in = ?, hours_out = ?, login_changed_at = ? WHERE queue_id = ? AND extension_id = ?`,
			boolInt(!closed), boolInt(closed), now, queueID, ext); err != nil {
			return nil, nil, err
		}
	}
	if closed {
		return nil, list, nil
	}
	return list, nil, nil
}

// SetBreak starts or ends an extension's break. It reports whether it
// changed.
func (s *Store) SetBreak(ctx context.Context, tx *store.Tx, extensionID int64, on bool) (bool, error) {
	var n int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM queue_breaks WHERE extension_id = ?`, extensionID).Scan(&n); err != nil {
		return false, err
	}
	if (n > 0) == on {
		return false, nil
	}
	if on {
		_, err := tx.Exec(ctx, `INSERT INTO queue_breaks (extension_id, started_at) VALUES (?, ?)`, extensionID, store.TimeValue(s.now()))
		return err == nil, err
	}
	_, err := tx.Exec(ctx, `DELETE FROM queue_breaks WHERE extension_id = ?`, extensionID)
	return err == nil, err
}

// Break says whether an extension is on a break, and since when.
func Break(ctx context.Context, q store.Querier, extensionID int64) (*httpx.Time, error) {
	var t httpx.Time
	err := q.QueryRow(ctx, `SELECT started_at FROM queue_breaks WHERE extension_id = ?`, extensionID).Scan(&t)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// Breaks reads when each extension on a break started it, with one
// query: the table holds only the extensions on a break now.
func Breaks(ctx context.Context, q store.Querier) (map[int64]httpx.Time, error) {
	rows, err := q.Query(ctx, `SELECT extension_id, started_at FROM queue_breaks`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]httpx.Time{}
	for rows.Next() {
		var id int64
		var t httpx.Time
		if err := rows.Scan(&id, &t); err != nil {
			return nil, err
		}
		out[id] = t
	}
	return out, rows.Err()
}

// Snapshot reads every queue for the engine.
func (s *Store) Snapshot(ctx context.Context) (queues.Snapshot, error) {
	var snap queues.Snapshot
	err := s.db.InSnapshot(ctx, func(tx *store.Tx) error {
		list, _, err := List(ctx, tx, access.Scope{All: true}, Filter{}, 1_000_000, 0)
		if err != nil {
			return err
		}
		for _, x := range list {
			snap.Queues = append(snap.Queues, Engine(x))
		}
		snap.Breaks = map[string]bool{}
		rows, err := tx.Query(ctx, `SELECT extension_id FROM queue_breaks`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return err
			}
			snap.Breaks[strconv.FormatInt(id, 10)] = true
		}
		if err := rows.Err(); err != nil {
			return err
		}
		keys, err := loginKeys(ctx, tx)
		for _, k := range keys {
			snap.Lamps = append(snap.Lamps, k.lamp)
		}
		return err
	})
	return snap, err
}

func ref(d *calling.Destination) engine.Ref {
	if d == nil {
		return engine.Ref{}
	}
	return engine.Ref{Kind: engine.DestinationKind(d.Kind), ID: d.ID}
}

func secs(n int) time.Duration { return time.Duration(n) * time.Second }

// Engine turns a stored queue into what the engine runs.
func Engine(x Queue) queues.Queue {
	q := queues.Queue{
		ID: strconv.FormatInt(x.ID, 10), Number: x.Number, Name: x.Name, DepartmentID: strconv.FormatInt(x.DepartmentID, 10),
		Strategy: queues.Strategy(x.Strategy), Escalation: queues.Escalation(x.Escalation), EscalationAfter: secs(x.EscalationSeconds),
		Ring: secs(x.RingSeconds), MaxWait: secs(x.MaxWaitSeconds), MaxCallers: x.MaxCallers, WrapUp: secs(x.WrapUpSeconds),
		Priority: x.Priority, SLA: secs(x.SLASeconds), MissedLogout: x.MissedCallsLogout,
		Music: x.MusicClass, Language: x.Language, Intro: x.IntroPrompt, IntroFull: x.IntroFull,
		PositionEvery: secs(x.PositionIntervalSeconds), AnnounceWait: x.AnnounceWait,
		Comfort: x.ComfortPrompts, ComfortEvery: secs(x.ComfortIntervalSeconds), ComfortRandom: x.ComfortRandom,
		Callback: queues.CallbackMode(x.Callback), CallbackAfter: secs(x.CallbackAfterSeconds), CallbackKey: x.CallbackKey,
		CallbackOnTimeout: x.CallbackOnTimeout, CallbackPrefix: x.CallbackPrefix, PriorityCallers: x.PriorityCallers,
		Timeout: ref(x.TimeoutDestination), Full: ref(x.FullDestination), NoAgents: ref(x.NoAgentsDestination),
		LeavePrompts: x.LeavePrompts, Closed: x.HoursClosed, RingMobiles: x.RingMobiles, ShowName: engine.ShowName(x.ShowName), StatsReset: queues.Reset(x.StatsReset),
	}
	q.PromptSet, _ = strconv.ParseInt(x.PromptSetID, 10, 64)
	for _, a := range x.Agents {
		q.Agents = append(q.Agents, queues.Agent{ExtensionID: strconv.FormatInt(a.ExtensionID, 10), Skill: a.Skill, LoggedIn: a.LoggedIn,
			ChangedAt: a.changedAt.Time})
	}
	return q
}
