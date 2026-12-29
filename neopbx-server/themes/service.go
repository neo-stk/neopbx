package themes

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/branding"
	"github.com/neodeskapp/neopbx/neopbx-server/console/brandmail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/extkit"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// Service keeps resolved theme packages, department overrides, trusted keys,
// and policy cached in memory. Readers never block on database queries.
type Service struct {
	db    *store.DB
	brand *branding.Service

	mu          sync.RWMutex
	cur         snapshot
	lastChecked time.Time
	loadMu      sync.Mutex
}

type snapshot struct {
	revision       string
	brandRev       string
	activeID       int64
	activeMailLogo *mail.Inline
	packages       map[int64]Record
	sanitizedCSS   map[int64]string
	assets         map[int64]map[string]AssetMeta
	deptOverrides  map[int64]DepartmentOverride
	policy         Policy
	keys           []extkit.TrustedKey
}

// AssetMeta caches path and SHA-256 hash without holding raw binary blobs.
type AssetMeta struct {
	Path   string
	Kind   string
	SHA256 string
}

// New creates a theme service backed by db and coordinated with brand.
func New(db *store.DB, brand *branding.Service) *Service {
	return &Service{
		db:    db,
		brand: brand,
		cur: snapshot{
			packages:      map[int64]Record{},
			sanitizedCSS:  map[int64]string{},
			assets:        map[int64]map[string]AssetMeta{},
			deptOverrides: map[int64]DepartmentOverride{},
		},
	}
}

// SeedBuiltins installs embedded demo themes once, inactive by default. If an
// admin later uninstalls one, KeySeededDemos keeps it from coming back.
func (s *Service) SeedBuiltins(ctx context.Context, now time.Time) error {
	if s.db == nil {
		return nil
	}
	var seededRaw string
	err := s.db.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, KeySeededDemos).Scan(&seededRaw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	seeded := map[string]bool{}
	for _, id := range strings.Split(seededRaw, ",") {
		if id = strings.TrimSpace(id); id != "" {
			seeded[id] = true
		}
	}
	if seeded["org.neopbx.theme.slate-cyan"] {
		return nil
	}
	b, _, err := extkit.SlateCyanBundle()
	if err != nil {
		return err
	}
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		if _, found, err := GetByPackageID(ctx, tx, b.Manifest.ID); err != nil {
			return err
		} else if !found {
			if _, err := SaveBundle(ctx, tx, b, SourceBuiltin, "", extkit.VerifyResult{}, nil, now); err != nil {
				return err
			}
		}
		seeded[b.Manifest.ID] = true
		list := make([]string, 0, len(seeded))
		for id := range seeded {
			list = append(list, id)
		}
		sort.Strings(list)
		return branding.SetConfig(ctx, tx, KeySeededDemos, strings.Join(list, ","), now)
	})
	return err
}

// Load reloads all theme packages, overrides, policy, and trusted keys from DB.
func (s *Service) Load(ctx context.Context) error {
	if s.db == nil {
		return nil
	}
	s.loadMu.Lock()
	defer s.loadMu.Unlock()

	activeID, err := ReadActivePackageID(ctx, s.db)
	if err != nil {
		return err
	}
	rev, err := ReadRevision(ctx, s.db)
	if err != nil {
		return err
	}
	policy, err := ReadPolicy(ctx, s.db)
	if err != nil {
		return err
	}
	list, err := List(ctx, s.db)
	if err != nil {
		return err
	}
	pkgs := make(map[int64]Record, len(list))
	sanitized := make(map[int64]string, len(list))
	assets := make(map[int64]map[string]AssetMeta, len(list))
	for _, r := range list {
		pkgs[r.ID] = r
		if r.CustomCSS != "" {
			cleaned, err := extkit.SanitizeThemeCSS(r.CustomCSS)
			if err != nil {
				logging.Logf("themes", "WARN: skipping custom CSS of theme %s (%d): %v", r.PackageID, r.ID, err)
			} else {
				sanitized[r.ID] = cleaned
			}
		}
		rows, err := s.db.Query(ctx, `SELECT path, kind, sha256 FROM theme_package_assets WHERE theme_id = ?`, r.ID)
		if err != nil {
			return err
		}
		m := map[string]AssetMeta{}
		for rows.Next() {
			var a AssetMeta
			if err := rows.Scan(&a.Path, &a.Kind, &a.SHA256); err != nil {
				_ = rows.Close()
				return err
			}
			m[a.Path] = a
		}
		_ = rows.Close()
		assets[r.ID] = m
	}
	ovs, err := ListDepartmentOverrides(ctx, s.db)
	if err != nil {
		return err
	}
	deptMap := make(map[int64]DepartmentOverride, len(ovs))
	for _, o := range ovs {
		deptMap[o.DepartmentID] = o
	}
	keyRecs, err := ListTrustedKeys(ctx, s.db)
	if err != nil {
		return err
	}
	keys := make([]extkit.TrustedKey, 0, len(keyRecs))
	for _, kr := range keyRecs {
		if pub, err := extkit.ParsePublicKey(kr.PublicKey); err == nil {
			keys = append(keys, extkit.TrustedKey{KeyID: kr.KeyID, Name: kr.Name, PublicKey: pub})
		}
	}

	var activeMailLogo *mail.Inline
	if activeID > 0 {
		if rec, ok := pkgs[activeID]; ok && rec.Manifest.Theme != nil && rec.Manifest.Theme.Assets.MailLogo != "" {
			if a, found, err := GetAsset(ctx, s.db, activeID, rec.Manifest.Theme.Assets.MailLogo); err == nil && found &&
				(a.ContentType == "image/png" || a.ContentType == "image/jpeg") && len(a.Data) > 0 {
				activeMailLogo = &mail.Inline{
					ContentID:   brandmail.LogoCID,
					ContentType: a.ContentType,
					Name:        path.Base(a.Path),
					Data:        a.Data,
				}
			}
		}
	}

	brandRev := ""
	if s.brand != nil {
		brandRev = s.brand.State().Revision
	}
	snap := snapshot{
		revision:       rev,
		brandRev:       brandRev,
		activeID:       activeID,
		activeMailLogo: activeMailLogo,
		packages:       pkgs,
		sanitizedCSS:   sanitized,
		assets:         assets,
		deptOverrides:  deptMap,
		policy:         policy,
		keys:           keys,
	}
	s.mu.Lock()
	s.cur = snap
	s.lastChecked = time.Now()
	s.mu.Unlock()
	return nil
}

// RefreshIfChanged reloads when a local command (neopbx-server theme reset)
// bumped branding.theme_revision. Checks at most once every 5 seconds.
func (s *Service) RefreshIfChanged(ctx context.Context) {
	if s.db == nil {
		return
	}
	s.mu.RLock()
	tooSoon := time.Since(s.lastChecked) < 5*time.Second
	knownRev := s.cur.revision
	s.mu.RUnlock()
	if tooSoon {
		return
	}
	rev, err := ReadRevision(ctx, s.db)
	if err != nil {
		return
	}
	if rev != knownRev {
		_ = s.Load(ctx)
		if s.brand != nil {
			_ = s.brand.Load(ctx)
		}
		return
	}
	s.mu.Lock()
	s.lastChecked = time.Now()
	s.mu.Unlock()
}

// HasDepartmentOverrides reports whether any department override exists.
func (s *Service) HasDepartmentOverrides() bool {
	if s == nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.cur.deptOverrides) > 0
}

// ActivePackageID returns the server-wide active theme package ID, or 0.
func (s *Service) ActivePackageID() int64 {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cur.activeID
}

// Policy returns the current package trust policy.
func (s *Service) Policy() Policy {
	if s == nil {
		return Policy{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cur.policy
}

// TrustedKeys returns a copy of the trusted publisher Ed25519 keys.
func (s *Service) TrustedKeys() []extkit.TrustedKey {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]extkit.TrustedKey(nil), s.cur.keys...)
}

// Resolved holds the effective theme view for a request (server-wide before
// sign-in, optional department override after sign-in).
type Resolved struct {
	Active         extkit.ActiveTheme
	CSS            string
	DepartmentUsed bool
}

// CanReadAsset reports whether a request may read an asset belonging to
// themeID and whether the asset is part of the public server-wide theme.
func (s *Service) CanReadAsset(ctx context.Context, themeID, accountID int64, canManage bool) (allowed bool, isPublic bool) {
	if s == nil || themeID <= 0 {
		return false, false
	}
	s.mu.RLock()
	activeID := s.cur.activeID
	hasOverrides := len(s.cur.deptOverrides) > 0
	s.mu.RUnlock()
	if activeID == themeID {
		return true, true
	}
	if canManage {
		return true, false
	}
	if accountID > 0 && hasOverrides {
		if deptID := s.PrimaryDepartmentID(ctx, accountID); deptID > 0 {
			s.mu.RLock()
			ov, ok := s.cur.deptOverrides[deptID]
			s.mu.RUnlock()
			if ok && ov.ThemePackageID == themeID {
				return true, false
			}
		}
	}
	return false, false
}

// ResolveFor computes the active theme payload and stylesheet for deptID
// (0 means unauthenticated / sign-in page, always server-wide). safe forces
// the built-in default palette with zero custom CSS.
func (s *Service) ResolveFor(deptID int64, safe bool) Resolved {
	brandState := branding.State{Settings: branding.Settings{ThemeMode: "system"}}
	var basePal branding.Palettes
	if s.brand != nil {
		brandState = s.brand.State()
		basePal = s.brand.Base()
	}
	if safe {
		rev := "safe"
		return Resolved{
			Active: extkit.ActiveTheme{
				Source:     "builtin",
				Scope:      "server",
				Name:       branding.DefaultAppName,
				Revision:   rev,
				AppName:    branding.DefaultAppName,
				ThemeMode:  "system",
				Palettes:   basePal,
				Assets:     extkit.ActiveThemeAssets{FaviconURL: "/branding/favicon.svg"},
				CSSURL:     "/css/branding.css?safe=1",
				SafeCSSURL: "/css/branding.css?safe=1",
			},
			CSS: branding.CSS(basePal),
		}
	}

	s.mu.RLock()
	snap := s.cur
	s.mu.RUnlock()

	var rec Record
	var hasPkg bool
	scope := "server"
	var ov DepartmentOverride
	var hasOv bool
	if deptID > 0 {
		ov, hasOv = snap.deptOverrides[deptID]
		if hasOv && ov.ThemePackageID > 0 {
			if p, ok := snap.packages[ov.ThemePackageID]; ok && p.Manifest.Theme != nil {
				rec, hasPkg = p, true
				scope = "department"
			}
		}
	}
	if !hasPkg && snap.activeID > 0 {
		if p, ok := snap.packages[snap.activeID]; ok && p.Manifest.Theme != nil {
			rec, hasPkg = p, true
		}
	}

	appName := brandState.Settings.ShownAppName()
	appDesc := brandState.Settings.AppDescription
	footer := brandState.Settings.FooterText
	mode := brandState.Settings.ShownThemeMode()
	assets := extkit.ActiveThemeAssets{
		LogoURL:     brandState.FileURL(branding.KindLogo),
		LogoDarkURL: brandState.FileURL(branding.KindLogoDark),
		FaviconURL:  "/branding/favicon.svg",
	}

	if !hasPkg {
		pal := brandState.Palettes
		source := "builtin"
		if brandState.Settings.ThemeID != 0 {
			source = "custom"
		}
		if hasOv && deptID > 0 {
			scope = "department"
			if branding.ValidThemeMode(ov.ThemeMode) {
				mode = ov.ThemeMode
			}
			pal = applyAccentsIfValid(pal, ov.AccentLight, ov.AccentDark)
			rev := combineRev(brandState.Revision, snap.revision, deptID, ov)
			return Resolved{
				Active: extkit.ActiveTheme{
					Source:         source,
					Scope:          scope,
					DepartmentID:   deptIDStr(deptID, hasOv),
					Name:           appName,
					Revision:       rev,
					AppName:        appName,
					AppDescription: appDesc,
					FooterText:     footer,
					ThemeMode:      mode,
					Palettes:       pal,
					Assets:         assets,
					CSSURL:         "/css/branding.css?v=" + rev,
					SafeCSSURL:     "/css/branding.css?safe=1",
				},
				CSS:            branding.CSS(pal),
				DepartmentUsed: true,
			}
		}
		return Resolved{
			Active: extkit.ActiveTheme{
				Source:         source,
				Scope:          "server",
				Name:           appName,
				Revision:       brandState.Revision,
				AppName:        appName,
				AppDescription: appDesc,
				FooterText:     footer,
				ThemeMode:      mode,
				Palettes:       pal,
				Assets:         assets,
				CSSURL:         "/css/branding.css?v=" + brandState.Revision,
				SafeCSSURL:     "/css/branding.css?safe=1",
			},
			CSS:            branding.CSS(pal),
			DepartmentUsed: false,
		}
	}

	spec := *rec.Manifest.Theme
	if spec.AppName != "" && brandState.Settings.AppName == "" {
		appName = spec.AppName
	}
	if spec.AppDescription != "" && appDesc == "" {
		appDesc = spec.AppDescription
	}
	if spec.FooterText != "" && footer == "" {
		footer = spec.FooterText
	}
	if spec.DefaultMode != "" && brandState.Settings.ThemeMode == "" {
		mode = spec.DefaultMode
	}
	if hasOv && deptID > 0 {
		if branding.ValidThemeMode(ov.ThemeMode) {
			mode = ov.ThemeMode
		}
		if ov.AccentLight != "" || ov.AccentDark != "" {
			light := spec.Tokens.Light.Palette.Clone()
			dark := spec.Tokens.Dark.Palette.Clone()
			if ov.AccentLight != "" && branding.IsHexColor(ov.AccentLight) {
				light["accentBlue"] = ov.AccentLight
			}
			if ov.AccentDark != "" && branding.IsHexColor(ov.AccentDark) {
				dark["accentBlue"] = ov.AccentDark
			}
			cand := branding.Palettes{Light: light.Derive(false), Dark: dark.Derive(true)}
			if len(branding.CheckBoth(cand)) == 0 {
				spec.Tokens.Light.Palette = light
				spec.Tokens.Dark.Palette = dark
			}
		}
	}

	meta := snap.assets[rec.ID]
	assetURL := func(rel string) string {
		am, ok := meta[rel]
		if !ok || len(am.SHA256) < 12 {
			return ""
		}
		return fmt.Sprintf("/themes/%d/asset?path=%s&v=%s", rec.ID, url.QueryEscape(rel), am.SHA256[:12])
	}
	if assets.LogoURL == "" && spec.Assets.Logo != "" {
		assets.LogoURL = assetURL(spec.Assets.Logo)
	}
	if assets.LogoDarkURL == "" && spec.Assets.LogoDark != "" {
		assets.LogoDarkURL = assetURL(spec.Assets.LogoDark)
	}
	if _, ok := brandState.Files[branding.KindFavicon]; !ok && spec.Assets.Favicon != "" {
		assets.FaviconURL = assetURL(spec.Assets.Favicon)
	}
	if spec.Assets.MailLogo != "" {
		assets.MailLogoURL = assetURL(spec.Assets.MailLogo)
	}
	var fonts []extkit.ActiveThemeFont
	for _, ff := range spec.FontFiles {
		if u := assetURL(ff.File); u != "" {
			fonts = append(fonts, extkit.ActiveThemeFont{Family: ff.Family, URL: u, Weight: ff.Weight, Style: ff.Style})
		}
	}

	rev := combineRev(brandState.Revision, rec.Revision+":"+snap.revision, deptID, ov)
	css := extkit.RenderCSS(spec, assetURL, snap.sanitizedCSS[rec.ID], true)
	return Resolved{
		Active: extkit.ActiveTheme{
			Source:         "package",
			Scope:          scope,
			DepartmentID:   deptIDStr(deptID, hasOv),
			PackageID:      rec.PackageID,
			Name:           rec.Name,
			Version:        rec.Version,
			Revision:       rev,
			AppName:        appName,
			AppDescription: appDesc,
			FooterText:     footer,
			ThemeMode:      mode,
			Palettes:       spec.Palettes(),
			Tokens:         &spec.Tokens,
			Caller:         spec.Caller,
			Mail:           spec.Mail,
			Widget:         spec.Widget,
			Assets:         assets,
			Fonts:          fonts,
			CSSURL:         "/css/branding.css?v=" + rev,
			SafeCSSURL:     "/css/branding.css?safe=1",
		},
		CSS:            css,
		DepartmentUsed: scope == "department",
	}
}

// MailTheme returns the active server-wide email theme overrides for brandmail.
// Returns the zero Theme when no theme package is active.
func (s *Service) MailTheme() brandmail.Theme {
	if s == nil {
		return brandmail.Theme{}
	}
	s.mu.RLock()
	logo := s.cur.activeMailLogo
	s.mu.RUnlock()

	res := s.ResolveFor(0, false)
	if res.Active.Source != "package" {
		return brandmail.Theme{}
	}
	pickButtonText := func(accent string) string {
		rw, okW := branding.ContrastRatio("#ffffff", accent)
		rd, okD := branding.ContrastRatio("#0b1a2e", accent)
		if okW && (!okD || rw >= rd) && rw >= 4.5 {
			return "#ffffff"
		}
		if okD {
			return "#0b1a2e"
		}
		return "#ffffff"
	}
	lp := res.Active.Palettes.Light
	dp := res.Active.Palettes.Dark
	out := brandmail.Theme{
		AppName: res.Active.AppName,
		Light: brandmail.Palette{
			PageBg:     lp["bgPrimary"],
			Ink:        lp["textPrimary"],
			Muted:      lp["textSecondary"],
			Rule:       lp["borderSecondary"],
			Accent:     lp["accentBlue"],
			ButtonText: pickButtonText(lp["accentBlue"]),
		},
		Dark: brandmail.Palette{
			PageBg:     dp["bgPrimary"],
			Ink:        dp["textPrimary"],
			Muted:      dp["textSecondary"],
			Rule:       dp["borderSecondary"],
			Accent:     dp["accentBlue"],
			ButtonText: pickButtonText(dp["accentBlue"]),
		},
		Logo: logo,
	}
	if res.Active.Tokens != nil {
		out.Font = res.Active.Tokens.Light.Fonts.Sans
		out.Radius = res.Active.Tokens.Light.Radius
	}
	if res.Active.Mail != nil {
		overlayMail := func(dst *brandmail.Palette, src extkit.MailTokens) {
			if src.PageBg != "" {
				dst.PageBg = src.PageBg
			}
			if src.Ink != "" {
				dst.Ink = src.Ink
			}
			if src.Muted != "" {
				dst.Muted = src.Muted
			}
			if src.Rule != "" {
				dst.Rule = src.Rule
			}
			if src.Accent != "" {
				dst.Accent = src.Accent
				if src.ButtonText == "" {
					dst.ButtonText = pickButtonText(src.Accent)
				}
			}
			if src.ButtonText != "" {
				dst.ButtonText = src.ButtonText
			}
		}
		overlayMail(&out.Light, res.Active.Mail.Light)
		overlayMail(&out.Dark, res.Active.Mail.Dark)
		if res.Active.Mail.Light.Font != "" {
			out.Font = res.Active.Mail.Light.Font
		}
		if res.Active.Mail.Light.Radius != "" {
			out.Radius = res.Active.Mail.Light.Radius
		}
	}
	return out
}

// WidgetTheme returns the resolved live-chat widget theme overrides for deptID.
// Returns nil when no theme package applies.
func (s *Service) WidgetTheme(deptID int64) *widget.WidgetTheme {
	if s == nil {
		return nil
	}
	res := s.ResolveFor(deptID, false)
	if res.Active.Source != "package" {
		return nil
	}
	lp := res.Active.Palettes.Light
	dp := res.Active.Palettes.Dark
	out := &widget.WidgetTheme{
		Accent:       lp["accentBlue"],
		SurfaceLight: lp["bgPrimary"],
		SurfaceDark:  dp["bgPrimary"],
		TextLight:    lp["textPrimary"],
		TextDark:     dp["textPrimary"],
	}
	if res.Active.Tokens != nil && res.Active.Tokens.Light.Radius != "" {
		out.Radius = res.Active.Tokens.Light.Radius
	}
	if w := res.Active.Widget; w != nil {
		if w.Accent != "" {
			out.Accent = w.Accent
		}
		if w.SurfaceLight != "" {
			out.SurfaceLight = w.SurfaceLight
		}
		if w.SurfaceDark != "" {
			out.SurfaceDark = w.SurfaceDark
		}
		if w.TextLight != "" {
			out.TextLight = w.TextLight
		}
		if w.TextDark != "" {
			out.TextDark = w.TextDark
		}
		if w.Radius != "" {
			out.Radius = w.Radius
		}
	}
	return out
}

// PrimaryDepartmentID returns the department to resolve a signed-in user's
// theme from (their lowest membership ID that has an override, else 0).
func (s *Service) PrimaryDepartmentID(ctx context.Context, accountID int64) int64 {
	if s == nil || s.db == nil || accountID <= 0 || !s.HasDepartmentOverrides() {
		return 0
	}
	s.mu.RLock()
	ovs := s.cur.deptOverrides
	s.mu.RUnlock()
	rows, err := s.db.Query(ctx, `SELECT department_id FROM memberships WHERE account_id = ? ORDER BY department_id`, accountID)
	if err != nil {
		return 0
	}
	defer rows.Close()
	for rows.Next() {
		var deptID int64
		if err := rows.Scan(&deptID); err == nil {
			if _, ok := ovs[deptID]; ok {
				return deptID
			}
		}
	}
	return 0
}

func applyAccentsIfValid(base branding.Palettes, light, dark string) branding.Palettes {
	cand := branding.Palettes{
		Light: base.Light.WithAccent(light, false),
		Dark:  base.Dark.WithAccent(dark, true),
	}
	if len(branding.CheckBoth(cand)) > 0 {
		return base
	}
	return cand
}

func deptIDStr(id int64, ok bool) string {
	if !ok || id <= 0 {
		return ""
	}
	return fmt.Sprintf("%d", id)
}

func combineRev(brandRev, themeRev string, deptID int64, ov DepartmentOverride) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s|%s|%d|%d|%s|%s|%s", brandRev, themeRev, deptID, ov.ThemePackageID, ov.ThemeMode, ov.AccentLight, ov.AccentDark)
	return hex.EncodeToString(h.Sum(nil))[:12]
}

// memFS is a tiny read-only fs.FS over a map of relative paths to bytes.
type memFS map[string][]byte

func mapFS(m map[string][]byte) fs.FS { return memFS(m) }

func (m memFS) Open(name string) (fs.File, error) {
	if name == "." {
		return &memDir{files: m}, nil
	}
	data, ok := m[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return &memFile{name: name, r: bytes.NewReader(data), size: int64(len(data))}, nil
}

func (m memFS) ReadDir(name string) ([]fs.DirEntry, error) {
	prefix := ""
	if name != "." && name != "" {
		prefix = name + "/"
	}
	seen := map[string]bool{}
	var out []fs.DirEntry
	for k := range m {
		if !strings.HasPrefix(k, prefix) {
			continue
		}
		rest := strings.TrimPrefix(k, prefix)
		part, isDir := rest, false
		if idx := strings.IndexByte(rest, '/'); idx >= 0 {
			part, isDir = rest[:idx], true
		}
		if seen[part] {
			continue
		}
		seen[part] = true
		out = append(out, memEntry{name: part, dir: isDir, size: int64(len(m[k]))})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out, nil
}

type memDir struct{ files memFS }

func (d *memDir) Stat() (fs.FileInfo, error) { return memEntry{name: ".", dir: true}, nil }
func (d *memDir) Read([]byte) (int, error)   { return 0, io.EOF }
func (d *memDir) Close() error               { return nil }
func (d *memDir) ReadDir(n int) ([]fs.DirEntry, error) {
	return d.files.ReadDir(".")
}

type memFile struct {
	name string
	r    *bytes.Reader
	size int64
}

func (f *memFile) Stat() (fs.FileInfo, error) { return memEntry{name: f.name, size: f.size}, nil }
func (f *memFile) Read(p []byte) (int, error) { return f.r.Read(p) }
func (f *memFile) Close() error               { return nil }

type memEntry struct {
	name string
	dir  bool
	size int64
}

func (e memEntry) Name() string { return e.name }
func (e memEntry) Size() int64  { return e.size }
func (e memEntry) Mode() fs.FileMode {
	if e.dir {
		return fs.ModeDir | 0o755
	}
	return 0o644
}
func (e memEntry) ModTime() time.Time         { return time.Time{} }
func (e memEntry) IsDir() bool                { return e.dir }
func (e memEntry) Sys() any                   { return nil }
func (e memEntry) Type() fs.FileMode          { return e.Mode().Type() }
func (e memEntry) Info() (fs.FileInfo, error) { return e, nil }
