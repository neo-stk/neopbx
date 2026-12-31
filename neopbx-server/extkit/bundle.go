package extkit

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/console/branding"
)

// Package bundle size and file count limits.
const (
	MaxArchiveBytes      = 10 << 20
	MaxUncompressedBytes = 20 << 20
	MaxFiles             = 128
	MaxManifestBytes     = 256 << 10
	MaxSignatureBytes    = 16 << 10
	MaxCustomCSSBytes    = 64 << 10
	MaxFontBytes         = 512 << 10
	MaxSingleAssetBytes  = 2 << 20
)

// Bundle is a parsed, validated extension or theme package archive.
type Bundle struct {
	Manifest       Manifest
	ManifestRaw    []byte
	Signature      *Signature
	Files          map[string][]byte
	ArchiveSHA256  string
	ManifestSHA256 string
	FilesSHA256    string
	RawCSS         string
	SanitizedCSS   string
}

// readZipFiles extracts package entries after enforcing archive size, entry
// count, symlink, duplicate path, single-file size, and total size limits.
func readZipFiles(raw []byte) (map[string][]byte, error) {
	if len(raw) == 0 {
		return nil, errors.New("package archive is empty")
	}
	if len(raw) > MaxArchiveBytes {
		return nil, fmt.Errorf("package archive exceeds %d bytes", MaxArchiveBytes)
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, fmt.Errorf("open package archive: %w", err)
	}
	if len(zr.File) > MaxFiles {
		return nil, fmt.Errorf("package archive has %d entries (max %d)", len(zr.File), MaxFiles)
	}
	files := make(map[string][]byte, len(zr.File))
	var total uint64
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("package archive contains symlink %q", f.Name)
		}
		rel, err := CleanRelativePath(f.Name)
		if err != nil {
			return nil, fmt.Errorf("invalid archive entry %q: %w", f.Name, err)
		}
		if _, dup := files[rel]; dup {
			return nil, fmt.Errorf("duplicate archive entry %q", rel)
		}
		if f.UncompressedSize64 > MaxSingleAssetBytes {
			return nil, fmt.Errorf("file %q exceeds %d bytes", rel, MaxSingleAssetBytes)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("read %q: %w", rel, err)
		}
		data, err := io.ReadAll(io.LimitReader(rc, MaxSingleAssetBytes+1))
		_ = rc.Close()
		if err != nil {
			return nil, fmt.Errorf("read %q: %w", rel, err)
		}
		if len(data) > MaxSingleAssetBytes {
			return nil, fmt.Errorf("file %q exceeds %d bytes", rel, MaxSingleAssetBytes)
		}
		total += uint64(len(data))
		if total > MaxUncompressedBytes {
			return nil, fmt.Errorf("package uncompressed size exceeds %d bytes", MaxUncompressedBytes)
		}
		files[rel] = data
	}
	return files, nil
}

// OpenZip reads, bounds-checks, parses, and validates a .neopkg/.zip bundle.
func OpenZip(raw []byte) (*Bundle, error) {
	files, err := readZipFiles(raw)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	return parseFiles(files, hex.EncodeToString(sum[:]))
}

// PackFS builds a deterministic zip archive from an fs.FS (useful for
// embedded built-in themes and CLI packing).
func PackFS(fsys fs.FS) ([]byte, error) {
	var paths []string
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == "." || d.IsDir() {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("symlink %q is not allowed in a package", p)
		}
		base := path.Base(p)
		if base == ".DS_Store" {
			return nil
		}
		rel, err := CleanRelativePath(p)
		if err != nil {
			return err
		}
		paths = append(paths, rel)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	if len(paths) > MaxFiles {
		return nil, fmt.Errorf("package has %d files (max %d)", len(paths), MaxFiles)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, rel := range paths {
		data, err := fs.ReadFile(fsys, rel)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		hdr := &zip.FileHeader{Name: rel, Method: zip.Deflate}
		hdr.SetMode(0o644)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if _, err := w.Write(data); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	if buf.Len() > MaxArchiveBytes {
		return nil, fmt.Errorf("packed archive exceeds %d bytes", MaxArchiveBytes)
	}
	return buf.Bytes(), nil
}

// PackDir packs a directory on disk into a deterministic .neopkg zip archive.
func PackDir(dir string) ([]byte, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", dir)
	}
	var paths []string
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("symlink %q is not allowed in a package", p)
		}
		if d.Name() == ".DS_Store" {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		clean, err := CleanRelativePath(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		paths = append(paths, clean)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	if len(paths) > MaxFiles {
		return nil, fmt.Errorf("package has %d files (max %d)", len(paths), MaxFiles)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, rel := range paths {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		hdr := &zip.FileHeader{Name: rel, Method: zip.Deflate}
		hdr.SetMode(0o644)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if _, err := w.Write(data); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// FilesDigest returns the canonical SHA-256 hex digest over all package
// files except signature.json, sorted by normalized relative path.
func FilesDigest(files map[string][]byte) string {
	names := make([]string, 0, len(files))
	for name := range files {
		if name == SignatureFile {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, name := range names {
		fs := sha256.Sum256(files[name])
		_, _ = fmt.Fprintf(h, "%s:%s\n", name, hex.EncodeToString(fs[:]))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func parseFiles(files map[string][]byte, archiveSHA string) (*Bundle, error) {
	manifestRaw, ok := files["manifest.json"]
	if !ok {
		return nil, errors.New("package is missing manifest.json")
	}
	if !utf8.Valid(manifestRaw) {
		return nil, errors.New("manifest.json must be valid UTF-8")
	}
	if len(manifestRaw) > MaxManifestBytes {
		return nil, fmt.Errorf("manifest.json exceeds %d bytes", MaxManifestBytes)
	}
	if err := checkNoDuplicateJSONKeys(manifestRaw); err != nil {
		return nil, fmt.Errorf("parse manifest.json: %w", err)
	}
	var m Manifest
	dec := json.NewDecoder(bytes.NewReader(manifestRaw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("parse manifest.json: %w", err)
	}
	hasFile := func(rel string) bool {
		_, exists := files[rel]
		return exists
	}
	if err := m.Validate(hasFile); err != nil {
		return nil, err
	}
	var sig *Signature
	if sigRaw, hasSig := files[SignatureFile]; hasSig {
		if len(sigRaw) > MaxSignatureBytes {
			return nil, fmt.Errorf("%s exceeds %d bytes", SignatureFile, MaxSignatureBytes)
		}
		parsed, err := ParseSignature(sigRaw)
		if err != nil {
			return nil, err
		}
		sig = &parsed
	}
	mSum := sha256.Sum256(manifestRaw)
	b := &Bundle{
		Manifest:       m,
		ManifestRaw:    manifestRaw,
		Signature:      sig,
		Files:          files,
		ArchiveSHA256:  archiveSHA,
		ManifestSHA256: hex.EncodeToString(mSum[:]),
		FilesSHA256:    FilesDigest(files),
	}
	if m.Kind == KindTheme && m.Theme != nil {
		if err := b.validateThemeAssets(); err != nil {
			return nil, err
		}
	}
	return b, nil
}

func (b *Bundle) validateThemeAssets() error {
	t := b.Manifest.Theme
	for _, a := range []struct {
		kind, rel string
	}{
		{branding.KindLogo, t.Assets.Logo},
		{branding.KindLogoDark, t.Assets.LogoDark},
		{branding.KindFavicon, t.Assets.Favicon},
		{"mail_logo", t.Assets.MailLogo},
	} {
		if a.rel == "" {
			continue
		}
		data := b.Files[a.rel]
		ct := detectImageContentType(a.rel, data)
		if ct == "" {
			return fmt.Errorf("asset %q has an unsupported image type", a.rel)
		}
		if a.kind == "mail_logo" {
			if ct != branding.TypePNG && ct != branding.TypeJPEG {
				return fmt.Errorf("mail_logo %q must be PNG or JPEG", a.rel)
			}
			if _, err := branding.CheckPicture(branding.KindLogo, ct, data); err != nil {
				return fmt.Errorf("mail_logo %q refused: %w", a.rel, err)
			}
			continue
		}
		cleaned, err := branding.CheckPicture(a.kind, ct, data)
		if err != nil {
			return fmt.Errorf("asset %q refused: %w", a.rel, err)
		}
		b.Files[a.rel] = cleaned
	}
	for _, ff := range t.FontFiles {
		data := b.Files[ff.File]
		if len(data) > MaxFontBytes {
			return fmt.Errorf("font %q exceeds %d bytes", ff.File, MaxFontBytes)
		}
		if len(data) < 4 || string(data[:4]) != "wOF2" {
			return fmt.Errorf("font %q is not a valid WOFF2 file", ff.File)
		}
	}
	if t.CustomCSS != "" {
		raw := b.Files[t.CustomCSS]
		if len(raw) > MaxCustomCSSBytes {
			return fmt.Errorf("custom CSS %q exceeds %d bytes", t.CustomCSS, MaxCustomCSSBytes)
		}
		cleaned, err := SanitizeThemeCSS(string(raw))
		if err != nil {
			return fmt.Errorf("custom CSS %q refused: %w", t.CustomCSS, err)
		}
		b.RawCSS = string(raw)
		b.SanitizedCSS = cleaned
	}
	return nil
}

// AssetContentType returns the safe Content-Type for a validated package asset.
func AssetContentType(rel string, data []byte) string {
	lower := strings.ToLower(rel)
	switch {
	case strings.HasSuffix(lower, ".woff2"):
		return "font/woff2"
	case strings.HasSuffix(lower, ".css"):
		return "text/css; charset=utf-8"
	default:
		return detectImageContentType(rel, data)
	}
}

func detectImageContentType(rel string, data []byte) string {
	lower := strings.ToLower(rel)
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return branding.TypePNG
	case bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}):
		return branding.TypeJPEG
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return branding.TypeWebP
	case strings.HasSuffix(lower, ".svg"):
		return branding.TypeSVG
	default:
		return ""
	}
}
