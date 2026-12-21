package settings

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/branding"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Appearance is Settings › Appearance as the API answers it: the stored
// settings, the uploaded pictures, the admin's themes, the built-in
// palettes a theme starts from, and the palettes in effect.
type Appearance struct {
	AppName        string            `json:"app_name"`
	AppDescription string            `json:"app_description"`
	FooterText     string            `json:"footer_text"`
	ThemeMode      string            `json:"theme_mode"`
	ThemeID        *string           `json:"theme_id"`
	AccentLight    string            `json:"accent_light"`
	AccentDark     string            `json:"accent_dark"`
	Files          []Picture         `json:"files"`
	Themes         []Theme           `json:"themes"`
	BuiltIn        ThemeColors       `json:"builtin"`
	Palettes       branding.Palettes `json:"palettes"`
	Revision       string            `json:"revision"`
}

// Picture is an uploaded picture.
type Picture struct {
	Kind        string     `json:"kind"`
	ContentType string     `json:"content_type"`
	SizeBytes   int        `json:"size_bytes"`
	URL         string     `json:"url"`
	UpdatedAt   httpx.Time `json:"updated_at"`
}

// ThemeColors are the editable colours of a theme's two palettes.
type ThemeColors struct {
	Light branding.Palette `json:"light"`
	Dark  branding.Palette `json:"dark"`
}

// Theme is a theme an admin made.
type Theme struct {
	ID        string           `json:"id"`
	Name      string           `json:"name"`
	Light     branding.Palette `json:"light"`
	Dark      branding.Palette `json:"dark"`
	CreatedAt httpx.Time       `json:"created_at"`
	UpdatedAt httpx.Time       `json:"updated_at"`
}

func themeOf(t branding.Theme) Theme {
	return Theme{ID: routeutil.IDText(t.ID), Name: t.Name, Light: t.Light.Editable(), Dark: t.Dark.Editable(), CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt}
}

func (h *handlers) appearanceOf(r *http.Request) (Appearance, error) {
	ctx := r.Context()
	st := h.brand.State()
	themes, err := branding.ListThemes(ctx, h.d.Store)
	if err != nil {
		return Appearance{}, err
	}
	base := h.brand.Base()
	s := st.Settings
	out := Appearance{
		AppName: s.AppName, AppDescription: s.AppDescription, FooterText: s.FooterText, ThemeMode: s.ShownThemeMode(),
		AccentLight: s.AccentLight, AccentDark: s.AccentDark, Files: []Picture{}, Themes: []Theme{},
		BuiltIn:  ThemeColors{Light: base.Light.Editable(), Dark: base.Dark.Editable()},
		Palettes: st.Palettes, Revision: st.Revision,
	}
	if s.ThemeID != 0 {
		id := routeutil.IDText(s.ThemeID)
		out.ThemeID = &id
	}
	for _, k := range branding.Kinds {
		if f, ok := st.Files[k]; ok {
			out.Files = append(out.Files, Picture{Kind: k, ContentType: f.ContentType, SizeBytes: f.Size, URL: st.FileURL(k), UpdatedAt: f.UpdatedAt})
		}
	}
	for _, t := range themes {
		out.Themes = append(out.Themes, themeOf(t))
	}
	return out, nil
}

func (h *handlers) appearance(w http.ResponseWriter, r *http.Request) {
	a, err := h.appearanceOf(r)
	if err != nil {
		routeutil.Internal(w, r, "appearance", err)
		return
	}
	kit.OK(w, r, a)
}

// reload reads the appearance again after a change, so every page shows
// it at once.
func (h *handlers) reload(r *http.Request) {
	if err := h.brand.Load(r.Context()); err != nil {
		logging.Logf("branding", "ERROR: read the appearance again: %v", err)
	}
}

// textOK reports a text of at most max characters without control
// characters.
func textOK(s string, max int) bool {
	return len([]rune(s)) <= max && !strings.ContainsFunc(s, unicode.IsControl)
}

// contrastFailure answers 422 with the first pair of colours that breaks
// the console's contrast rule, in words.
func contrastFailure(w http.ResponseWriter, r *http.Request, p branding.Problem) {
	vars := kit.Vars{
		"theme": kit.T(r, "theme."+p.Theme, nil),
		"front": kit.T(r, "settings.appearance.token_"+tokenWord(p.Front), nil),
		"back":  kit.T(r, "settings.appearance.token_"+tokenWord(p.Back), nil),
		"ratio": strconv.FormatFloat(p.Ratio, 'f', 1, 64),
		"min":   strconv.FormatFloat(p.Min, 'f', 1, 64),
	}
	fail(w, r, http.StatusUnprocessableEntity, "api_errors.contrast_too_low", "contrast_too_low", vars)
}

// tokenWord is the end of the language key that names a token: --text-muted
// is text_muted.
func tokenWord(token string) string {
	return strings.ReplaceAll(strings.TrimPrefix(token, "--"), "-", "_")
}

func (h *handlers) saveAppearance(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AppName        *string `json:"app_name"`
		AppDescription *string `json:"app_description"`
		FooterText     *string `json:"footer_text"`
		ThemeMode      *string `json:"theme_mode"`
		ThemeID        *string `json:"theme_id"`
		AccentLight    *string `json:"accent_light"`
		AccentDark     *string `json:"accent_dark"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	old, err := branding.ReadSettings(ctx, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "appearance", err)
		return
	}
	next := old
	for _, f := range []struct {
		dst *string
		v   *string
		max int
		key string
	}{
		{&next.AppName, in.AppName, branding.MaxAppName, "api_errors.app_name_invalid"},
		{&next.AppDescription, in.AppDescription, branding.MaxAppDescription, "api_errors.app_description_invalid"},
		{&next.FooterText, in.FooterText, branding.MaxFooterText, "api_errors.footer_text_invalid"},
	} {
		if f.v == nil {
			continue
		}
		v := strings.TrimSpace(*f.v)
		if !textOK(v, f.max) {
			fail(w, r, http.StatusBadRequest, f.key, "text_invalid", kit.Vars{"max": f.max})
			return
		}
		*f.dst = v
	}
	if in.ThemeMode != nil {
		if !branding.ValidThemeMode(*in.ThemeMode) {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.theme_mode_invalid", "theme_mode_invalid")
			return
		}
		next.ThemeMode = *in.ThemeMode
	}
	for _, f := range []struct {
		dst *string
		v   *string
	}{{&next.AccentLight, in.AccentLight}, {&next.AccentDark, in.AccentDark}} {
		if f.v == nil {
			continue
		}
		v := strings.ToLower(strings.TrimSpace(*f.v))
		if v != "" && !branding.IsHexColor(v) {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.color_invalid", "color_invalid")
			return
		}
		*f.dst = v
	}
	if in.ThemeID != nil {
		next.ThemeID = 0
		if *in.ThemeID != "" {
			id, ok := routeutil.ParseID(*in.ThemeID)
			if !ok {
				routeutil.Fail(w, r, http.StatusNotFound, "api_errors.theme_not_found", "theme_not_found")
				return
			}
			// Checked here for the contrast check below, and again in
			// the transaction that saves it.
			if _, found, err := branding.GetTheme(ctx, h.d.Store, id); err != nil {
				routeutil.Internal(w, r, "appearance", err)
				return
			} else if !found {
				routeutil.Fail(w, r, http.StatusNotFound, "api_errors.theme_not_found", "theme_not_found")
				return
			}
			next.ThemeID = id
		}
	}
	pal, err := h.brand.Effective(ctx, h.d.Store, next)
	if err != nil {
		routeutil.Internal(w, r, "appearance", err)
		return
	}
	if problems := branding.CheckBoth(pal); len(problems) > 0 {
		contrastFailure(w, r, problems[0])
		return
	}
	changed := map[string]any{}
	for _, f := range []struct {
		name     string
		was, now any
	}{
		{"app_name", old.AppName, next.AppName}, {"app_description", old.AppDescription, next.AppDescription},
		{"footer_text", old.FooterText, next.FooterText}, {"theme_mode", old.ShownThemeMode(), next.ShownThemeMode()},
		{"theme_id", old.ThemeID, next.ThemeID}, {"accent_light", old.AccentLight, next.AccentLight}, {"accent_dark", old.AccentDark, next.AccentDark},
	} {
		if f.was != f.now {
			changed[f.name] = f.now
		}
	}
	if len(changed) > 0 {
		if id, ok := changed["theme_id"].(int64); ok {
			changed["theme_id"] = routeutil.IDText(id)
		}
		err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
			// The picked theme is still there and stays until the commit.
			if next.ThemeID != 0 {
				if found, err := branding.HoldTheme(ctx, tx, next.ThemeID); err != nil {
					return err
				} else if !found {
					return branding.ErrThemeNotFound
				}
			}
			if err := branding.WriteSettings(ctx, tx, next, h.now()); err != nil {
				return err
			}
			return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "settings.appearance_changed", TargetType: "settings",
				TargetID: "appearance", Details: changed})
		})
		if errors.Is(err, branding.ErrThemeNotFound) {
			routeutil.Fail(w, r, http.StatusNotFound, "api_errors.theme_not_found", "theme_not_found")
			return
		}
		if err != nil {
			routeutil.Internal(w, r, "appearance", err)
			return
		}
		h.reload(r)
	}
	h.appearance(w, r)
}

// kindOf reads the kind of picture from the path; false answered 404.
func kindOf(w http.ResponseWriter, r *http.Request) (string, bool) {
	k := r.PathValue("kind")
	if !branding.ValidKind(k) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.picture_kind_unknown", "picture_kind_unknown")
		return "", false
	}
	return k, true
}

func (h *handlers) putFile(w http.ResponseWriter, r *http.Request) {
	kind, ok := kindOf(w, r)
	if !ok {
		return
	}
	var in struct {
		ContentType string `json:"content_type"`
		DataBase64  string `json:"data_base64"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	raw, err := base64.StdEncoding.DecodeString(in.DataBase64)
	if err != nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.picture_base64", "picture_base64")
		return
	}
	data, err := branding.CheckPicture(kind, strings.ToLower(strings.TrimSpace(in.ContentType)), raw)
	var pe *branding.PictureError
	if errors.As(err, &pe) {
		vars := kit.Vars{"max_kib": branding.MaxBytes(kind) >> 10, "max_px": branding.MaxPictureSide, "parts": strings.Join(pe.Parts, ", "),
			"types": typeNames(kind)}
		status := http.StatusBadRequest
		if pe.Reason == branding.RefusedTooLarge {
			status = http.StatusRequestEntityTooLarge
		}
		fail(w, r, status, "api_errors.picture_"+pe.Reason, "picture_"+pe.Reason, vars)
		return
	}
	ctx := r.Context()
	var f branding.File
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if f, err = branding.PutFile(ctx, tx, kind, strings.ToLower(strings.TrimSpace(in.ContentType)), data, h.now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "settings.picture_uploaded", TargetType: "settings",
			TargetID: "appearance", Details: map[string]any{"kind": kind, "content_type": f.ContentType, "size_bytes": f.Size}})
	})
	if err != nil {
		routeutil.Internal(w, r, "picture", err)
		return
	}
	h.reload(r)
	st := h.brand.State()
	kit.OK(w, r, Picture{Kind: kind, ContentType: f.ContentType, SizeBytes: f.Size, URL: st.FileURL(kind), UpdatedAt: f.UpdatedAt})
}

// typeNames lists the types a kind takes, as people know them.
func typeNames(kind string) string {
	names := []string{}
	for _, t := range branding.Types(kind) {
		names = append(names, map[string]string{branding.TypeSVG: "SVG", branding.TypePNG: "PNG", branding.TypeJPEG: "JPEG", branding.TypeWebP: "WebP"}[t])
	}
	return strings.Join(names, ", ")
}

func (h *handlers) deleteFile(w http.ResponseWriter, r *http.Request) {
	kind, ok := kindOf(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := branding.DeleteFile(ctx, tx, kind); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "settings.picture_removed", TargetType: "settings",
			TargetID: "appearance", Details: map[string]any{"kind": kind}})
	})
	if errors.Is(err, branding.ErrNoFile) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.picture_not_found", "picture_not_found")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "picture", err)
		return
	}
	h.reload(r)
	kit.OK(w, r, nil)
}

// themeInput is the body of a theme's create or change.
type themeInput struct {
	Name  *string           `json:"name"`
	Light *branding.Palette `json:"light"`
	Dark  *branding.Palette `json:"dark"`
}

// readTheme lays the body over a theme and checks it; false has answered.
func (h *handlers) readTheme(w http.ResponseWriter, r *http.Request, t *branding.Theme) bool {
	var in themeInput
	if !kit.Bind(w, r, &in) {
		return false
	}
	if in.Name != nil {
		t.Name = strings.TrimSpace(*in.Name)
	}
	if t.Name == "" || !textOK(t.Name, branding.MaxThemeName) {
		fail(w, r, http.StatusBadRequest, "api_errors.theme_name_invalid", "theme_name_invalid", kit.Vars{"max": branding.MaxThemeName})
		return false
	}
	for _, p := range []struct {
		in  *branding.Palette
		dst *branding.Palette
	}{{in.Light, &t.Light}, {in.Dark, &t.Dark}} {
		if p.in == nil {
			continue
		}
		next := branding.Palette{}
		for k, v := range *p.in {
			v = strings.ToLower(strings.TrimSpace(v))
			if !branding.IsHexColor(v) || !isEditable(k) {
				routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.color_invalid", "color_invalid")
				return false
			}
			next[k] = v
		}
		*p.dst = next
	}
	for _, p := range []branding.Palette{t.Light, t.Dark} {
		for _, k := range branding.EditableKeys {
			if _, ok := p[k]; !ok {
				fail(w, r, http.StatusBadRequest, "api_errors.theme_colors_missing", "theme_colors_missing", nil)
				return false
			}
		}
	}
	if problems := branding.CheckBoth(t.Palettes()); len(problems) > 0 {
		contrastFailure(w, r, problems[0])
		return false
	}
	taken, err := branding.ThemeNameTaken(r.Context(), h.d.Store, t.Name, t.ID)
	if err != nil {
		routeutil.Internal(w, r, "theme", err)
		return false
	}
	if taken {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.theme_name_taken", "theme_name_taken")
		return false
	}
	return true
}

// errThemeInUse is a delete of the theme the appearance shows.
var errThemeInUse = errors.New("theme in use")

// errNameTaken is a theme name another theme has.
var errNameTaken = errors.New("theme name taken")

// nameFree checks in the transaction that no other theme has t's name.
func nameFree(ctx context.Context, tx *store.Tx, t branding.Theme) error {
	taken, err := branding.ThemeNameTaken(ctx, tx, t.Name, t.ID)
	if err == nil && taken {
		err = errNameTaken
	}
	return err
}

// themeSaveFailed answers a failed save of a theme and tells whether it
// failed. Two saves with one name at the same time on PostgreSQL both
// pass the check, and the unique index refuses the second: when the name
// is taken after the failure, that is the answer.
func (h *handlers) themeSaveFailed(w http.ResponseWriter, r *http.Request, t branding.Theme, err error) bool {
	if err == nil {
		return false
	}
	taken := errors.Is(err, errNameTaken)
	if !taken {
		taken, _ = branding.ThemeNameTaken(r.Context(), h.d.Store, t.Name, t.ID)
	}
	if taken {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.theme_name_taken", "theme_name_taken")
	} else {
		routeutil.Internal(w, r, "theme", err)
	}
	return true
}

func isEditable(k string) bool {
	for _, e := range branding.EditableKeys {
		if e == k {
			return true
		}
	}
	return false
}

func (h *handlers) createTheme(w http.ResponseWriter, r *http.Request) {
	var t branding.Theme
	if !h.readTheme(w, r, &t) {
		return
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := nameFree(ctx, tx, t); err != nil {
			return err
		}
		id, err := branding.SaveTheme(ctx, tx, t, h.now())
		if err != nil {
			return err
		}
		t.ID = id
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "settings.theme_created", TargetType: "theme",
			TargetID: routeutil.IDText(id), Details: map[string]any{"name": t.Name}})
	})
	if h.themeSaveFailed(w, r, t, err) {
		return
	}
	saved, _, err := branding.GetTheme(ctx, h.d.Store, t.ID)
	if err != nil {
		routeutil.Internal(w, r, "theme", err)
		return
	}
	kit.Created(w, r, themeOf(saved))
}

// themeID reads the theme of the path; false has answered 404.
func (h *handlers) themeID(w http.ResponseWriter, r *http.Request) (branding.Theme, bool) {
	id, ok := routeutil.ParseID(r.PathValue("id"))
	if ok {
		t, found, err := branding.GetTheme(r.Context(), h.d.Store, id)
		if err != nil {
			routeutil.Internal(w, r, "theme", err)
			return branding.Theme{}, false
		}
		if found {
			return t, true
		}
	}
	routeutil.Fail(w, r, http.StatusNotFound, "api_errors.theme_not_found", "theme_not_found")
	return branding.Theme{}, false
}

func (h *handlers) updateTheme(w http.ResponseWriter, r *http.Request) {
	t, ok := h.themeID(w, r)
	if !ok || !h.readTheme(w, r, &t) {
		return
	}
	ctx := r.Context()
	set := h.brand.State().Settings
	inUse := set.ThemeID == t.ID
	// The theme in use is shown with the accents laid over: check that too.
	if inUse {
		p := t.Palettes()
		eff := branding.Palettes{Light: p.Light.WithAccent(set.AccentLight, false), Dark: p.Dark.WithAccent(set.AccentDark, true)}
		if problems := branding.CheckBoth(eff); len(problems) > 0 {
			contrastFailure(w, r, problems[0])
			return
		}
	}
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := nameFree(ctx, tx, t); err != nil {
			return err
		}
		if _, err := branding.SaveTheme(ctx, tx, t, h.now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "settings.theme_changed", TargetType: "theme",
			TargetID: routeutil.IDText(t.ID), Details: map[string]any{"name": t.Name, "in_use": inUse}})
	})
	if errors.Is(err, branding.ErrThemeNotFound) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.theme_not_found", "theme_not_found")
		return
	}
	if h.themeSaveFailed(w, r, t, err) {
		return
	}
	if inUse {
		h.reload(r)
	}
	saved, _, err := branding.GetTheme(ctx, h.d.Store, t.ID)
	if err != nil {
		routeutil.Internal(w, r, "theme", err)
		return
	}
	kit.OK(w, r, themeOf(saved))
}

func (h *handlers) deleteTheme(w http.ResponseWriter, r *http.Request) {
	t, ok := h.themeID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	// The delete comes first and holds the row: a save that picks the
	// theme at the same time waits for it and then finds no theme, or
	// it came first and the settings read after the delete show it.
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := branding.DeleteTheme(ctx, tx, t.ID); err != nil {
			return err
		}
		set, err := branding.ReadSettings(ctx, tx)
		if err != nil {
			return err
		}
		if set.ThemeID == t.ID {
			return errThemeInUse
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "settings.theme_deleted", TargetType: "theme",
			TargetID: routeutil.IDText(t.ID), Details: map[string]any{"name": t.Name}})
	})
	if errors.Is(err, errThemeInUse) {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.theme_in_use", "theme_in_use")
		return
	}
	if errors.Is(err, branding.ErrThemeNotFound) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.theme_not_found", "theme_not_found")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "theme", fmt.Errorf("delete theme %d: %w", t.ID, err))
		return
	}
	kit.OK(w, r, nil)
}
