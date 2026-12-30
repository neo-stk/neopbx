package extkit

import (
	"crypto/ed25519"
	"embed"
	"encoding/base64"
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

// officialReleasePublicKeyB64 is the 32-byte Ed25519 public key corresponding
// to neopbx-server/updater/release-key.pub.
const officialReleasePublicKeyB64 = "QFt6U8jEDRTL3/8aPE20bzftW8H5i4O0rSdeSU2tsaY="

// BuiltinThemeIDs lists the demo theme package IDs embedded in the binary.
var BuiltinThemeIDs = []string{"org.neopbx.theme.slate-cyan"}

// IsBuiltinPackageID reports whether id belongs to a built-in package shipped
// inside the server binary.
func IsBuiltinPackageID(id string) bool {
	return slices.Contains(BuiltinThemeIDs, strings.ToLower(strings.TrimSpace(id)))
}

// IsOfficialPackageID reports whether id uses the reserved org.neopbx. prefix.
func IsOfficialPackageID(id string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(id)), OfficialPackagePrefix)
}

// IsOfficialKeyID reports whether keyID belongs to NeoPBX's built-in official keys.
func IsOfficialKeyID(keyID string) bool {
	return strings.EqualFold(strings.TrimSpace(keyID), OfficialKeyID)
}

// OfficialTrustedKeys returns the immutable NeoPBX publisher signing keys
// allowed to sign packages under OfficialPackagePrefix.
func OfficialTrustedKeys() []TrustedKey {
	raw, err := base64.StdEncoding.DecodeString(officialReleasePublicKeyB64)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil
	}
	return []TrustedKey{{
		KeyID:     OfficialKeyID,
		Name:      "NeoPBX",
		PublicKey: ed25519.PublicKey(raw),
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
