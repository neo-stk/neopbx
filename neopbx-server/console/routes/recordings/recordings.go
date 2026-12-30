// Package recordings holds the routes of call recording (docs/recording.md):
// the recording rules, the recordings with their audio, the recording
// settings with the storage, and the recording controls of a live call.
//
// A person sees and plays the recordings of calls their own extension
// took part in without a permission; recording.view adds the recordings
// of the departments it reaches, recording.delete lets them be deleted.
// Rules need recording.edit; the server's own rules (the whole server, a
// trunk) only from a system role. Settings need server.config. Every
// change, every play and every download writes an audit entry. A record the
// permission does not reach answers 404.
package recordings

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

type handlers struct {
	d   *kit.Deps
	a   *authn.Service
	svc *recording.Service
	now func() time.Time
	// played is who has an entry of a play
	played routeutil.Listens
}

// Register adds the group's routes and its jobs.
func Register(d *kit.Deps, a *authn.Service) {
	if d.Recording == nil || d.Store == nil {
		return
	}
	h := &handlers{d: d, a: a, svc: d.Recording, now: time.Now}
	edit := d.RequirePermission("recording.edit")
	d.Router.Get("/api/recording-rules", h.listRules, edit)
	d.Router.Post("/api/recording-rules", h.createRule, edit)
	d.Router.Get("/api/recording-rules/{id}", h.getRule, edit)
	d.Router.Patch("/api/recording-rules/{id}", h.updateRule, edit)
	d.Router.Delete("/api/recording-rules/{id}", h.deleteRule, edit)

	d.Router.Get("/api/recordings", h.list, d.RequireAuth)
	d.Router.Get("/api/recordings/settings", h.getSettings, d.RequirePermission("server.config"))
	d.Router.Patch("/api/recordings/settings", h.setSettings, d.RequirePermission("server.config"), a.StepUpForSessions)
	d.Router.Get("/api/recordings/download", h.downloadMany, d.RequireAuth)
	d.Router.Post("/api/recordings/delete", h.deleteMany, d.RequirePermission("recording.delete"))
	d.Router.Get("/api/recordings/{id}", h.get, d.RequireAuth)
	d.Router.Get("/api/recordings/{id}/audio", h.audio, d.RequireAuth)
	d.Router.Get("/api/recordings/{id}/download", h.download, d.RequireAuth)
	d.Router.Delete("/api/recordings/{id}", h.delete, d.RequirePermission("recording.delete"))

	d.Router.Get("/api/calls/{id}/recording", h.callState, d.RequireAuth)
	d.Router.Post("/api/calls/{id}/recording", h.control, d.RequireAuth)

	h.svc.SetAlert(alert(d))
	h.svc.SetReady(mailReady(d, a))
	// The archive goes to a backup target, whose settings and sealed
	// secrets the backup part keeps.
	targets := backup.NewService(backup.Options{Env: backup.Env{Config: d.Config, Store: d.Store, Version: d.Version}, Sealer: a.Sealer()})
	h.svc.SetTarget(func(ctx context.Context, id int64) (target.Settings, error) {
		t, err := targets.Target(ctx, id)
		if err != nil {
			return target.Settings{}, err
		}
		if t.LastError == "secrets_unreadable" {
			return target.Settings{}, errors.New("recording: the archive target's secrets do not open with this server's secret")
		}
		return t.Settings, nil
	}, func(ctx context.Context, id int64) error {
		_, err := targets.CopyTarget(ctx, id)
		return err
	}, target.Options{})
	if d.Jobs != nil {
		d.Job("recording jobs", func(ctx context.Context) { h.svc.RunJobs(ctx, h.systemAudit) })
	}
}

// systemAudit writes an audit entry of the server itself (retention,
// archive).
func (h *handlers) systemAudit(ctx context.Context, action string, details map[string]any) {
	var err error
	switch action {
	case "recording.expired":
		err = auditlog.Write(ctx, h.d.Store, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "recording.expired", TargetType: "recording", Details: details})
	case "recording.archive_copy_left":
		err = auditlog.Write(ctx, h.d.Store, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "recording.archive_copy_left", TargetType: "recording", Details: details})
	case "recording.deleted":
		// One whose deletion failed before; the entry of that names who asked
		id, _ := details["recording_id"].(string)
		err = auditlog.Write(ctx, h.d.Store, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "recording.deleted", TargetType: "recording", TargetID: id, Details: details})
	case "recording.archived":
		err = auditlog.Write(ctx, h.d.Store, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "recording.archived", TargetType: "recording", Details: details})
	}
	if err != nil {
		log.Printf("WARN: recordings: audit entry %s: %v", action, err)
	}
}

// fail answers an error of the recording part.
func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	var field *recording.RuleField
	var setting *recording.ErrSettings
	switch {
	case errors.As(err, &field):
		kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.recording_rule_invalid", kit.Vars{"field": field.Field}), "recording_rule_invalid")
	case errors.As(err, &setting):
		kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.recording_setting_invalid", kit.Vars{"field": setting.Field}), "recording_setting_invalid")
	case errors.Is(err, calling.ErrTransferCodeTaken):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.transfer_code_taken", "transfer_code_taken")
	case errors.Is(err, recording.ErrRuleNotFound):
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.recording_rule_not_found", "recording_rule_not_found")
	case errors.Is(err, recording.ErrRecordingNotFound):
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.call_recording_not_found", "call_recording_not_found")
	case errors.Is(err, recording.ErrRuleName):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.recording_rule_name_invalid", "recording_rule_name_invalid")
	case errors.Is(err, recording.ErrRuleTarget):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.recording_rule_target_invalid", "recording_rule_target_invalid")
	case errors.Is(err, recording.ErrNotAllowed):
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.recording_not_allowed", "recording_not_allowed")
	case errors.Is(err, recording.ErrNotRecording):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.recording_not_running", "recording_not_running")
	case errors.Is(err, recording.ErrAlreadyRunning):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.recording_already_running", "recording_already_running")
	case errors.Is(err, recording.ErrStopFailed):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.recording_stop_failed", "recording_stop_failed")
	case errors.Is(err, recording.ErrPauseFailed):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.recording_pause_failed", "recording_pause_failed")
	case errors.Is(err, recording.ErrResumeFailed):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.recording_resume_failed", "recording_resume_failed")
	case errors.Is(err, recording.ErrAnnouncing):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.recording_announcing", "recording_announcing")
	case errors.Is(err, recording.ErrStorageFull):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.recording_storage_full", "recording_storage_full")
	case errors.Is(err, recording.ErrNotReady):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.recording_not_ready", "recording_not_ready")
	case errors.Is(err, recording.ErrArchiveCopy):
		log.Printf("WARN: recordings: %s: %v", where, err)
		routeutil.Fail(w, r, http.StatusBadGateway, "api_errors.recording_archive_copy_failed", "recording_archive_copy_failed")
	case errors.Is(err, recording.ErrFilesAway):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.recording_files_away", "recording_files_away")
	case errors.Is(err, recording.ErrCopyChanged):
		log.Printf("WARN: recordings: %s: %v", where, err)
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.recording_copy_changed", "recording_copy_changed")
	case errors.Is(err, recording.ErrDecrypt):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.recording_unreadable", "recording_unreadable")
	case errors.Is(err, engine.ErrFaxCall):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.call_is_fax", "call_is_fax")
	case errors.Is(err, engine.ErrEmergencyCall):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.call_is_emergency", "call_is_emergency")
	case errors.Is(err, recording.ErrNoRecorder), errors.Is(err, engine.ErrCallNotFound):
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.call_not_found", "call_not_found")
	case errors.Is(err, engine.ErrStopped), errors.Is(err, pbx.ErrOff):
		routeutil.Fail(w, r, http.StatusServiceUnavailable, "api_errors.pbx_asterisk_not_running", "asterisk_unavailable")
	default:
		routeutil.Internal(w, r, where, err)
	}
}

func (h *handlers) audit(r *http.Request, q store.Querier, e auditlog.Entry) error {
	return auditlog.Write(r.Context(), q, authn.Actor(r), e)
}

func deptOf(id string) int64 {
	n, _ := routeutil.ParseID(id)
	return n
}

// ownExtension is the extension of the signed-in account, if it has one.
func (h *handlers) ownExtension(r *http.Request) (calling.Extension, bool) {
	x, found, err := routeutil.OwnExtension(r, h.d.Store)
	return x, found && err == nil
}

// own is what makes a recording the person's own; nothing when it does not
// read, so an error never shows a recording.
func (h *handlers) own(r *http.Request) calling.Own {
	o, err := routeutil.OwnCalls(r, h.d.Store)
	if err != nil {
		logging.Logf("recording", "WARN: the extensions of a person do not read: %v", err)
		return calling.Own{}
	}
	return o
}

func accountID(r *http.Request) int64 {
	if p := authn.From(r); p != nil {
		return p.Account.ID
	}
	return 0
}

// Rules.

// mayEditRule reports whether the person may change a rule of a
// department, or of the server (dept "").
// forbiddenRule answers a change of a rule mayEditRule refuses.
func forbiddenRule(w http.ResponseWriter, r *http.Request, dept string) {
	if dept == "" {
		routeutil.ForbiddenServer(w, r, "recording.edit")
		return
	}
	routeutil.Forbidden(w, r, "recording.edit")
}

func mayEditRule(r *http.Request, dept string) bool {
	g := authn.Grants(r)
	if dept == "" {
		return g.Scope("recording.edit").All
	}
	return g.HasIn("recording.edit", deptOf(dept))
}

func mayReadRule(r *http.Request, dept string) bool {
	if dept == "" {
		return true
	}
	return authn.Grants(r).HasIn("recording.edit", deptOf(dept))
}

func (h *handlers) listRules(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 100, 1000)
	if !ok {
		return
	}
	cond, args := authn.Grants(r).Scope("recording.edit").SQL("department_id")
	q := recording.RuleQuery{Scope: cond, ScopeArgs: args, AppliesTo: r.URL.Query().Get("applies_to"), Limit: limit, Offset: offset}
	rows, total, err := recording.ListRules(r.Context(), h.d.Store, q)
	if err != nil {
		routeutil.Internal(w, r, "list rules", err)
		return
	}
	kit.OK(w, r, kit.Page[recording.RuleRow]{Items: rows, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) getRule(w http.ResponseWriter, r *http.Request) {
	row, err := recording.GetRule(r.Context(), h.d.Store, r.PathValue("id"))
	if err == nil && !mayReadRule(r, row.DepartmentID) {
		err = recording.ErrRuleNotFound
	}
	if err != nil {
		fail(w, r, "read rule", err)
		return
	}
	kit.OK(w, r, row)
}

// ruleIn is the body of a rule's create and update; every member may be
// left out of an update.
type ruleIn struct {
	DepartmentID  *string `json:"department_id"`
	Name          *string `json:"name"`
	Position      *int    `json:"position"`
	Enabled       *bool   `json:"enabled"`
	AppliesTo     *string `json:"applies_to"`
	TargetID      *string `json:"target_id"`
	Direction     *string `json:"direction"`
	Mode          *string `json:"mode"`
	Announcement  *string `json:"announcement"`
	ObjectionKey  *string `json:"objection_key"`
	AllowControl  *bool   `json:"allow_control"`
	Protect       *bool   `json:"protect"`
	RetentionDays *int    `json:"retention_days"`
}

func (in ruleIn) apply(row *recording.RuleRow) {
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = *v
		}
	}
	set(&row.DepartmentID, in.DepartmentID)
	set(&row.Name, in.Name)
	set(&row.AppliesTo, in.AppliesTo)
	set(&row.TargetID, in.TargetID)
	set(&row.Direction, in.Direction)
	set(&row.Mode, in.Mode)
	set(&row.Announcement, in.Announcement)
	set(&row.ObjectionKey, in.ObjectionKey)
	if in.Position != nil {
		row.Position = *in.Position
	}
	if in.Enabled != nil {
		row.Enabled = *in.Enabled
	}
	if in.AllowControl != nil {
		row.AllowControl = *in.AllowControl
	}
	if in.Protect != nil {
		row.Protect = *in.Protect
	}
	if in.RetentionDays != nil {
		row.RetentionDays = *in.RetentionDays
	}
}

func ruleDetails(row recording.RuleRow) map[string]any {
	return map[string]any{"name": row.Name, "applies_to": row.AppliesTo, "target_id": row.TargetID, "direction": row.Direction,
		"mode": row.Mode, "announcement": row.Announcement, "enabled": row.Enabled, "allow_control": row.AllowControl,
		"protect": row.Protect, "retention_days": row.RetentionDays}
}

func (h *handlers) createRule(w http.ResponseWriter, r *http.Request) {
	var in ruleIn
	if !kit.Bind(w, r, &in) {
		return
	}
	keeping := h.a.Keeping()
	defer keeping.Done()
	row := recording.RuleRow{Enabled: true, Direction: recording.DirectionAll, Announcement: recording.AnnounceNone}
	in.apply(&row)
	var out recording.RuleRow
	dept := "" // of the rule the account may not change
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if err := recording.CheckRule(r.Context(), tx, &row); err != nil {
			return err
		}
		if !mayEditRule(r, row.DepartmentID) {
			dept = row.DepartmentID
			return errForbidden
		}
		keep, err := ruleKeep(r.Context(), tx, nil, &row)
		if err != nil {
			return err
		}
		if !keeping.MayKeepLess(w, r, authn.RetentionToken, keep...) {
			return errAnswered
		}
		if out, err = recording.CreateRule(r.Context(), tx, row, h.now()); err != nil {
			return err
		}
		details := ruleDetails(out)
		authn.KeepAudit(details, keep...)
		return h.audit(r, tx, auditlog.Entry{Action: "recording_rule.created", TargetType: "recording_rule", TargetID: out.ID,
			DepartmentID: deptOf(out.DepartmentID), Details: details})
	})
	if errors.Is(err, errAnswered) {
		return
	}
	if errors.Is(err, errForbidden) {
		forbiddenRule(w, r, dept)
		return
	}
	if err != nil {
		fail(w, r, "create rule", err)
		return
	}
	h.svc.Changed()
	kit.Created(w, r, out)
}

var errForbidden = errors.New("forbidden")

// errAnswered ends a change whose refusal is written.
var errAnswered = errors.New("answered")

// ruleKeep is what a change of a rule does to how long new recordings and
// messages are kept: before is nil for a new rule, after for a deleted one. It
// counts for every call the rule takes from another one or leaves to it, or to
// the server's settings (recording.KeepsLess, #2861, #2866), and fewer days in
// a rule count also while it is off. The audit log has the recordings' days,
// and the messages' where those are fewer.
func ruleKeep(ctx context.Context, q store.Querier, before, after *recording.RuleRow) ([]authn.Keep, error) {
	s, err := recording.LoadSettings(ctx, q)
	if err != nil {
		return nil, err
	}
	rules, err := recording.AllRules(ctx, q)
	if err != nil {
		return nil, err
	}
	rule := func(r *recording.RuleRow) *recording.Rule {
		if r == nil {
			return nil
		}
		out := r.Rule()
		return &out
	}
	days := func(r *recording.RuleRow, setting int) int {
		if r == nil {
			return setting
		}
		return cmp.Or(r.RetentionDays, setting)
	}
	keep := func(name string, setting int) authn.Keep {
		out := authn.KeepDays(name, days(before, setting), days(after, setting))
		out.Less = out.Less && before != nil && after != nil
		if k, less := recording.KeepsLess(rules, rule(before), rule(after), setting); less && !out.Less {
			return authn.KeepDays(name, k.Before, k.After)
		}
		return out
	}
	out := []authn.Keep{keep("retention_days", s.RetentionDays)}
	if m := keep("message_retention_days", s.MessageRetentionDays); m.Less {
		out = append(out, m)
	}
	return out, nil
}

func (h *handlers) updateRule(w http.ResponseWriter, r *http.Request) {
	var in ruleIn
	if !kit.Bind(w, r, &in) {
		return
	}
	keeping := h.a.Keeping()
	defer keeping.Done()
	var out recording.RuleRow
	dept := "" // of the rule the account may not change
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		row, err := recording.GetRule(r.Context(), tx, r.PathValue("id"))
		if err != nil {
			return err
		}
		if !mayReadRule(r, row.DepartmentID) {
			return recording.ErrRuleNotFound
		}
		if !mayEditRule(r, row.DepartmentID) {
			dept = row.DepartmentID
			return errForbidden
		}
		before := row
		in.apply(&row)
		if err := recording.CheckRule(r.Context(), tx, &row); err != nil {
			return err
		}
		if !mayEditRule(r, row.DepartmentID) {
			dept = row.DepartmentID
			return errForbidden
		}
		keep, err := ruleKeep(r.Context(), tx, &before, &row)
		if err != nil {
			return err
		}
		if !keeping.MayKeepLess(w, r, authn.RetentionToken, keep...) {
			return errAnswered
		}
		details := ruleDetails(row)
		authn.KeepAudit(details, keep...)
		if out, err = recording.UpdateRule(r.Context(), tx, row, h.now()); err != nil {
			return err
		}
		return h.audit(r, tx, auditlog.Entry{Action: "recording_rule.updated", TargetType: "recording_rule", TargetID: out.ID,
			DepartmentID: deptOf(out.DepartmentID), Details: details})
	})
	if errors.Is(err, errAnswered) {
		return
	}
	if errors.Is(err, errForbidden) {
		forbiddenRule(w, r, dept)
		return
	}
	if err != nil {
		fail(w, r, "update rule", err)
		return
	}
	h.svc.Changed()
	kit.OK(w, r, out)
}

func (h *handlers) deleteRule(w http.ResponseWriter, r *http.Request) {
	keeping := h.a.Keeping()
	defer keeping.Done()
	dept := "" // of the rule the account may not change
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		row, err := recording.GetRule(r.Context(), tx, r.PathValue("id"))
		if err != nil {
			return err
		}
		if !mayReadRule(r, row.DepartmentID) {
			return recording.ErrRuleNotFound
		}
		if !mayEditRule(r, row.DepartmentID) {
			dept = row.DepartmentID
			return errForbidden
		}
		keep, err := ruleKeep(r.Context(), tx, &row, nil)
		if err != nil {
			return err
		}
		if !keeping.MayKeepLess(w, r, authn.RetentionToken, keep...) {
			return errAnswered
		}
		if err := recording.DeleteRule(r.Context(), tx, row.ID); err != nil {
			return err
		}
		details := map[string]any{"name": row.Name}
		authn.KeepAudit(details, keep...)
		return h.audit(r, tx, auditlog.Entry{Action: "recording_rule.deleted", TargetType: "recording_rule", TargetID: row.ID,
			DepartmentID: deptOf(row.DepartmentID), Details: details})
	})
	if errors.Is(err, errAnswered) {
		return
	}
	if errors.Is(err, errForbidden) {
		forbiddenRule(w, r, dept)
		return
	}
	if err != nil {
		fail(w, r, "delete rule", err)
		return
	}
	h.svc.Changed()
	kit.OK(w, r, nil)
}

// Recordings.

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := h.filter(r)
	f.ExtensionID, f.Direction, f.State, f.Number, f.CallID = q.Get("extension_id"), q.Get("direction"), q.Get("state"), q.Get("number"), q.Get("call_id")
	f.Limit, f.Offset = limit, offset
	for _, t := range []struct {
		name string
		to   *time.Time
	}{{"from", &f.From}, {"to", &f.To}} {
		if v := q.Get(t.name); v != "" {
			var at httpx.Time
			if err := at.UnmarshalText([]byte(v)); err != nil {
				routeutil.BadFilter(w, r, t.name)
				return
			}
			*t.to = at.Time
		}
	}
	if !directionKnown(f.Direction) {
		routeutil.BadFilter(w, r, "direction")
		return
	}
	rows, total, err := recording.List(r.Context(), h.d.Store, f)
	if err != nil {
		routeutil.Internal(w, r, "list recordings", err)
		return
	}
	kit.OK(w, r, kit.Page[recording.Row]{Items: rows, Total: total, Limit: limit, Offset: offset})
}

// visible reads a recording the person may see: one of their own
// extension's calls, or of a department recording.view reaches.
func (h *handlers) visible(r *http.Request, id string) (recording.Row, error) {
	row, err := recording.Get(r.Context(), h.d.Store, id)
	if err != nil {
		return row, err
	}
	if n, ok := routeutil.ParseID(row.DepartmentID); ok && authn.Grants(r).HasIn("recording.view", n) {
		return row, nil
	}
	if row.DepartmentID == "" && authn.Grants(r).Scope("recording.view").All {
		return row, nil
	}
	// A recording of the extension from before the person got it is the
	// previous person's, who keeps it
	if mine, err := recording.IsOwn(r.Context(), h.d.Store, id, h.own(r)); err != nil {
		return row, err
	} else if mine {
		return row, nil
	}
	return row, recording.ErrRecordingNotFound
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	row, err := h.visible(r, r.PathValue("id"))
	if err != nil {
		fail(w, r, "read recording", err)
		return
	}
	kit.OK(w, r, row)
}

// audio plays a recording: WAV, with ranges, so a player can jump.
func (h *handlers) audio(w http.ResponseWriter, r *http.Request) {
	h.serve(w, r, false)
}

// download hands the file over as an attachment.
func (h *handlers) download(w http.ResponseWriter, r *http.Request) {
	h.serve(w, r, true)
}

func (h *handlers) serve(w http.ResponseWriter, r *http.Request, attachment bool) {
	row, err := h.visible(r, r.PathValue("id"))
	if err != nil {
		fail(w, r, "read recording", err)
		return
	}
	rs, _, err := h.svc.Open(r.Context(), row)
	if err != nil {
		fail(w, r, "open recording", err)
		return
	}
	defer rs.Close()
	// Every play and every download count; the many range requests of a
	// player jumping around are one play.
	now := h.now()
	if r.Method == http.MethodGet && attachment || !attachment && h.played.Due(r, row.ID, now) {
		action := "recording.played"
		if attachment {
			action = "recording.downloaded"
		}
		var aerr error
		switch action {
		case "recording.played":
			aerr = h.audit(r, h.d.Store, auditlog.Entry{Action: "recording.played", TargetType: "recording", TargetID: row.ID,
				DepartmentID: deptOf(row.DepartmentID), Details: map[string]any{"call_id": row.CallID}})
		case "recording.downloaded":
			aerr = h.audit(r, h.d.Store, auditlog.Entry{Action: "recording.downloaded", TargetType: "recording", TargetID: row.ID,
				DepartmentID: deptOf(row.DepartmentID), Details: map[string]any{"call_id": row.CallID}})
		}
		if aerr != nil {
			routeutil.Internal(w, r, "audit", aerr)
			return
		}
		if !attachment {
			h.played.Written(r, row.ID, now)
		}
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "private, no-store")
	if attachment {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="recording-%s.wav"`, row.ID))
	}
	http.ServeContent(w, r, "", row.StartedAt.Time, rs)
}

// copyStays is the answer to who may leave a copy that cannot be removed.
type copyStays struct {
	Success bool          `json:"success"`
	Error   string        `json:"error"`
	Code    string        `json:"code"`
	Data    copyStaysData `json:"data"`
}

type copyStaysData struct {
	Copy recording.Copy `json:"copy"`
	// LeaveCopy is what leave_copy takes to leave this copy.
	LeaveCopy string `json:"leave_copy"`
}

func (h *handlers) delete(w http.ResponseWriter, r *http.Request) {
	row, err := h.visible(r, r.PathValue("id"))
	if err != nil {
		fail(w, r, "read recording", err)
		return
	}
	if !mayDelete(r, row) {
		if row.DepartmentID == "" {
			routeutil.ForbiddenServer(w, r, "recording.delete")
		} else {
			routeutil.Forbidden(w, r, "recording.delete")
		}
		return
	}
	leave := r.URL.Query().Get("leave_copy")
	// Only a person who read which copy stays where leaves it, no script
	p := authn.From(r)
	token := p != nil && p.Token != nil
	if leave != "" && token {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.recording_leave_copy_token", "recording_leave_copy_token")
		return
	}
	mayLeave := !token && authn.Grants(r).HasSystem("recording.delete")
	if leave != "" && !mayLeave {
		routeutil.ForbiddenServer(w, r, "recording.delete")
		return
	}
	run := h.svc.NewRemoval()
	run.LeaveCopy = leave
	left, err := h.remove(r, run, row)
	if errors.Is(err, recording.ErrArchiveCopy) && mayLeave {
		// Said with the place of the copy to who may leave it there
		if c, cerr := h.svc.CopyOf(r.Context(), row.ID); cerr == nil {
			log.Printf("WARN: recordings: delete recording: %v", err)
			httpx.WriteJSON(w, r, http.StatusBadGateway, copyStays{
				Error: kit.T(r, "api_errors.recording_archive_copy_stays", kit.Vars{"target": c.Target, "file": c.String()}),
				Code:  "recording_archive_copy_stays", Data: copyStaysData{Copy: c, LeaveCopy: c.String()}})
			return
		}
	}
	if err != nil {
		fail(w, r, "delete recording", err)
		return
	}
	if left == nil {
		kit.OK(w, r, nil)
		return
	}
	kit.OK(w, r, struct {
		CopyLeft recording.Copy `json:"copy_left"`
	}{*left})
}

// Settings.

type settingsOut struct {
	recording.Settings
	Storage recording.StorageStatus `json:"storage"`
}

func (h *handlers) getSettings(w http.ResponseWriter, r *http.Request) {
	s, err := recording.LoadSettings(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read settings", err)
		return
	}
	kit.OK(w, r, settingsOut{Settings: s, Storage: h.svc.CheckStorage(r.Context())})
}

func (h *handlers) setSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Stereo           *bool   `json:"stereo"`
		RetentionDays    *int    `json:"retention_days"`
		MessageDays      *int    `json:"message_retention_days"`
		QuotaBytes       *int64  `json:"quota_bytes"`
		MinFreeBytes     *int64  `json:"min_free_bytes"`
		Encrypt          *bool   `json:"encrypt"`
		ArchiveTargetID  *string `json:"archive_target_id"`
		ArchiveAfterDays *int    `json:"archive_after_days"`
		ArchiveMode      *string `json:"archive_mode"`
		ToggleCode       *string `json:"toggle_code"`
		PauseCode        *string `json:"pause_code"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	keeping := h.a.Keeping()
	defer keeping.Done()
	s, err := recording.LoadSettings(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read settings", err)
		return
	}
	before := s
	if in.Stereo != nil {
		s.Stereo = *in.Stereo
	}
	if in.RetentionDays != nil {
		s.RetentionDays = *in.RetentionDays
	}
	if in.MessageDays != nil {
		s.MessageRetentionDays = *in.MessageDays
	}
	if in.QuotaBytes != nil {
		s.QuotaBytes = *in.QuotaBytes
	}
	if in.MinFreeBytes != nil {
		s.MinFreeBytes = *in.MinFreeBytes
	}
	if in.Encrypt != nil {
		s.Encrypt = *in.Encrypt
	}
	if in.ArchiveTargetID != nil {
		s.ArchiveTargetID = *in.ArchiveTargetID
	}
	if in.ArchiveAfterDays != nil {
		s.ArchiveAfterDays = *in.ArchiveAfterDays
	}
	if in.ArchiveMode != nil {
		s.ArchiveMode = *in.ArchiveMode
	}
	if in.ToggleCode != nil {
		s.ToggleCode = *in.ToggleCode
	}
	if in.PauseCode != nil {
		s.PauseCode = *in.PauseCode
	}
	if err := s.Check(); err != nil {
		fail(w, r, "settings", err)
		return
	}
	if s.ArchiveTargetID != "" {
		// One that is switched off takes no copies: it is not chosen anew,
		// and other settings still save while it is the one set
		n, _ := routeutil.ParseID(s.ArchiveTargetID)
		was, _ := routeutil.ParseID(before.ArchiveTargetID)
		var found int
		if err := h.d.Store.QueryRow(r.Context(), `SELECT COUNT(*) FROM backup_targets WHERE id = ? AND (enabled = 1 OR id = ?)`, n, was).Scan(&found); err != nil || found == 0 {
			fail(w, r, "settings", &recording.ErrSettings{Field: "archive_target_id"})
			return
		}
	}
	keep := []authn.Keep{authn.KeepDays("retention_days", before.RetentionDays, s.RetentionDays),
		authn.KeepDays("message_retention_days", before.MessageRetentionDays, s.MessageRetentionDays)}
	if !keeping.MayKeepLess(w, r, authn.RetentionToken, keep...) {
		return
	}
	details := map[string]any{"stereo": s.Stereo, "retention_days": s.RetentionDays,
		"message_retention_days": s.MessageRetentionDays, "quota_bytes": s.QuotaBytes,
		"min_free_bytes": s.MinFreeBytes, "encrypt": s.Encrypt, "archive_target_id": s.ArchiveTargetID,
		"archive_after_days": s.ArchiveAfterDays, "archive_mode": s.ArchiveMode, "toggle_code": s.ToggleCode,
		"pause_code": s.PauseCode}
	authn.KeepAudit(details, keep...)
	err = h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if in.ToggleCode != nil || in.PauseCode != nil {
			c, err := calling.GetCallHandling(r.Context(), tx)
			if err != nil {
				return err
			}
			if calling.CodesClash(c.TransferCode, s.ToggleCode) || calling.CodesClash(c.TransferCode, s.PauseCode) {
				return calling.ErrTransferCodeTaken
			}
		}
		if err := recording.SaveSettings(r.Context(), tx, s, h.now()); err != nil {
			return err
		}
		return h.audit(r, tx, auditlog.Entry{Action: "recording.settings_updated", TargetType: "settings", TargetID: "recording",
			Details: details})
	})
	if err != nil {
		fail(w, r, "settings", err)
		return
	}
	h.svc.Changed()
	if err := h.svc.Reload(r.Context()); err != nil {
		routeutil.Internal(w, r, "reload", err)
		return
	}
	kit.OK(w, r, settingsOut{Settings: s, Storage: h.svc.CheckStorage(r.Context())})
}

// Live calls.

// liveCall finds a live call the person may see: one of their own
// extension, or of a department call.view or call.control reaches.
func (h *handlers) liveCall(w http.ResponseWriter, r *http.Request) (engine.CallSnapshot, string, bool) {
	notFound := func() { routeutil.Fail(w, r, http.StatusNotFound, "api_errors.call_not_found", "call_not_found") }
	if h.d.PBX == nil {
		notFound()
		return engine.CallSnapshot{}, "", false
	}
	calls, err := h.d.PBX.Calls(r.Context())
	if err != nil && !errors.Is(err, engine.ErrStopped) {
		routeutil.Internal(w, r, "live", err)
		return engine.CallSnapshot{}, "", false
	}
	person, err := routeutil.Person(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "own calls", err)
		return engine.CallSnapshot{}, "", false
	}
	g := authn.Grants(r)
	for _, c := range calls {
		if c.ID != r.PathValue("id") {
			continue
		}
		own, party := c.OnCallAs(person), false
		for _, p := range c.Parties {
			if own != "" && p.ExtensionID == own {
				party = true
			}
		}
		if party {
			return c, own, true
		}
		if dept, ok := routeutil.ParseID(c.DepartmentID); ok && (g.HasIn("call.view", dept) || g.HasIn("call.control", dept)) {
			return c, "", true
		}
		break
	}
	notFound()
	return engine.CallSnapshot{}, "", false
}

func (h *handlers) callState(w http.ResponseWriter, r *http.Request) {
	c, ext, ok := h.liveCall(w, r)
	if !ok {
		return
	}
	st, err := h.svc.CallState(r.Context(), h.d.PBX.WithCall, c.ID, ext)
	if err != nil {
		fail(w, r, "recording state", err)
		return
	}
	if ext == "" {
		dept, _ := routeutil.ParseID(c.DepartmentID)
		st.MayControl = st.MayControl && !c.Emergency && authn.Grants(r).HasIn("call.control", dept)
	}
	kit.OK(w, r, st)
}

func (h *handlers) control(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action string `json:"action"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	switch in.Action {
	case recording.ActionStart, recording.ActionStop, recording.ActionPause, recording.ActionResume:
	default:
		kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.recording_action_invalid", nil), "recording_action_invalid")
		return
	}
	c, ext, ok := h.liveCall(w, r)
	if !ok {
		return
	}
	dept, _ := routeutil.ParseID(c.DepartmentID)
	if ext == "" && !authn.Grants(r).HasIn("call.control", dept) {
		routeutil.Forbidden(w, r, "call.control")
		return
	}
	st, err := h.svc.Control(r.Context(), h.d.PBX.WithCall, c.ID, in.Action, ext, accountID(r))
	reason := ""
	switch {
	case errors.Is(err, recording.ErrPauseFailed):
		reason = "pause_failed"
	case errors.Is(err, recording.ErrResumeFailed):
		reason = "resume_failed"
	}
	if reason != "" {
		if err := h.audit(r, h.d.Store, auditlog.Entry{Action: "recording.stopped", TargetType: "call", TargetID: c.ID, DepartmentID: dept,
			Details: map[string]any{"call_id": c.ID, "reason": reason}}); err != nil {
			log.Printf("WARN: recordings: audit entry: %v", err)
		}
	}
	if err != nil {
		fail(w, r, "recording control", err)
		return
	}
	details := map[string]any{"call_id": c.ID, "recording_id": st.RecordingID}
	var aerr error
	switch in.Action {
	case recording.ActionStart:
		aerr = h.audit(r, h.d.Store, auditlog.Entry{Action: "recording.started", TargetType: "call", TargetID: c.ID, DepartmentID: dept, Details: details})
	case recording.ActionStop:
		aerr = h.audit(r, h.d.Store, auditlog.Entry{Action: "recording.stopped", TargetType: "call", TargetID: c.ID, DepartmentID: dept, Details: details})
	case recording.ActionPause:
		aerr = h.audit(r, h.d.Store, auditlog.Entry{Action: "recording.paused", TargetType: "call", TargetID: c.ID, DepartmentID: dept, Details: details})
	case recording.ActionResume:
		aerr = h.audit(r, h.d.Store, auditlog.Entry{Action: "recording.resumed", TargetType: "call", TargetID: c.ID, DepartmentID: dept, Details: details})
	}
	if aerr != nil {
		log.Printf("WARN: recordings: audit entry: %v", aerr)
	}
	kit.OK(w, r, st)
}

// Visible reads a recording the request's person may see, by the same
// rules as the recordings routes; one they may not see is
// recording.ErrRecordingNotFound. The speech routes use it, so a
// transcript follows its recording's rights.
func Visible(d *kit.Deps, r *http.Request, id string) (recording.Row, error) {
	return (&handlers{d: d}).visible(r, id)
}
