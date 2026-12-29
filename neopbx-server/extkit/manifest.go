// Package extkit defines the shared extension and theme package format,
// capability policy, Ed25519 signing, strict CSS sanitizer, theme CSS
// renderer, and directory feed fetcher. It stays product-neutral so both
// NeoPBX and NeoDesk can share the same manifest, bundle, and theme layer.
package extkit

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/neodeskapp/neopbx/neopbx-server/console/branding"
)

// SchemaVersion is the package manifest format version implemented here.
const SchemaVersion = 1

// Package kinds.
const (
	KindTheme  = "theme"
	KindPlugin = "plugin"
)

// Valid product targets.
const (
	ProductAny     = "any"
	ProductNeoPBX  = "neopbx"
	ProductNeoDesk = "neodesk"
)

// Limits on manifest metadata fields.
const (
	MaxIDLen          = 80
	MaxNameLen        = 80
	MaxVersionLen     = 40
	MaxDescriptionLen = 300
	MaxAuthorLen      = 80
	MaxLicenseLen     = 60
	MaxHomepageLen    = 200
	MaxFontFiles      = 6
	MaxEvents         = 64
	MaxCallflowSteps  = 32
	MaxAllowedHosts   = 32
)

var (
	rePackageID = regexp.MustCompile(`^[a-z0-9]+(?:\.[a-z0-9-]+){1,6}$`)
	reSemver    = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9a-zA-Z.-]+)?(?:\+[0-9a-zA-Z.-]+)?$`)
	reSafeFont  = regexp.MustCompile(`^[a-zA-Z0-9 ,'"_-]+$`)
	reSafeLen   = regexp.MustCompile(`^(?:0|[0-9]+(?:\.[0-9]+)?(?:px|rem))$`)
	reWeight    = regexp.MustCompile(`^(?:[1-9]00)(?: [1-9]00)?$`)
)

// Manifest is the top-level manifest.json of a theme or plugin package.
type Manifest struct {
	SchemaVersion          int         `json:"schema_version"`
	ID                     string      `json:"id"`
	Kind                   string      `json:"kind"`
	Name                   string      `json:"name"`
	Version                string      `json:"version"`
	Description            string      `json:"description,omitempty"`
	Author                 string      `json:"author,omitempty"`
	License                string      `json:"license,omitempty"`
	Homepage               string      `json:"homepage,omitempty"`
	Products               []string    `json:"products"`
	MinHostVersion         string      `json:"min_host_version,omitempty"`
	DepartmentConfigurable bool        `json:"department_configurable,omitempty"`
	Permissions            []string    `json:"permissions,omitempty"`
	Theme                  *ThemeSpec  `json:"theme,omitempty"`
	Plugin                 *PluginSpec `json:"plugin,omitempty"`
}

// ThemeSpec describes a theme package's branding, tokens, assets, and
// optional scoped CSS.
type ThemeSpec struct {
	DefaultMode    string            `json:"default_mode,omitempty"`
	AppName        string            `json:"app_name,omitempty"`
	AppDescription string            `json:"app_description,omitempty"`
	FooterText     string            `json:"footer_text,omitempty"`
	Tokens         ThemeTokensPair   `json:"tokens"`
	Caller         *CallerTokensPair `json:"caller,omitempty"`
	Login          *LoginTokensPair  `json:"login,omitempty"`
	Mail           *MailTokensPair   `json:"mail,omitempty"`
	Widget         *WidgetTokens     `json:"widget,omitempty"`
	FontFiles      []FontFile        `json:"font_files,omitempty"`
	Assets         ThemeAssets       `json:"assets,omitempty"`
	CustomCSS      string            `json:"custom_css,omitempty"`
}

// ThemeTokensPair holds light and dark console token sets.
type ThemeTokensPair struct {
	Light ThemeTokens `json:"light"`
	Dark  ThemeTokens `json:"dark"`
}

// ThemeTokens defines the colours, shape, spacing density, typography,
// chart series, and shell chrome colours for one mode.
type ThemeTokens struct {
	Palette branding.Palette `json:"palette"`
	Radius  string           `json:"radius,omitempty"`
	RadiusS string           `json:"radius_s,omitempty"`
	RadiusM string           `json:"radius_m,omitempty"`
	RadiusL string           `json:"radius_l,omitempty"`
	Density string           `json:"density,omitempty"`
	Fonts   FontStacks       `json:"fonts,omitempty"`
	Series  *[3]string       `json:"series,omitempty"`
	Chrome  *ChromeTokens    `json:"chrome,omitempty"`
}

// FontStacks configures font-family stacks for UI text, display titles,
// and monospaced values.
type FontStacks struct {
	Sans    string `json:"sans,omitempty"`
	Display string `json:"display,omitempty"`
	Mono    string `json:"mono,omitempty"`
}

// ChromeTokens configures optional area rail and topbar surface colours
// while enforcing readable foreground contrast.
type ChromeTokens struct {
	RailBg         string `json:"rail_bg,omitempty"`
	RailText       string `json:"rail_text,omitempty"`
	RailActiveBg   string `json:"rail_active_bg,omitempty"`
	RailActiveText string `json:"rail_active_text,omitempty"`
	RailActiveBar  string `json:"rail_active_bar,omitempty"`
	TopbarBg       string `json:"topbar_bg,omitempty"`
	TopbarText     string `json:"topbar_text,omitempty"`
	TopbarLine     string `json:"topbar_line,omitempty"`
	SearchBg       string `json:"search_bg,omitempty"`
	SearchInk      string `json:"search_ink,omitempty"`
	SearchLine     string `json:"search_line,omitempty"`
}

// LoginTokensPair holds light and dark styling for public sign-in framing.
type LoginTokensPair struct {
	Light LoginTokens `json:"light"`
	Dark  LoginTokens `json:"dark"`
}

// LoginTokens defines surface framing for the public sign-in box.
type LoginTokens struct {
	Backdrop  string `json:"backdrop,omitempty"`
	BoxBg     string `json:"box_bg,omitempty"`
	BoxBorder string `json:"box_border,omitempty"`
	BoxRadius string `json:"box_radius,omitempty"`
}

// CallerTokensPair holds light and dark overrides for the web caller UI.
type CallerTokensPair struct {
	Light CallerTokens `json:"light"`
	Dark  CallerTokens `json:"dark"`
}

// CallerTokens maps cleanly to the web caller's custom properties.
type CallerTokens struct {
	Bg         string `json:"bg,omitempty"`
	Canvas     string `json:"canvas,omitempty"`
	Raised     string `json:"raised,omitempty"`
	Fill       string `json:"fill,omitempty"`
	Hover      string `json:"hover,omitempty"`
	Pressed    string `json:"pressed,omitempty"`
	Ink        string `json:"ink,omitempty"`
	Ink2       string `json:"ink_2,omitempty"`
	Ink3       string `json:"ink_3,omitempty"`
	Line       string `json:"line,omitempty"`
	LineStrong string `json:"line_strong,omitempty"`
	Tint       string `json:"tint,omitempty"`
	Lime       string `json:"lime,omitempty"`
	LimeHover  string `json:"lime_hover,omitempty"`
	OnLime     string `json:"on_lime,omitempty"`
	LimeInk    string `json:"lime_ink,omitempty"`
	Red        string `json:"red,omitempty"`
	RedHover   string `json:"red_hover,omitempty"`
	OnRed      string `json:"on_red,omitempty"`
	RedInk     string `json:"red_ink,omitempty"`
	Amber      string `json:"amber,omitempty"`
	Focus      string `json:"focus,omitempty"`
	RadiusS    string `json:"radius_s,omitempty"`
	RadiusM    string `json:"radius_m,omitempty"`
	RadiusL    string `json:"radius_l,omitempty"`
}

// MailTokensPair holds light and dark email theme overrides (applied in PR 2).
type MailTokensPair struct {
	Light MailTokens `json:"light"`
	Dark  MailTokens `json:"dark"`
}

// MailTokens defines colours and typography for outgoing emails.
type MailTokens struct {
	PageBg     string `json:"page_bg,omitempty"`
	Ink        string `json:"ink,omitempty"`
	Muted      string `json:"muted,omitempty"`
	Rule       string `json:"rule,omitempty"`
	Accent     string `json:"accent,omitempty"`
	ButtonText string `json:"button_text,omitempty"`
	Font       string `json:"font,omitempty"`
	Radius     string `json:"radius,omitempty"`
}

// WidgetTokens defines live-chat widget theme defaults (applied in PR 2).
type WidgetTokens struct {
	Accent       string `json:"accent,omitempty"`
	SurfaceLight string `json:"surface_light,omitempty"`
	SurfaceDark  string `json:"surface_dark,omitempty"`
	TextLight    string `json:"text_light,omitempty"`
	TextDark     string `json:"text_dark,omitempty"`
	Radius       string `json:"radius,omitempty"`
}

// FontFile references a bundled WOFF2 font inside the package.
type FontFile struct {
	Family string `json:"family"`
	File   string `json:"file"`
	Weight string `json:"weight,omitempty"`
	Style  string `json:"style,omitempty"`
}

// ThemeAssets references bundled visual assets inside the package.
type ThemeAssets struct {
	Logo     string `json:"logo,omitempty"`
	LogoDark string `json:"logo_dark,omitempty"`
	Favicon  string `json:"favicon,omitempty"`
	MailLogo string `json:"mail_logo,omitempty"`
}

// PluginSpec declares a plugin package manifest (schema-validated here;
// runtime support lands in a later pull request).
type PluginSpec struct {
	Runtime        string             `json:"runtime"`
	Entry          string             `json:"entry,omitempty"`
	UI             []PluginUISlot     `json:"ui,omitempty"`
	Events         []string           `json:"events,omitempty"`
	CallflowSteps  []CallflowStepDecl `json:"callflow_steps,omitempty"`
	LookupProvider bool               `json:"lookup_provider,omitempty"`
	ConfigSchema   json.RawMessage    `json:"config_schema,omitempty"`
	AllowedHosts   []string           `json:"allowed_hosts,omitempty"`
}

// PluginUISlot declares a UI extension surface for a plugin.
type PluginUISlot struct {
	Surface string `json:"surface"`
	Slot    string `json:"slot"`
	Title   string `json:"title"`
	Entry   string `json:"entry,omitempty"`
}

// CallflowStepDecl declares a custom call flow step exported by a plugin.
type CallflowStepDecl struct {
	Type    string   `json:"type"`
	Label   string   `json:"label"`
	Outputs []string `json:"outputs,omitempty"`
}

// ParseManifest parses JSON bytes strictly into a Manifest and validates
// its structure without checking package file presence.
func ParseManifest(raw []byte) (Manifest, error) {
	if len(raw) == 0 {
		return Manifest{}, errors.New("manifest is empty")
	}
	if len(raw) > MaxManifestBytes {
		return Manifest{}, fmt.Errorf("manifest exceeds %d bytes", MaxManifestBytes)
	}
	if err := checkNoDuplicateJSONKeys(raw); err != nil {
		return Manifest{}, fmt.Errorf("parse manifest: %w", err)
	}
	var m Manifest
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return Manifest{}, fmt.Errorf("parse manifest: %w", err)
	}
	if err := m.Validate(nil); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// SupportsProduct reports whether the manifest declares compatibility with
// the given product ("neopbx" or "neodesk").
func (m Manifest) SupportsProduct(product string) bool {
	return slices.Contains(m.Products, ProductAny) || slices.Contains(m.Products, product)
}

// Validate checks every manifest field, contrast rules, permissions, and
// (when hasFile is non-nil) that all referenced package files exist.
func (m Manifest) Validate(hasFile func(relPath string) bool) error {
	if m.SchemaVersion != SchemaVersion {
		return fmt.Errorf("unsupported schema_version %d (want %d)", m.SchemaVersion, SchemaVersion)
	}
	if len(m.ID) > MaxIDLen || !rePackageID.MatchString(m.ID) {
		return fmt.Errorf("invalid package id %q: use reverse-DNS lowercase letters, digits, dots, and hyphens", m.ID)
	}
	if m.Kind != KindTheme && m.Kind != KindPlugin {
		return fmt.Errorf("invalid kind %q: want %q or %q", m.Kind, KindTheme, KindPlugin)
	}
	if !safeText(m.Name, 1, MaxNameLen) {
		return fmt.Errorf("invalid name: 1 to %d characters without control characters", MaxNameLen)
	}
	if len(m.Version) > MaxVersionLen || !reSemver.MatchString(m.Version) {
		return fmt.Errorf("invalid version %q: use semantic versioning (X.Y.Z)", m.Version)
	}
	if !safeText(m.Description, 0, MaxDescriptionLen) {
		return fmt.Errorf("description exceeds %d characters or has control characters", MaxDescriptionLen)
	}
	if !safeText(m.Author, 0, MaxAuthorLen) {
		return fmt.Errorf("author exceeds %d characters or has control characters", MaxAuthorLen)
	}
	if !safeText(m.License, 0, MaxLicenseLen) {
		return fmt.Errorf("license exceeds %d characters or has control characters", MaxLicenseLen)
	}
	if m.Homepage != "" {
		if len(m.Homepage) > MaxHomepageLen || !validHTTPSURL(m.Homepage) {
			return fmt.Errorf("homepage must be a valid https URL up to %d characters", MaxHomepageLen)
		}
	}
	if len(m.Products) == 0 {
		return errors.New("products must name at least one product (any, neopbx, or neodesk)")
	}
	seenProd := map[string]bool{}
	for _, p := range m.Products {
		if p != ProductAny && p != ProductNeoPBX && p != ProductNeoDesk {
			return fmt.Errorf("unknown product %q", p)
		}
		if seenProd[p] {
			return fmt.Errorf("duplicate product %q", p)
		}
		seenProd[p] = true
	}
	if m.MinHostVersion != "" && !reSemver.MatchString(m.MinHostVersion) {
		return fmt.Errorf("invalid min_host_version %q", m.MinHostVersion)
	}
	switch m.Kind {
	case KindTheme:
		if m.Theme == nil {
			return errors.New("theme manifest requires a theme section")
		}
		if m.Plugin != nil {
			return errors.New("theme manifest must not include a plugin section")
		}
		if len(m.Permissions) > 0 {
			return errors.New("theme packages cannot request runtime permissions")
		}
		return m.Theme.Validate(hasFile)
	case KindPlugin:
		if m.Plugin == nil {
			return errors.New("plugin manifest requires a plugin section")
		}
		if m.Theme != nil {
			return errors.New("plugin manifest must not include a theme section")
		}
		if _, _, err := ValidatePluginPermissions(m.Permissions); err != nil {
			return err
		}
		return m.Plugin.Validate(hasFile)
	}
	return nil
}

// Palettes returns the theme's derived light and dark palettes.
func (t ThemeSpec) Palettes() branding.Palettes {
	return branding.Palettes{
		Light: t.Tokens.Light.Palette.Derive(false),
		Dark:  t.Tokens.Dark.Palette.Derive(true),
	}
}

// Validate checks a theme specification, its WCAG contrast rules, asset
// paths, font declarations, and optional custom CSS path.
func (t ThemeSpec) Validate(hasFile func(relPath string) bool) error {
	if t.DefaultMode != "" && !branding.ValidThemeMode(t.DefaultMode) {
		return fmt.Errorf("invalid default_mode %q: want light, dark, or system", t.DefaultMode)
	}
	if !safeText(t.AppName, 0, branding.MaxAppName) {
		return fmt.Errorf("app_name exceeds %d characters or has control characters", branding.MaxAppName)
	}
	if !safeText(t.AppDescription, 0, branding.MaxAppDescription) {
		return fmt.Errorf("app_description exceeds %d characters or has control characters", branding.MaxAppDescription)
	}
	if !safeText(t.FooterText, 0, branding.MaxFooterText) {
		return fmt.Errorf("footer_text exceeds %d characters or has control characters", branding.MaxFooterText)
	}
	if err := t.Tokens.Light.validate("light"); err != nil {
		return err
	}
	if err := t.Tokens.Dark.validate("dark"); err != nil {
		return err
	}
	if problems := branding.CheckBoth(t.Palettes()); len(problems) > 0 {
		return fmt.Errorf("theme contrast check failed: %s", problems[0].String())
	}
	if t.Caller != nil {
		if err := t.Caller.Light.validate("caller.light"); err != nil {
			return err
		}
		if err := t.Caller.Dark.validate("caller.dark"); err != nil {
			return err
		}
	}
	if t.Login != nil {
		if err := t.Login.Light.validate("login.light"); err != nil {
			return err
		}
		if err := t.Login.Dark.validate("login.dark"); err != nil {
			return err
		}
	}
	if t.Mail != nil {
		if err := t.Mail.Light.validate("mail.light"); err != nil {
			return err
		}
		if err := t.Mail.Dark.validate("mail.dark"); err != nil {
			return err
		}
	}
	if t.Widget != nil {
		if err := t.Widget.validate(); err != nil {
			return err
		}
	}
	if len(t.FontFiles) > MaxFontFiles {
		return fmt.Errorf("at most %d font_files allowed", MaxFontFiles)
	}
	seenFonts := map[string]bool{}
	for _, f := range t.FontFiles {
		if !safeText(f.Family, 1, 60) || !reSafeFont.MatchString(f.Family) || strings.ContainsAny(f.Family, ",;{}<>") {
			return fmt.Errorf("invalid font family %q", f.Family)
		}
		p, err := CleanRelativePath(f.File)
		if err != nil || !strings.HasPrefix(p, "assets/fonts/") || !strings.HasSuffix(strings.ToLower(p), ".woff2") {
			return fmt.Errorf("font file %q must be a .woff2 path under assets/fonts/", f.File)
		}
		if seenFonts[p] {
			return fmt.Errorf("duplicate font file %q", p)
		}
		seenFonts[p] = true
		if f.Weight != "" && !reWeight.MatchString(f.Weight) {
			return fmt.Errorf("invalid font weight %q", f.Weight)
		}
		if f.Style != "" && f.Style != "normal" && f.Style != "italic" {
			return fmt.Errorf("invalid font style %q", f.Style)
		}
		if hasFile != nil && !hasFile(p) {
			return fmt.Errorf("font file %q is missing from the package", p)
		}
	}
	for _, a := range []struct {
		name, rel string
	}{
		{"logo", t.Assets.Logo},
		{"logo_dark", t.Assets.LogoDark},
		{"favicon", t.Assets.Favicon},
		{"mail_logo", t.Assets.MailLogo},
	} {
		if a.rel == "" {
			continue
		}
		p, err := CleanRelativePath(a.rel)
		if err != nil || !strings.HasPrefix(p, "assets/") {
			return fmt.Errorf("asset %s path %q must sit under assets/", a.name, a.rel)
		}
		if hasFile != nil && !hasFile(p) {
			return fmt.Errorf("asset %s file %q is missing from the package", a.name, p)
		}
	}
	if t.CustomCSS != "" {
		p, err := CleanRelativePath(t.CustomCSS)
		if err != nil || !strings.HasPrefix(p, "styles/") || !strings.HasSuffix(strings.ToLower(p), ".css") {
			return fmt.Errorf("custom_css %q must be a .css path under styles/", t.CustomCSS)
		}
		if hasFile != nil && !hasFile(p) {
			return fmt.Errorf("custom_css file %q is missing from the package", p)
		}
	}
	return nil
}

func (tt ThemeTokens) validate(mode string) error {
	if len(tt.Palette) == 0 {
		return fmt.Errorf("tokens.%s.palette is required", mode)
	}
	editable := map[string]bool{}
	for _, k := range branding.EditableKeys {
		editable[k] = true
	}
	for k, v := range tt.Palette {
		if !editable[k] {
			return fmt.Errorf("tokens.%s.palette has unknown key %q", mode, k)
		}
		if !branding.IsHexColor(strings.ToLower(strings.TrimSpace(v))) {
			return fmt.Errorf("tokens.%s.palette.%s must be #rrggbb", mode, k)
		}
	}
	for _, k := range branding.EditableKeys {
		if _, ok := tt.Palette[k]; !ok {
			return fmt.Errorf("tokens.%s.palette is missing %s", mode, k)
		}
	}
	for _, r := range []struct {
		name, val string
	}{
		{"radius", tt.Radius},
		{"radius_s", tt.RadiusS},
		{"radius_m", tt.RadiusM},
		{"radius_l", tt.RadiusL},
	} {
		if err := validateRadius(mode+"."+r.name, r.val); err != nil {
			return err
		}
	}
	switch tt.Density {
	case "", "compact", "default", "comfortable":
	default:
		return fmt.Errorf("tokens.%s.density %q must be compact, default, or comfortable", mode, tt.Density)
	}
	for _, f := range []struct {
		name, val string
	}{
		{"sans", tt.Fonts.Sans},
		{"display", tt.Fonts.Display},
		{"mono", tt.Fonts.Mono},
	} {
		if f.val != "" && (len(f.val) > 160 || !reSafeFont.MatchString(f.val)) {
			return fmt.Errorf("tokens.%s.fonts.%s has unsupported characters", mode, f.name)
		}
	}
	if tt.Series != nil {
		for i, c := range tt.Series {
			if !branding.IsHexColor(strings.ToLower(strings.TrimSpace(c))) {
				return fmt.Errorf("tokens.%s.series[%d] must be #rrggbb", mode, i)
			}
		}
	}
	if tt.Chrome != nil {
		c := tt.Chrome
		for _, pair := range []struct {
			name, val string
		}{
			{"rail_bg", c.RailBg},
			{"rail_text", c.RailText},
			{"rail_active_bg", c.RailActiveBg},
			{"rail_active_text", c.RailActiveText},
			{"rail_active_bar", c.RailActiveBar},
			{"topbar_bg", c.TopbarBg},
			{"topbar_text", c.TopbarText},
			{"topbar_line", c.TopbarLine},
			{"search_bg", c.SearchBg},
			{"search_ink", c.SearchInk},
			{"search_line", c.SearchLine},
		} {
			if pair.val != "" && !branding.IsHexColor(strings.ToLower(strings.TrimSpace(pair.val))) {
				return fmt.Errorf("tokens.%s.chrome.%s must be #rrggbb", mode, pair.name)
			}
		}
		if err := checkPairContrast(mode+".chrome.rail", c.RailText, c.RailBg); err != nil {
			return err
		}
		if err := checkPairContrast(mode+".chrome.rail_active", c.RailActiveText, c.RailActiveBg); err != nil {
			return err
		}
		if err := checkPairContrast(mode+".chrome.topbar", c.TopbarText, c.TopbarBg); err != nil {
			return err
		}
		if err := checkPairContrast(mode+".chrome.search", c.SearchInk, c.SearchBg); err != nil {
			return err
		}
	}
	return nil
}

func checkPairContrast(label, fg, bg string) error {
	if fg == "" || bg == "" {
		return nil
	}
	r, ok := branding.ContrastRatio(fg, bg)
	if !ok {
		return fmt.Errorf("tokens.%s colours could not be read", label)
	}
	if r < branding.MinText {
		return fmt.Errorf("tokens.%s contrast %.2f:1 is below %.1f:1", label, r, branding.MinText)
	}
	return nil
}

func (c CallerTokens) validate(label string) error {
	for _, f := range []struct {
		name, val string
	}{
		{"bg", c.Bg}, {"canvas", c.Canvas}, {"raised", c.Raised}, {"fill", c.Fill},
		{"hover", c.Hover}, {"pressed", c.Pressed}, {"ink", c.Ink}, {"ink_2", c.Ink2},
		{"ink_3", c.Ink3}, {"line", c.Line}, {"line_strong", c.LineStrong}, {"tint", c.Tint},
		{"lime", c.Lime}, {"lime_hover", c.LimeHover}, {"on_lime", c.OnLime}, {"lime_ink", c.LimeInk},
		{"red", c.Red}, {"red_hover", c.RedHover}, {"on_red", c.OnRed}, {"red_ink", c.RedInk},
		{"amber", c.Amber}, {"focus", c.Focus},
	} {
		if f.val != "" && !branding.IsHexColor(strings.ToLower(strings.TrimSpace(f.val))) {
			return fmt.Errorf("%s.%s must be #rrggbb", label, f.name)
		}
	}
	for _, r := range []struct {
		name, val string
	}{
		{"radius_s", c.RadiusS}, {"radius_m", c.RadiusM}, {"radius_l", c.RadiusL},
	} {
		if err := validateRadius(label+"."+r.name, r.val); err != nil {
			return err
		}
	}
	if err := checkPairContrast(label+".ink", c.Ink, c.Bg); err != nil {
		return err
	}
	if err := checkPairContrast(label+".on_lime", c.OnLime, c.Lime); err != nil {
		return err
	}
	if err := checkPairContrast(label+".on_red", c.OnRed, c.Red); err != nil {
		return err
	}
	return nil
}

func (l LoginTokens) validate(label string) error {
	for _, f := range []struct {
		name, val string
	}{
		{"backdrop", l.Backdrop}, {"box_bg", l.BoxBg}, {"box_border", l.BoxBorder},
	} {
		if f.val != "" && !branding.IsHexColor(strings.ToLower(strings.TrimSpace(f.val))) {
			return fmt.Errorf("%s.%s must be #rrggbb", label, f.name)
		}
	}
	return validateRadius(label+".box_radius", l.BoxRadius)
}

func (m MailTokens) validate(label string) error {
	for _, f := range []struct {
		name, val string
	}{
		{"page_bg", m.PageBg}, {"ink", m.Ink}, {"muted", m.Muted},
		{"rule", m.Rule}, {"accent", m.Accent}, {"button_text", m.ButtonText},
	} {
		if f.val != "" && !branding.IsHexColor(strings.ToLower(strings.TrimSpace(f.val))) {
			return fmt.Errorf("%s.%s must be #rrggbb", label, f.name)
		}
	}
	if m.Font != "" && (len(m.Font) > 160 || !reSafeFont.MatchString(m.Font)) {
		return fmt.Errorf("%s.font has unsupported characters", label)
	}
	return validateRadius(label+".radius", m.Radius)
}

func (w WidgetTokens) validate() error {
	for _, f := range []struct {
		name, val string
	}{
		{"accent", w.Accent}, {"surface_light", w.SurfaceLight}, {"surface_dark", w.SurfaceDark},
		{"text_light", w.TextLight}, {"text_dark", w.TextDark},
	} {
		if f.val != "" && !branding.IsHexColor(strings.ToLower(strings.TrimSpace(f.val))) {
			return fmt.Errorf("widget.%s must be #rrggbb", f.name)
		}
	}
	return validateRadius("widget.radius", w.Radius)
}

func (p PluginSpec) Validate(hasFile func(relPath string) bool) error {
	switch p.Runtime {
	case "wasm", "http", "ui_only":
	default:
		return fmt.Errorf("invalid plugin runtime %q: want wasm, http, or ui_only", p.Runtime)
	}
	if p.Runtime == "wasm" {
		rel, err := CleanRelativePath(p.Entry)
		if err != nil || !strings.HasSuffix(strings.ToLower(rel), ".wasm") {
			return fmt.Errorf("wasm plugin entry %q must be a relative .wasm path", p.Entry)
		}
		if hasFile != nil && !hasFile(rel) {
			return fmt.Errorf("wasm entry %q is missing from the package", rel)
		}
	}
	if p.Runtime == "http" && !validHTTPSURL(p.Entry) {
		return fmt.Errorf("http plugin entry %q must be an https URL", p.Entry)
	}
	if len(p.Events) > MaxEvents {
		return fmt.Errorf("at most %d plugin events allowed", MaxEvents)
	}
	if len(p.CallflowSteps) > MaxCallflowSteps {
		return fmt.Errorf("at most %d callflow_steps allowed", MaxCallflowSteps)
	}
	if len(p.AllowedHosts) > MaxAllowedHosts {
		return fmt.Errorf("at most %d allowed_hosts allowed", MaxAllowedHosts)
	}
	if len(p.ConfigSchema) > 0 && !json.Valid(p.ConfigSchema) {
		return errors.New("plugin config_schema is not valid JSON")
	}
	return nil
}

func validateRadius(label, val string) error {
	if val == "" {
		return nil
	}
	if !reSafeLen.MatchString(val) {
		return fmt.Errorf("%s %q must be 0 or a px/rem value", label, val)
	}
	switch {
	case strings.HasSuffix(val, "px"):
		n, err := strconv.ParseFloat(strings.TrimSuffix(val, "px"), 64)
		if err != nil || n < 0 || n > 24 {
			return fmt.Errorf("%s %q must be between 0px and 24px", label, val)
		}
	case strings.HasSuffix(val, "rem"):
		n, err := strconv.ParseFloat(strings.TrimSuffix(val, "rem"), 64)
		if err != nil || n < 0 || n > 1.5 {
			return fmt.Errorf("%s %q must be between 0rem and 1.5rem", label, val)
		}
	}
	return nil
}

// CleanRelativePath validates a relative forward-slash package path and
// rejects traversal, absolute paths, backslashes, and control characters.
func CleanRelativePath(raw string) (string, error) {
	if raw == "" {
		return "", errors.New("empty path")
	}
	if strings.ContainsRune(raw, '\\') || strings.ContainsFunc(raw, unicode.IsControl) {
		return "", fmt.Errorf("invalid path %q", raw)
	}
	if strings.HasPrefix(raw, "/") || strings.Contains(raw, ":") {
		return "", fmt.Errorf("path %q must be relative", raw)
	}
	cleaned := path.Clean(raw)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
		return "", fmt.Errorf("path %q escapes package root", raw)
	}
	if cleaned != raw {
		return "", fmt.Errorf("path %q is not normalized", raw)
	}
	return cleaned, nil
}

func safeText(s string, minLen, maxLen int) bool {
	n := len([]rune(strings.TrimSpace(s)))
	if n < minLen || len([]rune(s)) > maxLen {
		return false
	}
	return !strings.ContainsFunc(s, unicode.IsControl)
}

func validHTTPSURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && u.Scheme == "https" && u.Host != "" && u.Hostname() != "" && u.User == nil && u.Fragment == ""
}

// checkNoDuplicateJSONKeys walks raw JSON tokens and refuses duplicate keys at
// any object nesting depth as well as trailing tokens.
func checkNoDuplicateJSONKeys(raw []byte) error {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	if err := checkJSONValue(dec); err != nil {
		return err
	}
	if _, err := dec.Token(); err == nil {
		return errors.New("unexpected trailing JSON data")
	}
	return nil
}

func checkJSONValue(dec *json.Decoder) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for dec.More() {
			kTok, err := dec.Token()
			if err != nil {
				return err
			}
			key, ok := kTok.(string)
			if !ok {
				return errors.New("JSON object key must be a string")
			}
			if seen[key] {
				return fmt.Errorf("duplicate JSON key %q", key)
			}
			seen[key] = true
			if err := checkJSONValue(dec); err != nil {
				return err
			}
		}
		_, err := dec.Token()
		return err
	case '[':
		for dec.More() {
			if err := checkJSONValue(dec); err != nil {
				return err
			}
		}
		_, err := dec.Token()
		return err
	}
	return nil
}

// CompareSemver compares two valid SemVer 2.0.0 version strings (ignoring build
// metadata). It returns -1 if a < b, 0 if a == b, and 1 if a > b.
func CompareSemver(a, b string) int {
	pa := parseSemver(a)
	pb := parseSemver(b)
	for i := range 3 {
		if pa.nums[i] < pb.nums[i] {
			return -1
		}
		if pa.nums[i] > pb.nums[i] {
			return 1
		}
	}
	if pa.pre == pb.pre {
		return 0
	}
	if pa.pre == "" {
		return 1
	}
	if pb.pre == "" {
		return -1
	}
	as := strings.Split(pa.pre, ".")
	bs := strings.Split(pb.pre, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		if as[i] == bs[i] {
			continue
		}
		an, aErr := strconv.Atoi(as[i])
		bn, bErr := strconv.Atoi(bs[i])
		switch {
		case aErr == nil && bErr == nil:
			if an < bn {
				return -1
			}
			return 1
		case aErr == nil:
			return -1
		case bErr == nil:
			return 1
		case as[i] < bs[i]:
			return -1
		default:
			return 1
		}
	}
	if len(as) < len(bs) {
		return -1
	}
	if len(as) > len(bs) {
		return 1
	}
	return 0
}

type semverParts struct {
	nums [3]int
	pre  string
}

func parseSemver(s string) semverParts {
	s, _, _ = strings.Cut(s, "+")
	core, pre, _ := strings.Cut(s, "-")
	fields := strings.Split(core, ".")
	var out semverParts
	out.pre = pre
	for i := 0; i < 3 && i < len(fields); i++ {
		out.nums[i], _ = strconv.Atoi(fields[i])
	}
	return out
}
