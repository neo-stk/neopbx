package prompts

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/announcements"
	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// The routes of the admins' own announcements (package announcements).
// They take the permissions of the prompts, in the announcement's
// department: one prompt.view does not reach answers 404.
func (h *handlers) registerAnnouncements() {
	view, edit := h.d.RequirePermission(PermView), h.d.RequirePermission(PermEdit)
	h.d.Router.Get("/api/announcements", h.listAnnouncements, view)
	h.d.Router.Post("/api/announcements", h.createAnnouncement, edit)
	h.d.Router.Get("/api/announcements/{id}", h.getAnnouncement, view)
	h.d.Router.Patch("/api/announcements/{id}", h.renameAnnouncement, edit)
	h.d.Router.Delete("/api/announcements/{id}", h.deleteAnnouncement, edit)
	h.d.Router.Get("/api/announcements/{id}/recordings/{language}", h.listenAnnouncement, view)
	h.d.Router.Put("/api/announcements/{id}/recordings/{language}", h.uploadAnnouncement, edit, kit.Upload(media.MaxUploadBytes+1<<20))
	h.d.Router.Delete("/api/announcements/{id}/recordings/{language}", h.removeAnnouncementRecording, edit)
}

// AnnouncementView is an announcement with what plays it. A record of a
// department the account does not see is named by its kind alone.
type AnnouncementView struct {
	announcements.Announcement
	Uses []announcements.Use `json:"uses"`
}

func announcementViews(ctx context.Context, q store.Querier, g *access.Grants, list ...announcements.Announcement) ([]AnnouncementView, error) {
	uses, err := announcements.Uses(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]AnnouncementView, 0, len(list))
	for _, a := range list {
		v := AnnouncementView{Announcement: a, Uses: []announcements.Use{}}
		for _, u := range uses[a.Key] {
			if !g.HasIn(PermView, u.DepartmentID) {
				u.ID, u.Name, u.DepartmentID = "", "", 0
			}
			v.Uses = append(v.Uses, u)
		}
		out = append(out, v)
	}
	return out, nil
}

func announcementError(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := announcements.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

// announcement reads the announcement of the path when permission reaches
// its department.
func (h *handlers) announcement(w http.ResponseWriter, r *http.Request, permission string) (announcements.Announcement, bool) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.announcement_not_found", "announcement_not_found")
	if !ok {
		return announcements.Announcement{}, false
	}
	a, err := announcements.Get(r.Context(), h.d.Store, id)
	if err != nil {
		announcementError(w, r, "read the announcement", err)
		return a, false
	}
	g := authn.Grants(r)
	if !g.HasIn(PermView, a.DepartmentID) && !g.HasIn(permission, a.DepartmentID) {
		announcementError(w, r, "", announcements.ErrNotFound)
		return a, false
	}
	if !g.HasIn(permission, a.DepartmentID) {
		routeutil.Forbidden(w, r, permission)
		return a, false
	}
	return a, true
}

func (h *handlers) answerAnnouncement(w http.ResponseWriter, r *http.Request, id int64, created bool) {
	a, err := announcements.Get(r.Context(), h.d.Store, id)
	if err != nil {
		announcementError(w, r, "read the announcement", err)
		return
	}
	v, err := announcementViews(r.Context(), h.d.Store, authn.Grants(r), a)
	if err != nil {
		routeutil.Internal(w, r, "read what plays the announcement", err)
		return
	}
	if created {
		kit.Created(w, r, v[0])
		return
	}
	kit.OK(w, r, v[0])
}

func (h *handlers) listAnnouncements(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	g := authn.Grants(r)
	scope, ok := routeutil.ForDepartment(w, r, h.d.Store, g.Scope(PermView))
	if !ok {
		return
	}
	items, total, err := announcements.List(r.Context(), h.d.Store, scope, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list the announcements", err)
		return
	}
	views, err := announcementViews(r.Context(), h.d.Store, g, items...)
	if err != nil {
		routeutil.Internal(w, r, "read what plays the announcements", err)
		return
	}
	kit.OK(w, r, kit.Page[AnnouncementView]{Items: views, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) getAnnouncement(w http.ResponseWriter, r *http.Request) {
	if a, ok := h.announcement(w, r, PermView); ok {
		h.answerAnnouncement(w, r, a.ID, false)
	}
}

// auditAnnouncement writes the audit entry of a change.
func (h *handlers) auditAnnouncement(r *http.Request, tx *store.Tx, action string, id, department int64, details map[string]any) error {
	return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: action, TargetType: "announcement",
		TargetID: routeutil.IDText(id), DepartmentID: department, Details: details})
}

func (h *handlers) createAnnouncement(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name         string  `json:"name"`
		DepartmentID *string `json:"department_id"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	var department int64
	if in.DepartmentID == nil {
		var err error
		if department, err = access.DefaultDepartment(ctx, h.d.Store); err != nil {
			routeutil.Internal(w, r, "the default department", err)
			return
		}
		if !authn.Grants(r).HasIn(PermEdit, department) {
			routeutil.Forbidden(w, r, PermEdit)
			return
		}
	} else {
		id, ok := routeutil.ParseID(*in.DepartmentID)
		found := false
		if ok && authn.Grants(r).HasIn(PermEdit, id) {
			var err error
			if _, found, err = access.GetDepartment(ctx, h.d.Store, id); err != nil {
				routeutil.Internal(w, r, "read the department", err)
				return
			}
		}
		if !found {
			routeutil.Fail(w, r, http.StatusNotFound, "api_errors.department_not_found", "department_not_found")
			return
		}
		department = id
	}
	var id int64
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if id, err = announcements.Create(ctx, tx, department, in.Name, h.now()); err != nil {
			return err
		}
		a, err := announcements.Get(ctx, tx, id)
		if err != nil {
			return err
		}
		return h.auditAnnouncement(r, tx, "announcement.created", id, department, map[string]any{"name": a.Name})
	})
	if err != nil {
		announcementError(w, r, "create the announcement", err)
		return
	}
	h.m.Changed(ctx)
	h.answerAnnouncement(w, r, id, true)
}

func (h *handlers) renameAnnouncement(w http.ResponseWriter, r *http.Request) {
	a, ok := h.announcement(w, r, PermEdit)
	if !ok {
		return
	}
	var in struct {
		Name *string `json:"name"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.Name != nil {
		ctx := r.Context()
		err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
			if err := announcements.Rename(ctx, tx, a, *in.Name, h.now()); err != nil {
				return err
			}
			now, err := announcements.Get(ctx, tx, a.ID)
			if err != nil {
				return err
			}
			return h.auditAnnouncement(r, tx, "announcement.updated", a.ID, a.DepartmentID, map[string]any{"name": now.Name, "previous": a.Name})
		})
		if err != nil {
			announcementError(w, r, "rename the announcement", err)
			return
		}
	}
	h.answerAnnouncement(w, r, a.ID, false)
}

func (h *handlers) deleteAnnouncement(w http.ResponseWriter, r *http.Request) {
	a, ok := h.announcement(w, r, PermEdit)
	if !ok {
		return
	}
	ctx := r.Context()
	var folders []string
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if folders, err = announcements.Delete(ctx, tx, a); err != nil {
			return err
		}
		return h.auditAnnouncement(r, tx, "announcement.deleted", a.ID, a.DepartmentID, map[string]any{"name": a.Name})
	})
	if err != nil {
		announcementError(w, r, "delete the announcement", err)
		return
	}
	h.m.Changed(ctx)
	h.removeFolders(folders...)
	kit.OK(w, r, nil)
}

func (h *handlers) removeFolders(folders ...string) {
	for _, f := range folders {
		if f == "" {
			continue
		}
		if err := h.m.RemoveFolder(f); err != nil {
			logging.Logf("prompts", "WARN: remove %s: %v", f, err)
		}
	}
}

// recordingLanguage reads the path's language: "default" is the recording
// of every language without one of its own.
func recordingLanguage(w http.ResponseWriter, r *http.Request) (string, bool) {
	l := r.PathValue("language")
	if l == "default" {
		return "", true
	}
	if l == "" || !announcements.ValidLanguage(l) {
		announcementError(w, r, "", announcements.ErrLanguage)
		return "", false
	}
	return l, true
}

// uploadAnnouncement takes a WAV or MP3 file in the form field file as the
// recording of a language. The file's name is shown and nothing more: the
// recording's folder has a name of the server's own.
func (h *handlers) uploadAnnouncement(w http.ResponseWriter, r *http.Request) {
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(5 * time.Minute))
	a, ok := h.announcement(w, r, PermEdit)
	if !ok {
		return
	}
	lang, ok := recordingLanguage(w, r)
	if !ok {
		return
	}
	data, name, ok := readUpload(w, r)
	if !ok {
		return
	}
	conv, folder, ok := h.convert(w, r, data)
	if !ok {
		return
	}
	ctx := r.Context()
	var by int64
	if who := kit.Who(r); who != nil {
		by = who.UserID
	}
	rec := announcements.Recording{Language: lang, Folder: folder, OriginalName: name, OriginalType: conv.Type,
		OriginalBytes: int64(len(data)), DurationMS: conv.Encoded.DurationMS}
	var old string
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if old, err = announcements.PutRecording(ctx, tx, a.ID, rec, by, h.now()); err != nil {
			return err
		}
		return h.auditAnnouncement(r, tx, "announcement.recording_uploaded", a.ID, a.DepartmentID, map[string]any{"name": a.Name,
			"language": r.PathValue("language"), "file_name": name, "duration_ms": rec.DurationMS, "replaced": old != ""})
	})
	if err != nil {
		h.removeFolders(folder)
		announcementError(w, r, "store the recording", err)
		return
	}
	h.m.Changed(ctx)
	h.removeFolders(old)
	h.answerAnnouncement(w, r, a.ID, false)
}

func (h *handlers) removeAnnouncementRecording(w http.ResponseWriter, r *http.Request) {
	a, ok := h.announcement(w, r, PermEdit)
	if !ok {
		return
	}
	lang, ok := recordingLanguage(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	var rec announcements.Recording
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if rec, err = announcements.DeleteRecording(ctx, tx, a.ID, lang, h.now()); err != nil {
			return err
		}
		return h.auditAnnouncement(r, tx, "announcement.recording_deleted", a.ID, a.DepartmentID, map[string]any{"name": a.Name,
			"language": r.PathValue("language")})
	})
	if err != nil {
		announcementError(w, r, "remove the recording", err)
		return
	}
	h.m.Changed(ctx)
	h.removeFolders(rec.Folder)
	h.answerAnnouncement(w, r, a.ID, false)
}

// listenAnnouncement answers a recording as a 16 kHz WAV file.
func (h *handlers) listenAnnouncement(w http.ResponseWriter, r *http.Request) {
	a, ok := h.announcement(w, r, PermView)
	if !ok {
		return
	}
	lang, ok := recordingLanguage(w, r)
	if !ok {
		return
	}
	for _, rec := range a.Recordings {
		if rec.Language != lang {
			continue
		}
		raw, err := h.m.ReadRecording(rec.Folder, audio.FormatSLN16)
		if err != nil {
			routeutil.Internal(w, r, "read the recording", err)
			return
		}
		h.answerWAV(w, r, "announcement-"+strconv.FormatInt(a.ID, 10), audio.WAVFromPCM(16000, audio.ReadSLN(raw)))
		return
	}
	announcementError(w, r, "", announcements.ErrRecordingNotFound)
}

// answerWAV answers a WAV file for the browser's player.
func (h *handlers) answerWAV(w http.ResponseWriter, r *http.Request, name string, wav []byte) {
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Content-Length", strconv.Itoa(len(wav)))
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("Content-Disposition", `inline; filename="`+name+`.wav"`)
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(wav)
	}
}

// convert converts an upload and writes it into a folder of its own; false
// answered why not.
func (h *handlers) convert(w http.ResponseWriter, r *http.Request, data []byte) (media.Converted, string, bool) {
	conv, err := media.Convert(r.Context(), data)
	switch {
	case errors.Is(err, media.ErrUploadLong):
		kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.prompt_upload_too_long",
			kit.Vars{"minutes": int(media.MaxUploadDuration / time.Minute)}), "prompt_upload_too_long")
		return conv, "", false
	case errors.Is(err, media.ErrUploadSilent):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.prompt_upload_silent", "prompt_upload_silent")
		return conv, "", false
	case err != nil:
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.prompt_upload_format", "prompt_upload_format")
		return conv, "", false
	}
	folder, err := h.m.WriteRecording(r.Context(), conv, data)
	if errors.Is(err, media.ErrFilesAway) {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.prompt_drive_away", "prompt_drive_away")
		return conv, "", false
	}
	if err != nil {
		logging.Logf("prompts", "ERROR: write a recording: %v", err)
		routeutil.Fail(w, r, http.StatusServiceUnavailable, "api_errors.prompt_media_unavailable", "prompt_media_unavailable")
		return conv, "", false
	}
	return conv, folder, true
}
