// Package shell holds what the console's shell asks before and around
// every page (web-ui/API-NEEDS.md): the boot script, the bootstrap with
// the server-built navigation, the strings, the language and
// accessibility settings, notifications, search and avatars. The live
// events socket is console/livepush's.
package shell

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/branding"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/pictures"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/signin"
	"github.com/neodeskapp/neopbx/neopbx-server/console/serversettings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
	"github.com/neodeskapp/neopbx/neopbx-server/themes"
)

// bootHead is web-ui/boot/console-boot.js; a test keeps the two the same.
//
//go:embed console-boot.js
var bootHead string

// PublicPaths are the console pages that work without a session.
var PublicPaths = []string{"/login", "/setup", "/error", "/set-password", "/confirm-email", "/invite", "/kiosk", "/meet", "/step-up"}

// uiBase is the base path the web app is served under, "" at the root.
func (h *handlers) uiBase() string {
	if h.d.UIBase == nil {
		return ""
	}
	return h.d.UIBase()
}

// publicPaths are PublicPaths as the browser reaches them, under the base
// path the web app was built for: the boot script compares them with the
// page's own path (#2563).
func publicPaths(base string) []string {
	if base == "" {
		return PublicPaths
	}
	out := make([]string, len(PublicPaths))
	for i, p := range PublicPaths {
		out[i] = base + p
	}
	return out
}

type handlers struct {
	d      *kit.Deps
	a      *authn.Service
	brand  *branding.Service
	themes *themes.Service
}

// Register adds the group's routes and the console's events socket. brand
// is the console's appearance.
func Register(d *kit.Deps, a *authn.Service, brand *branding.Service) {
	RegisterWithThemes(d, a, brand, nil)
}

// RegisterWithThemes adds the group's routes with theme package resolution.
func RegisterWithThemes(d *kit.Deps, a *authn.Service, brand *branding.Service, themeSvc *themes.Service) {
	h := &handlers{d: d, a: a, brand: brand, themes: themeSvc}
	d.Router.Get("/console-boot.js", h.boot)
	d.Router.Get("/css/branding.css", h.brandingCSS)
	d.Router.Get("/css/theme-guard.css", h.themeGuardCSS)
	d.Router.Get("/branding/favicon.svg", h.favicon)
	d.Router.Get("/branding/logo", h.logo(branding.KindLogo))
	d.Router.Get("/branding/logo-dark", h.logo(branding.KindLogoDark))
	d.Router.Get("/api/console/bootstrap", h.bootstrap, d.RequireAuth)
	d.Router.Get("/api/console/strings/{lang}", h.strings)
	d.Router.Put("/api/console/language", h.language)
	d.Router.Put("/api/accessibility", h.accessibility, d.RequireAuth, a.SessionOnly)
	d.Router.Get("/api/notifications", h.notifications, d.RequireAuth)
	d.Router.Post("/api/notifications/read-all", h.readAll, d.RequireAuth)
	d.Router.Post("/api/notifications/{id}/read", h.read, d.RequireAuth)
	d.Router.Get("/api/search", h.search, d.RequireAuth)
	d.Router.Get("/api/users/avatars", h.avatars, d.RequireAuth)
	d.Router.Get("/api/users/{id}/avatar", h.avatar, d.RequireAuth)
}

// themeMode is the theme a request shows: the signed-in account's own,
// else the console's default.
func (h *handlers) themeMode(r *http.Request, set branding.Settings) string {
	if p := authn.From(r); p != nil && branding.ValidThemeMode(p.Account.Theme) {
		return p.Account.Theme
	}
	return set.ShownThemeMode()
}

// rtl reports a language written right to left.
func rtl(code string) bool {
	for _, l := range i18n.Languages {
		if l.Code == code {
			return l.RTL
		}
	}
	return false
}

func dir(code string) string {
	if rtl(code) {
		return "rtl"
	}
	return "ltr"
}

// stringsURL is the address of a language's strings with its revision.
func (h *handlers) stringsURL(code string) string {
	if _, rev, ok := h.d.I18n.Strings(code); ok {
		return "/api/console/strings/" + code + "?v=" + rev
	}
	return "/api/console/strings/" + code
}

type bootObject struct {
	Lang               string            `json:"lang"`
	Dir                string            `json:"dir"`
	ThemeMode          string            `json:"theme_mode"`
	Palettes           branding.Palettes `json:"palettes"`
	BrandingRevision   string            `json:"branding_revision"`
	AppName            string            `json:"app_name"`
	ServerName         string            `json:"server_name"`
	LogoURL            string            `json:"logo_url"`
	LogoDarkURL        string            `json:"logo_dark_url"`
	ThemePackageActive bool              `json:"theme_package_active,omitempty"`
	CallerLayout       string            `json:"caller_layout,omitempty"`
	SignedIn           bool              `json:"signed_in"`
	StringsURL         string            `json:"strings_url"`
	PublicPaths        []string          `json:"public_paths"`
}

// boot answers the boot script: the head, the boot object, ");". Every
// "<" of the JSON is written <, as encoding/json does.
func (h *handlers) boot(w http.ResponseWriter, r *http.Request) {
	lang := kit.Lang(r)
	st := h.brand.State()
	pal := st.Palettes
	rev := st.Revision
	appName := st.Settings.ShownAppName()
	logoURL := st.FileURL(branding.KindLogo)
	logoDarkURL := st.FileURL(branding.KindLogoDark)
	themePackageActive := false
	callerLayout := ""
	themeMode := h.themeMode(r, st.Settings)
	if h.themes != nil {
		h.themes.RefreshIfChanged(r.Context())
		safe := r.URL.Query().Get("safe_theme") == "1"
		deptID := int64(0)
		if !safe {
			if p := authn.From(r); p != nil {
				deptID = h.themes.PrimaryDepartmentID(r.Context(), p.Account.ID)
			}
		}
		res := h.themes.ResolveFor(deptID, safe)
		pal = res.Active.Palettes
		rev = res.Active.Revision
		appName = res.Active.AppName
		logoURL = res.Active.Assets.LogoURL
		logoDarkURL = res.Active.Assets.LogoDarkURL
		themePackageActive = !safe && res.Active.Source == "package"
		if !safe && res.Active.Caller != nil && res.Active.Caller.Layout == "operator" {
			callerLayout = "operator"
		}
		if p := authn.From(r); p == nil || !branding.ValidThemeMode(p.Account.Theme) {
			themeMode = res.Active.ThemeMode
		}
		if h.themes.HasDepartmentOverrides() || deptID > 0 {
			httpx.AddVary(w.Header(), "Cookie")
		}
	}
	gen, err := serversettings.Read(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "boot object", err)
		return
	}
	obj := bootObject{
		Lang: lang, Dir: dir(lang), ThemeMode: themeMode, Palettes: pal, BrandingRevision: rev,
		AppName: appName, ServerName: gen.ServerName, LogoURL: logoURL,
		LogoDarkURL: logoDarkURL, ThemePackageActive: themePackageActive, CallerLayout: callerLayout, SignedIn: authn.CookieSession(r), StringsURL: h.stringsURL(lang),
		PublicPaths: publicPaths(h.uiBase()),
	}
	body, err := json.Marshal(obj)
	if err != nil {
		routeutil.Internal(w, r, "boot object", err)
		return
	}
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(strings.TrimRight(bootHead, "\n\r\t ") + "(" + string(body) + ");\n"))
}

type language struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Native string `json:"native"`
	Flag   string `json:"flag"`
	RTL    bool   `json:"rtl"`
}

type langInfo struct {
	Code       string     `json:"code"`
	Dir        string     `json:"dir"`
	StringsURL string     `json:"strings_url"`
	Available  []language `json:"available"`
}

type brandingInfo struct {
	AppName        string `json:"app_name"`
	AppDescription string `json:"app_description"`
	ThemeMode      string `json:"theme_mode"`
	LogoURL        string `json:"logo_url"`
	LogoDarkURL    string `json:"logo_dark_url"`
	FooterText     string `json:"footer_text"`
	Revision       string `json:"revision"`
}

type sessionPolicy struct {
	IdleTimeoutMS int64 `json:"idle_timeout_ms"`
	WarnBeforeMS  int64 `json:"warn_before_ms"`
	MaxAgeMS      int64 `json:"max_age_ms"`
}

type bootUser struct {
	ID                string          `json:"id"`
	Username          string          `json:"username"`
	DisplayName       string          `json:"display_name"`
	Role              string          `json:"role"`
	RoleLabel         string          `json:"role_label"`
	PreferredLanguage *string         `json:"preferred_language"`
	AvatarVersion     *string         `json:"avatar_version"`
	Accessibility     json.RawMessage `json:"accessibility"`
	Theme             string          `json:"theme"`
	TimeZone          string          `json:"time_zone"`
	Formats           string          `json:"formats"`
	Clock             string          `json:"clock"`
}

type impersonationBanner struct {
	AdminUsername    string     `json:"admin_username"`
	AdminDisplayName string     `json:"admin_display_name"`
	Reason           string     `json:"reason"`
	StartedAt        httpx.Time `json:"started_at"`
	ExpiresAt        httpx.Time `json:"expires_at"`
	CanExtend        bool       `json:"can_extend"`
	ServerNow        httpx.Time `json:"server_now"`
	// LeftOut are the permissions of the person that this session does not
	// have, because the admin lacks them.
	LeftOut []string `json:"left_out"`
}

// bootGrants says where the account holds its permissions, so that a
// page offers only what the server would allow there: the permissions
// that reach every department, and per department of a membership the
// ones held there.
type bootGrants struct {
	Everywhere  []string         `json:"everywhere"`
	Departments []bootDepartment `json:"departments"`
}

type bootDepartment struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
}

type bootstrap struct {
	User           bootUser             `json:"user"`
	Permissions    []string             `json:"permissions"`
	Grants         bootGrants           `json:"grants"`
	Access         *access.PanelPolicy  `json:"access"`
	IsOwner        bool                 `json:"is_owner"`
	Nav            []access.NavArea     `json:"nav"`
	Lang           langInfo             `json:"lang"`
	Branding       brandingInfo         `json:"branding"`
	Palettes       branding.Palettes    `json:"palettes"`
	SessionPolicy  sessionPolicy        `json:"session_policy"`
	CSRFToken      string               `json:"csrf_token"`
	AppVersion     string               `json:"app_version"`
	ServerTimeZone string               `json:"server_time_zone"`
	ServerName     string               `json:"server_name"`
	DefaultFormats string               `json:"default_formats"`
	DefaultClock   string               `json:"default_clock"`
	FormatsLocales []string             `json:"formats_locales"`
	Impersonation  *impersonationBanner `json:"impersonation"`
	// MailReady says the server can send mail, so the console offers to
	// send a link by mail only then.
	MailReady bool `json:"mail_ready"`
	// PasswordPolicy are the rules a new password must meet, for the
	// pages where one is chosen.
	PasswordPolicy security.PasswordPolicy `json:"password_policy"`
}

// FormatsLocales are the formats an account may pick for dates and
// numbers.
var FormatsLocales = serversettings.FormatsLocales

// mainRole is the role the console shows for an account: its system role,
// else its highest department role.
func mainRole(g *access.Grants, a authn.Account) string {
	if a.SystemRole != "" {
		return a.SystemRole
	}
	best, rank := "", -1
	for d, role := range g.Memberships() {
		if r := g.RankIn(d); r > rank || (r == rank && role < best) {
			best, rank = role, r
		}
	}
	return best
}

func (h *handlers) bootstrap(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	ctx := r.Context()
	set, err := h.a.Settings(ctx)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	a := p.Account
	role := mainRole(p.Grants, a)
	user := bootUser{
		ID: routeutil.IDText(a.ID), Username: a.Username, DisplayName: a.DisplayName(), Role: role,
		RoleLabel: routeutil.RoleLabel(ctx, r, h.d.Store, role), Accessibility: json.RawMessage("null"),
		Theme: a.Theme, TimeZone: a.TimeZone, Formats: a.Formats, Clock: a.Clock,
	}
	if a.Language != "" {
		l := a.Language
		user.PreferredLanguage = &l
	}
	if a.Accessibility != "" && json.Valid([]byte(a.Accessibility)) {
		user.Accessibility = json.RawMessage(a.Accessibility)
	}
	if row, _, err := pictures.Get(ctx, h.d.Store, a.ID); err != nil {
		routeutil.Internal(w, r, "picture", err)
		return
	} else if row.Version != "" {
		v := row.Version
		user.AvatarVersion = &v
	}
	lang := kit.Lang(r)
	available := []language{}
	for _, l := range h.d.I18n.Loaded() {
		available = append(available, language{Code: l.Code, Name: l.Name, Native: l.NativeName, Flag: l.Code, RTL: l.RTL})
	}
	idle, maxAge, _ := signin.Policy(set, p.Session)
	gen, err := serversettings.Read(ctx, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	nav, policy, err := access.AccountNav(ctx, h.d.Store, p.Grants, func(key string) string { return kit.T(r, key, nil) })
	if err != nil {
		routeutil.Internal(w, r, "navigation", err)
		return
	}
	if p.Impersonator != nil {
		// Their chats are closed while an admin is signed in as them
		for i := range nav {
			nav[i].Entries = slices.DeleteFunc(nav[i].Entries, func(e access.NavEntry) bool { return e.ID == "phone-chat" })
		}
	}
	st := h.brand.State()
	brandInfo := brandingInfo{
		AppName: st.Settings.ShownAppName(), AppDescription: st.Settings.AppDescription, ThemeMode: st.Settings.ShownThemeMode(),
		LogoURL: st.FileURL(branding.KindLogo), LogoDarkURL: st.FileURL(branding.KindLogoDark), FooterText: st.Settings.FooterText,
		Revision: st.Revision,
	}
	pal := st.Palettes
	if h.themes != nil {
		h.themes.RefreshIfChanged(ctx)
		deptID := h.themes.PrimaryDepartmentID(ctx, p.Account.ID)
		res := h.themes.ResolveFor(deptID, false)
		pal = res.Active.Palettes
		brandInfo.AppName = res.Active.AppName
		brandInfo.AppDescription = res.Active.AppDescription
		brandInfo.ThemeMode = res.Active.ThemeMode
		brandInfo.LogoURL = res.Active.Assets.LogoURL
		brandInfo.LogoDarkURL = res.Active.Assets.LogoDarkURL
		brandInfo.FooterText = res.Active.FooterText
		brandInfo.Revision = res.Active.Revision
	}
	out := bootstrap{
		User: user, Permissions: p.Grants.Permissions(), IsOwner: !p.Grants.Restricted && p.Grants.Owner,
		Nav: h.builtPages(nav), Access: policy,
		Lang:          langInfo{Code: lang, Dir: dir(lang), StringsURL: h.stringsURL(lang), Available: available},
		Branding:      brandInfo,
		Palettes:      pal,
		SessionPolicy: sessionPolicy{IdleTimeoutMS: idle, WarnBeforeMS: 60_000, MaxAgeMS: maxAge},
		CSRFToken:     kit.CSRFToken(r), AppVersion: h.d.Version, ServerTimeZone: serverzone.Name(),
		ServerName: gen.ServerName, DefaultFormats: gen.DefaultFormats, DefaultClock: gen.DefaultClock, FormatsLocales: FormatsLocales,
	}
	if out.Permissions == nil {
		out.Permissions = []string{}
	}
	out.Grants = bootGrants{Everywhere: p.Grants.Everywhere(), Departments: []bootDepartment{}}
	for d := range p.Grants.Memberships() {
		dep, found, err := access.GetDepartment(ctx, h.d.Store, d)
		if err != nil {
			routeutil.Internal(w, r, "departments", err)
			return
		}
		if found {
			out.Grants.Departments = append(out.Grants.Departments,
				bootDepartment{ID: routeutil.IDText(d), Name: dep.Name, Permissions: p.Grants.PermissionsIn(d)})
		}
	}
	sort.Slice(out.Grants.Departments, func(i, j int) bool {
		return out.Grants.Departments[i].Name < out.Grants.Departments[j].Name
	})
	if out.PasswordPolicy, err = security.LoadPasswordPolicy(ctx, h.d.Store); err != nil {
		routeutil.Internal(w, r, "password rules", err)
		return
	}
	if h.d.Mail != nil {
		if _, ready, err := h.d.Mail.Ready(ctx, nil); err == nil {
			out.MailReady = ready
		}
	}
	if p.Impersonator != nil && p.Session != nil {
		out.Impersonation = &impersonationBanner{
			AdminUsername: p.Impersonator.Username, AdminDisplayName: p.Impersonator.DisplayName(),
			Reason: p.Session.ImpersonateReason, StartedAt: httpx.TimeOf(p.Session.ImpersonateStart),
			ExpiresAt: httpx.TimeOf(p.Session.ImpersonateEnd), CanExtend: !p.Session.ImpersonateExtend,
			ServerNow: httpx.TimeOf(h.a.Now()), LeftOut: append([]string{}, p.Grants.LeftOut()...),
		}
	}
	kit.OK(w, r, out)
}

// strings answers a language's texts merged over English, without the
// envelope; an unknown language answers English.
func (h *handlers) strings(w http.ResponseWriter, r *http.Request) {
	body, revision, ok := h.d.I18n.Strings(r.PathValue("lang"))
	if !ok {
		body, revision, ok = h.d.I18n.Strings(i18n.Fallback)
	}
	if !ok {
		body, revision = []byte("{}"), "none"
	}
	w.Header().Set("ETag", `"`+revision+`"`)
	if r.URL.Query().Get("v") == revision {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	httpx.WriteJSONBytes(w, r, http.StatusOK, body)
}

// language saves the console language: in the cookie always, on the
// account when someone is signed in.
func (h *handlers) language(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if !i18n.Known(in.Code) || !h.d.I18n.Has(in.Code) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.language_invalid", "language_invalid")
		return
	}
	ctx := r.Context()
	if p := authn.From(r); p != nil && p.Impersonator == nil && p.Token == nil {
		err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE accounts SET language = ? WHERE id = ?`, in.Code, p.Account.ID); err != nil {
				return err
			}
			return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "profile.language_changed", TargetType: "account",
				TargetID: routeutil.IDText(p.Account.ID), Details: map[string]any{"language": in.Code}})
		})
		if err != nil {
			routeutil.Internal(w, r, "language", err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: i18n.CookieName, Value: in.Code, Path: "/", MaxAge: 365 * 86400,
		SameSite: http.SameSiteLaxMode, Secure: kit.Secure(r)})
	kit.OK(w, r, nil)
}

// Accessibility are the six settings of the console's accessibility menu.
type Accessibility struct {
	ReduceMotion         string `json:"reduce_motion"`
	MoreContrast         string `json:"more_contrast"`
	UnderlineLinks       bool   `json:"underline_links"`
	ReadableFont         bool   `json:"readable_font"`
	NoSingleKeyShortcuts bool   `json:"no_single_key_shortcuts"`
	PauseLiveUpdates     bool   `json:"pause_live_updates"`
}

func choice(s string) bool { return s == "system" || s == "on" || s == "off" }

func (h *handlers) accessibility(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ReduceMotion         *string `json:"reduce_motion"`
		MoreContrast         *string `json:"more_contrast"`
		UnderlineLinks       *bool   `json:"underline_links"`
		ReadableFont         *bool   `json:"readable_font"`
		NoSingleKeyShortcuts *bool   `json:"no_single_key_shortcuts"`
		PauseLiveUpdates     *bool   `json:"pause_live_updates"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.ReduceMotion == nil || in.MoreContrast == nil || in.UnderlineLinks == nil || in.ReadableFont == nil ||
		in.NoSingleKeyShortcuts == nil || in.PauseLiveUpdates == nil || !choice(*in.ReduceMotion) || !choice(*in.MoreContrast) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.accessibility_invalid", "invalid_body")
		return
	}
	v := Accessibility{*in.ReduceMotion, *in.MoreContrast, *in.UnderlineLinks, *in.ReadableFont, *in.NoSingleKeyShortcuts, *in.PauseLiveUpdates}
	b, _ := json.Marshal(v)
	p := authn.From(r)
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE accounts SET accessibility = ? WHERE id = ?`, string(b), p.Account.ID); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "profile.accessibility_changed", TargetType: "account",
			TargetID: routeutil.IDText(p.Account.ID)})
	})
	if err != nil {
		routeutil.Internal(w, r, "accessibility", err)
		return
	}
	kit.OK(w, r, nil)
}

// Notification is a notification as the bell lists it. None exist yet;
// the features that raise them (voicemail, missed calls) add the table.
type Notification struct {
	ID        string     `json:"id"`
	Kind      string     `json:"kind"`
	Icon      string     `json:"icon"`
	Title     string     `json:"title"`
	Detail    string     `json:"detail"`
	Link      string     `json:"link"`
	Read      bool       `json:"read"`
	CreatedAt httpx.Time `json:"created_at"`
}

type notificationPage struct {
	Items  []Notification `json:"items"`
	Total  int            `json:"total"`
	Limit  int            `json:"limit"`
	Offset int            `json:"offset"`
	Unread int            `json:"unread"`
}

func (h *handlers) notifications(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 10, 100)
	if !ok {
		return
	}
	kit.OK(w, r, notificationPage{Items: []Notification{}, Limit: limit, Offset: offset})
}

func (h *handlers) readAll(w http.ResponseWriter, r *http.Request) { kit.OK(w, r, nil) }

func (h *handlers) read(w http.ResponseWriter, r *http.Request) {
	routeutil.Fail(w, r, http.StatusNotFound, "api_errors.notification_not_found", "notification_not_found")
}

// SearchItem is one search result.
type SearchItem struct {
	Title string `json:"title"`
	Sub   string `json:"sub"`
	Href  string `json:"href"`
	Icon  string `json:"icon"`
}

// search finds people, extensions and inbound numbers the person may see,
// each scoped to the departments its permission reaches.
func (h *handlers) search(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 8, 50)
	if !ok {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	page := kit.Page[SearchItem]{Items: []SearchItem{}, Limit: limit, Offset: offset}
	if len([]rune(q)) < 2 {
		kit.OK(w, r, page)
		return
	}
	g := authn.Grants(r)
	like := "%" + store.EscapeLike(strings.ToLower(q)) + "%"
	ctx := r.Context()
	var all []SearchItem

	// 1. People (accounts)
	if scope := g.Scope("account.view"); !scope.None() {
		cond, args := scope.SQL("m.department_id")
		where := `(a.id IN (SELECT m.account_id FROM memberships m WHERE ` + cond + `)`
		if scope.All {
			where = `(1=1`
		}
		where += `) AND (a.username LIKE ? ESCAPE '\' OR ` + store.LowerFor("a.first_name || ' ' || a.last_name", q) + ` LIKE ? ESCAPE '\' OR ` + store.LowerFor("a.email", q) + ` LIKE ? ESCAPE '\')`
		args = append(args, like, like, like)
		rows, err := h.d.Store.Query(ctx, `SELECT a.id, a.username, a.first_name, a.last_name FROM accounts a WHERE `+where+
			` ORDER BY a.username LIMIT 50`, args...)
		if err != nil {
			routeutil.Internal(w, r, "search", err)
			return
		}
		for rows.Next() {
			var id int64
			var user, first, last string
			if err := rows.Scan(&id, &user, &first, &last); err != nil {
				rows.Close()
				routeutil.Internal(w, r, "search", err)
				return
			}
			all = append(all, SearchItem{
				Title: access.DisplayName(first, last, user),
				Sub:   user,
				Href:  "/admin/people/users/" + routeutil.IDText(id),
				Icon:  "person",
			})
		}
		rows.Close()
	}

	// 2. Extensions
	if scope := g.Scope("extension.view"); !scope.None() {
		cond, args := scope.SQL("e.department_id")
		where := `(` + cond + `) AND (lower(e.number) LIKE ? ESCAPE '\' OR ` + store.LowerFor("e.name", q) + ` LIKE ? ESCAPE '\')`
		args = append(args, like, like)
		rows, err := h.d.Store.Query(ctx, `SELECT e.id, e.number, e.name, e.account_id FROM extensions e WHERE `+where+
			` ORDER BY e.number LIMIT 50`, args...)
		if err != nil {
			routeutil.Internal(w, r, "search", err)
			return
		}
		type found struct {
			id      int64
			num     string
			name    string
			account sql.NullInt64
		}
		var exts []found
		for rows.Next() {
			var f found
			if err := rows.Scan(&f.id, &f.num, &f.name, &f.account); err != nil {
				rows.Close()
				routeutil.Internal(w, r, "search", err)
				return
			}
			exts = append(exts, f)
		}
		rows.Close()
		for _, f := range exts {
			title := f.num
			if f.name != "" {
				title = f.name + " (" + f.num + ")"
			}
			// A person's extension opens the person's page where the
			// caller may see the account; the others open Rooms and doors
			item := SearchItem{
				Title: title,
				Sub:   kit.T(r, "server.nav.rooms_and_doors", nil),
				Href:  "/admin/devices/rooms/" + routeutil.IDText(f.id),
				Icon:  "dialpad",
			}
			if f.account.Valid {
				see, err := routeutil.Reaches(ctx, h.d.Store, g, "account.view", f.account.Int64)
				if err != nil {
					routeutil.Internal(w, r, "search", err)
					return
				}
				if see {
					item.Sub = kit.T(r, "server.nav.entry_people", nil)
					item.Href = "/admin/people/users/" + routeutil.IDText(f.account.Int64)
				}
			}
			all = append(all, item)
		}
	}

	// 3. Inbound numbers (DIDs)
	if scope := g.Scope("number.view"); !scope.None() {
		cond, args := scope.SQL("d.department_id")
		where := `(` + cond + `) AND (lower(d.number) LIKE ? ESCAPE '\' OR ` + store.LowerFor("d.name", q) + ` LIKE ? ESCAPE '\')`
		args = append(args, like, like)
		rows, err := h.d.Store.Query(ctx, `SELECT d.number, d.name FROM dids d WHERE `+where+
			` ORDER BY d.number LIMIT 50`, args...)
		if err != nil {
			routeutil.Internal(w, r, "search", err)
			return
		}
		for rows.Next() {
			var num, name string
			if err := rows.Scan(&num, &name); err != nil {
				rows.Close()
				routeutil.Internal(w, r, "search", err)
				return
			}
			sub := name
			if sub == "" {
				sub = kit.T(r, "server.nav.numbers", nil)
			}
			all = append(all, SearchItem{
				Title: num,
				Sub:   sub,
				Href:  "/admin/incoming-calls",
				Icon:  "pin",
			})
		}
		rows.Close()
	}

	page.Total = len(all)
	if offset < len(all) {
		end := min(offset+limit, len(all))
		page.Items = all[offset:end]
	}
	kit.OK(w, r, page)
}

// builtPages leaves out navigation tabs and entries whose page the web
// app's build does not have, and areas that then hold nothing. Without a
// list of the build's pages the navigation stays whole.
func (h *handlers) builtPages(nav []access.NavArea) []access.NavArea {
	if h.d.HasPage == nil {
		return nav
	}
	hasBuilt := func(href string) bool {
		if has, known := h.d.HasPage(href); known && !has {
			return false
		}
		return true
	}
	out := make([]access.NavArea, 0, len(nav))
	for _, a := range nav {
		entries := make([]access.NavEntry, 0, len(a.Entries))
		for _, e := range a.Entries {
			if len(e.Tabs) > 0 {
				tabs := make([]access.NavTab, 0, len(e.Tabs))
				for _, tab := range e.Tabs {
					if hasBuilt(tab.Href) {
						tabs = append(tabs, tab)
					}
				}
				if len(tabs) == 0 {
					continue
				}
				e.Tabs = tabs
				e.Href = tabs[0].Href
				entries = append(entries, e)
				continue
			}
			if !hasBuilt(e.Href) {
				continue
			}
			entries = append(entries, e)
		}
		if len(entries) > 0 {
			a.Entries = entries
			a.Href = entries[0].Href
			out = append(out, a)
		}
	}
	return out
}
