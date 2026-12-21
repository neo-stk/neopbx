package branding

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	_ "image/jpeg" // DecodeConfig reads JPEG
	_ "image/png"  // PNG
	"time"
	"unicode/utf8"

	_ "golang.org/x/image/webp" // and WebP

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The pictures an admin can upload.
const (
	KindLogo     = "logo"      // the logo on light backgrounds
	KindLogoDark = "logo_dark" // the logo on dark backgrounds
	KindFavicon  = "favicon"   // the browser tab's icon
)

// Kinds are the pictures in their order.
var Kinds = []string{KindLogo, KindLogoDark, KindFavicon}

// ValidKind reports a kind of picture.
func ValidKind(k string) bool { return k == KindLogo || k == KindLogoDark || k == KindFavicon }

// The types a picture may have.
const (
	TypePNG  = "image/png"
	TypeJPEG = "image/jpeg"
	TypeWebP = "image/webp"
	TypeSVG  = "image/svg+xml"
)

// Largest pictures, in bytes, and the largest side of a PNG or JPEG.
const (
	MaxLogoBytes    = 512 << 10
	MaxFaviconBytes = 128 << 10
	MaxPictureSide  = 4096
)

// MaxBytes is the largest file of a kind.
func MaxBytes(kind string) int {
	if kind == KindFavicon {
		return MaxFaviconBytes
	}
	return MaxLogoBytes
}

// Types are the types a kind of picture takes.
func Types(kind string) []string {
	if kind == KindFavicon {
		return []string{TypeSVG, TypePNG}
	}
	return []string{TypeSVG, TypePNG, TypeJPEG, TypeWebP}
}

// File is an uploaded picture.
type File struct {
	Kind        string
	ContentType string
	SHA256      string
	Size        int
	UpdatedAt   httpx.Time
	data        []byte
}

// Data is the file's bytes.
func (f File) Data() []byte { return f.data }

// Why a picture is refused; each is the end of a language key
// (api_errors.picture_<reason>).
const (
	RefusedType     = "type"      // not one of the kind's types
	RefusedMismatch = "mismatch"  // the bytes are another type than named
	RefusedTooLarge = "too_large" // over MaxBytes
	RefusedSize     = "size"      // a side over MaxPictureSide, or none
	RefusedSVG      = "svg"       // not one SVG image
	RefusedSVGParts = "svg_parts" // SVG with parts that run or load something
)

// PictureError is a refused picture: the reason, and for RefusedSVGParts
// the parts.
type PictureError struct {
	Reason string
	Parts  []string
}

func (e *PictureError) Error() string { return "branding: picture refused: " + e.Reason }

// sniff names the type the bytes have, "" for none of ours.
func sniff(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return TypePNG
	case bytes.HasPrefix(b, []byte{0xff, 0xd8, 0xff}):
		return TypeJPEG
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return TypeWebP
	}
	return ""
}

// CheckPicture checks an upload: the type must be one the kind takes and
// the one the bytes have, the size within the limits, a PNG or JPEG at
// most MaxPictureSide on each side, and SVG markup one image that the
// cleaner keeps as it is: markup with parts that run or load something is
// refused with those parts named, never stored cleaned behind the admin's
// back. It returns the bytes to store.
func CheckPicture(kind, contentType string, data []byte) ([]byte, error) {
	allowed := false
	for _, t := range Types(kind) {
		allowed = allowed || t == contentType
	}
	if !allowed {
		return nil, &PictureError{Reason: RefusedType}
	}
	if len(data) == 0 {
		return nil, &PictureError{Reason: RefusedMismatch}
	}
	if len(data) > MaxBytes(kind) {
		return nil, &PictureError{Reason: RefusedTooLarge}
	}
	if contentType == TypeSVG {
		if sniff(data) != "" || !utf8.Valid(data) {
			return nil, &PictureError{Reason: RefusedMismatch}
		}
		removed, ok := SVGRemovals(string(data))
		if !ok {
			return nil, &PictureError{Reason: RefusedSVG}
		}
		if len(removed) > 0 {
			return nil, &PictureError{Reason: RefusedSVGParts, Parts: removed}
		}
		return []byte(SanitizeSVG(string(data))), nil
	}
	if sniff(data) != contentType {
		return nil, &PictureError{Reason: RefusedMismatch}
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, &PictureError{Reason: RefusedMismatch}
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > MaxPictureSide || cfg.Height > MaxPictureSide {
		return nil, &PictureError{Reason: RefusedSize}
	}
	return data, nil
}

// PutFile stores a checked picture, replacing the kind's one.
func PutFile(ctx context.Context, q store.Querier, kind, contentType string, data []byte, now time.Time) (File, error) {
	sum := sha256.Sum256(data)
	f := File{Kind: kind, ContentType: contentType, SHA256: hex.EncodeToString(sum[:]), Size: len(data), UpdatedAt: httpx.TimeOf(now), data: data}
	_, err := q.Exec(ctx, `INSERT INTO branding_files (kind, content_type, data, sha256, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (kind) DO UPDATE SET content_type = excluded.content_type, data = excluded.data, sha256 = excluded.sha256,
		updated_at = excluded.updated_at`, kind, contentType, data, f.SHA256, store.TimeValue(now))
	return f, err
}

// ErrNoFile is a kind without an uploaded picture.
var ErrNoFile = errors.New("branding: no picture")

// DeleteFile removes the kind's picture.
func DeleteFile(ctx context.Context, q store.Querier, kind string) error {
	res, err := q.Exec(ctx, `DELETE FROM branding_files WHERE kind = ?`, kind)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoFile
	}
	return nil
}

func readFiles(ctx context.Context, q store.Querier) (map[string]File, error) {
	rows, err := q.Query(ctx, `SELECT kind, content_type, data, sha256, updated_at FROM branding_files`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]File{}
	for rows.Next() {
		var f File
		if err := rows.Scan(&f.Kind, &f.ContentType, &f.data, &f.SHA256, &f.UpdatedAt); err != nil {
			return nil, err
		}
		f.Size = len(f.data)
		out[f.Kind] = f
	}
	return out, rows.Err()
}
