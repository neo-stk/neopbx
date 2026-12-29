// Package prompts holds the routes of the prompts: the languages and
// sound packs installed, the prompt sets, the catalogue with each sound's
// source, listening, uploading a recording and going back to the pack's,
// and the admins' own announcements (announcements.go).
//
// Reading needs prompt.view, changing prompt.edit, both per department: a
// prompt set belongs to a department, and a set the permission does not
// reach answers 404. The languages, the packs and the catalogue are the
// same for everyone with prompt.view. Every change writes an audit entry.
package prompts

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	catalogue "github.com/neodeskapp/neopbx/neopbx-server/prompts"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts/pack"
)

// The permissions of the group.
const (
	PermView = "prompt.view"
	PermEdit = "prompt.edit"
)

type handlers struct {
	d   *kit.Deps
	m   *media.Service
	cat *catalogue.Catalogue
	now func() time.Time
}

// Register adds the group's routes. m is the media folder; without it
// (a server without a store) the group is not registered.
func Register(d *kit.Deps, m *media.Service) {
	if m == nil {
		return
	}
	h := &handlers{d: d, m: m, cat: m.Library().Catalogue, now: time.Now}
	view, edit := d.RequirePermission(PermView), d.RequirePermission(PermEdit)
	d.Router.Get("/api/prompts/languages", h.languages, view)
	d.Router.Get("/api/prompts/packs", h.packs, view)
	d.Router.Get("/api/prompts/groups", h.groups, view)
	d.Router.Get("/api/prompts/sets", h.listSets, view)
	d.Router.Post("/api/prompts/sets", h.createSet, edit)
	d.Router.Get("/api/prompts/sets/{id}", h.getSet, view)
	d.Router.Patch("/api/prompts/sets/{id}", h.updateSet, edit)
	d.Router.Delete("/api/prompts/sets/{id}", h.deleteSet, edit)
	d.Router.Get("/api/prompts", h.list, view)
	d.Router.Get("/api/prompts/sounds/{sound}/audio", h.listen, view)
	d.Router.Put("/api/prompts/sets/{id}/sounds/{sound}", h.upload, edit, kit.Upload(media.MaxUploadBytes+1<<20))
	d.Router.Delete("/api/prompts/sets/{id}/sounds/{sound}", h.revert, edit)
	d.Router.Get("/api/prompts/sets/{id}/sounds/{sound}/original", h.original, view)
	h.registerAnnouncements()
	d.Router.Post("/api/prompts/phone-recording", h.recordByPhone, edit, routeutil.NoCallsAs)
	d.Router.Get("/api/prompts/phone-recording", h.phoneRecording, edit)
	d.Router.Delete("/api/prompts/phone-recording", h.cancelPhoneRecording, edit)
	d.Router.Get("/api/prompts/phone-recording/audio", h.phoneRecordingAudio, edit)
}

// ---- Languages, packs, groups ----

// PackView is an installed sound pack.
type PackView struct {
	Name       string      `json:"name"`
	Version    string      `json:"version"`
	Kind       string      `json:"kind"`
	Language   *string     `json:"language"`
	Voice      *VoiceView  `json:"voice"`
	Engine     *EngineView `json:"engine"`
	Sounds     int         `json:"sounds"`
	DurationMS int64       `json:"duration_ms"`
	Formats    []string    `json:"formats"`
	Tracks     []TrackView `json:"tracks"`
}

// VoiceView is the voice of a prompt pack, with where it comes from.
type VoiceView struct {
	Name           string `json:"name"`
	Licence        string `json:"licence"`
	Dataset        string `json:"dataset"`
	DatasetLicence string `json:"dataset_licence"`
	ModelURL       string `json:"model_url"`
}

// EngineView is the engine that spoke a prompt pack.
type EngineView struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// TrackView is a piece of a music pack.
type TrackView struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Artist     string `json:"artist"`
	Source     string `json:"source"`
	Licence    string `json:"licence"`
	DurationMS int64  `json:"duration_ms"`
}

func packView(p *pack.Installed) PackView {
	m := p.Manifest
	v := PackView{Name: m.Name, Version: m.Version, Kind: m.Kind, Sounds: len(m.Sounds), Formats: append([]string{}, m.Formats...), Tracks: []TrackView{}}
	if m.Language != "" {
		lang := m.Language
		v.Language = &lang
	}
	if m.Voice != nil {
		v.Voice = &VoiceView{Name: m.Voice.Name, Licence: m.Voice.Licence, Dataset: m.Voice.Dataset, DatasetLicence: m.Voice.DatasetLicence, ModelURL: m.Voice.ModelURL}
	}
	if m.Engine != nil {
		v.Engine = &EngineView{Name: m.Engine.Name, Version: m.Engine.Version}
	}
	for _, s := range m.Sounds {
		v.DurationMS += s.DurationMS
		if m.Kind == pack.KindMusic {
			v.Tracks = append(v.Tracks, TrackView{ID: s.ID, Title: s.Title, Artist: s.Artist, Source: s.Source, Licence: s.Licence, DurationMS: s.DurationMS})
		}
	}
	return v
}

// LanguageView is a language of the catalogue with its pack.
type LanguageView struct {
	Code          string    `json:"code"`
	Pack          *PackView `json:"pack"`
	Sounds        int       `json:"sounds"`
	MissingSounds int       `json:"missing_sounds"`
}

func page[T any](w http.ResponseWriter, r *http.Request, all []T) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	total := len(all)
	items := all[min(offset, total):min(offset+limit, total)]
	kit.OK(w, r, kit.Page[T]{Items: append([]T{}, items...), Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) languages(w http.ResponseWriter, r *http.Request) {
	lib := h.m.Library()
	var out []LanguageView
	for _, lang := range h.cat.Languages {
		v := LanguageView{Code: lang}
		sounds := h.cat.Sounds(lang)
		v.Sounds = len(sounds)
		p := lib.Pack(lang)
		if p != nil {
			pv := packView(p)
			v.Pack = &pv
		}
		for _, s := range sounds {
			if p == nil || p.Manifest.Sound(s.ID) == nil {
				v.MissingSounds++
			}
		}
		out = append(out, v)
	}
	page(w, r, out)
}

func (h *handlers) packs(w http.ResponseWriter, r *http.Request) {
	out := []PackView{}
	for _, p := range h.m.Library().Packs() {
		out = append(out, packView(p))
	}
	page(w, r, out)
}

// GroupView is a group of the catalogue.
type GroupView struct {
	Name    string `json:"name"`
	Prompts int    `json:"prompts"`
}

func (h *handlers) groups(w http.ResponseWriter, r *http.Request) {
	counts := map[string]int{}
	for _, p := range h.cat.Prompts {
		counts[p.Group]++
	}
	out := []GroupView{}
	for _, g := range h.cat.Groups {
		out = append(out, GroupView{Name: g.Name, Prompts: counts[g.Name]})
	}
	page(w, r, out)
}

// ---- Sets ----

func setNotFound(w http.ResponseWriter, r *http.Request) {
	routeutil.Fail(w, r, http.StatusNotFound, "api_errors.prompt_set_not_found", "prompt_set_not_found")
}

// set reads the set of the path when permission reaches its department;
// one it does not reach answers 404 like one that does not exist, and one
// it sees but may not change 403.
func (h *handlers) set(w http.ResponseWriter, r *http.Request, permission string) (media.Set, bool) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.prompt_set_not_found", "prompt_set_not_found")
	if !ok {
		return media.Set{}, false
	}
	s, err := media.GetSet(r.Context(), h.d.Store, id)
	if errors.Is(err, media.ErrSetNotFound) {
		setNotFound(w, r)
		return s, false
	}
	if err != nil {
		routeutil.Internal(w, r, "read the prompt set", err)
		return s, false
	}
	g := authn.Grants(r)
	if !g.HasIn(PermView, s.DepartmentID) && !g.HasIn(permission, s.DepartmentID) {
		setNotFound(w, r)
		return s, false
	}
	if !g.HasIn(permission, s.DepartmentID) {
		routeutil.Forbidden(w, r, permission)
		return s, false
	}
	return s, true
}

func setError(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case errors.Is(err, media.ErrSetName):
		kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.prompt_set_name_invalid", kit.Vars{"max": media.MaxSetName}), "prompt_set_name_invalid")
	case errors.Is(err, media.ErrSetNameTaken):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.prompt_set_name_taken", "prompt_set_name_taken")
	case errors.Is(err, media.ErrSetDefault):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.prompt_set_default", "prompt_set_default")
	case errors.Is(err, media.ErrSetNotFound):
		setNotFound(w, r)
	default:
		return false
	}
	return true
}

// SetView is a prompt set with what names it. A record of a department the
// account does not see is named by its kind alone.
type SetView struct {
	media.Set
	Uses []media.Use `json:"uses"`
}

func setViews(r *http.Request, q store.Querier, list ...media.Set) ([]SetView, error) {
	uses, err := media.SetUses(r.Context(), q)
	if err != nil {
		return nil, err
	}
	g := authn.Grants(r)
	out := make([]SetView, 0, len(list))
	for _, s := range list {
		v := SetView{Set: s, Uses: []media.Use{}}
		for _, u := range uses[s.ID] {
			if !g.HasIn(PermView, u.DepartmentID) {
				u.ID, u.Name, u.DepartmentID = "", "", 0
			}
			v.Uses = append(v.Uses, u)
		}
		out = append(out, v)
	}
	return out, nil
}

// answerSet answers the set as it is now.
func (h *handlers) answerSet(w http.ResponseWriter, r *http.Request, id int64, created bool) {
	s, err := media.GetSet(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read the prompt set", err)
		return
	}
	v, err := setViews(r, h.d.Store, s)
	if err != nil {
		routeutil.Internal(w, r, "read what names the prompt set", err)
		return
	}
	if created {
		kit.Created(w, r, v[0])
		return
	}
	kit.OK(w, r, v[0])
}

func (h *handlers) listSets(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	cond, args := authn.Grants(r).Scope(PermView).SQL("s.department_id")
	items, total, err := media.ListSets(r.Context(), h.d.Store, cond, args, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list the prompt sets", err)
		return
	}
	views, err := setViews(r, h.d.Store, items...)
	if err != nil {
		routeutil.Internal(w, r, "read what names the prompt sets", err)
		return
	}
	kit.OK(w, r, kit.Page[SetView]{Items: views, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) getSet(w http.ResponseWriter, r *http.Request) {
	if s, ok := h.set(w, r, PermView); ok {
		h.answerSet(w, r, s.ID, false)
	}
}

func (h *handlers) createSet(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name         *string `json:"name"`
		DepartmentID *string `json:"department_id"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	g := authn.Grants(r)
	var department int64
	if in.DepartmentID == nil {
		var err error
		if department, err = access.DefaultDepartment(ctx, h.d.Store); err != nil {
			routeutil.Internal(w, r, "the default department", err)
			return
		}
	} else {
		id, ok := routeutil.ParseID(*in.DepartmentID)
		if !ok || !g.HasIn(PermEdit, id) {
			routeutil.Fail(w, r, http.StatusNotFound, "api_errors.department_not_found", "department_not_found")
			return
		}
		if _, found, err := access.GetDepartment(ctx, h.d.Store, id); err != nil {
			routeutil.Internal(w, r, "read the department", err)
			return
		} else if !found {
			routeutil.Fail(w, r, http.StatusNotFound, "api_errors.department_not_found", "department_not_found")
			return
		}
		department = id
	}
	if !g.HasIn(PermEdit, department) {
		routeutil.Forbidden(w, r, PermEdit)
		return
	}
	name := ""
	if in.Name != nil {
		name = *in.Name
	}
	var id int64
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if id, err = media.CreateSet(ctx, tx, department, name, h.now()); err != nil {
			return err
		}
		clean, _ := media.CleanSetName(name)
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "prompt_set.created", TargetType: "prompt_set",
			TargetID: routeutil.IDText(id), DepartmentID: department, Details: map[string]any{"name": clean}})
	})
	if err != nil {
		if !setError(w, r, err) {
			routeutil.Internal(w, r, "create the prompt set", err)
		}
		return
	}
	h.answerSet(w, r, id, true)
}

func (h *handlers) updateSet(w http.ResponseWriter, r *http.Request) {
	s, ok := h.set(w, r, PermEdit)
	if !ok {
		return
	}
	var in struct {
		Name *string `json:"name"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	if in.Name != nil {
		err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
			if err := media.RenameSet(ctx, tx, s, *in.Name, h.now()); err != nil {
				return err
			}
			clean, _ := media.CleanSetName(*in.Name)
			return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "prompt_set.updated", TargetType: "prompt_set",
				TargetID: routeutil.IDText(s.ID), DepartmentID: s.DepartmentID, Details: map[string]any{"name": clean}})
		})
		if err != nil {
			if !setError(w, r, err) {
				routeutil.Internal(w, r, "rename the prompt set", err)
			}
			return
		}
	}
	h.answerSet(w, r, s.ID, false)
}

func (h *handlers) deleteSet(w http.ResponseWriter, r *http.Request) {
	s, ok := h.set(w, r, PermEdit)
	if !ok {
		return
	}
	ctx := r.Context()
	var folders []string
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if folders, err = media.DeleteSet(ctx, tx, s); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "prompt_set.deleted", TargetType: "prompt_set",
			TargetID: routeutil.IDText(s.ID), DepartmentID: s.DepartmentID, Details: map[string]any{"name": s.Name, "recordings": len(folders)}})
	})
	if err != nil {
		if !setError(w, r, err) {
			routeutil.Internal(w, r, "delete the prompt set", err)
		}
		return
	}
	h.m.Changed(ctx)
	for _, f := range folders {
		if err := h.m.RemoveFolder(f); err != nil {
			logging.Logf("prompts", "WARN: remove %s: %v", f, err)
		}
	}
	kit.OK(w, r, nil)
}

// ---- The catalogue ----

// PromptView is a prompt of the catalogue in one language.
type PromptView struct {
	Key   string      `json:"key"`
	Group string      `json:"group"`
	Tone  bool        `json:"tone"`
	Vars  []VarView   `json:"vars"`
	Texts []TextView  `json:"texts"`
	Sound []SoundView `json:"sounds"`
}

// VarView is a placeholder of a prompt.
type VarView struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// TextView is a prompt's text in one plural form ("" for none).
type TextView struct {
	Form string `json:"form"`
	Text string `json:"text"`
}

// SoundView is one sound of a prompt with where it plays from.
type SoundView struct {
	ID         string           `json:"id"`
	Form       string           `json:"form"`
	Piece      int              `json:"piece"`
	Text       string           `json:"text"`
	Source     string           `json:"source"`
	DurationMS *int64           `json:"duration_ms"`
	Recording  *media.Recording `json:"recording"`
}

// language reads ?language=; empty is the server's default language when
// the catalogue has it, else English.
func (h *handlers) language(w http.ResponseWriter, r *http.Request) (string, bool) {
	lang := strings.TrimSpace(r.URL.Query().Get("language"))
	if lang == "" {
		for _, l := range catalogue.Languages("", "", "", h.d.DefaultLanguage()) {
			if slices.Contains(h.cat.Languages, l) {
				return l, true
			}
		}
	}
	if !slices.Contains(h.cat.Languages, lang) {
		kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.prompt_language_unknown",
			kit.Vars{"languages": strings.Join(h.cat.Languages, ", ")}), "prompt_language_unknown")
		return "", false
	}
	return lang, true
}

// querySet reads ?set_id=: 0 when it is missing; a set the permission
// does not reach answers 404.
func (h *handlers) querySet(w http.ResponseWriter, r *http.Request) (media.Set, bool) {
	raw := strings.TrimSpace(r.URL.Query().Get("set_id"))
	if raw == "" {
		return media.Set{}, true
	}
	id, ok := routeutil.ParseID(raw)
	if !ok {
		setNotFound(w, r)
		return media.Set{}, false
	}
	s, err := media.GetSet(r.Context(), h.d.Store, id)
	if errors.Is(err, media.ErrSetNotFound) || (err == nil && !authn.Grants(r).HasIn(PermView, s.DepartmentID)) {
		setNotFound(w, r)
		return s, false
	}
	if err != nil {
		routeutil.Internal(w, r, "read the prompt set", err)
		return s, false
	}
	return s, true
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	lang, ok := h.language(w, r)
	if !ok {
		return
	}
	set, ok := h.querySet(w, r)
	if !ok {
		return
	}
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	q := r.URL.Query()
	group := strings.TrimSpace(q.Get("group"))
	search := strings.ToLower(strings.TrimSpace(q.Get("search")))
	source := strings.TrimSpace(q.Get("source"))
	recs := map[string]media.Recording{}
	if set.ID != 0 {
		var err error
		if recs, err = media.Recordings(r.Context(), h.d.Store, set.ID, lang); err != nil {
			routeutil.Internal(w, r, "read the recordings", err)
			return
		}
	}
	lib := h.m.Library()
	var out []PromptView
	for _, p := range h.cat.PromptsIn(lang) {
		if group != "" && p.Group != group {
			continue
		}
		v := PromptView{Key: p.Key, Group: p.Group, Tone: p.Tone != nil, Vars: []VarView{}, Texts: []TextView{}, Sound: []SoundView{}}
		names := make([]string, 0, len(p.Vars))
		for n := range p.Vars {
			names = append(names, n)
		}
		slices.Sort(names)
		for _, n := range names {
			v.Vars = append(v.Vars, VarView{Name: n, Type: p.Vars[n]})
		}
		hay := p.Key
		if t, ok := h.cat.Text(p.Key, lang); ok {
			for _, f := range t.FormNames() {
				v.Texts = append(v.Texts, TextView{Form: f, Text: t.Forms[f]})
				hay += " " + t.Forms[f]
			}
		}
		if search != "" && !strings.Contains(strings.ToLower(hay), search) {
			continue
		}
		match := source == ""
		for _, s := range h.cat.PromptSounds(p.Key, lang) {
			sv := SoundView{ID: s.ID, Form: s.Form, Piece: s.Piece, Text: s.Text}
			_, src := lib.File(set.ID, lang, s.ID)
			sv.Source = string(src)
			if rec, ok := recs[s.ID]; ok {
				rec := rec
				sv.Recording = &rec
				sv.DurationMS = &rec.DurationMS
			} else if pk := lib.Pack(lang); pk != nil && src == catalogue.SourcePack {
				if ps := pk.Manifest.Sound(s.ID); ps != nil {
					d := ps.DurationMS
					sv.DurationMS = &d
				}
			}
			if sv.Source == source {
				match = true
			}
			v.Sound = append(v.Sound, sv)
		}
		if match {
			out = append(out, v)
		}
	}
	total := len(out)
	items := out[min(offset, total):min(offset+limit, total)]
	kit.OK(w, r, kit.Page[PromptView]{Items: append([]PromptView{}, items...), Total: total, Limit: limit, Offset: offset})
}

// sound reads the sound of the path in lang; false answered 404.
func (h *handlers) sound(w http.ResponseWriter, r *http.Request, lang string) (catalogue.Sound, bool) {
	id := r.PathValue("sound")
	for _, s := range h.cat.Sounds(lang) {
		if s.ID == id {
			return s, true
		}
	}
	routeutil.Fail(w, r, http.StatusNotFound, "api_errors.prompt_sound_not_found", "prompt_sound_not_found")
	return catalogue.Sound{}, false
}

// listen answers GET /api/prompts/sounds/{sound}/audio: the sound as a
// 16 kHz WAV file, from the set's recording when the set has one, else
// from the pack.
func (h *handlers) listen(w http.ResponseWriter, r *http.Request) {
	lang, ok := h.language(w, r)
	if !ok {
		return
	}
	set, ok := h.querySet(w, r)
	if !ok {
		return
	}
	s, ok := h.sound(w, r, lang)
	if !ok {
		return
	}
	path, src := h.m.Library().File(set.ID, lang, s.ID)
	if src == catalogue.SourceMissing {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.prompt_audio_missing", "prompt_audio_missing")
		return
	}
	raw, err := h.m.ReadFile(path, audio.FormatSLN16)
	if err != nil {
		routeutil.Internal(w, r, "read the sound", err)
		return
	}
	h.answerWAV(w, r, s.ID, audio.WAVFromPCM(16000, audio.ReadSLN(raw)))
}

// upload answers PUT /api/prompts/sets/{id}/sounds/{sound}: a WAV or MP3
// file in the form field file becomes the set's recording of the sound.
func (h *handlers) upload(w http.ResponseWriter, r *http.Request) {
	// A large file over a slow line needs longer than the pipeline's 30
	// seconds for a body
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(5 * time.Minute))
	set, ok := h.set(w, r, PermEdit)
	if !ok {
		return
	}
	lang, ok := h.language(w, r)
	if !ok {
		return
	}
	s, ok := h.sound(w, r, lang)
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
	rec := media.Recording{Language: lang, SoundID: s.ID, Folder: folder, OriginalName: name, OriginalType: conv.Type,
		OriginalBytes: int64(len(data)), DurationMS: conv.Encoded.DurationMS}
	var by int64
	if who := kit.Who(r); who != nil {
		by = who.UserID
	}
	var old string
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if _, old, err = media.PutRecording(ctx, tx, set.ID, rec, by, h.now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "prompt.recording_uploaded", TargetType: "prompt_set",
			TargetID: routeutil.IDText(set.ID), DepartmentID: set.DepartmentID,
			Details: map[string]any{"sound": s.ID, "language": lang, "file_name": name, "duration_ms": rec.DurationMS, "replaced": old != ""}})
	})
	if err != nil {
		_ = h.m.RemoveFolder(folder)
		routeutil.Internal(w, r, "store the recording", err)
		return
	}
	h.m.Changed(ctx)
	if old != "" {
		if err := h.m.RemoveFolder(old); err != nil {
			logging.Logf("prompts", "WARN: remove %s: %v", old, err)
		}
	}
	h.answerSound(w, r, set, lang, s)
}

// readUpload reads the form field file of a multipart body.
func readUpload(w http.ResponseWriter, r *http.Request) ([]byte, string, bool) {
	missing := func() {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.prompt_upload_missing", "prompt_upload_missing")
	}
	mr, err := r.MultipartReader()
	if err != nil {
		missing()
		return nil, "", false
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			missing()
			return nil, "", false
		}
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				tooLargeUpload(w, r)
			} else {
				missing()
			}
			return nil, "", false
		}
		if part.FormName() != "file" {
			continue
		}
		var buf bytes.Buffer
		if _, err := io.Copy(&buf, io.LimitReader(part, media.MaxUploadBytes+1)); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				tooLargeUpload(w, r)
			} else {
				missing()
			}
			return nil, "", false
		}
		if buf.Len() > media.MaxUploadBytes {
			tooLargeUpload(w, r)
			return nil, "", false
		}
		if buf.Len() == 0 {
			missing()
			return nil, "", false
		}
		name := part.FileName()
		if len(name) > 200 {
			name = name[:200]
		}
		return buf.Bytes(), strings.ToValidUTF8(name, ""), true
	}
}

func tooLargeUpload(w http.ResponseWriter, r *http.Request) {
	kit.FailCode(w, r, http.StatusRequestEntityTooLarge, kit.T(r, "api_errors.prompt_upload_too_large",
		kit.Vars{"max_mib": media.MaxUploadBytes >> 20}), "prompt_upload_too_large")
}

// answerSound answers the sound as the list shows it.
func (h *handlers) answerSound(w http.ResponseWriter, r *http.Request, set media.Set, lang string, s catalogue.Sound) {
	_, src := h.m.Library().File(set.ID, lang, s.ID)
	v := SoundView{ID: s.ID, Form: s.Form, Piece: s.Piece, Text: s.Text, Source: string(src)}
	rec, err := media.GetRecording(r.Context(), h.d.Store, set.ID, lang, s.ID)
	switch {
	case err == nil:
		v.Recording = &rec
		v.DurationMS = &rec.DurationMS
	case errors.Is(err, media.ErrRecordingNotFound):
		if pk := h.m.Library().Pack(lang); pk != nil {
			if ps := pk.Manifest.Sound(s.ID); ps != nil {
				d := ps.DurationMS
				v.DurationMS = &d
			}
		}
	default:
		routeutil.Internal(w, r, "read the recording", err)
		return
	}
	kit.OK(w, r, v)
}

// revert answers DELETE /api/prompts/sets/{id}/sounds/{sound}: the set's
// recording goes, and the sound plays from the pack again.
func (h *handlers) revert(w http.ResponseWriter, r *http.Request) {
	set, ok := h.set(w, r, PermEdit)
	if !ok {
		return
	}
	lang, ok := h.language(w, r)
	if !ok {
		return
	}
	s, ok := h.sound(w, r, lang)
	if !ok {
		return
	}
	ctx := r.Context()
	var rec media.Recording
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if rec, err = media.DeleteRecording(ctx, tx, set.ID, lang, s.ID, h.now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "prompt.recording_reverted", TargetType: "prompt_set",
			TargetID: routeutil.IDText(set.ID), DepartmentID: set.DepartmentID,
			Details: map[string]any{"sound": s.ID, "language": lang}})
	})
	if errors.Is(err, media.ErrRecordingNotFound) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.prompt_recording_not_found", "prompt_recording_not_found")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "revert the recording", err)
		return
	}
	h.m.Changed(ctx)
	if err := h.m.RemoveFolder(rec.Folder); err != nil {
		logging.Logf("prompts", "WARN: remove %s: %v", rec.Folder, err)
	}
	h.answerSound(w, r, set, lang, s)
}

// original answers the file an admin uploaded, as it came.
func (h *handlers) original(w http.ResponseWriter, r *http.Request) {
	set, ok := h.set(w, r, PermView)
	if !ok {
		return
	}
	lang, ok := h.language(w, r)
	if !ok {
		return
	}
	s, ok := h.sound(w, r, lang)
	if !ok {
		return
	}
	rec, err := media.GetRecording(r.Context(), h.d.Store, set.ID, lang, s.ID)
	if errors.Is(err, media.ErrRecordingNotFound) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.prompt_recording_not_found", "prompt_recording_not_found")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "read the recording", err)
		return
	}
	ext := "wav"
	if rec.OriginalType == "audio/mpeg" {
		ext = "mp3"
	}
	data, err := h.m.Original(rec.Folder, ext)
	if err != nil {
		routeutil.Internal(w, r, "read the original", err)
		return
	}
	w.Header().Set("Content-Type", rec.OriginalType)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("Content-Disposition", `attachment; filename="`+s.ID+"."+ext+`"`)
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}
