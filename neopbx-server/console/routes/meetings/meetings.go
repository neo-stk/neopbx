// Package meetings holds the routes of video meetings (docs/meetings.md):
// meetings in the console (/api/meetings), the meeting page that guests
// and colleagues use through a meeting's link (/api/meet/{link}), the
// SFU's signalling socket (/sfu/rtc) and its events.
//
// Every signed-in person may hold meetings of their own and needs no
// permission for them; a scoped API token reaches its creator's meetings
// only with meeting.view or meeting.edit, as for anyone's (#2104).
// meeting.view shows the meetings of the departments
// it reaches and meeting.edit lets an account run and change them; a
// meeting the account does not see answers 404. The meeting page knows a
// participant by the key it got when it joined (X-Meeting-Key), not by a
// session, so guests without an account use it too.
package meetings

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings"
)

type handlers struct {
	d   *kit.Deps
	a   *authn.Service
	svc *meetings.Service
	now func() time.Time
	// fetched knows whose fetch of a recording has its audit entry
	fetched routeutil.Listens
}

// Register adds the group's routes. Without a store there are none.
func Register(d *kit.Deps, a *authn.Service, svc *meetings.Service) {
	if d.Store == nil || svc == nil || a == nil {
		return
	}
	h := &handlers{d: d, a: a, svc: svc, now: time.Now}
	r := d.Router
	r.Get("/api/meetings", h.list, d.RequireAuth)
	r.Post("/api/meetings", h.create, d.RequireAuth)
	r.Get("/api/meetings/personal", h.personal, d.RequireAuth)
	r.Post("/api/meetings/personal", h.ensurePersonal, d.RequireAuth)
	r.Get("/api/meetings/knocks", h.knocks, d.RequireAuth)
	r.Get("/api/meetings/status", h.status, d.RequireAuth)
	r.Get("/api/meetings/settings", h.settings, d.RequirePermission("server.config"))
	r.Put("/api/meetings/settings", h.saveSettings, d.RequirePermission("server.config"), a.StepUpForSessions)
	r.Get("/api/meetings/{id}", h.get, d.RequireAuth)
	r.Patch("/api/meetings/{id}", h.update, d.RequireAuth)
	r.Delete("/api/meetings/{id}", h.remove, d.RequireAuth)
	r.Get("/api/meetings/{id}/participants", h.participants, d.RequireAuth)
	r.Post("/api/meetings/{id}/participants/{pid}/actions", h.participantAction, d.RequireAuth)
	r.Post("/api/meetings/{id}/actions", h.meetingAction, d.RequireAuth)
	r.Post("/api/meetings/{id}/dial-out", h.dialOut, d.RequireAuth, routeutil.NoCallsAs)
	r.Post("/api/meetings/{id}/join-by-phone", h.joinByPhone, d.RequireAuth, routeutil.NoCallsAs)
	r.Post("/api/meetings/{id}/invitations", h.invite, d.RequireAuth)
	r.Get("/api/meetings/{id}/invitation.ics", h.ics, d.RequireAuth)
	r.Get("/api/meetings/{id}/recordings", h.recordings, d.RequireAuth)
	r.Get("/api/meetings/recordings/{id}/file", h.recordingFile, d.RequireAuth)
	r.Delete("/api/meetings/recordings/{id}", h.deleteRecording, d.RequireAuth)
	registerMeet(h)
	registerRoom(h)
	registerShown(h)
	registerSFU(h)
	d.Job("meeting recordings", func(ctx context.Context) { expireRecordings(ctx, svc) })
}

// expireRecordings looks after the recordings that run (#2925), marks those
// the egress left behind as failed every minute (#581) and deletes recordings past the retention setting,
// with their files, every hour.
func expireRecordings(ctx context.Context, svc *meetings.Service) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	var last time.Time
	for {
		if err := svc.WatchRunning(ctx); err != nil && ctx.Err() == nil {
			logging.Logf("meetings", "WARN: looking after the recordings that run: %v", err)
		}
		if _, err := svc.FailStuckRecordings(ctx, 0); err != nil && ctx.Err() == nil {
			logging.Logf("meetings", "WARN: stuck recordings were not marked: %v", err)
		}
		if _, err := svc.KeepWaiting(ctx); err != nil && ctx.Err() == nil {
			logging.Logf("meetings", "WARN: looking after the recordings that wait for their drive: %v", err)
		}
		if time.Since(last) >= time.Hour {
			last = time.Now()
			if err := svc.SweepFiles(ctx); err != nil && ctx.Err() == nil {
				logging.Logf("meetings", "WARN: files of ended meetings were not deleted: %v", err)
			}
			if _, err := svc.ExpireRecordings(ctx); err != nil && ctx.Err() == nil {
				logging.Logf("meetings", "WARN: old recordings were not deleted: %v", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-svc.WaitingKicked():
		case <-t.C:
		}
	}
}

// fail answers an error of the package or the store.
func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := meetings.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

func viewer(r *http.Request) meetings.Viewer {
	p := authn.From(r)
	if p == nil {
		return meetings.Viewer{}
	}
	return meetings.Viewer{AccountID: p.Account.ID, Grants: authn.Grants(r)}
}

// meetingID reads {id} and the meeting the viewer sees.
func (h *handlers) meeting(w http.ResponseWriter, r *http.Request) (*meetings.Meeting, bool) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.meeting_not_found", "meeting_not_found")
	if !ok {
		return nil, false
	}
	m, err := h.svc.Get(r.Context(), viewer(r), id)
	if err != nil {
		fail(w, r, "read meeting", err)
		return nil, false
	}
	h.fill(r, m)
	return m, true
}

// fill puts the meeting's address into an answer.
func (h *handlers) fill(r *http.Request, m *meetings.Meeting) {
	m.URL = h.d.ConsoleURL(h.base(r), "/meet/"+m.Link)
}

// publicURL is the console address an admin set (server.public_url, or
// NEOPBX_PUBLIC_URL), "" when none is set.
func (h *handlers) publicURL(r *http.Request) string {
	set, err := h.a.Settings(r.Context())
	if err != nil {
		return ""
	}
	return strings.TrimRight(set.PublicURL, "/")
}

// base is the console's address as people reach it: the console address
// when one is set, else the request's own.
func (h *handlers) base(r *http.Request) string {
	if u := h.publicURL(r); u != "" {
		return u
	}
	return routeutil.BaseURL(r, "")
}

// sfuURL is where the meeting page's browser connects to the SFU: the
// server's own /sfu socket on the origin the page was loaded from, which
// the socket's origin check accepts.
func (h *handlers) sfuURL(r *http.Request) string {
	scheme := "ws"
	if kit.Secure(r) {
		scheme = "wss"
	}
	return scheme + "://" + kit.Host(r) + "/sfu"
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 200)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := meetings.Filter{Kind: q.Get("kind"), Search: q.Get("search"), Upcoming: q.Get("upcoming") == "true"}
	switch q.Get("scope") {
	case "", "mine":
		f.Mine = true
	case "all":
	case "invited":
		f.Invited = true
	default:
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.meeting_scope_invalid", "meeting_scope_invalid")
		return
	}
	list, total, err := h.svc.List(r.Context(), viewer(r), f, limit, offset)
	if err != nil {
		fail(w, r, "list meetings", err)
		return
	}
	for _, m := range list {
		h.fill(r, m)
	}
	kit.OK(w, r, kit.Page[*meetings.Meeting]{Items: list, Total: total, Limit: limit, Offset: offset})
}

// mayMakeOwn refuses a request that may not make and change meetings of
// its own: a scoped API token whose permissions do not name meeting.edit
// (#2104). The meeting would be made and then out of its reach.
func mayMakeOwn(w http.ResponseWriter, r *http.Request) bool {
	if !authn.Grants(r).ActsForSelfWith("meeting.edit") {
		routeutil.Forbidden(w, r, "meeting.edit")
		return false
	}
	return true
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	if !mayMakeOwn(w, r) {
		return
	}
	var in meetings.Input
	if !kit.Bind(w, r, &in) {
		return
	}
	m, err := h.svc.Create(r.Context(), viewer(r), authn.Actor(r), in)
	if err != nil {
		fail(w, r, "create meeting", err)
		return
	}
	h.fill(r, m)
	kit.Created(w, r, m)
}

func (h *handlers) personal(w http.ResponseWriter, r *http.Request) {
	v := viewer(r)
	m, err := meetings.Personal(r.Context(), h.d.Store, v.AccountID)
	if err != nil {
		fail(w, r, "read personal room", err)
		return
	}
	m, err = h.svc.Get(r.Context(), v, m.RowID())
	if err != nil {
		fail(w, r, "read personal room", err)
		return
	}
	h.fill(r, m)
	kit.OK(w, r, m)
}

func (h *handlers) ensurePersonal(w http.ResponseWriter, r *http.Request) {
	// The room and its passcode are the person's own
	if !mayMakeOwn(w, r) {
		return
	}
	m, made, err := h.svc.EnsurePersonal(r.Context(), viewer(r), authn.Actor(r))
	if err != nil {
		fail(w, r, "make personal room", err)
		return
	}
	h.fill(r, m)
	if made {
		kit.Created(w, r, m)
		return
	}
	kit.OK(w, r, m)
}

func (h *handlers) status(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.Status(r.Context(), authn.Grants(r).Scope("meeting.view"))
	if err != nil {
		fail(w, r, "meetings status", err)
		return
	}
	kit.OK(w, r, st)
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	m, ok := h.meeting(w, r)
	if !ok {
		return
	}
	kit.OK(w, r, m)
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.meeting_not_found", "meeting_not_found")
	if !ok {
		return
	}
	var in meetings.Input
	if !kit.Bind(w, r, &in) {
		return
	}
	m, err := h.svc.Update(r.Context(), viewer(r), authn.Actor(r), id, in)
	if err != nil {
		fail(w, r, "update meeting", err)
		return
	}
	h.fill(r, m)
	kit.OK(w, r, m)
}

func (h *handlers) remove(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.meeting_not_found", "meeting_not_found")
	if !ok {
		return
	}
	if err := h.svc.Delete(r.Context(), viewer(r), authn.Actor(r), id); err != nil {
		fail(w, r, "delete meeting", err)
		return
	}
	kit.OK(w, r, map[string]any{"deleted": true})
}

// running reads the meeting for an action: the viewer must be allowed to
// run it.
func (h *handlers) running(w http.ResponseWriter, r *http.Request) (*meetings.Meeting, bool) {
	m, ok := h.meeting(w, r)
	if !ok {
		return nil, false
	}
	if !viewer(r).MayEdit(m) {
		fail(w, r, "", meetings.ErrNotOrganiser)
		return nil, false
	}
	return m, true
}

// knocks lists the person's own meetings where people wait to be let in and
// nobody who runs the meeting is in it.
func (h *handlers) knocks(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.Knocks(r.Context(), viewer(r))
	if err != nil {
		fail(w, r, "list who waits", err)
		return
	}
	kit.OK(w, r, kit.Page[meetings.Knock]{Items: list, Total: len(list), Limit: len(list), Offset: 0})
}

func (h *handlers) participants(w http.ResponseWriter, r *http.Request) {
	m, ok := h.running(w, r)
	if !ok {
		return
	}
	list, err := meetings.Participants(r.Context(), h.d.Store, m)
	if err != nil {
		fail(w, r, "list participants", err)
		return
	}
	h.svc.MarkUnheard(list)
	kit.OK(w, r, kit.Page[*meetings.Participant]{Items: list, Total: len(list), Limit: len(list), Offset: 0})
}

type actionInput struct {
	Action string `json:"action"`
}

func (h *handlers) participantAction(w http.ResponseWriter, r *http.Request) {
	m, ok := h.running(w, r)
	if !ok {
		return
	}
	pid, ok := routeutil.ID(w, r, "pid", "api_errors.meeting_participant_not_found", "meeting_participant_not_found")
	if !ok {
		return
	}
	var in actionInput
	if !kit.Bind(w, r, &in) {
		return
	}
	p, err := h.svc.ActOnParticipant(r.Context(), m, authn.Actor(r), 0, pid, in.Action)
	if err != nil {
		fail(w, r, "participant action", err)
		return
	}
	kit.OK(w, r, p)
}

func (h *handlers) meetingAction(w http.ResponseWriter, r *http.Request) {
	m, ok := h.running(w, r)
	if !ok {
		return
	}
	var in actionInput
	if !kit.Bind(w, r, &in) {
		return
	}
	name := authn.From(r).Account.Username
	m, err := h.svc.ActOnMeeting(r.Context(), m, authn.Actor(r), name, in.Action)
	if err != nil {
		fail(w, r, "meeting action", err)
		return
	}
	m, err = h.svc.Get(r.Context(), viewer(r), m.RowID())
	if err != nil {
		fail(w, r, "read meeting", err)
		return
	}
	h.fill(r, m)
	kit.OK(w, r, m)
}

type dialInput struct {
	Number string `json:"number"`
}

func (h *handlers) dialOut(w http.ResponseWriter, r *http.Request) {
	m, ok := h.running(w, r)
	if !ok {
		return
	}
	if !authn.Grants(r).ActsForSelf() {
		fail(w, r, "", meetings.ErrDialOutRefused)
		return
	}
	var in dialInput
	if !kit.Bind(w, r, &in) {
		return
	}
	p, err := h.svc.DialOut(r.Context(), m, authn.Actor(r), authn.From(r).Account.ID, in.Number)
	if err != nil {
		fail(w, r, "dial out", err)
		return
	}
	kit.Created(w, r, p)
}

// joinByPhone calls the signed-in person's own extension into a meeting
// they are invited to or may see (#939). The phone enters the lobby when the
// meeting has one, as a browser join does.
func (h *handlers) joinByPhone(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.meeting_not_found", "meeting_not_found")
	if !ok {
		return
	}
	if !authn.Grants(r).ActsForSelf() {
		fail(w, r, "", meetings.ErrDialOutRefused)
		return
	}
	p := authn.From(r)
	if err := h.svc.RingOwnPhone(r.Context(), viewer(r), id, authn.Actor(r), p.Account.Username); err != nil {
		fail(w, r, "join by phone", err)
		return
	}
	kit.OK(w, r, map[string]string{"state": "ringing"})
}

func (h *handlers) recordings(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.meeting_not_found", "meeting_not_found")
	if !ok {
		return
	}
	m, err := meetings.Get(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read meeting", err)
		return
	}
	if !mayAccessRecording(r, m, "recording.view") {
		fail(w, r, "", meetings.ErrNotFound)
		return
	}
	list, err := meetings.Recordings(r.Context(), h.d.Store, m.RowID())
	if err != nil {
		fail(w, r, "list recordings", err)
		return
	}
	kit.OK(w, r, kit.Page[*meetings.Recording]{Items: list, Total: len(list), Limit: len(list), Offset: 0})
}

func mayAccessRecording(r *http.Request, m *meetings.Meeting, permission string) bool {
	v := viewer(r)
	own := v.Grants.ActsForSelf() && m.OrganiserID() == v.AccountID && v.Grants.OwnScope(permission).Contains(m.Department())
	return own || v.Grants.HasIn(permission, m.Department())
}

// recording reads {id} as a recording and its meeting.
func (h *handlers) recording(w http.ResponseWriter, r *http.Request) (*meetings.Recording, *meetings.Meeting, bool) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.meeting_recording_not_found", "meeting_recording_not_found")
	if !ok {
		return nil, nil, false
	}
	rec, err := meetings.GetRecording(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read recording", err)
		return nil, nil, false
	}
	m, err := meetings.MeetingOfRecording(r.Context(), h.d.Store, rec)
	if err != nil {
		fail(w, r, "read meeting", err)
		return nil, nil, false
	}
	if !mayAccessRecording(r, m, "recording.view") {
		fail(w, r, "", meetings.ErrRecordingNotFound)
		return nil, nil, false
	}
	return rec, m, true
}

func (h *handlers) recordingFile(w http.ResponseWriter, r *http.Request) {
	rec, m, ok := h.recording(w, r)
	if !ok {
		return
	}
	path, err := h.svc.RecordingPath(rec)
	if err != nil {
		fail(w, r, "", err)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		fail(w, r, "", meetings.ErrRecordingNotFound)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		routeutil.Internal(w, r, "recording file", err)
		return
	}
	if now := h.now(); h.fetched.Due(r, rec.ID, now) {
		if err := auditlog.Write(r.Context(), h.d.Store, authn.Actor(r), auditlog.Entry{Action: "meeting.recording_downloaded",
			TargetType: "meeting", TargetID: m.ID, DepartmentID: m.Department(), Details: map[string]any{"recording_id": rec.ID}}); err != nil {
			routeutil.Internal(w, r, "audit", err)
			return
		}
		h.fetched.Written(r, rec.ID, now)
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Content-Disposition", `attachment; filename="`+rec.File()+`"`)
	http.ServeContent(w, r, rec.File(), info.ModTime(), f)
}

func (h *handlers) deleteRecording(w http.ResponseWriter, r *http.Request) {
	rec, m, ok := h.recording(w, r)
	if !ok {
		return
	}
	if !mayAccessRecording(r, m, "recording.delete") {
		routeutil.Forbidden(w, r, "recording.delete")
		return
	}
	if err := h.svc.DeleteRecording(r.Context(), rec, authn.Actor(r)); err != nil {
		fail(w, r, "delete recording", err)
		return
	}
	kit.OK(w, r, map[string]any{"deleted": true})
}

// Settings are the meeting settings people change.
type Settings struct {
	MaxParticipants        int    `json:"max_participants"`
	RecordingRetentionDays int    `json:"recording_retention_days"`
	DialInNumber           string `json:"dial_in_number"`
}

func (h *handlers) answerSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	days, err := h.svc.RetentionDays(ctx)
	if errors.Is(err, meetings.ErrRetentionSetting) {
		// Shown as the default, so a new number can be saved over it
		days, err = meetings.DefaultRetentionDays, nil
	}
	if err != nil {
		routeutil.Internal(w, r, "read meeting settings", err)
		return
	}
	kit.OK(w, r, Settings{MaxParticipants: h.svc.MaxParticipants(ctx), RecordingRetentionDays: days, DialInNumber: h.svc.DialInNumber(ctx)})
}

func (h *handlers) settings(w http.ResponseWriter, r *http.Request) {
	h.answerSettings(w, r)
}

func (h *handlers) saveSettings(w http.ResponseWriter, r *http.Request) {
	var in Settings
	if !kit.Bind(w, r, &in) {
		return
	}
	in.DialInNumber = strings.TrimSpace(in.DialInNumber)
	if in.MaxParticipants < 2 || in.MaxParticipants > 1000 || in.RecordingRetentionDays < 0 || in.RecordingRetentionDays > 3650 ||
		len(in.DialInNumber) > 32 || strings.Trim(in.DialInNumber, "+0123456789 ") != "" {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.meeting_settings_invalid", "meeting_settings_invalid")
		return
	}
	keeping := h.a.Keeping()
	defer keeping.Done()
	before, err := h.svc.RetentionDays(r.Context())
	if errors.Is(err, meetings.ErrRetentionSetting) {
		before, err = 0, nil // no recording is deleted then
	}
	if err != nil {
		routeutil.Internal(w, r, "read meeting settings", err)
		return
	}
	keep := authn.KeepDays("recording_retention_days", before, in.RecordingRetentionDays)
	if !keeping.MayKeepLess(w, r, authn.RetentionToken, keep) {
		return
	}
	details := map[string]any{"max_participants": in.MaxParticipants, "recording_retention_days": in.RecordingRetentionDays, "dial_in_number": in.DialInNumber}
	authn.KeepAudit(details, keep)
	err = h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		for k, v := range map[string]string{meetings.ConfigMaxParticipants: strconv.Itoa(in.MaxParticipants),
			meetings.ConfigRetentionDays: strconv.Itoa(in.RecordingRetentionDays), meetings.ConfigDialInNumber: in.DialInNumber} {
			if err := store.PutConfig(r.Context(), tx, k, v, h.now()); err != nil {
				return err
			}
		}
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "meeting.settings_updated", TargetType: "settings", TargetID: "meetings",
			Details: details})
	})
	if err != nil {
		routeutil.Internal(w, r, "save meeting settings", err)
		return
	}
	h.answerSettings(w, r)
}
