// Package themes holds the HTTP routes for theme packages, department theme
// overrides, signed directory feeds, trusted publisher Ed25519 keys, and the
// package signature policy.
package themes

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/branding"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/extkit"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	themestore "github.com/neodeskapp/neopbx/neopbx-server/themes"
)

const (
	// PermissionManage allows installing, activating, exporting, and removing
	// server-wide theme packages, directories, trusted keys, and policy.
	PermissionManage = "theme.manage"
	// PermissionDepartment allows choosing a department's post-sign-in theme.
	PermissionDepartment = "theme.department"

	assetCSP = "default-src 'none'; style-src 'unsafe-inline'; sandbox"
)

type handlers struct {
	d         *kit.Deps
	a         *authn.Service
	brand     *branding.Service
	svc       *themestore.Service
	fetchOpts extkit.FetchOptions
}

// Register adds all theme package, department theme, and extension trust routes.
func Register(d *kit.Deps, a *authn.Service, brand *branding.Service, svc *themestore.Service, fetchOpts extkit.FetchOptions) {
	h := &handlers{d: d, a: a, brand: brand, svc: svc, fetchOpts: fetchOpts}
	manage := d.RequirePermission(PermissionManage)
	deptPerm := d.RequirePermission(PermissionDepartment)
	step := a.StepUpForSessions

	// Public or optional-auth active theme contract and validated theme assets.
	d.Router.Get("/api/theme/active", h.activeTheme)
	d.Router.Get("/themes/{id}/asset", h.asset)

	// Installed theme packages.
	d.Router.Get("/api/themes", h.listThemes, d.RequireAuth)
	d.Router.Get("/api/themes/{id}", h.getTheme, d.RequireAuth)
	d.Router.Post("/api/themes/upload", h.uploadTheme, manage, step, kit.Upload(extkit.MaxArchiveBytes+64<<10))
	d.Router.Post("/api/themes/install-url", h.installURL, manage, step)
	d.Router.Post("/api/themes/install-directory", h.installDirectory, manage, step)
	d.Router.Post("/api/themes/{id}/activate", h.activateTheme, manage, step)
	d.Router.Post("/api/themes/reset", h.resetTheme, manage, step)
	d.Router.Get("/api/themes/{id}/export", h.exportTheme, manage)
	d.Router.Delete("/api/themes/{id}", h.deleteTheme, manage, step)

	// Per-department theme overrides (applied strictly after sign-in).
	d.Router.Get("/api/departments/{id}/theme", h.getDepartmentTheme, deptPerm)
	d.Router.Put("/api/departments/{id}/theme", h.setDepartmentTheme, deptPerm, step)
	d.Router.Delete("/api/departments/{id}/theme", h.clearDepartmentTheme, deptPerm, step)

	// Shared package trust policy, directory feeds, and Ed25519 publisher keys.
	d.Router.Get("/api/packages/policy", h.getPolicy, manage)
	d.Router.Patch("/api/packages/policy", h.savePolicy, manage, step)
	d.Router.Get("/api/packages/directories", h.listDirectories, manage)
	d.Router.Post("/api/packages/directories", h.addDirectory, manage, step)
	d.Router.Delete("/api/packages/directories/{id}", h.deleteDirectory, manage, step)
	d.Router.Get("/api/packages/directories/{id}/catalog", h.directoryCatalog, manage)
	d.Router.Get("/api/packages/keys", h.listKeys, manage)
	d.Router.Post("/api/packages/keys", h.addKey, manage, step)
	d.Router.Delete("/api/packages/keys/{id}", h.deleteKey, manage, step)
	d.Router.Get("/api/packages/signers", h.listPackageSigners, manage)
	d.Router.Delete("/api/packages/signers/{package_id}", h.liftPackageSigner, manage, step)
}

func (h *handlers) now() time.Time {
	if h.a != nil {
		return h.a.Now()
	}
	return time.Now()
}

func (h *handlers) reload(ctx context.Context) {
	if err := h.svc.Load(ctx); err != nil {
		logging.Logf("themes", "ERROR: reload themes: %v", err)
	}
	if h.brand != nil {
		if err := h.brand.Load(ctx); err != nil {
			logging.Logf("branding", "ERROR: reload branding: %v", err)
		}
	}
}

func actorAccountID(r *http.Request) *int64 {
	if p := authn.From(r); p != nil {
		id := p.Account.ID
		return &id
	}
	return nil
}

func canListThemes(g *access.Grants) bool {
	if g == nil {
		return false
	}
	if g.HasSystem(PermissionManage) || g.Has(PermissionDepartment) {
		return true
	}
	for d := range g.Memberships() {
		if g.HasIn(PermissionDepartment, d) {
			return true
		}
	}
	return false
}

// themeSummary is the API view of an installed theme package.
type themeSummary struct {
	ID                     string           `json:"id"`
	PackageID              string           `json:"package_id"`
	Name                   string           `json:"name"`
	Version                string           `json:"version"`
	Description            string           `json:"description"`
	Author                 string           `json:"author"`
	License                string           `json:"license"`
	Signed                 bool             `json:"signed"`
	Verified               bool             `json:"verified"`
	SignerKeyID            string           `json:"signer_key_id"`
	SourceKind             string           `json:"source_kind"`
	Active                 bool             `json:"active"`
	DepartmentConfigurable bool             `json:"department_configurable"`
	HasCustomCSS           bool             `json:"has_custom_css"`
	Revision               string           `json:"revision"`
	LightSwatches          []string         `json:"light_swatches"`
	DarkSwatches           []string         `json:"dark_swatches"`
	Manifest               *extkit.Manifest `json:"manifest,omitempty"`
	CreatedAt              httpx.Time       `json:"created_at"`
	UpdatedAt              httpx.Time       `json:"updated_at"`
}

func (h *handlers) summaryOf(rec themestore.Record, includeManifest bool) themeSummary {
	verified := false
	if rec.Signed && rec.SignerKeyID != "" {
		for _, k := range h.svc.TrustedKeys() {
			if k.KeyID == rec.SignerKeyID {
				verified = true
				break
			}
		}
	}
	var lightSwatches, darkSwatches []string
	if rec.Manifest.Theme != nil {
		lp := rec.Manifest.Theme.Tokens.Light.Palette
		dp := rec.Manifest.Theme.Tokens.Dark.Palette
		lightSwatches = []string{lp["bgPrimary"], lp["bgSecondary"], lp["accentBlue"], lp["textPrimary"]}
		darkSwatches = []string{dp["bgPrimary"], dp["bgSecondary"], dp["accentBlue"], dp["textPrimary"]}
	}
	s := themeSummary{
		ID:                     routeutil.IDText(rec.ID),
		PackageID:              rec.PackageID,
		Name:                   rec.Name,
		Version:                rec.Version,
		Description:            rec.Description,
		Author:                 rec.Author,
		License:                rec.License,
		Signed:                 rec.Signed,
		Verified:               verified,
		SignerKeyID:            rec.SignerKeyID,
		SourceKind:             rec.SourceKind,
		Active:                 h.svc.ActivePackageID() == rec.ID,
		DepartmentConfigurable: rec.Manifest.DepartmentConfigurable,
		HasCustomCSS:           rec.CustomCSS != "",
		Revision:               rec.Revision,
		LightSwatches:          lightSwatches,
		DarkSwatches:           darkSwatches,
		CreatedAt:              rec.CreatedAt,
		UpdatedAt:              rec.UpdatedAt,
	}
	if includeManifest {
		m := rec.Manifest
		s.Manifest = &m
	}
	return s
}

func (h *handlers) activeTheme(w http.ResponseWriter, r *http.Request) {
	h.svc.RefreshIfChanged(r.Context())
	safe := r.URL.Query().Get("safe") == "1"
	deptID := int64(0)
	if !safe {
		if p := authn.From(r); p != nil {
			deptID = h.svc.PrimaryDepartmentID(r.Context(), p.Account.ID)
		}
	}
	res := h.svc.ResolveFor(deptID, safe)
	if h.svc.HasDepartmentOverrides() || deptID > 0 {
		w.Header().Set("Cache-Control", "private, no-cache")
		httpx.AddVary(w.Header(), "Cookie")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	kit.OK(w, r, res.Active)
}

func (h *handlers) asset(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ParseID(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	rel, err := extkit.CleanRelativePath(r.URL.Query().Get("path"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	g := authn.Grants(r)
	canManage := g != nil && g.HasSystem(PermissionManage)
	var accountID int64
	if p := authn.From(r); p != nil {
		accountID = p.Account.ID
	}
	allowed, isPublic := h.svc.CanReadAsset(r.Context(), id, accountID, canManage)
	if !allowed {
		http.NotFound(w, r)
		return
	}
	a, found, err := themestore.GetAsset(r.Context(), h.d.Store, id, rel)
	if err != nil || !found {
		http.NotFound(w, r)
		return
	}
	etag := `"` + a.SHA256[:16] + `"`
	w.Header().Set("Content-Type", a.ContentType)
	w.Header().Set("ETag", etag)
	if a.Kind != "font" {
		w.Header().Set("Content-Security-Policy", assetCSP)
	}
	if !isPublic {
		w.Header().Set("Cache-Control", "private, no-cache")
		httpx.AddVary(w.Header(), "Cookie")
	} else if v := r.URL.Query().Get("v"); v != "" && strings.HasPrefix(a.SHA256, v) && len(v) >= 12 {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if matchETag(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write(a.Data)
}

func matchETag(r *http.Request, etag string) bool {
	for _, v := range strings.Split(r.Header.Get("If-None-Match"), ",") {
		if v = strings.TrimSpace(v); v == etag || v == "W/"+etag || v == "*" {
			return true
		}
	}
	return false
}

func (h *handlers) listThemes(w http.ResponseWriter, r *http.Request) {
	if !canListThemes(authn.Grants(r)) {
		routeutil.Forbidden(w, r, PermissionDepartment)
		return
	}
	list, err := themestore.List(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "list themes", err)
		return
	}
	out := make([]themeSummary, 0, len(list))
	for _, rec := range list {
		out = append(out, h.summaryOf(rec, false))
	}
	kit.OK(w, r, map[string]any{"items": out, "total": len(out)})
}

func (h *handlers) getTheme(w http.ResponseWriter, r *http.Request) {
	if !canListThemes(authn.Grants(r)) {
		routeutil.Forbidden(w, r, PermissionDepartment)
		return
	}
	id, ok := routeutil.ID(w, r, "id", "api_errors.theme_not_found", "theme_not_found")
	if !ok {
		return
	}
	rec, found, err := themestore.Get(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "get theme", err)
		return
	}
	if !found {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.theme_not_found", "theme_not_found")
		return
	}
	kit.OK(w, r, h.summaryOf(rec, true))
}

type signerSummary struct {
	Signed         bool   `json:"signed"`
	KeyID          string `json:"key_id,omitempty"`
	Name           string `json:"name,omitempty"`
	KeyFingerprint string `json:"key_fingerprint,omitempty"`
}

func isOwnerSession(r *http.Request) bool {
	if !signinsettings.IsOwner(r) {
		return false
	}
	p := authn.From(r)
	return p != nil && p.Token == nil && p.Impersonator == nil && (p.Session != nil || p.App != nil)
}

type installConflict struct {
	PackageID      string        `json:"package_id"`
	PackageName    string        `json:"package_name"`
	CurrentVersion string        `json:"current_version"`
	NextVersion    string        `json:"next_version"`
	NextSHA256     string        `json:"next_sha256"`
	CurrentSigner  signerSummary `json:"current_signer"`
	NextSigner     signerSummary `json:"next_signer"`
	Unsigned       bool          `json:"unsigned,omitempty"`
	SignerChanged  bool          `json:"signer_changed"`
	Downgrade      bool          `json:"downgrade"`
	RequiresOwner  bool          `json:"requires_owner"`
}

type installConflictResponse struct {
	Success  bool            `json:"success"`
	Error    string          `json:"error"`
	Code     string          `json:"code"`
	Conflict installConflict `json:"conflict"`
}

type installConflictErr struct {
	code     string
	message  string
	conflict installConflict
}

func (e *installConflictErr) Error() string { return e.message }

var (
	errOwnerOnly      = errors.New("owner_only_setting")
	errBuiltinReplace = errors.New("theme_builtin_replace_forbidden")
)

func lookupSigner(keys []extkit.TrustedKey, signed bool, keyID, fallbackName string) signerSummary {
	if !signed {
		return signerSummary{Signed: false}
	}
	out := signerSummary{Signed: true, KeyID: keyID, Name: fallbackName}
	for _, k := range keys {
		if k.KeyID == keyID {
			if out.Name == "" {
				out.Name = k.Name
			}
			out.KeyFingerprint = extkit.ShortKeyFingerprint(k.PublicKey)
			break
		}
	}
	return out
}

func (h *handlers) installArchive(w http.ResponseWriter, r *http.Request, raw []byte, sourceKind, sourceURL string, allowUnsigned, allowDowngrade, allowSignerChange, requireVerified bool, expectedSHA256 string, extraKeys []extkit.TrustedKey) {
	expectedSHA256 = strings.TrimSpace(expectedSHA256)
	isRemote := sourceKind == themestore.SourceURL || sourceKind == themestore.SourceDirectory
	if isRemote && (allowUnsigned || allowDowngrade || allowSignerChange) && expectedSHA256 == "" {
		kit.FailCode(w, r, http.StatusUnprocessableEntity, "Confirming a remote install requires the SHA-256 digest shown in the confirmation prompt.", "theme_digest_required")
		return
	}
	if expectedSHA256 != "" {
		if err := extkit.CheckArchiveSHA256(raw, expectedSHA256); err != nil {
			kit.FailCode(w, r, http.StatusConflict, "The downloaded package differs from the one shown in the confirmation prompt. Review the package and try again.", "theme_digest_mismatch")
			return
		}
	}
	keys := append(extkit.OfficialTrustedKeys(), h.svc.TrustedKeys()...)
	keys = append(keys, extraKeys...)
	vr, err := extkit.VerifyBundleRaw(raw, keys)
	if err != nil {
		kit.FailCode(w, r, http.StatusBadRequest, err.Error(), "theme_package_invalid")
		return
	}
	b, err := extkit.OpenZip(raw)
	if err != nil {
		kit.FailCode(w, r, http.StatusBadRequest, err.Error(), "theme_package_invalid")
		return
	}
	if b.Manifest.Kind != extkit.KindTheme {
		kit.FailCode(w, r, http.StatusBadRequest, "Package is not a theme package.", "theme_package_wrong_kind")
		return
	}
	if !b.Manifest.SupportsProduct(extkit.ProductNeoPBX) {
		kit.FailCode(w, r, http.StatusBadRequest, "Package does not target NeoPBX.", "theme_package_incompatible")
		return
	}
	if extkit.IsBuiltinPackageID(b.Manifest.ID) {
		kit.FailCode(w, r, http.StatusForbidden, "Built-in theme packages cannot be replaced.", "theme_builtin_replace_forbidden")
		return
	}
	if extkit.IsOfficialPackageID(b.Manifest.ID) && !(vr.Verified && vr.Official) {
		kit.FailCode(w, r, http.StatusForbidden, "Package IDs under org.neopbx. are reserved for official NeoPBX-signed packages.", "theme_official_prefix_reserved")
		return
	}
	policy := h.svc.Policy()
	if requireVerified {
		if !vr.Verified {
			reason := vr.Reason
			if reason == "" {
				reason = "unsigned"
			}
			kit.FailCode(w, r, http.StatusUnprocessableEntity, fmt.Sprintf("Package signature verification failed (%s).", reason), "theme_signature_invalid")
			return
		}
	} else if !vr.Verified {
		if policy.RequireSignedPackages {
			kit.FailCode(w, r, http.StatusUnprocessableEntity, "Signed packages are required by server policy.", "theme_signature_required")
			return
		}
		if vr.Signed {
			kit.FailCode(w, r, http.StatusUnprocessableEntity, fmt.Sprintf("Package signature could not be verified (%s).", vr.Reason), "theme_signature_invalid")
			return
		}
	}
	if !requireVerified && !vr.Verified && !allowUnsigned {
		kit.JSON(w, r, http.StatusUnprocessableEntity, installConflictResponse{
			Success: false,
			Error:   "This package is unsigned. Confirm installation to continue.",
			Code:    "theme_unsigned_confirm_required",
			Conflict: installConflict{
				PackageID:   b.Manifest.ID,
				PackageName: b.Manifest.Name,
				NextVersion: b.Manifest.Version,
				NextSHA256:  b.ArchiveSHA256,
				NextSigner:  signerSummary{Signed: false},
				Unsigned:    true,
			},
		})
		return
	}
	ctx := r.Context()
	var saved themestore.Record
	var conflictErr *installConflictErr
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if tx.Dialect() == store.Postgres {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext(?))`, "theme_install:"+b.Manifest.ID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE theme_packages SET id = id WHERE package_id = ?`, b.Manifest.ID); err != nil {
			return err
		}
		existing, found, err := themestore.GetByPackageID(ctx, tx, b.Manifest.ID)
		if err != nil {
			return err
		}
		if found && existing.SourceKind == themestore.SourceBuiltin {
			return errBuiltinReplace
		}
		remembered, hasRemembered, err := themestore.GetPackageSigner(ctx, tx, b.Manifest.ID)
		if err != nil {
			return err
		}
		prevSigned := found && existing.Signed
		prevSignerKeyID := existing.SignerKeyID
		if !prevSigned && hasRemembered && remembered.SignerKeyID != "" {
			prevSigned = true
			prevSignerKeyID = remembered.SignerKeyID
		}
		signerChanged := prevSigned && (!vr.Verified || vr.KeyID != prevSignerKeyID)
		isDowngrade := found && extkit.CompareSemver(b.Manifest.Version, existing.Version) < 0
		if signerChanged && allowSignerChange && !isOwnerSession(r) {
			return errOwnerOnly
		}
		if (signerChanged && !allowSignerChange) || (isDowngrade && !allowDowngrade) {
			code := "theme_downgrade_confirm_required"
			msg := fmt.Sprintf("Package version %s is older than installed version %s. Confirm to downgrade.", b.Manifest.Version, existing.Version)
			if signerChanged && !allowSignerChange {
				code = "theme_signer_changed"
				switch {
				case !found && !vr.Verified:
					msg = "This package ID was previously signed. Only the owner may confirm installing an unsigned package under it."
				case !found:
					msg = "This package ID was previously signed by a different key. Only the owner may confirm installing it with a new signer."
				case !vr.Verified:
					msg = "This unsigned package replaces a signed installed version. Only the owner may confirm replacing it."
				default:
					msg = "This package is signed by a different key than the installed version. Only the owner may confirm replacing it."
				}
			}
			return &installConflictErr{
				code:    code,
				message: msg,
				conflict: installConflict{
					PackageID:      b.Manifest.ID,
					PackageName:    b.Manifest.Name,
					CurrentVersion: existing.Version,
					NextVersion:    b.Manifest.Version,
					NextSHA256:     b.ArchiveSHA256,
					CurrentSigner:  lookupSigner(keys, prevSigned, prevSignerKeyID, ""),
					NextSigner:     lookupSigner(keys, vr.Signed && vr.Verified, vr.KeyID, vr.SignerName),
					SignerChanged:  signerChanged,
					Downgrade:      isDowngrade,
					RequiresOwner:  signerChanged,
				},
			}
		}
		saved, err = themestore.SaveBundle(ctx, tx, b, sourceKind, sourceURL, vr, actorAccountID(r), h.now())
		if err != nil {
			return err
		}
		if signerChanged && !vr.Verified {
			if err := themestore.DeletePackageSigner(ctx, tx, b.Manifest.ID); err != nil && !errors.Is(err, themestore.ErrNotFound) {
				return err
			}
		}
		if _, err := themestore.BumpRevision(ctx, tx, h.now()); err != nil {
			return err
		}
		nextSigner := lookupSigner(keys, vr.Signed && vr.Verified, vr.KeyID, vr.SignerName)
		details := map[string]any{
			"package_id":  saved.PackageID,
			"version":     saved.Version,
			"source_kind": sourceKind,
			"signed":      vr.Signed,
			"verified":    vr.Verified,
			"signer_id":   vr.KeyID,
		}
		if nextSigner.KeyFingerprint != "" {
			details["signer_fingerprint"] = nextSigner.KeyFingerprint
		}
		if found || prevSigned {
			prevSigner := lookupSigner(keys, prevSigned, prevSignerKeyID, "")
			if found {
				details["previous_version"] = existing.Version
			}
			details["previous_signed"] = prevSigned
			details["previous_signer_id"] = prevSignerKeyID
			if prevSigner.KeyFingerprint != "" {
				details["previous_signer_fingerprint"] = prevSigner.KeyFingerprint
			}
		}
		if signerChanged {
			details["confirmed_signer_change"] = true
		}
		if isDowngrade {
			details["confirmed_downgrade"] = true
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{
			Action:     "theme.installed",
			TargetType: "theme",
			TargetID:   routeutil.IDText(saved.ID),
			Details:    details,
		})
	})
	if errors.Is(err, errOwnerOnly) {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors."+signinsettings.OwnerCode, signinsettings.OwnerCode)
		return
	}
	if errors.Is(err, errBuiltinReplace) {
		kit.FailCode(w, r, http.StatusForbidden, "Built-in theme packages cannot be replaced.", "theme_builtin_replace_forbidden")
		return
	}
	if errors.As(err, &conflictErr) {
		kit.JSON(w, r, http.StatusConflict, installConflictResponse{
			Success:  false,
			Error:    conflictErr.message,
			Code:     conflictErr.code,
			Conflict: conflictErr.conflict,
		})
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "install theme", err)
		return
	}
	h.reload(ctx)
	kit.OK(w, r, h.summaryOf(saved, true))
}

func (h *handlers) uploadTheme(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(extkit.MaxArchiveBytes + 32<<10); err != nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.upload_invalid", "upload_invalid")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.upload_missing_file", "upload_missing_file")
		return
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, extkit.MaxArchiveBytes+1))
	if err != nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.upload_invalid", "upload_invalid")
		return
	}
	if len(raw) > extkit.MaxArchiveBytes {
		routeutil.Fail(w, r, http.StatusRequestEntityTooLarge, "api_errors.upload_too_large", "body_too_large")
		return
	}
	allowUnsigned := r.FormValue("allow_unsigned") == "true" || r.FormValue("allow_unsigned") == "1"
	allowDowngrade := r.FormValue("allow_downgrade") == "true" || r.FormValue("allow_downgrade") == "1"
	allowSignerChange := r.FormValue("allow_signer_change") == "true" || r.FormValue("allow_signer_change") == "1"
	expectedSHA256 := r.FormValue("expected_sha256")
	h.installArchive(w, r, raw, themestore.SourceUpload, "", allowUnsigned, allowDowngrade, allowSignerChange, false, expectedSHA256, nil)
}

func (h *handlers) installURL(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL               string `json:"url"`
		AllowUnsigned     bool   `json:"allow_unsigned"`
		AllowDowngrade    bool   `json:"allow_downgrade"`
		AllowSignerChange bool   `json:"allow_signer_change"`
		ExpectedSHA256    string `json:"expected_sha256"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	raw, err := extkit.FetchPackage(r.Context(), in.URL, h.fetchOpts)
	if err != nil {
		if errors.Is(err, ssrfguard.ErrBlocked) || errors.Is(err, ssrfguard.ErrURL) {
			kit.FailCode(w, r, http.StatusBadRequest, err.Error(), "theme_url_blocked")
			return
		}
		kit.FailCode(w, r, http.StatusBadGateway, err.Error(), "theme_fetch_failed")
		return
	}
	h.installArchive(w, r, raw, themestore.SourceURL, strings.TrimSpace(in.URL), in.AllowUnsigned, in.AllowDowngrade, in.AllowSignerChange, false, in.ExpectedSHA256, nil)
}

func checkIndexNotOlder(lastUpdatedAt, nextUpdatedAt string) error {
	if lastUpdatedAt == "" {
		return nil
	}
	oldT, err := time.Parse(time.RFC3339, lastUpdatedAt)
	if err != nil {
		return nil
	}
	newT, err := time.Parse(time.RFC3339, nextUpdatedAt)
	if err != nil {
		return err
	}
	if newT.Before(oldT) {
		return fmt.Errorf("directory index timestamp %s is older than last seen %s", nextUpdatedAt, lastUpdatedAt)
	}
	return nil
}

func (h *handlers) installDirectory(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DirectoryID       string `json:"directory_id"`
		PackageID         string `json:"package_id"`
		AllowDowngrade    bool   `json:"allow_downgrade"`
		AllowSignerChange bool   `json:"allow_signer_change"`
		ExpectedSHA256    string `json:"expected_sha256"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	dirID, ok := routeutil.ParseID(in.DirectoryID)
	if !ok {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.directory_not_found", "directory_not_found")
		return
	}
	dir, found, err := themestore.GetDirectory(r.Context(), h.d.Store, dirID)
	if err != nil {
		routeutil.Internal(w, r, "get directory", err)
		return
	}
	if !found {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.directory_not_found", "directory_not_found")
		return
	}
	if !dir.Enabled {
		kit.FailCode(w, r, http.StatusConflict, "This directory feed is disabled.", "directory_disabled")
		return
	}
	pub, err := extkit.ParsePublicKey(dir.PublicKey)
	if err != nil {
		routeutil.Internal(w, r, "directory key", err)
		return
	}
	dirKeys := []extkit.TrustedKey{{KeyID: dir.KeyID, Name: dir.Name, PublicKey: pub}}
	opts := h.fetchOpts
	idx, _, err := extkit.FetchDirectory(r.Context(), dir.URL, dirKeys, opts)
	if err != nil {
		_ = themestore.UpdateDirectorySync(r.Context(), h.d.Store, dir.ID, "", err.Error(), h.now())
		kit.FailCode(w, r, http.StatusBadGateway, err.Error(), "directory_fetch_failed")
		return
	}
	if err := checkIndexNotOlder(dir.LastIndexUpdatedAt, idx.UpdatedAt); err != nil {
		_ = themestore.UpdateDirectorySync(r.Context(), h.d.Store, dir.ID, "", err.Error(), h.now())
		kit.FailCode(w, r, http.StatusUnprocessableEntity, err.Error(), "directory_index_stale")
		return
	}
	_ = themestore.UpdateDirectorySync(r.Context(), h.d.Store, dir.ID, idx.UpdatedAt, "", h.now())
	var entry *extkit.DirectoryEntry
	for i := range idx.Packages {
		if idx.Packages[i].ID == in.PackageID && idx.Packages[i].Kind == extkit.KindTheme {
			entry = &idx.Packages[i]
			break
		}
	}
	if entry == nil {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.theme_not_found", "theme_not_found")
		return
	}
	raw, err := extkit.FetchPackage(r.Context(), entry.DownloadURL, opts)
	if err != nil {
		kit.FailCode(w, r, http.StatusBadGateway, err.Error(), "theme_fetch_failed")
		return
	}
	if err := extkit.CheckArchiveSHA256(raw, entry.SHA256); err != nil {
		kit.FailCode(w, r, http.StatusUnprocessableEntity, err.Error(), "theme_digest_mismatch")
		return
	}
	h.installArchive(w, r, raw, themestore.SourceDirectory, entry.DownloadURL, false, in.AllowDowngrade, in.AllowSignerChange, true, in.ExpectedSHA256, dirKeys)
}

func (h *handlers) activateTheme(w http.ResponseWriter, r *http.Request) {
	rawID := r.PathValue("id")
	ctx := r.Context()
	if rawID == "default" {
		h.resetTheme(w, r)
		return
	}
	id, ok := routeutil.ID(w, r, "id", "api_errors.theme_not_found", "theme_not_found")
	if !ok {
		return
	}
	rec, found, err := themestore.Get(ctx, h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "activate theme", err)
		return
	}
	if !found {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.theme_not_found", "theme_not_found")
		return
	}
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := themestore.WriteActivePackageID(ctx, tx, rec.ID, h.now()); err != nil {
			return err
		}
		if _, err := themestore.BumpRevision(ctx, tx, h.now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{
			Action:     "theme.activated",
			TargetType: "theme",
			TargetID:   routeutil.IDText(rec.ID),
			Details:    map[string]any{"package_id": rec.PackageID, "version": rec.Version},
		})
	})
	if err != nil {
		routeutil.Internal(w, r, "activate theme", err)
		return
	}
	h.reload(ctx)
	res := h.svc.ResolveFor(0, false)
	kit.OK(w, r, res.Active)
}

func (h *handlers) resetTheme(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := themestore.ResetAll(ctx, tx, false, h.now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{
			Action:     "theme.reset",
			TargetType: "settings",
			TargetID:   "appearance",
		})
	})
	if err != nil {
		routeutil.Internal(w, r, "reset theme", err)
		return
	}
	h.reload(ctx)
	kit.OK(w, r, h.svc.ResolveFor(0, false).Active)
}

func (h *handlers) exportTheme(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.theme_not_found", "theme_not_found")
	if !ok {
		return
	}
	rec, raw, err := themestore.ExportZip(r.Context(), h.d.Store, id)
	if errors.Is(err, themestore.ErrNotFound) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.theme_not_found", "theme_not_found")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "export theme", err)
		return
	}
	filename := rec.PackageID + "-" + rec.Version + ".neopkg"
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (h *handlers) deleteTheme(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.theme_not_found", "theme_not_found")
	if !ok {
		return
	}
	ctx := r.Context()
	rec, found, err := themestore.Get(ctx, h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "delete theme", err)
		return
	}
	if !found {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.theme_not_found", "theme_not_found")
		return
	}
	if rec.SourceKind == themestore.SourceBuiltin {
		kit.FailCode(w, r, http.StatusForbidden, "Built-in themes cannot be deleted.", "theme_builtin_delete_forbidden")
		return
	}
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		activeID, err := themestore.ReadActivePackageID(ctx, tx)
		if err != nil {
			return err
		}
		if activeID == rec.ID {
			if err := themestore.WriteActivePackageID(ctx, tx, 0, h.now()); err != nil {
				return err
			}
		}
		if err := themestore.Delete(ctx, tx, rec.ID); err != nil {
			return err
		}
		if _, err := themestore.BumpRevision(ctx, tx, h.now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{
			Action:     "theme.deleted",
			TargetType: "theme",
			TargetID:   routeutil.IDText(rec.ID),
			Details:    map[string]any{"package_id": rec.PackageID, "version": rec.Version},
		})
	})
	if err != nil {
		routeutil.Internal(w, r, "delete theme", err)
		return
	}
	h.reload(ctx)
	kit.OK(w, r, nil)
}

type departmentThemeView struct {
	DepartmentID   string  `json:"department_id"`
	ThemePackageID *string `json:"theme_package_id"`
	ThemeMode      string  `json:"theme_mode"`
	AccentLight    string  `json:"accent_light"`
	AccentDark     string  `json:"accent_dark"`
}

func (h *handlers) departmentCheck(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.department_not_found", "department_not_found")
	if !ok {
		return 0, false
	}
	g := authn.Grants(r)
	if !g.HasIn(PermissionDepartment, id) {
		routeutil.Forbidden(w, r, PermissionDepartment)
		return 0, false
	}
	if _, found, err := access.GetDepartment(r.Context(), h.d.Store, id); err != nil {
		routeutil.Internal(w, r, "department", err)
		return 0, false
	} else if !found {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.department_not_found", "department_not_found")
		return 0, false
	}
	return id, true
}

func (h *handlers) getDepartmentTheme(w http.ResponseWriter, r *http.Request) {
	deptID, ok := h.departmentCheck(w, r)
	if !ok {
		return
	}
	ov, found, err := themestore.GetDepartmentOverride(r.Context(), h.d.Store, deptID)
	if err != nil {
		routeutil.Internal(w, r, "get department theme", err)
		return
	}
	out := departmentThemeView{DepartmentID: routeutil.IDText(deptID)}
	if found {
		if ov.ThemePackageID > 0 {
			tid := routeutil.IDText(ov.ThemePackageID)
			out.ThemePackageID = &tid
		}
		out.ThemeMode = ov.ThemeMode
		out.AccentLight = ov.AccentLight
		out.AccentDark = ov.AccentDark
	}
	kit.OK(w, r, out)
}

func (h *handlers) setDepartmentTheme(w http.ResponseWriter, r *http.Request) {
	deptID, ok := h.departmentCheck(w, r)
	if !ok {
		return
	}
	var in struct {
		ThemePackageID *string `json:"theme_package_id"`
		ThemeMode      string  `json:"theme_mode"`
		AccentLight    string  `json:"accent_light"`
		AccentDark     string  `json:"accent_dark"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	var pkgID int64
	if in.ThemePackageID != nil && *in.ThemePackageID != "" {
		parsed, ok := routeutil.ParseID(*in.ThemePackageID)
		if !ok {
			routeutil.Fail(w, r, http.StatusNotFound, "api_errors.theme_not_found", "theme_not_found")
			return
		}
		rec, found, err := themestore.Get(r.Context(), h.d.Store, parsed)
		if err != nil {
			routeutil.Internal(w, r, "department theme", err)
			return
		}
		if !found {
			routeutil.Fail(w, r, http.StatusNotFound, "api_errors.theme_not_found", "theme_not_found")
			return
		}
		if !rec.Manifest.DepartmentConfigurable {
			kit.FailCode(w, r, http.StatusForbidden, "This theme cannot be assigned per department.", "theme_not_department_configurable")
			return
		}
		pkgID = rec.ID
	}
	mode := strings.TrimSpace(in.ThemeMode)
	if mode != "" && !branding.ValidThemeMode(mode) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.theme_mode_invalid", "theme_mode_invalid")
		return
	}
	al := strings.ToLower(strings.TrimSpace(in.AccentLight))
	ad := strings.ToLower(strings.TrimSpace(in.AccentDark))
	if (al != "" && !branding.IsHexColor(al)) || (ad != "" && !branding.IsHexColor(ad)) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.color_invalid", "color_invalid")
		return
	}
	if al != "" || ad != "" {
		base := h.brand.Base()
		if pkgID > 0 {
			if rec, found, err := themestore.Get(r.Context(), h.d.Store, pkgID); err == nil && found && rec.Manifest.Theme != nil {
				base = rec.Manifest.Theme.Palettes()
			}
		} else if activeID := h.svc.ActivePackageID(); activeID > 0 {
			if rec, found, err := themestore.Get(r.Context(), h.d.Store, activeID); err == nil && found && rec.Manifest.Theme != nil {
				base = rec.Manifest.Theme.Palettes()
			}
		}
		cand := branding.Palettes{Light: base.Light.WithAccent(al, false), Dark: base.Dark.WithAccent(ad, true)}
		if probs := branding.CheckBoth(cand); len(probs) > 0 {
			kit.FailCode(w, r, http.StatusUnprocessableEntity, probs[0].String(), "contrast_too_low")
			return
		}
	}
	ov := themestore.DepartmentOverride{
		DepartmentID:   deptID,
		ThemePackageID: pkgID,
		ThemeMode:      mode,
		AccentLight:    al,
		AccentDark:     ad,
		UpdatedBy:      actorAccountID(r),
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := themestore.SaveDepartmentOverride(ctx, tx, ov, h.now()); err != nil {
			return err
		}
		if _, err := themestore.BumpRevision(ctx, tx, h.now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{
			Action:       "department.theme_changed",
			TargetType:   "department",
			TargetID:     routeutil.IDText(deptID),
			DepartmentID: deptID,
			Details:      map[string]any{"theme_package_id": pkgID, "theme_mode": mode, "accent_light": al, "accent_dark": ad},
		})
	})
	if err != nil {
		routeutil.Internal(w, r, "save department theme", err)
		return
	}
	h.reload(ctx)
	h.getDepartmentTheme(w, r)
}

func (h *handlers) clearDepartmentTheme(w http.ResponseWriter, r *http.Request) {
	deptID, ok := h.departmentCheck(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := themestore.DeleteDepartmentOverride(ctx, tx, deptID); err != nil {
			return err
		}
		if _, err := themestore.BumpRevision(ctx, tx, h.now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{
			Action:       "department.theme_cleared",
			TargetType:   "department",
			TargetID:     routeutil.IDText(deptID),
			DepartmentID: deptID,
		})
	})
	if err != nil {
		routeutil.Internal(w, r, "clear department theme", err)
		return
	}
	h.reload(ctx)
	kit.OK(w, r, nil)
}

func (h *handlers) getPolicy(w http.ResponseWriter, r *http.Request) {
	p, err := themestore.ReadPolicy(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read policy", err)
		return
	}
	kit.OK(w, r, p)
}

func (h *handlers) savePolicy(w http.ResponseWriter, r *http.Request) {
	if !isOwnerSession(r) {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors."+signinsettings.OwnerCode, signinsettings.OwnerCode)
		return
	}
	var in struct {
		RequireSignedPackages *bool `json:"require_signed_packages"`
	}
	if !kit.Bind(w, r, &in) || in.RequireSignedPackages == nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.invalid_body", "invalid_body")
		return
	}
	p := themestore.Policy{RequireSignedPackages: *in.RequireSignedPackages}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := themestore.WritePolicy(ctx, tx, p, h.now()); err != nil {
			return err
		}
		if _, err := themestore.BumpRevision(ctx, tx, h.now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{
			Action:     "packages.policy_changed",
			TargetType: "settings",
			TargetID:   "extensions",
			Details:    map[string]any{"require_signed_packages": p.RequireSignedPackages},
		})
	})
	if err != nil {
		routeutil.Internal(w, r, "save policy", err)
		return
	}
	h.reload(ctx)
	kit.OK(w, r, p)
}

type directoryView struct {
	ID                 string      `json:"id"`
	Name               string      `json:"name"`
	URL                string      `json:"url"`
	KeyID              string      `json:"key_id"`
	PublicKey          string      `json:"public_key"`
	Enabled            bool        `json:"enabled"`
	LastSyncedAt       *httpx.Time `json:"last_synced_at"`
	LastIndexUpdatedAt string      `json:"last_index_updated_at"`
	LastError          string      `json:"last_error"`
	CreatedAt          httpx.Time  `json:"created_at"`
	UpdatedAt          httpx.Time  `json:"updated_at"`
}

func directoryViewOf(d themestore.DirectoryRecord) directoryView {
	return directoryView{
		ID: routeutil.IDText(d.ID), Name: d.Name, URL: d.URL, KeyID: d.KeyID, PublicKey: d.PublicKey,
		Enabled: d.Enabled, LastSyncedAt: d.LastSyncedAt, LastIndexUpdatedAt: d.LastIndexUpdatedAt, LastError: d.LastError, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt,
	}
}

func (h *handlers) listDirectories(w http.ResponseWriter, r *http.Request) {
	list, err := themestore.ListDirectories(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "list directories", err)
		return
	}
	out := make([]directoryView, 0, len(list))
	for _, d := range list {
		out = append(out, directoryViewOf(d))
	}
	kit.OK(w, r, map[string]any{"items": out, "total": len(out)})
}

func (h *handlers) addDirectory(w http.ResponseWriter, r *http.Request) {
	if !isOwnerSession(r) {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors."+signinsettings.OwnerCode, signinsettings.OwnerCode)
		return
	}
	var in struct {
		Name      string `json:"name"`
		URL       string `json:"url"`
		KeyID     string `json:"key_id"`
		PublicKey string `json:"public_key"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	rawURL := strings.TrimSpace(in.URL)
	keyID := strings.TrimSpace(in.KeyID)
	pubKey := strings.TrimSpace(in.PublicKey)
	if !plainText(name, 1, 80) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.invalid_body", "invalid_body")
		return
	}
	if !extkit.ValidKeyID(keyID) {
		kit.FailCode(w, r, http.StatusBadRequest, "Invalid key ID format.", "key_id_invalid")
		return
	}
	if _, err := ssrfguard.CheckURL(rawURL, false); err != nil {
		kit.FailCode(w, r, http.StatusBadRequest, err.Error(), "directory_url_invalid")
		return
	}
	if _, err := extkit.ParsePublicKey(pubKey); err != nil {
		kit.FailCode(w, r, http.StatusBadRequest, err.Error(), "key_invalid")
		return
	}
	ctx := r.Context()
	errConflict := errors.New("directory_exists")
	var rec themestore.DirectoryRecord
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var existingID int64
		qerr := tx.QueryRow(ctx, `SELECT id FROM extension_directories WHERE lower(url) = lower(?)`, rawURL).Scan(&existingID)
		if qerr == nil {
			return errConflict
		}
		var err error
		rec, err = themestore.AddDirectory(ctx, tx, name, rawURL, keyID, pubKey, h.now())
		if err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{
			Action:     "packages.directory_added",
			TargetType: "extension_directory",
			TargetID:   routeutil.IDText(rec.ID),
			Details:    map[string]any{"name": name, "url": rawURL, "key_id": keyID},
		})
	})
	if errors.Is(err, errConflict) {
		kit.FailCode(w, r, http.StatusConflict, "A directory feed with this URL already exists.", "directory_exists")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "add directory", err)
		return
	}
	kit.Created(w, r, directoryViewOf(rec))
}

func (h *handlers) deleteDirectory(w http.ResponseWriter, r *http.Request) {
	if !isOwnerSession(r) {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors."+signinsettings.OwnerCode, signinsettings.OwnerCode)
		return
	}
	id, ok := routeutil.ID(w, r, "id", "api_errors.directory_not_found", "directory_not_found")
	if !ok {
		return
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := themestore.DeleteDirectory(ctx, tx, id); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{
			Action:     "packages.directory_deleted",
			TargetType: "extension_directory",
			TargetID:   routeutil.IDText(id),
		})
	})
	if errors.Is(err, themestore.ErrDirectoryNotFound) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.directory_not_found", "directory_not_found")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "delete directory", err)
		return
	}
	kit.OK(w, r, nil)
}

func (h *handlers) directoryCatalog(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.directory_not_found", "directory_not_found")
	if !ok {
		return
	}
	dir, found, err := themestore.GetDirectory(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "get directory", err)
		return
	}
	if !found {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.directory_not_found", "directory_not_found")
		return
	}
	if !dir.Enabled {
		kit.FailCode(w, r, http.StatusConflict, "This directory feed is disabled.", "directory_disabled")
		return
	}
	pub, err := extkit.ParsePublicKey(dir.PublicKey)
	if err != nil {
		routeutil.Internal(w, r, "directory key", err)
		return
	}
	idx, vr, err := extkit.FetchDirectory(r.Context(), dir.URL, []extkit.TrustedKey{{KeyID: dir.KeyID, Name: dir.Name, PublicKey: pub}}, h.fetchOpts)
	if err != nil {
		_ = themestore.UpdateDirectorySync(r.Context(), h.d.Store, dir.ID, "", err.Error(), h.now())
		kit.FailCode(w, r, http.StatusBadGateway, err.Error(), "directory_fetch_failed")
		return
	}
	if err := checkIndexNotOlder(dir.LastIndexUpdatedAt, idx.UpdatedAt); err != nil {
		_ = themestore.UpdateDirectorySync(r.Context(), h.d.Store, dir.ID, "", err.Error(), h.now())
		kit.FailCode(w, r, http.StatusUnprocessableEntity, err.Error(), "directory_index_stale")
		return
	}
	_ = themestore.UpdateDirectorySync(r.Context(), h.d.Store, dir.ID, idx.UpdatedAt, "", h.now())
	kit.OK(w, r, map[string]any{"index": idx, "signature": vr})
}

type keyView struct {
	ID        string     `json:"id"`
	KeyID     string     `json:"key_id"`
	Name      string     `json:"name"`
	PublicKey string     `json:"public_key"`
	CreatedAt httpx.Time `json:"created_at"`
}

func (h *handlers) listKeys(w http.ResponseWriter, r *http.Request) {
	list, err := themestore.ListTrustedKeys(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "list keys", err)
		return
	}
	out := make([]keyView, 0, len(list))
	for _, k := range list {
		out = append(out, keyView{ID: routeutil.IDText(k.ID), KeyID: k.KeyID, Name: k.Name, PublicKey: k.PublicKey, CreatedAt: k.CreatedAt})
	}
	kit.OK(w, r, map[string]any{"items": out, "total": len(out)})
}

func (h *handlers) addKey(w http.ResponseWriter, r *http.Request) {
	if !isOwnerSession(r) {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors."+signinsettings.OwnerCode, signinsettings.OwnerCode)
		return
	}
	var in struct {
		KeyID     string `json:"key_id"`
		Name      string `json:"name"`
		PublicKey string `json:"public_key"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	keyID := strings.TrimSpace(in.KeyID)
	name := strings.TrimSpace(in.Name)
	pubKey := strings.TrimSpace(in.PublicKey)
	if !plainText(name, 1, 80) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.invalid_body", "invalid_body")
		return
	}
	if !extkit.ValidKeyID(keyID) || extkit.IsOfficialKeyID(keyID) {
		kit.FailCode(w, r, http.StatusBadRequest, "Invalid or reserved key ID format.", "key_id_invalid")
		return
	}
	if _, err := extkit.ParsePublicKey(pubKey); err != nil {
		kit.FailCode(w, r, http.StatusBadRequest, err.Error(), "key_invalid")
		return
	}
	ctx := r.Context()
	errConflict := errors.New("key_exists")
	var rec themestore.TrustedKeyRecord
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var existingID int64
		if qerr := tx.QueryRow(ctx, `SELECT id FROM extension_trusted_keys WHERE key_id = ?`, keyID).Scan(&existingID); qerr == nil {
			return errConflict
		}
		var err error
		rec, err = themestore.AddTrustedKey(ctx, tx, keyID, name, pubKey, actorAccountID(r), h.now())
		if err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{
			Action:     "packages.key_added",
			TargetType: "extension_key",
			TargetID:   routeutil.IDText(rec.ID),
			Details:    map[string]any{"key_id": keyID, "name": name},
		})
	})
	if errors.Is(err, errConflict) {
		kit.FailCode(w, r, http.StatusConflict, "A trusted key with this key ID already exists.", "key_exists")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "add key", err)
		return
	}
	h.reload(ctx)
	kit.Created(w, r, keyView{ID: routeutil.IDText(rec.ID), KeyID: rec.KeyID, Name: rec.Name, PublicKey: rec.PublicKey, CreatedAt: rec.CreatedAt})
}

func (h *handlers) deleteKey(w http.ResponseWriter, r *http.Request) {
	if !isOwnerSession(r) {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors."+signinsettings.OwnerCode, signinsettings.OwnerCode)
		return
	}
	id, ok := routeutil.ID(w, r, "id", "api_errors.key_not_found", "key_not_found")
	if !ok {
		return
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := themestore.DeleteTrustedKey(ctx, tx, id); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{
			Action:     "packages.key_deleted",
			TargetType: "extension_key",
			TargetID:   routeutil.IDText(id),
		})
	})
	if errors.Is(err, themestore.ErrKeyNotFound) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.key_not_found", "key_not_found")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "delete key", err)
		return
	}
	h.reload(ctx)
	kit.OK(w, r, nil)
}

type packageSignerView struct {
	PackageID      string     `json:"package_id"`
	SignerKeyID    string     `json:"signer_key_id"`
	KeyName        string     `json:"key_name,omitempty"`
	KeyFingerprint string     `json:"key_fingerprint,omitempty"`
	UpdatedAt      httpx.Time `json:"updated_at"`
}

func (h *handlers) listPackageSigners(w http.ResponseWriter, r *http.Request) {
	list, err := themestore.ListPackageSigners(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "list package signers", err)
		return
	}
	keys := h.svc.TrustedKeys()
	out := make([]packageSignerView, 0, len(list))
	for _, ps := range list {
		info := lookupSigner(keys, true, ps.SignerKeyID, "")
		out = append(out, packageSignerView{
			PackageID:      ps.PackageID,
			SignerKeyID:    ps.SignerKeyID,
			KeyName:        info.Name,
			KeyFingerprint: info.KeyFingerprint,
			UpdatedAt:      ps.UpdatedAt,
		})
	}
	kit.OK(w, r, map[string]any{"items": out, "total": len(out)})
}

func (h *handlers) liftPackageSigner(w http.ResponseWriter, r *http.Request) {
	if !isOwnerSession(r) {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors."+signinsettings.OwnerCode, signinsettings.OwnerCode)
		return
	}
	pkgID := strings.TrimSpace(r.PathValue("package_id"))
	if pkgID == "" {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.theme_not_found", "package_signer_not_found")
		return
	}
	ctx := r.Context()
	var prev themestore.PackageSigner
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var found bool
		var err error
		prev, found, err = themestore.GetPackageSigner(ctx, tx, pkgID)
		if err != nil {
			return err
		}
		if !found {
			return themestore.ErrNotFound
		}
		if err := themestore.DeletePackageSigner(ctx, tx, pkgID); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{
			Action:     "packages.signer_lifted",
			TargetType: "extension_package_signer",
			TargetID:   pkgID,
			Details: map[string]any{
				"package_id":         pkgID,
				"previous_signer_id": prev.SignerKeyID,
			},
		})
	})
	if errors.Is(err, themestore.ErrNotFound) {
		kit.FailCode(w, r, http.StatusNotFound, "No remembered signer exists for this package ID.", "package_signer_not_found")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "lift package signer", err)
		return
	}
	kit.OK(w, r, nil)
}

func plainText(s string, minLen, maxLen int) bool {
	n := len([]rune(s))
	return n >= minLen && n <= maxLen && !strings.ContainsFunc(s, unicode.IsControl)
}
