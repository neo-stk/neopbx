package identity

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"image"
	_ "image/png" // DecodeConfig reads PNG
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	_ "golang.org/x/image/webp" // and WebP
)

// MaxIconBytes is the largest provider icon, in bytes, and MaxIconSide
// the longest side of a PNG or WebP icon, in pixels: the sign-in page
// shows it small (#2531).
const (
	MaxIconBytes = 128 << 10
	MaxIconSide  = 1024
)

var (
	ErrIconInvalid  = errors.New("icon_invalid")
	ErrIconTooLarge = errors.New("icon_too_large")
)

// ProviderIcon is the stored image and its version.
type ProviderIcon struct {
	Data        []byte
	ContentType string
	SHA256      string
}

// iconType checks the bytes independently of upload metadata.
func iconType(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp"
	case isSVG(data):
		return "image/svg+xml"
	default:
		return ""
	}
}

func isSVG(data []byte) bool {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(data) {
		return false
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	depth := 0
	seenRoot := false
	for {
		start := dec.InputOffset()
		token, err := dec.Token()
		if err == io.EOF {
			return seenRoot && depth == 0
		}
		if err != nil {
			return false
		}
		raw := data[start:dec.InputOffset()]
		switch t := token.(type) {
		case xml.StartElement:
			if depth == 0 {
				if seenRoot || t.Name.Local != "svg" || t.Name.Space != "http://www.w3.org/2000/svg" {
					return false
				}
				seenRoot = true
			}
			if bytes.ContainsRune(raw, '&') {
				return false
			}
			attrs := make(map[xml.Name]bool, len(t.Attr))
			for _, attr := range t.Attr {
				if attrs[attr.Name] {
					return false
				}
				attrs[attr.Name] = true
			}
			depth++
		case xml.EndElement:
			depth--
		case xml.CharData:
			cdata := bytes.HasPrefix(raw, []byte("<![CDATA["))
			if depth == 0 && (cdata || len(bytes.Trim(t, " \t\r\n")) != 0) {
				return false
			}
			if !cdata && bytes.ContainsRune(raw, '&') {
				return false
			}
		case xml.Directive:
			return false
		case xml.ProcInst:
			if strings.EqualFold(t.Target, "xml") && (start != 0 || t.Target != "xml") {
				return false
			}
		}
	}
}

// GetProviderIcon reads the image and, on the public route, checks that
// the provider is enabled in the same query.
func GetProviderIcon(ctx context.Context, q store.Querier, id int64, enabledOnly bool) (ProviderIcon, bool, error) {
	var icon ProviderIcon
	err := q.QueryRow(ctx, `SELECT icon_data, icon_content_type, icon_sha256 FROM oidc_providers
		WHERE id = ? AND icon_sha256 <> '' AND (? = 0 OR enabled = 1)`, id, flag(enabledOnly)).
		Scan(&icon.Data, &icon.ContentType, &icon.SHA256)
	if errors.Is(err, sql.ErrNoRows) {
		return ProviderIcon{}, false, nil
	}
	return icon, err == nil, err
}

// SetProviderIcon checks and stores the image, returning its version.
func SetProviderIcon(ctx context.Context, tx *store.Tx, proof signinproof.Proof, id int64, data []byte, now time.Time) (string, error) {
	if err := signinproof.Require(proof); err != nil {
		return "", err
	}
	if len(data) > MaxIconBytes {
		return "", ErrIconTooLarge
	}
	contentType := iconType(data)
	if contentType == "" {
		return "", ErrIconInvalid
	}
	if contentType != "image/svg+xml" {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > MaxIconSide || cfg.Height > MaxIconSide {
			return "", ErrIconInvalid
		}
	}
	sum := sha256.Sum256(data)
	version := hex.EncodeToString(sum[:])
	err := writeProviderIcon(ctx, tx, proof, id, data, contentType, version, now)
	return version, err
}

// RemoveProviderIcon clears the image. Removing it again also succeeds.
func RemoveProviderIcon(ctx context.Context, tx *store.Tx, proof signinproof.Proof, id int64, now time.Time) error {
	if err := signinproof.Require(proof); err != nil {
		return err
	}
	return writeProviderIcon(ctx, tx, proof, id, nil, "", "", now)
}

func writeProviderIcon(ctx context.Context, tx *store.Tx, proof signinproof.Proof, id int64, data []byte, contentType, version string, now time.Time) error {
	if err := signinproof.Require(proof); err != nil {
		return err
	}
	res, err := tx.Exec(ctx, `UPDATE oidc_providers
		SET icon_data = ?, icon_content_type = ?, icon_sha256 = ?, updated_at = ? WHERE id = ?`,
		data, contentType, version, store.TimeValue(now), id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrProviderMissing
	}
	return err
}
