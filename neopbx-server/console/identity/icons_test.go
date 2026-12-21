package identity_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func TestProviderIconStore(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		now := time.Now()
		var id int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			var err error
			id, err = tx.Insert(ctx, `INSERT INTO oidc_providers
				(name, issuer_url, client_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
				"Test provider", "https://id.example", "neopbx", store.TimeValue(now), store.TimeValue(now))
			return err
		}); err != nil {
			t.Fatal(err)
		}

		svg := []byte(`<?xml version="1.0"?><!-- icon --><s:svg xmlns:s="http://www.w3.org/2000/svg"><s:title><![CDATA[One & two]]></s:title><s:script type="text/plain">example</s:script></s:svg>`)
		// A real PNG header padded to the largest size, a lossless WebP
		png := append(pngOf(t, 16, 16), make([]byte, identity.MaxIconBytes)...)[:identity.MaxIconBytes]
		webp := webpOf(64, 64)
		var lastHash string
		set := func(data []byte) error {
			return db.InTx(ctx, func(tx *store.Tx) error {
				hash, err := identity.SetProviderIcon(ctx, tx, signinproof.ForTest(), id, data, now)
				if err == nil {
					lastHash = hash
				}
				return err
			})
		}
		for _, test := range []struct {
			data []byte
			mime string
		}{
			{svg, "image/svg+xml"},
			{webp, "image/webp"},
			{png, "image/png"},
		} {
			if err := set(test.data); err != nil {
				t.Fatal(err)
			}
			icon, found, err := identity.GetProviderIcon(ctx, db, id, false)
			if err != nil || !found || !bytes.Equal(icon.Data, test.data) || icon.ContentType != test.mime ||
				icon.SHA256 != lastHash || lastHash != fmt.Sprintf("%x", sha256.Sum256(test.data)) {
				t.Errorf("stored %s: found %v, type %s, hash %s, error %v", test.mime, found, icon.ContentType, icon.SHA256, err)
			}
			if _, found, err := identity.GetProviderIcon(ctx, db, id, true); err != nil || found {
				t.Errorf("disabled provider's public icon: found %v, error %v", found, err)
			}
		}

		for _, text := range []string{
			"",
			"<svg/>",
			`<svg xmlns="http://www.w3.org/1999/xhtml"/>`,
			`<!DOCTYPE svg [<!ENTITY example "example">]><svg xmlns="http://www.w3.org/2000/svg"/>`,
			`<svg xmlns="http://www.w3.org/2000/svg"><title>&amp;</title></svg>`,
			`<svg xmlns="http://www.w3.org/2000/svg"><title></svg>`,
			`<svg xmlns="http://www.w3.org/2000/svg" width="1" width="2"/>`,
			`<svg xmlns="http://www.w3.org/2000/svg"/>trailing text`,
			`<svg xmlns="http://www.w3.org/2000/svg"/><svg xmlns="http://www.w3.org/2000/svg"/>`,
		} {
			if err := set([]byte(text)); !errors.Is(err, identity.ErrIconInvalid) {
				t.Errorf("accepted %q: %v", text, err)
			}
		}
		// A PNG or WebP icon has a size in pixels of 1 to MaxIconSide on
		// each side (#2531)
		for name, data := range map[string][]byte{
			"a PNG wider than an icon":   pngOf(t, identity.MaxIconSide+1, 1),
			"a WebP taller than an icon": webpOf(1, identity.MaxIconSide+1),
			"a PNG without its size":     []byte("\x89PNG\r\n\x1a\n"),
			"a WebP without its size":    []byte("RIFF\x04\x00\x00\x00WEBP"),
		} {
			if err := set(data); !errors.Is(err, identity.ErrIconInvalid) {
				t.Errorf("accepted %s: %v", name, err)
			}
		}
		if err := set(pngOf(t, identity.MaxIconSide, identity.MaxIconSide)); err != nil {
			t.Errorf("refused a PNG of the largest size: %v", err)
		}
		if err := set(png); err != nil {
			t.Fatal(err)
		}
		if err := set(append(png, 0)); !errors.Is(err, identity.ErrIconTooLarge) {
			t.Errorf("accepted oversize icon: %v", err)
		}
		if icon, found, err := identity.GetProviderIcon(ctx, db, id, false); err != nil || !found || !bytes.Equal(icon.Data, png) {
			t.Errorf("rejected upload replaced the image: found %v, error %v", found, err)
		}
		if err := db.InTx(ctx, func(tx *store.Tx) error { return identity.DeleteProvider(ctx, tx, signinproof.ForTest(), id) }); err != nil {
			t.Fatal(err)
		}
		if _, found, err := identity.GetProviderIcon(ctx, db, id, false); err != nil || found {
			t.Errorf("deleted provider's icon: found %v, error %v", found, err)
		}
		if err := set(svg); !errors.Is(err, identity.ErrProviderMissing) {
			t.Errorf("uploaded to a deleted provider: %v", err)
		}
	})
}

// pngOf is a PNG of w by h pixels.
func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// webpOf is the header of a lossless WebP of w by h pixels, as much as a
// reader of its size needs.
func webpOf(w, h int) []byte {
	p := make([]byte, 10)
	p[0] = 0x2f
	binary.LittleEndian.PutUint32(p[1:5], uint32(w-1)&0x3fff|(uint32(h-1)&0x3fff)<<14)
	out := binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(12+len(p)))
	out = binary.LittleEndian.AppendUint32(append(out, "WEBPVP8L"...), uint32(len(p)))
	return append(out, p...)
}
