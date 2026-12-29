package extkit

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"
)

// SignatureFile is the detached signature filename inside a package zip.
const SignatureFile = "signature.json"

// SignatureAlgorithm is the only supported package signature algorithm.
const SignatureAlgorithm = "ed25519"

var reKeyID = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,63}$`)

// ValidKeyID reports whether id is a valid publisher or directory key ID.
func ValidKeyID(id string) bool { return reKeyID.MatchString(id) }

// Signature is a detached Ed25519 signature over a package's canonical hashes.
type Signature struct {
	Algorithm      string `json:"algorithm"`
	KeyID          string `json:"key_id"`
	ManifestSHA256 string `json:"manifest_sha256"`
	FilesSHA256    string `json:"files_sha256"`
	SignedAt       string `json:"signed_at"`
	Signature      string `json:"signature"`
}

// TrustedKey is a publisher Ed25519 public key trusted by the host server.
type TrustedKey struct {
	KeyID     string
	Name      string
	PublicKey ed25519.PublicKey
}

// VerifyResult reports the outcome of checking a package or feed signature.
type VerifyResult struct {
	Signed     bool   `json:"signed"`
	Verified   bool   `json:"verified"`
	KeyID      string `json:"key_id,omitempty"`
	SignerName string `json:"signer_name,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

// ParsePublicKey decodes an Ed25519 public key from base64 (standard or URL)
// or hex.
func ParsePublicKey(raw string) (ed25519.PublicKey, error) {
	s := strings.TrimSpace(raw)
	if len(s) == 64 {
		b, err := hex.DecodeString(s)
		if err == nil && len(b) == ed25519.PublicKeySize {
			return ed25519.PublicKey(b), nil
		}
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.RawURLEncoding} {
		b, err := enc.DecodeString(s)
		if err == nil && len(b) == ed25519.PublicKeySize {
			return ed25519.PublicKey(b), nil
		}
	}
	return nil, errors.New("invalid Ed25519 public key (expected 32 bytes in base64 or hex)")
}

// ParseSignature parses signature.json strictly.
func ParseSignature(raw []byte) (Signature, error) {
	var s Signature
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return Signature{}, fmt.Errorf("parse %s: %w", SignatureFile, err)
	}
	if s.Algorithm != SignatureAlgorithm {
		return Signature{}, fmt.Errorf("unsupported signature algorithm %q", s.Algorithm)
	}
	if !reKeyID.MatchString(s.KeyID) {
		return Signature{}, fmt.Errorf("invalid signature key_id %q", s.KeyID)
	}
	if s.SignedAt != "" {
		if _, err := time.Parse(time.RFC3339, s.SignedAt); err != nil {
			return Signature{}, fmt.Errorf("invalid signed_at %q", s.SignedAt)
		}
	}
	if len(s.ManifestSHA256) != 64 || len(s.FilesSHA256) != 64 {
		return Signature{}, errors.New("signature hashes must be 64-character hex SHA-256 values")
	}
	sigBytes, err := base64.StdEncoding.DecodeString(s.Signature)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return Signature{}, errors.New("signature must be base64-encoded Ed25519 signature bytes")
	}
	return s, nil
}

func bundleSigningPayload(manifestSHA, filesSHA, keyID, signedAt string) []byte {
	return []byte("neopbx-ext-sig-v1\n" + manifestSHA + "\n" + filesSHA + "\n" + keyID + "\n" + signedAt)
}

func directorySigningPayload(indexSHA, keyID, signedAt string) []byte {
	return []byte("neopbx-ext-dir-v1\n" + indexSHA + "\n" + keyID + "\n" + signedAt)
}

// SignBundle creates a detached Ed25519 Signature over a bundle's raw
// manifest and file hashes.
func SignBundle(b *Bundle, keyID string, priv ed25519.PrivateKey, now time.Time) (Signature, error) {
	if b == nil {
		return Signature{}, errors.New("bundle is nil")
	}
	if !reKeyID.MatchString(keyID) {
		return Signature{}, fmt.Errorf("invalid key_id %q", keyID)
	}
	if len(priv) != ed25519.PrivateKeySize {
		return Signature{}, errors.New("invalid Ed25519 private key length")
	}
	signedAt := now.UTC().Format(time.RFC3339)
	filesSHA := b.FilesSHA256
	if filesSHA == "" {
		filesSHA = FilesDigest(b.Files)
	}
	payload := bundleSigningPayload(b.ManifestSHA256, filesSHA, keyID, signedAt)
	sigBytes := ed25519.Sign(priv, payload)
	return Signature{
		Algorithm:      SignatureAlgorithm,
		KeyID:          keyID,
		ManifestSHA256: b.ManifestSHA256,
		FilesSHA256:    filesSHA,
		SignedAt:       signedAt,
		Signature:      base64.StdEncoding.EncodeToString(sigBytes),
	}, nil
}

// VerifyBundleRaw checks a raw archive's signature before SVG cleanup alters
// any file digest, ensuring tampered or modified bytes never verify.
func VerifyBundleRaw(zipRaw []byte, keys []TrustedKey) (VerifyResult, error) {
	zr, err := zip.NewReader(bytes.NewReader(zipRaw), int64(len(zipRaw)))
	if err != nil {
		return VerifyResult{}, fmt.Errorf("open package archive: %w", err)
	}
	files := make(map[string][]byte, len(zr.File))
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		rel, err := CleanRelativePath(f.Name)
		if err != nil {
			return VerifyResult{}, err
		}
		rc, err := f.Open()
		if err != nil {
			return VerifyResult{}, err
		}
		var buf bytes.Buffer
		_, err = buf.ReadFrom(io.LimitReader(rc, MaxSingleAssetBytes+1))
		_ = rc.Close()
		if err != nil {
			return VerifyResult{}, err
		}
		files[rel] = buf.Bytes()
	}
	sigRaw, ok := files[SignatureFile]
	if !ok {
		return VerifyResult{Signed: false, Verified: false, Reason: "unsigned"}, nil
	}
	sig, err := ParseSignature(sigRaw)
	if err != nil {
		return VerifyResult{Signed: true, Verified: false, Reason: err.Error()}, nil
	}
	manifestRaw, ok := files["manifest.json"]
	if !ok {
		return VerifyResult{Signed: true, Verified: false, KeyID: sig.KeyID, Reason: "manifest.json missing"}, nil
	}
	mSum := sha256.Sum256(manifestRaw)
	mHex := hex.EncodeToString(mSum[:])
	fHex := FilesDigest(files)
	if !strings.EqualFold(sig.ManifestSHA256, mHex) || !strings.EqualFold(sig.FilesSHA256, fHex) {
		return VerifyResult{Signed: true, Verified: false, KeyID: sig.KeyID, Reason: "digest_mismatch"}, nil
	}
	return verifyPayload(bundleSigningPayload(mHex, fHex, sig.KeyID, sig.SignedAt), sig.KeyID, sig.Signature, keys), nil
}

// SignDirectoryIndex signs raw canonical directory index JSON bytes.
func SignDirectoryIndex(indexRaw []byte, keyID string, priv ed25519.PrivateKey, now time.Time) (Signature, error) {
	if !reKeyID.MatchString(keyID) {
		return Signature{}, fmt.Errorf("invalid key_id %q", keyID)
	}
	if len(priv) != ed25519.PrivateKeySize {
		return Signature{}, errors.New("invalid Ed25519 private key length")
	}
	sum := sha256.Sum256(indexRaw)
	idxHex := hex.EncodeToString(sum[:])
	signedAt := now.UTC().Format(time.RFC3339)
	sigBytes := ed25519.Sign(priv, directorySigningPayload(idxHex, keyID, signedAt))
	return Signature{
		Algorithm:      SignatureAlgorithm,
		KeyID:          keyID,
		ManifestSHA256: idxHex,
		FilesSHA256:    idxHex,
		SignedAt:       signedAt,
		Signature:      base64.StdEncoding.EncodeToString(sigBytes),
	}, nil
}

// VerifyDirectoryIndex verifies a signed directory feed JSON document against
// the trusted keys.
func VerifyDirectoryIndex(indexRaw []byte, sig Signature, keys []TrustedKey) VerifyResult {
	sum := sha256.Sum256(indexRaw)
	idxHex := hex.EncodeToString(sum[:])
	if sig.Algorithm != SignatureAlgorithm {
		return VerifyResult{Signed: true, Verified: false, KeyID: sig.KeyID, Reason: "unsupported_algorithm"}
	}
	if !strings.EqualFold(sig.FilesSHA256, idxHex) {
		return VerifyResult{Signed: true, Verified: false, KeyID: sig.KeyID, Reason: "digest_mismatch"}
	}
	return verifyPayload(directorySigningPayload(idxHex, sig.KeyID, sig.SignedAt), sig.KeyID, sig.Signature, keys)
}

func verifyPayload(payload []byte, keyID, sigB64 string, keys []TrustedKey) VerifyResult {
	sigBytes, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return VerifyResult{Signed: true, Verified: false, KeyID: keyID, Reason: "invalid_signature_bytes"}
	}
	var matched *TrustedKey
	for i := range keys {
		if keys[i].KeyID == keyID {
			matched = &keys[i]
			break
		}
	}
	if matched == nil || len(matched.PublicKey) != ed25519.PublicKeySize {
		return VerifyResult{Signed: true, Verified: false, KeyID: keyID, Reason: "unknown_key"}
	}
	if !ed25519.Verify(matched.PublicKey, payload, sigBytes) {
		return VerifyResult{Signed: true, Verified: false, KeyID: keyID, SignerName: matched.Name, Reason: "bad_signature"}
	}
	return VerifyResult{Signed: true, Verified: true, KeyID: keyID, SignerName: matched.Name}
}

// WithSignature returns a copy of a zip archive with signature.json written
// or replaced.
func WithSignature(zipRaw []byte, sig Signature) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(zipRaw), int64(len(zipRaw)))
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || f.Name == SignatureFile {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		var b bytes.Buffer
		_, err = b.ReadFrom(rc)
		_ = rc.Close()
		if err != nil {
			return nil, err
		}
		files[f.Name] = b.Bytes()
	}
	sigJSON, err := json.MarshalIndent(sig, "", "  ")
	if err != nil {
		return nil, err
	}
	files[SignatureFile] = append(sigJSON, '\n')
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, n := range names {
		hdr := &zip.FileHeader{Name: n, Method: zip.Deflate}
		hdr.SetMode(0o644)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if _, err := w.Write(files[n]); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
