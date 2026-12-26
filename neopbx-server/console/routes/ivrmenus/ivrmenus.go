// Package ivrmenus holds the routes of the digital receptionist: IVR menus
// with their options, greetings and office hours, and the recordings of
// their greetings. docs/ivr.md describes the model.
//
// A menu belongs to a department: ivr.view and ivr.edit reach the menus of
// the departments they hold there. A menu the permission does not reach
// answers 404.
package ivrmenus

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

type handlers struct {
	d          *kit.Deps
	s          *ivr.Store
	recordings *ivr.Recordings
}

// GreetingsDir is the folder of the uploaded greetings in the media folder,
// which the server writes and Asterisk reads.
func GreetingsDir(cfg *config.Config) string {
	if cfg.MediaDir == "" {
		return ""
	}
	return filepath.Join(cfg.MediaDir, ivr.GreetingsFolder)
}

// The greetings are files next to their rows, so every backup holds them (#2948).
func init() {
	backup.Register(backup.Item{
		Name: "menu_greetings", Group: "prompts", Dir: true, KeepNewer: true,
		Path: GreetingsDir,
	})
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service) {
	if d.Calling == nil {
		return
	}
	h := &handlers{d: d, s: ivr.New(d.Store)}
	if d.Config != nil && d.Config.MediaDir != "" {
		h.recordings = &ivr.Recordings{Dir: GreetingsDir(d.Config)}
		if d.Config.AsteriskSpoolDir != "" {
			// Where they were before
			away, err := ivr.GreetingsAway(context.Background(), d.Store, h.recordings.Dir, time.Now())
			if err == nil && !away {
				err = h.recordings.TakeOver(filepath.Join(d.Config.AsteriskSpoolDir, "greetings"))
			}
			if err != nil {
				logging.Logf("ivr", "WARN: uploaded greetings of menus could not be moved to %s: %v", h.recordings.Dir, err)
			}
		}
	}
	d.Router.Get("/api/ivr-menus", h.list, d.RequirePermission("ivr.view"))
	d.Router.Post("/api/ivr-menus", h.create, d.RequirePermission("ivr.edit"))
	d.Router.Get("/api/ivr-menus/{id}", h.get, d.RequirePermission("ivr.view"))
	d.Router.Patch("/api/ivr-menus/{id}", h.update, d.RequirePermission("ivr.edit"))
	d.Router.Delete("/api/ivr-menus/{id}", h.delete, d.RequirePermission("ivr.edit"))
	d.Router.Get("/api/ivr-menus/{id}/greetings/{language}/recording", h.listen, d.RequirePermission("ivr.view"))
	d.Router.Put("/api/ivr-menus/{id}/greetings/{language}/recording", h.upload, d.RequirePermission("ivr.edit"),
		kit.Upload(ivr.MaxUploadBytes+1<<20))
	d.Router.Delete("/api/ivr-menus/{id}/greetings/{language}/recording", h.removeRecording, d.RequirePermission("ivr.edit"))
}

func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := ivr.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	if p, ok := calling.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	items, total, err := ivr.List(r.Context(), h.d.Store, authn.Grants(r).Scope("ivr.view"), limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, kit.Page[ivr.Menu]{Items: items, Total: total, Limit: limit, Offset: offset})
}

// fields are the members a create or a PATCH sends.
type fields struct {
	Number             *string             `json:"number"`
	DepartmentID       *string             `json:"department_id"`
	Name               *string             `json:"name"`
	Language           *string             `json:"language"`
	PromptSetID        *string             `json:"prompt_set_id"`
	Greetings          *[]ivr.Greeting     `json:"greetings"`
	Options            *[]ivr.Option       `json:"options"`
	LanguageRules      *[]ivr.LanguageRule `json:"language_rules"`
	DirectDial         *bool               `json:"direct_dial"`
	TimeoutSeconds     *int                `json:"timeout_seconds"`
	Repeats            *int                `json:"repeats"`
	MaxInvalid         *int                `json:"max_invalid"`
	TimeoutDestination calling.DestPatch   `json:"timeout_destination"`
	InvalidDestination calling.DestPatch   `json:"invalid_destination"`
	calling.HoursPatch
}

func (f fields) apply(m *ivr.Menu) error {
	if f.Number != nil {
		m.Number = *f.Number
	}
	if f.DepartmentID != nil {
		id, ok := routeutil.ParseID(*f.DepartmentID)
		if !ok {
			return calling.ErrDepartmentInvalid
		}
		m.DepartmentID = id
	}
	if f.Name != nil {
		m.Name = *f.Name
	}
	if f.Language != nil {
		m.Language = *f.Language
	}
	if f.PromptSetID != nil {
		m.PromptSetID = *f.PromptSetID
	}
	if f.Greetings != nil {
		m.Greetings = *f.Greetings
	}
	if f.Options != nil {
		m.Options = *f.Options
	}
	if f.LanguageRules != nil {
		m.LanguageRules = *f.LanguageRules
	}
	if f.DirectDial != nil {
		m.DirectDial = *f.DirectDial
	}
	if f.TimeoutSeconds != nil {
		m.TimeoutSeconds = *f.TimeoutSeconds
	}
	if f.Repeats != nil {
		m.Repeats = *f.Repeats
	}
	if f.MaxInvalid != nil {
		m.MaxInvalid = *f.MaxInvalid
	}
	if f.TimeoutDestination.Set {
		m.TimeoutDestination = f.TimeoutDestination.Value
	}
	if f.InvalidDestination.Set {
		m.InvalidDestination = f.InvalidDestination.Value
	}
	f.HoursPatch.Apply(&m.OfficeHours)
	return nil
}

func reach(w http.ResponseWriter, r *http.Request, need string, department int64) bool {
	g := authn.Grants(r)
	if !g.HasIn("ivr.view", department) && !g.HasIn(need, department) {
		fail(w, r, "", ivr.ErrNotFound)
		return false
	}
	if !g.HasIn(need, department) {
		routeutil.Forbidden(w, r, need)
		return false
	}
	return true
}

func (h *handlers) menu(w http.ResponseWriter, r *http.Request, need string) (ivr.Menu, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, r, "", ivr.ErrNotFound)
		return ivr.Menu{}, false
	}
	m, err := ivr.Get(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return m, false
	}
	return m, reach(w, r, need, m.DepartmentID)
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
	m, err := ivr.Get(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	if created {
		kit.Created(w, r, m)
		return
	}
	kit.OK(w, r, m)
}

// mayNamePromptSet refuses a menu's new prompt set when the account may not
// see it, in the words of a set that does not exist.
func mayNamePromptSet(r *http.Request, tx *store.Tx, set, was string) error {
	err := routeutil.MayNamePromptSet(r, tx, set, was)
	if errors.Is(err, calling.ErrPromptSetInvalid) {
		return ivr.ErrPromptSetInvalid
	}
	return err
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var in fields
	if !kit.Bind(w, r, &in) {
		return
	}
	// 0 is a choice, so only a request that leaves the repeats out gets the default
	m := ivr.Menu{Repeats: ivr.DefaultRepeats}
	if err := in.apply(&m); err != nil {
		fail(w, r, "", err)
		return
	}
	if m.DepartmentID == 0 {
		dept, err := access.DefaultDepartment(r.Context(), h.d.Store)
		if err != nil {
			routeutil.Internal(w, r, "department", err)
			return
		}
		m.DepartmentID = dept
	}
	if !authn.Grants(r).HasIn("ivr.edit", m.DepartmentID) {
		routeutil.Forbidden(w, r, "ivr.edit")
		return
	}
	var id int64
	if !h.write(w, r, "create", func(tx *store.Tx) error {
		if err := mayNamePromptSet(r, tx, m.PromptSetID, ""); err != nil {
			return err
		}
		var err error
		if id, err = h.s.Create(r.Context(), tx, m); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "ivr_menu.created", TargetType: "ivr_menu", TargetID: routeutil.IDText(id),
			DepartmentID: m.DepartmentID, Details: map[string]any{"number": m.Number, "name": m.Name}})
	}) {
		return
	}
	h.answer(w, r, id, true)
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	if m, ok := h.menu(w, r, "ivr.view"); ok {
		kit.OK(w, r, m)
	}
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	m, ok := h.menu(w, r, "ivr.edit")
	if !ok {
		return
	}
	var in fields
	if !kit.Bind(w, r, &in) {
		return
	}
	from, spoke := m.DepartmentID, m.PromptSetID
	if err := in.apply(&m); err != nil {
		fail(w, r, "", err)
		return
	}
	if m.DepartmentID != from && !authn.Grants(r).HasIn("ivr.edit", m.DepartmentID) {
		routeutil.Forbidden(w, r, "ivr.edit")
		return
	}
	if !h.write(w, r, "update", func(tx *store.Tx) error {
		if err := mayNamePromptSet(r, tx, m.PromptSetID, spoke); err != nil {
			return err
		}
		if err := h.s.Update(r.Context(), tx, m); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "ivr_menu.updated", TargetType: "ivr_menu", TargetID: routeutil.IDText(m.ID),
			DepartmentID: m.DepartmentID, Details: map[string]any{"number": m.Number, "name": m.Name}})
	}) {
		return
	}
	h.answer(w, r, m.ID, false)
}

func (h *handlers) delete(w http.ResponseWriter, r *http.Request) {
	m, ok := h.menu(w, r, "ivr.edit")
	if !ok {
		return
	}
	if !h.write(w, r, "delete", func(tx *store.Tx) error {
		if err := h.s.Delete(r.Context(), tx, m.ID); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "ivr_menu.deleted", TargetType: "ivr_menu", TargetID: routeutil.IDText(m.ID),
			DepartmentID: m.DepartmentID, Details: map[string]any{"number": m.Number, "name": m.Name}})
	}) {
		return
	}
	if h.recordings != nil {
		_ = h.recordings.RemoveAll(m.ID)
	}
	kit.OK(w, r, nil)
}

// language reads the path's language: "default" is the greeting of every
// language.
func language(w http.ResponseWriter, r *http.Request) (string, bool) {
	l := r.PathValue("language")
	if l == "default" {
		return "", true
	}
	if !ivr.ValidLanguage(l) {
		fail(w, r, "", ivr.ErrLanguageInvalid)
		return "", false
	}
	return l, true
}

func (h *handlers) listen(w http.ResponseWriter, r *http.Request) {
	m, ok := h.menu(w, r, "ivr.view")
	if !ok {
		return
	}
	lang, ok := language(w, r)
	if !ok || h.recordings == nil {
		if ok {
			fail(w, r, "", ivr.ErrRecordingMissing)
		}
		return
	}
	b, err := h.recordings.Read(m.ID, lang)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.Header().Set("Content-Disposition", `inline; filename="greeting.wav"`)
	http.ServeContent(w, r, "greeting.wav", time.Time{}, bytes.NewReader(b))
}

func (h *handlers) upload(w http.ResponseWriter, r *http.Request) {
	m, ok := h.menu(w, r, "ivr.edit")
	if !ok {
		return
	}
	lang, ok := language(w, r)
	if !ok {
		return
	}
	if h.recordings == nil {
		routeutil.Internal(w, r, "upload", errNoFolder)
		return
	}
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(5 * time.Minute))
	file, _, err := r.FormFile("file")
	if err != nil {
		fail(w, r, "", ivr.ErrAudioInvalid)
		return
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, ivr.MaxUploadBytes+1))
	if err != nil {
		fail(w, r, "", ivr.ErrAudioInvalid)
		return
	}
	if here, err := ivr.GreetingsHere(r.Context(), h.d.Store, h.recordings.Dir, true, time.Now()); err != nil {
		routeutil.Internal(w, r, "upload", err)
		return
	} else if !here {
		fail(w, r, "", ivr.ErrFilesAway)
		return
	}
	// The new file waits under a temporary name until the change is
	// saved: a change that fails keeps the greeting there was (#385)
	staged, err := h.recordings.Stage(r.Context(), m.ID, lang, raw)
	if err != nil {
		fail(w, r, "save", err)
		return
	}
	if !h.write(w, r, "upload", func(tx *store.Tx) error {
		if err := h.s.SetRecording(r.Context(), tx, m.ID, lang, true); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "ivr_menu.greeting_uploaded", TargetType: "ivr_menu",
			TargetID: routeutil.IDText(m.ID), DepartmentID: m.DepartmentID,
			Details: map[string]any{"language": r.PathValue("language"), "bytes": len(raw)}})
	}) {
		staged.Discard()
		return
	}
	if err := staged.Commit(); err != nil {
		staged.Discard()
		routeutil.Internal(w, r, "upload", err)
		return
	}
	h.answer(w, r, m.ID, false)
}

func (h *handlers) removeRecording(w http.ResponseWriter, r *http.Request) {
	m, ok := h.menu(w, r, "ivr.edit")
	if !ok {
		return
	}
	lang, ok := language(w, r)
	if !ok {
		return
	}
	if !h.write(w, r, "remove", func(tx *store.Tx) error {
		if err := h.s.SetRecording(r.Context(), tx, m.ID, lang, false); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "ivr_menu.greeting_removed", TargetType: "ivr_menu",
			TargetID: routeutil.IDText(m.ID), DepartmentID: m.DepartmentID,
			Details: map[string]any{"language": r.PathValue("language")}})
	}) {
		return
	}
	if h.recordings != nil {
		if err := h.recordings.Remove(m.ID, lang); err != nil {
			routeutil.Internal(w, r, "remove", err)
			return
		}
	}
	h.answer(w, r, m.ID, false)
}

type folderError struct{}

func (folderError) Error() string { return "the server has no folder for greetings" }

var errNoFolder = folderError{}
