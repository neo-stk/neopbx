package extkit

import (
	"crypto/ed25519"
	"embed"
	"io/fs"
	"slices"
	"strings"
)

//go:embed all:builtin/slate-cyan
var builtinSlateCyanFS embed.FS

// OfficialPackagePrefix is reserved for packages signed with NeoPBX's official
// signing key.
const OfficialPackagePrefix = "org.neopbx."

// OfficialKeyID is the key identifier for NeoPBX's official package signing key.
const OfficialKeyID = "neopbx-official-1"

// officialReleasePublicKey holds the 32-byte Ed25519 public key from
// neopbx-server/updater/release-key.pub.
var officialReleasePublicKey = ed25519.PublicKey{
	0x40, 0x5b, 0x7a, 0x53, 0xc8, 0xc4, 0x0d, 0x14,
	0xcb, 0xdf, 0xff, 0x1a, 0x3c, 0x4d, 0xb4, 0x6f,
	0x37, 0xed, 0x5b, 0xc1, 0xf9, 0x8b, 0x83, 0xb4,
	0xad, 0x27, 0x5e, 0x49, 0x4d, 0xad, 0xb1, 0xa6,
}

// BuiltinThemeIDs lists the demo theme package IDs embedded in the binary.
var BuiltinThemeIDs = []string{"org.neopbx.theme.slate-cyan"}

// IsBuiltinPackageID reports whether id belongs to a built-in package shipped
// inside the server binary.
func IsBuiltinPackageID(id string) bool {
	return slices.Contains(BuiltinThemeIDs, strings.ToLower(strings.TrimSpace(id)))
}

// IsOfficialPackageID reports whether id is org.neopbx or uses the reserved
// org.neopbx. prefix.
func IsOfficialPackageID(id string) bool {
	norm := strings.ToLower(strings.TrimSpace(id))
	return norm == "org.neopbx" || strings.HasPrefix(norm, OfficialPackagePrefix)
}

// IsOfficialKeyID reports whether keyID belongs to NeoPBX's built-in official keys.
func IsOfficialKeyID(keyID string) bool {
	return strings.EqualFold(strings.TrimSpace(keyID), OfficialKeyID)
}

// OfficialTrustedKeys returns the immutable NeoPBX publisher signing keys
// allowed to sign packages under OfficialPackagePrefix.
func OfficialTrustedKeys() []TrustedKey {
	pub := make(ed25519.PublicKey, len(officialReleasePublicKey))
	copy(pub, officialReleasePublicKey)
	return []TrustedKey{{
		KeyID:     OfficialKeyID,
		Name:      "NeoPBX",
		PublicKey: pub,
		Official:  true,
	}}
}

// SlateCyanBundle returns the embedded Slate Cyan demo theme bundle and its
// deterministic .neopkg archive bytes.
func SlateCyanBundle() (*Bundle, []byte, error) {
	sub, err := fs.Sub(builtinSlateCyanFS, "builtin/slate-cyan")
	if err != nil {
		return nil, nil, err
	}
	raw, err := PackFS(sub)
	if err != nil {
		return nil, nil, err
	}
	b, err := OpenZip(raw)
	if err != nil {
		return nil, nil, err
	}
	return b, raw, nil
}
