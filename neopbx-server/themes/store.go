// Package themes stores and resolves shared theme packages, per-department
// theme overrides, signed directory feeds, and trusted publisher Ed25519 keys.
// All package assets live in the database so existing full backups carry them.
package themes

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/branding"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/extkit"
)

// Server config keys owned by the themes and extensions trust layer.
const (
	KeyThemePackageID = "branding.theme_package_id"
	KeyThemeRevision  = "branding.theme_revision"
	KeySeededDemos    = "branding.seeded_demo_themes"
	KeyRequireSigned  = "extensions.require_signed"
)

// Source kinds for installed theme packages.
const (
	SourceBuiltin   = "builtin"
	SourceUpload    = "upload"
	SourceURL       = "url"
	SourceDirectory = "directory"
)

// Common store errors.
var (
	ErrNotFound          = errors.New("themes: theme package not found")
	ErrKeyNotFound       = errors.New("themes: trusted key not found")
	ErrDirectoryNotFound = errors.New("themes: directory not found")
)

// Record is one installed theme package row.
type Record struct {
	ID            int64           `json:"id"`
	PackageID     string          `json:"package_id"`
	Name          string          `json:"name"`
	Version       string          `json:"version"`
	Description   string          `json:"description"`
	Author        string          `json:"author"`
	License       string          `json:"license"`
	ManifestJSON  string          `json:"-"`
	Manifest      extkit.Manifest `json:"manifest"`
	SignatureJSON string          `json:"-"`
	Signed        bool            `json:"signed"`
	SignerKeyID   string          `json:"signer_key_id"`
	SourceKind    string          `json:"source_kind"`
	SourceURL     string          `json:"source_url"`
	SHA256        string          `json:"sha256"`
	CustomCSS     string          `json:"-"`
	Revision      string          `json:"revision"`
	InstalledBy   *int64          `json:"-"`
	CreatedAt     httpx.Time      `json:"created_at"`
	UpdatedAt     httpx.Time      `json:"updated_at"`
}

// Asset is one validated file belonging to an installed theme package.
type Asset struct {
	ID          int64
	ThemeID     int64
	Path        string
	Kind        string
	ContentType string
	Data        []byte
	SHA256      string
	SizeBytes   int
}

// DepartmentOverride is a department's post-sign-in theme override.
type DepartmentOverride struct {
	DepartmentID   int64
	ThemePackageID int64
	ThemeMode      string
	AccentLight    string
	AccentDark     string
	UpdatedBy      *int64
	UpdatedAt      httpx.Time
}

// TrustedKeyRecord is a stored publisher Ed25519 key.
type TrustedKeyRecord struct {
	ID        int64
	KeyID     string
	Name      string
	PublicKey string
	TrustedBy *int64
	CreatedAt httpx.Time
}

// DirectoryRecord is a configured signed extension directory feed.
type DirectoryRecord struct {
	ID                 int64
	Name               string
	URL                string
	KeyID              string
	PublicKey          string
	Enabled            bool
	LastSyncedAt       *httpx.Time
	LastIndexUpdatedAt string
	LastError          string
	CreatedAt          httpx.Time
	UpdatedAt          httpx.Time
}

// Policy holds server-wide package trust settings.
type Policy struct {
	RequireSignedPackages bool `json:"require_signed_packages"`
}

// ReadPolicy reads extensions.require_signed from server_config.
func ReadPolicy(ctx context.Context, q store.Querier) (Policy, error) {
	var raw string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, KeyRequireSigned).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Policy{}, nil
	}
	if err != nil {
		return Policy{}, err
	}
	return Policy{RequireSignedPackages: raw == "true"}, nil
}

// WritePolicy writes extensions.require_signed inside a transaction.
func WritePolicy(ctx context.Context, q store.Querier, p Policy, now time.Time) error {
	val := ""
	if p.RequireSignedPackages {
		val = "true"
	}
	return branding.SetConfig(ctx, q, KeyRequireSigned, val, now)
}

// ReadActivePackageID returns the server-wide active theme package DB id, or 0.
func ReadActivePackageID(ctx context.Context, q store.Querier) (int64, error) {
	var raw string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, KeyThemePackageID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) || raw == "" {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id < 0 {
		return 0, nil
	}
	return id, nil
}

// WriteActivePackageID sets or clears the server-wide active theme package.
func WriteActivePackageID(ctx context.Context, q store.Querier, id int64, now time.Time) error {
	val := ""
	if id > 0 {
		val = strconv.FormatInt(id, 10)
	}
	return branding.SetConfig(ctx, q, KeyThemePackageID, val, now)
}

// BumpRevision updates branding.theme_revision so running servers reload.
func BumpRevision(ctx context.Context, q store.Querier, now time.Time) (string, error) {
	h := sha256.Sum256([]byte(fmt.Sprintf("%d", now.UTC().UnixNano())))
	rev := hex.EncodeToString(h[:])[:16]
	if err := branding.SetConfig(ctx, q, KeyThemeRevision, rev, now); err != nil {
		return "", err
	}
	return rev, nil
}

// ReadRevision reads branding.theme_revision from server_config.
func ReadRevision(ctx context.Context, q store.Querier) (string, error) {
	var raw string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, KeyThemeRevision).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return raw, err
}

// SaveBundle inserts or replaces a theme package and its validated assets.
func SaveBundle(ctx context.Context, q store.Querier, b *extkit.Bundle, sourceKind, sourceURL string, verified extkit.VerifyResult, installedBy *int64, now time.Time) (Record, error) {
	if b.Manifest.Kind != extkit.KindTheme || b.Manifest.Theme == nil {
		return Record{}, errors.New("themes: bundle is not a theme package")
	}
	sigJSON := ""
	signedInt := 0
	signerKeyID := ""
	if b.Signature != nil {
		raw, err := json.Marshal(b.Signature)
		if err != nil {
			return Record{}, err
		}
		sigJSON = string(raw)
		signedInt = 1
		signerKeyID = b.Signature.KeyID
	}
	if verified.Verified {
		signedInt = 1
		signerKeyID = verified.KeyID
	}
	revSum := sha256.Sum256([]byte(b.ArchiveSHA256 + ":" + b.FilesSHA256 + ":" + b.Manifest.Version))
	rev := hex.EncodeToString(revSum[:])[:12]
	ts := store.TimeValue(now)

	var existingID int64
	err := q.QueryRow(ctx, `SELECT id FROM theme_packages WHERE package_id = ?`, b.Manifest.ID).Scan(&existingID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Record{}, err
	}
	if existingID > 0 {
		if _, err := q.Exec(ctx, `UPDATE theme_packages
			SET name = ?, version = ?, description = ?, author = ?, license = ?,
			    manifest_json = ?, signature_json = ?, signed = ?, signer_key_id = ?,
			    source_kind = ?, source_url = ?, sha256 = ?, custom_css = ?, revision = ?,
			    installed_by = ?, updated_at = ?
			WHERE id = ?`,
			b.Manifest.Name, b.Manifest.Version, b.Manifest.Description, b.Manifest.Author, b.Manifest.License,
			string(b.ManifestRaw), sigJSON, signedInt, signerKeyID,
			sourceKind, sourceURL, b.ArchiveSHA256, b.RawCSS, rev,
			installedBy, ts, existingID); err != nil {
			return Record{}, err
		}
		if _, err := q.Exec(ctx, `DELETE FROM theme_package_assets WHERE theme_id = ?`, existingID); err != nil {
			return Record{}, err
		}
	} else {
		existingID, err = q.Insert(ctx, `INSERT INTO theme_packages
			(package_id, name, version, description, author, license, manifest_json, signature_json, signed, signer_key_id, source_kind, source_url, sha256, custom_css, revision, installed_by, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			b.Manifest.ID, b.Manifest.Name, b.Manifest.Version, b.Manifest.Description, b.Manifest.Author, b.Manifest.License,
			string(b.ManifestRaw), sigJSON, signedInt, signerKeyID, sourceKind, sourceURL, b.ArchiveSHA256, b.RawCSS, rev,
			installedBy, ts, ts)
		if err != nil {
			return Record{}, err
		}
	}

	assetPaths := assetKinds(b.Manifest.Theme)
	keys := make([]string, 0, len(assetPaths))
	for p := range assetPaths {
		keys = append(keys, p)
	}
	sort.Strings(keys)
	for _, rel := range keys {
		data, ok := b.Files[rel]
		if !ok {
			continue
		}
		ct := extkit.AssetContentType(rel, data)
		if ct == "" {
			continue
		}
		sum := sha256.Sum256(data)
		if _, err := q.Exec(ctx, `INSERT INTO theme_package_assets (theme_id, path, kind, content_type, data, sha256, size_bytes)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			existingID, rel, assetPaths[rel], ct, data, hex.EncodeToString(sum[:]), len(data)); err != nil {
			return Record{}, err
		}
	}
	if verified.Signed && verified.Verified && verified.KeyID != "" {
		if err := UpsertPackageSigner(ctx, q, b.Manifest.ID, verified.KeyID, now); err != nil {
			return Record{}, err
		}
	}
	rec, found, err := Get(ctx, q, existingID)
	if err != nil {
		return Record{}, err
	}
	if !found {
		return Record{}, ErrNotFound
	}
	return rec, nil
}

func assetKinds(t *extkit.ThemeSpec) map[string]string {
	m := map[string]string{}
	if t.Assets.Logo != "" {
		m[t.Assets.Logo] = "logo"
	}
	if t.Assets.LogoDark != "" {
		m[t.Assets.LogoDark] = "logo_dark"
	}
	if t.Assets.Favicon != "" {
		m[t.Assets.Favicon] = "favicon"
	}
	if t.Assets.MailLogo != "" {
		m[t.Assets.MailLogo] = "mail_logo"
	}
	for _, ff := range t.FontFiles {
		m[ff.File] = "font"
	}
	return m
}

// Get fetches one installed theme package by numeric ID.
func Get(ctx context.Context, q store.Querier, id int64) (Record, bool, error) {
	row := q.QueryRow(ctx, `SELECT id, package_id, name, version, description, author, license, manifest_json, signature_json, signed, signer_key_id, source_kind, source_url, sha256, custom_css, revision, installed_by, created_at, updated_at FROM theme_packages WHERE id = ?`, id)
	r, err := scanRecord(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, false, nil
	}
	return r, err == nil, err
}

// GetByPackageID fetches one installed theme package by reverse-DNS package ID.
func GetByPackageID(ctx context.Context, q store.Querier, pkgID string) (Record, bool, error) {
	row := q.QueryRow(ctx, `SELECT id, package_id, name, version, description, author, license, manifest_json, signature_json, signed, signer_key_id, source_kind, source_url, sha256, custom_css, revision, installed_by, created_at, updated_at FROM theme_packages WHERE package_id = ?`, pkgID)
	r, err := scanRecord(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, false, nil
	}
	return r, err == nil, err
}

// List returns all installed theme packages sorted by name.
func List(ctx context.Context, q store.Querier) ([]Record, error) {
	rows, err := q.Query(ctx, `SELECT id, package_id, name, version, description, author, license, manifest_json, signature_json, signed, signer_key_id, source_kind, source_url, sha256, custom_css, revision, installed_by, created_at, updated_at FROM theme_packages ORDER BY lower(name), id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Record{}
	for rows.Next() {
		r, err := scanRecord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Delete removes an installed theme package (cascading its assets and nulling
// department overrides via foreign key constraints).
func Delete(ctx context.Context, q store.Querier, id int64) error {
	res, err := q.Exec(ctx, `DELETE FROM theme_packages WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListAssets reads all assets of one theme package.
func ListAssets(ctx context.Context, q store.Querier, themeID int64) ([]Asset, error) {
	rows, err := q.Query(ctx, `SELECT id, theme_id, path, kind, content_type, data, sha256, size_bytes FROM theme_package_assets WHERE theme_id = ? ORDER BY path`, themeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Asset{}
	for rows.Next() {
		var a Asset
		if err := rows.Scan(&a.ID, &a.ThemeID, &a.Path, &a.Kind, &a.ContentType, &a.Data, &a.SHA256, &a.SizeBytes); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetAsset reads one asset by theme ID and normalized relative path.
func GetAsset(ctx context.Context, q store.Querier, themeID int64, relPath string) (Asset, bool, error) {
	var a Asset
	err := q.QueryRow(ctx, `SELECT id, theme_id, path, kind, content_type, data, sha256, size_bytes FROM theme_package_assets WHERE theme_id = ? AND path = ?`, themeID, relPath).
		Scan(&a.ID, &a.ThemeID, &a.Path, &a.Kind, &a.ContentType, &a.Data, &a.SHA256, &a.SizeBytes)
	if errors.Is(err, sql.ErrNoRows) {
		return Asset{}, false, nil
	}
	return a, err == nil, err
}

// ExportZip packs an installed theme package back into a .neopkg archive.
func ExportZip(ctx context.Context, q store.Querier, id int64) (Record, []byte, error) {
	rec, found, err := Get(ctx, q, id)
	if err != nil {
		return Record{}, nil, err
	}
	if !found {
		return Record{}, nil, ErrNotFound
	}
	assets, err := ListAssets(ctx, q, id)
	if err != nil {
		return Record{}, nil, err
	}
	files := map[string][]byte{
		"manifest.json": []byte(rec.ManifestJSON),
	}
	for _, a := range assets {
		files[a.Path] = a.Data
	}
	if rec.Manifest.Theme != nil && rec.Manifest.Theme.CustomCSS != "" && rec.CustomCSS != "" {
		files[rec.Manifest.Theme.CustomCSS] = []byte(rec.CustomCSS + "\n")
	}
	raw, err := extkit.PackFS(mapFS(files))
	if err != nil {
		return Record{}, nil, err
	}
	if rec.SignatureJSON != "" {
		if sig, err := extkit.ParseSignature([]byte(rec.SignatureJSON)); err == nil {
			if withSig, err := extkit.WithSignature(raw, sig); err == nil {
				raw = withSig
			}
		}
	}
	return rec, raw, nil
}

// ListDepartmentOverrides reads all department theme overrides.
func ListDepartmentOverrides(ctx context.Context, q store.Querier) ([]DepartmentOverride, error) {
	rows, err := q.Query(ctx, `SELECT department_id, theme_package_id, theme_mode, accent_light, accent_dark, updated_by, updated_at FROM department_themes ORDER BY department_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DepartmentOverride{}
	for rows.Next() {
		var o DepartmentOverride
		var pkgID sql.NullInt64
		if err := rows.Scan(&o.DepartmentID, &pkgID, &o.ThemeMode, &o.AccentLight, &o.AccentDark, &o.UpdatedBy, &o.UpdatedAt); err != nil {
			return nil, err
		}
		if pkgID.Valid {
			o.ThemePackageID = pkgID.Int64
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// GetDepartmentOverride reads one department's theme override.
func GetDepartmentOverride(ctx context.Context, q store.Querier, deptID int64) (DepartmentOverride, bool, error) {
	var o DepartmentOverride
	var pkgID sql.NullInt64
	err := q.QueryRow(ctx, `SELECT department_id, theme_package_id, theme_mode, accent_light, accent_dark, updated_by, updated_at FROM department_themes WHERE department_id = ?`, deptID).
		Scan(&o.DepartmentID, &pkgID, &o.ThemeMode, &o.AccentLight, &o.AccentDark, &o.UpdatedBy, &o.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return DepartmentOverride{}, false, nil
	}
	if err != nil {
		return DepartmentOverride{}, false, err
	}
	if pkgID.Valid {
		o.ThemePackageID = pkgID.Int64
	}
	return o, true, nil
}

// SaveDepartmentOverride upserts one department's post-sign-in theme override.
func SaveDepartmentOverride(ctx context.Context, q store.Querier, o DepartmentOverride, now time.Time) error {
	var pkgID any
	if o.ThemePackageID > 0 {
		pkgID = o.ThemePackageID
	}
	ts := store.TimeValue(now)
	res, err := q.Exec(ctx, `UPDATE department_themes SET theme_package_id = ?, theme_mode = ?, accent_light = ?, accent_dark = ?, updated_by = ?, updated_at = ? WHERE department_id = ?`,
		pkgID, o.ThemeMode, o.AccentLight, o.AccentDark, o.UpdatedBy, ts, o.DepartmentID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	_, err = q.Exec(ctx, `INSERT INTO department_themes (department_id, theme_package_id, theme_mode, accent_light, accent_dark, updated_by, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		o.DepartmentID, pkgID, o.ThemeMode, o.AccentLight, o.AccentDark, o.UpdatedBy, ts)
	return err
}

// DeleteDepartmentOverride clears one department's theme override.
func DeleteDepartmentOverride(ctx context.Context, q store.Querier, deptID int64) error {
	_, err := q.Exec(ctx, `DELETE FROM department_themes WHERE department_id = ?`, deptID)
	return err
}

// ResetAll clears the server-wide active theme package (and legacy theme_id),
// and when all is true clears every department override too.
func ResetAll(ctx context.Context, q store.Querier, all bool, now time.Time) error {
	if err := branding.SetConfig(ctx, q, KeyThemePackageID, "", now); err != nil {
		return err
	}
	if err := branding.SetConfig(ctx, q, branding.KeyThemeID, "", now); err != nil {
		return err
	}
	if all {
		if _, err := q.Exec(ctx, `DELETE FROM department_themes`); err != nil {
			return err
		}
	}
	_, err := BumpRevision(ctx, q, now)
	return err
}

// ListTrustedKeys returns all trusted publisher Ed25519 keys.
func ListTrustedKeys(ctx context.Context, q store.Querier) ([]TrustedKeyRecord, error) {
	rows, err := q.Query(ctx, `SELECT id, key_id, name, public_key, trusted_by, created_at FROM extension_trusted_keys ORDER BY lower(name), key_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TrustedKeyRecord{}
	for rows.Next() {
		var k TrustedKeyRecord
		if err := rows.Scan(&k.ID, &k.KeyID, &k.Name, &k.PublicKey, &k.TrustedBy, &k.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// AddTrustedKey inserts a new trusted publisher Ed25519 public key.
func AddTrustedKey(ctx context.Context, q store.Querier, keyID, name, pubKey string, trustedBy *int64, now time.Time) (TrustedKeyRecord, error) {
	if _, err := extkit.ParsePublicKey(pubKey); err != nil {
		return TrustedKeyRecord{}, err
	}
	ts := store.TimeValue(now)
	id, err := q.Insert(ctx, `INSERT INTO extension_trusted_keys (key_id, name, public_key, trusted_by, created_at) VALUES (?, ?, ?, ?, ?)`,
		keyID, name, pubKey, trustedBy, ts)
	if err != nil {
		return TrustedKeyRecord{}, err
	}
	return TrustedKeyRecord{ID: id, KeyID: keyID, Name: name, PublicKey: pubKey, TrustedBy: trustedBy, CreatedAt: httpx.TimeOf(now)}, nil
}

// DeleteTrustedKey removes a trusted key by ID.
func DeleteTrustedKey(ctx context.Context, q store.Querier, id int64) error {
	res, err := q.Exec(ctx, `DELETE FROM extension_trusted_keys WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrKeyNotFound
	}
	return nil
}

// PackageSigner remembers the last verified signer key for a package ID across
// package deletions until the owner lifts it or confirms a different signer.
type PackageSigner struct {
	PackageID   string     `json:"package_id"`
	SignerKeyID string     `json:"signer_key_id"`
	UpdatedAt   httpx.Time `json:"updated_at"`
}

// GetPackageSigner returns the remembered signer for packageID, if any.
func GetPackageSigner(ctx context.Context, q store.Querier, packageID string) (PackageSigner, bool, error) {
	var ps PackageSigner
	err := q.QueryRow(ctx, `SELECT package_id, signer_key_id, updated_at FROM extension_package_signers WHERE package_id = ?`, packageID).
		Scan(&ps.PackageID, &ps.SignerKeyID, &ps.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return PackageSigner{}, false, nil
	}
	return ps, err == nil, err
}

// ListPackageSigners returns all remembered package signers sorted by package ID.
func ListPackageSigners(ctx context.Context, q store.Querier) ([]PackageSigner, error) {
	rows, err := q.Query(ctx, `SELECT package_id, signer_key_id, updated_at FROM extension_package_signers ORDER BY package_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PackageSigner{}
	for rows.Next() {
		var ps PackageSigner
		if err := rows.Scan(&ps.PackageID, &ps.SignerKeyID, &ps.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, ps)
	}
	return out, rows.Err()
}

// UpsertPackageSigner records the latest verified signer key ID for packageID.
func UpsertPackageSigner(ctx context.Context, q store.Querier, packageID, signerKeyID string, now time.Time) error {
	ts := store.TimeValue(now)
	res, err := q.Exec(ctx, `UPDATE extension_package_signers SET signer_key_id = ?, updated_at = ? WHERE package_id = ?`,
		signerKeyID, ts, packageID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	_, err = q.Exec(ctx, `INSERT INTO extension_package_signers (package_id, signer_key_id, updated_at) VALUES (?, ?, ?)`,
		packageID, signerKeyID, ts)
	return err
}

// DeletePackageSigner lifts the remembered signer pin for packageID.
func DeletePackageSigner(ctx context.Context, q store.Querier, packageID string) error {
	res, err := q.Exec(ctx, `DELETE FROM extension_package_signers WHERE package_id = ?`, packageID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListDirectories returns all configured extension directory feeds.
func ListDirectories(ctx context.Context, q store.Querier) ([]DirectoryRecord, error) {
	rows, err := q.Query(ctx, `SELECT id, name, url, key_id, public_key, enabled, last_synced_at, last_index_updated_at, last_error, created_at, updated_at FROM extension_directories ORDER BY lower(name), id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DirectoryRecord{}
	for rows.Next() {
		var d DirectoryRecord
		var enabled int
		if err := rows.Scan(&d.ID, &d.Name, &d.URL, &d.KeyID, &d.PublicKey, &enabled, &d.LastSyncedAt, &d.LastIndexUpdatedAt, &d.LastError, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, err
		}
		d.Enabled = enabled != 0
		out = append(out, d)
	}
	return out, rows.Err()
}

// GetDirectory reads one directory feed by ID.
func GetDirectory(ctx context.Context, q store.Querier, id int64) (DirectoryRecord, bool, error) {
	var d DirectoryRecord
	var enabled int
	err := q.QueryRow(ctx, `SELECT id, name, url, key_id, public_key, enabled, last_synced_at, last_index_updated_at, last_error, created_at, updated_at FROM extension_directories WHERE id = ?`, id).
		Scan(&d.ID, &d.Name, &d.URL, &d.KeyID, &d.PublicKey, &enabled, &d.LastSyncedAt, &d.LastIndexUpdatedAt, &d.LastError, &d.CreatedAt, &d.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return DirectoryRecord{}, false, nil
	}
	if err != nil {
		return DirectoryRecord{}, false, err
	}
	d.Enabled = enabled != 0
	return d, true, nil
}

// AddDirectory stores a new signed extension directory feed.
func AddDirectory(ctx context.Context, q store.Querier, name, url, keyID, pubKey string, now time.Time) (DirectoryRecord, error) {
	if _, err := extkit.ParsePublicKey(pubKey); err != nil {
		return DirectoryRecord{}, err
	}
	ts := store.TimeValue(now)
	id, err := q.Insert(ctx, `INSERT INTO extension_directories (name, url, key_id, public_key, enabled, created_at, updated_at) VALUES (?, ?, ?, ?, 1, ?, ?)`,
		name, url, keyID, pubKey, ts, ts)
	if err != nil {
		return DirectoryRecord{}, err
	}
	return DirectoryRecord{ID: id, Name: name, URL: url, KeyID: keyID, PublicKey: pubKey, Enabled: true, CreatedAt: httpx.TimeOf(now), UpdatedAt: httpx.TimeOf(now)}, nil
}

// UpdateDirectorySync records the result of syncing a directory feed. When
// indexUpdatedAt is non-empty, last_index_updated_at advances to it.
func UpdateDirectorySync(ctx context.Context, q store.Querier, id int64, indexUpdatedAt, lastErr string, now time.Time) error {
	ts := store.TimeValue(now)
	if indexUpdatedAt != "" {
		_, err := q.Exec(ctx, `UPDATE extension_directories SET last_synced_at = ?, last_index_updated_at = ?, last_error = ?, updated_at = ? WHERE id = ?`,
			ts, indexUpdatedAt, lastErr, ts, id)
		return err
	}
	_, err := q.Exec(ctx, `UPDATE extension_directories SET last_synced_at = ?, last_error = ?, updated_at = ? WHERE id = ?`,
		ts, lastErr, ts, id)
	return err
}

// DeleteDirectory removes a directory feed by ID.
func DeleteDirectory(ctx context.Context, q store.Querier, id int64) error {
	res, err := q.Exec(ctx, `DELETE FROM extension_directories WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrDirectoryNotFound
	}
	return nil
}

func scanRecord(s interface{ Scan(...any) error }) (Record, error) {
	var r Record
	var signed int
	if err := s.Scan(&r.ID, &r.PackageID, &r.Name, &r.Version, &r.Description, &r.Author, &r.License,
		&r.ManifestJSON, &r.SignatureJSON, &signed, &r.SignerKeyID, &r.SourceKind, &r.SourceURL,
		&r.SHA256, &r.CustomCSS, &r.Revision, &r.InstalledBy, &r.CreatedAt, &r.UpdatedAt); err != nil {
		return Record{}, err
	}
	r.Signed = signed != 0
	if err := json.Unmarshal([]byte(r.ManifestJSON), &r.Manifest); err != nil {
		return Record{}, fmt.Errorf("theme %d manifest: %w", r.ID, err)
	}
	return r, nil
}
