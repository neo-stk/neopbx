// Package music holds the routes of music on hold (docs/media.md): the
// classes, their files, how they play, and the class of each department.
// Reading needs prompt.view; classes belong to the whole server, so making
// and changing them needs prompt.edit from a system role; a department's
// class needs prompt.edit in that department. The server's default class
// is the call handling setting (PATCH /api/calling/call-handling).
package music

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	consolemedia "github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/music"
)

// The permissions of the routes.
const (
	PermView = "prompt.view"
	PermEdit = "prompt.edit"
)

type handlers struct {
	d *kit.Deps
	s *music.Service
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service) {
	if d.Media == nil || d.Calling == nil {
		return
	}
	h := &handlers{d: d, s: music.New(d.Store, d.Media)}
	view, edit := d.RequirePermission(PermView), d.RequirePermission(PermEdit)
	d.Router.Get("/api/music/classes", h.list, view)
	d.Router.Post("/api/music/classes", h.create, edit)
	d.Router.Get("/api/music/classes/{name}", h.get, view)
	d.Router.Patch("/api/music/classes/{name}", h.update, edit)
	d.Router.Delete("/api/music/classes/{name}", h.remove, edit)
	d.Router.Post("/api/music/classes/{name}/files", h.upload, edit, kit.Upload(music.MaxUploadSize+1<<20))
	d.Router.Put("/api/music/classes/{name}/order", h.order, edit)
	d.Router.Delete("/api/music/classes/{name}/files/{id}", h.removeFile, edit)
	d.Router.Get("/api/music/classes/{name}/files/{id}/audio", h.listen, view)
	d.Router.Get("/api/music/departments", h.departments, view)
	d.Router.Put("/api/music/departments/{id}", h.setDepartment, edit)
}

func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := calling.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	switch {
	case errors.Is(err, consolemedia.ErrUploadLong):
		kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.prompt_upload_too_long",
			kit.Vars{"minutes": int(consolemedia.MaxUploadDuration / time.Minute)}), "prompt_upload_too_long")
	case errors.Is(err, consolemedia.ErrUploadSilent):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.prompt_upload_silent", "prompt_upload_silent")
	case errors.Is(err, consolemedia.ErrUploadFormat):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.prompt_upload_format", "prompt_upload_format")
	default:
		routeutil.Internal(w, r, where, err)
	}
}

// system refuses an account whose permission does not reach every
// department: classes belong to the whole server.
func system(w http.ResponseWriter, r *http.Request) bool {
	if !authn.Grants(r).Scope(PermEdit).All {
		routeutil.ForbiddenServer(w, r, PermEdit)
		return false
	}
	return true
}

func audit(r *http.Request, tx *store.Tx, e auditlog.Entry) error {
	return auditlog.Write(r.Context(), tx, authn.Actor(r), e)
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 100, 1000)
	if !ok {
		return
	}
	all, err := h.s.Classes(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	total := len(all)
	offset = min(offset, total)
	kit.OK(w, r, kit.Page[music.Class]{Items: all[offset:min(offset+limit, total)], Total: total, Limit: limit, Offset: offset})
}

// ClassWithFiles is a class with its files.
type ClassWithFiles struct {
	music.Class
	FileList []music.File `json:"file_list"`
}

func (h *handlers) answer(w http.ResponseWriter, r *http.Request, name string, status int) {
	c, files, err := h.s.Class(r.Context(), name)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	out := ClassWithFiles{Class: c, FileList: files}
	if status == http.StatusCreated {
		kit.Created(w, r, out)
		return
	}
	kit.OK(w, r, out)
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	h.answer(w, r, r.PathValue("name"), http.StatusOK)
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Sort string `json:"sort"`
	}
	if !kit.Bind(w, r, &in) || !system(w, r) {
		return
	}
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if err := h.s.CreateClass(r.Context(), tx, in.Name, in.Sort); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "music.class_created", TargetType: "music_class", TargetID: in.Name,
			Details: map[string]any{"sort": in.Sort}})
	}); err != nil {
		fail(w, r, "create", err)
		return
	}
	h.answer(w, r, in.Name, http.StatusCreated)
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Sort string `json:"sort"`
	}
	if !kit.Bind(w, r, &in) || !system(w, r) {
		return
	}
	name := r.PathValue("name")
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if err := h.s.SetSort(r.Context(), tx, name, in.Sort); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "music.class_updated", TargetType: "music_class", TargetID: name,
			Details: map[string]any{"sort": in.Sort}})
	}); err != nil {
		fail(w, r, "update", err)
		return
	}
	h.d.Calling.Changed()
	h.answer(w, r, name, http.StatusOK)
}

func (h *handlers) remove(w http.ResponseWriter, r *http.Request) {
	if !system(w, r) {
		return
	}
	name := r.PathValue("name")
	var id int64
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		var err error
		if id, err = h.s.DeleteClass(r.Context(), tx, name); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "music.class_deleted", TargetType: "music_class", TargetID: name})
	}); err != nil {
		fail(w, r, "delete", err)
		return
	}
	h.d.Calling.Changed()
	_ = h.s.RemoveFolder(id)
	kit.OK(w, r, nil)
}

// readUpload reads the multipart field "file" and the optional "title".
func readUpload(w http.ResponseWriter, r *http.Request) (data []byte, name, title string, ok bool) {
	missing := func() {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.prompt_upload_missing", "prompt_upload_missing")
	}
	tooLarge := func() {
		kit.FailCode(w, r, http.StatusRequestEntityTooLarge, kit.T(r, "api_errors.prompt_upload_too_large",
			kit.Vars{"max_mib": music.MaxUploadSize >> 20}), "prompt_upload_too_large")
	}
	mr, err := r.MultipartReader()
	if err != nil {
		missing()
		return nil, "", "", false
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var big *http.MaxBytesError
			if errors.As(err, &big) {
				tooLarge()
			} else {
				missing()
			}
			return nil, "", "", false
		}
		switch part.FormName() {
		case "title":
			b, _ := io.ReadAll(io.LimitReader(part, 1024))
			title = string(b)
		case "file":
			var buf bytes.Buffer
			if _, err := io.Copy(&buf, io.LimitReader(part, music.MaxUploadSize+1)); err != nil {
				var big *http.MaxBytesError
				if errors.As(err, &big) {
					tooLarge()
				} else {
					missing()
				}
				return nil, "", "", false
			}
			if buf.Len() > music.MaxUploadSize {
				tooLarge()
				return nil, "", "", false
			}
			data, name = buf.Bytes(), part.FileName()
		}
	}
	if data == nil {
		missing()
		return nil, "", "", false
	}
	if title == "" {
		title = name
	}
	return data, name, title, true
}

func (h *handlers) upload(w http.ResponseWriter, r *http.Request) {
	// A large file over a slow line needs longer than the pipeline's 30
	// seconds for a body.
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(5 * time.Minute))
	if !system(w, r) {
		return
	}
	name := r.PathValue("name")
	data, fileName, title, ok := readUpload(w, r)
	if !ok {
		return
	}
	f, err := h.s.AddFile(r.Context(), name, title, data, func(tx *store.Tx, f music.File) error {
		return audit(r, tx, auditlog.Entry{Action: "music.file_uploaded", TargetType: "music_class", TargetID: name,
			Details: map[string]any{"file_name": fileName, "title": f.Title, "duration_ms": f.DurationMS}})
	})
	if err != nil {
		fail(w, r, "upload", err)
		return
	}
	h.d.Calling.Changed()
	kit.Created(w, r, f)
}

func (h *handlers) order(w http.ResponseWriter, r *http.Request) {
	var in struct {
		FileIDs []string `json:"file_ids"`
	}
	if !kit.Bind(w, r, &in) || !system(w, r) {
		return
	}
	ids := make([]int64, 0, len(in.FileIDs))
	for _, s := range in.FileIDs {
		id, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			fail(w, r, "", music.ErrOrder)
			return
		}
		ids = append(ids, id)
	}
	name := r.PathValue("name")
	if err := h.s.Reorder(r.Context(), name, ids, func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "music.files_ordered", TargetType: "music_class", TargetID: name})
	}); err != nil {
		fail(w, r, "order", err)
		return
	}
	h.d.Calling.Changed()
	h.answer(w, r, name, http.StatusOK)
}

func fileID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, r, "", music.ErrFileNotFound)
		return 0, false
	}
	return id, true
}

func (h *handlers) removeFile(w http.ResponseWriter, r *http.Request) {
	id, ok := fileID(w, r)
	if !ok || !system(w, r) {
		return
	}
	name := r.PathValue("name")
	var f music.File
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		var err error
		if f, err = h.s.DeleteFile(r.Context(), tx, name, id); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "music.file_deleted", TargetType: "music_class", TargetID: name,
			Details: map[string]any{"title": f.Title}})
	}); err != nil {
		fail(w, r, "delete", err)
		return
	}
	h.s.RemoveFiles(name, f)
	h.d.Calling.Changed()
	kit.OK(w, r, nil)
}

func (h *handlers) listen(w http.ResponseWriter, r *http.Request) {
	id, ok := fileID(w, r)
	if !ok {
		return
	}
	wav, err := h.s.Listen(r.Context(), r.PathValue("name"), id)
	if err != nil {
		fail(w, r, "listen", err)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Content-Length", strconv.Itoa(len(wav)))
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Header().Set("Content-Disposition", `inline; filename="music-`+strconv.FormatInt(id, 10)+`.wav"`)
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(wav)
	}
}

func (h *handlers) departments(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 100, 1000)
	if !ok {
		return
	}
	all, err := music.DepartmentClasses(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	g := authn.Grants(r)
	seen := []music.DepartmentClass{}
	for _, d := range all {
		if g.HasIn(PermView, d.DepartmentID) {
			seen = append(seen, d)
		}
	}
	total := len(seen)
	offset = min(offset, total)
	kit.OK(w, r, kit.Page[music.DepartmentClass]{Items: seen[offset:min(offset+limit, total)], Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) setDepartment(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Class string `json:"class"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	g := authn.Grants(r)
	if err != nil || id <= 0 || (!g.HasIn(PermView, id) && !g.HasIn(PermEdit, id)) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.department_not_found", "department_not_found")
		return
	}
	if !g.HasIn(PermEdit, id) {
		routeutil.Forbidden(w, r, PermEdit)
		return
	}
	var n int
	if err := h.d.Store.QueryRow(r.Context(), `SELECT COUNT(*) FROM departments WHERE id = ?`, id).Scan(&n); err != nil || n == 0 {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.department_not_found", "department_not_found")
		return
	}
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if err := h.s.SetDepartmentClass(r.Context(), tx, id, in.Class); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "music.department_class_set", TargetType: "department",
			TargetID: strconv.FormatInt(id, 10), DepartmentID: id, Details: map[string]any{"class": in.Class}})
	}); err != nil {
		fail(w, r, "save", err)
		return
	}
	h.d.Calling.Changed()
	all, err := music.DepartmentClasses(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	for _, d := range all {
		if d.DepartmentID == id {
			kit.OK(w, r, d)
			return
		}
	}
	routeutil.Internal(w, r, "read", errors.New("department gone"))
}
