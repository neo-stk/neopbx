package extkit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
)

// Directory feed and remote fetch limits.
const (
	MaxDirectoryIndexBytes = 2 << 20
	FetchTimeout           = 15 * time.Second
)

// DirectoryIndex is a signed catalog of theme and plugin packages shared by
// NeoPBX and NeoDesk.
type DirectoryIndex struct {
	SchemaVersion int              `json:"schema_version"`
	Name          string           `json:"name"`
	UpdatedAt     string           `json:"updated_at"`
	Packages      []DirectoryEntry `json:"packages"`
}

// DirectoryEnvelope wraps the canonical raw index JSON alongside its detached
// Ed25519 signature so verification checks exact bytes.
type DirectoryEnvelope struct {
	IndexJSON json.RawMessage `json:"index"`
	Signature Signature       `json:"signature"`
}

// DirectoryEntry describes one package offered in a directory catalog.
type DirectoryEntry struct {
	ID          string   `json:"id"`
	Kind        string   `json:"kind"`
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Description string   `json:"description,omitempty"`
	Author      string   `json:"author,omitempty"`
	License     string   `json:"license,omitempty"`
	Products    []string `json:"products"`
	DownloadURL string   `json:"download_url"`
	SHA256      string   `json:"sha256"`
	SizeBytes   int64    `json:"size_bytes,omitempty"`
}

// FetchOptions configures SSRF-guarded remote fetches.
type FetchOptions struct {
	AllowedNetworks []netip.Prefix
	AllowHTTP       bool
	Timeout         time.Duration
}

// FetchBytes downloads a bounded response from rawURL using ssrfguard.
func FetchBytes(ctx context.Context, rawURL string, maxBytes int64, opts FetchOptions) ([]byte, error) {
	u, err := ssrfguard.CheckURL(rawURL, opts.AllowHTTP)
	if err != nil {
		return nil, err
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = FetchTimeout
	}
	pol := ssrfguard.Policy{Allowed: opts.AllowedNetworks, RedirectToHTTP: opts.AllowHTTP}
	client := pol.HTTPClient(timeout)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "NeoPBX-Extensions/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("remote server returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("remote response exceeds %d bytes", maxBytes)
	}
	return data, nil
}

// FetchPackage downloads a package archive from rawURL with SSRF protection.
func FetchPackage(ctx context.Context, rawURL string, opts FetchOptions) ([]byte, error) {
	return FetchBytes(ctx, rawURL, MaxArchiveBytes, opts)
}

// FetchDirectory fetches and strictly verifies a signed directory envelope
// against the configured trusted keys.
func FetchDirectory(ctx context.Context, rawURL string, keys []TrustedKey, opts FetchOptions) (DirectoryIndex, VerifyResult, error) {
	raw, err := FetchBytes(ctx, rawURL, MaxDirectoryIndexBytes, opts)
	if err != nil {
		return DirectoryIndex{}, VerifyResult{}, err
	}
	if err := checkNoDuplicateJSONKeys(raw); err != nil {
		return DirectoryIndex{}, VerifyResult{}, fmt.Errorf("parse directory envelope: %w", err)
	}
	var env DirectoryEnvelope
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&env); err != nil {
		return DirectoryIndex{}, VerifyResult{}, fmt.Errorf("parse directory envelope: %w", err)
	}
	if len(env.IndexJSON) == 0 {
		return DirectoryIndex{}, VerifyResult{}, errors.New("directory envelope is missing index")
	}
	res := VerifyDirectoryIndex(env.IndexJSON, env.Signature, keys)
	if !res.Verified {
		return DirectoryIndex{}, res, fmt.Errorf("directory signature rejected: %s", res.Reason)
	}
	if err := checkNoDuplicateJSONKeys(env.IndexJSON); err != nil {
		return DirectoryIndex{}, res, fmt.Errorf("parse directory index: %w", err)
	}
	var idx DirectoryIndex
	idec := json.NewDecoder(strings.NewReader(string(env.IndexJSON)))
	idec.DisallowUnknownFields()
	if err := idec.Decode(&idx); err != nil {
		return DirectoryIndex{}, res, fmt.Errorf("parse directory index: %w", err)
	}
	if idx.SchemaVersion != SchemaVersion {
		return DirectoryIndex{}, res, fmt.Errorf("unsupported directory schema_version %d", idx.SchemaVersion)
	}
	if _, err := time.Parse(time.RFC3339, idx.UpdatedAt); err != nil {
		return DirectoryIndex{}, res, fmt.Errorf("invalid directory updated_at %q", idx.UpdatedAt)
	}
	for _, entry := range idx.Packages {
		if !opts.AllowHTTP {
			if !validHTTPSURL(entry.DownloadURL) {
				return DirectoryIndex{}, res, fmt.Errorf("directory entry %q has non-HTTPS download URL", entry.ID)
			}
		} else if _, err := ssrfguard.CheckURL(entry.DownloadURL, true); err != nil {
			return DirectoryIndex{}, res, fmt.Errorf("directory entry %q has invalid download URL: %w", entry.ID, err)
		}
		if len(entry.SHA256) != 64 {
			return DirectoryIndex{}, res, fmt.Errorf("directory entry %q is missing a valid SHA-256 digest", entry.ID)
		}
	}
	return idx, res, nil
}

// CheckArchiveSHA256 verifies that raw matches expectedHex (case-insensitive).
func CheckArchiveSHA256(raw []byte, expectedHex string) error {
	sum := sha256.Sum256(raw)
	got := hex.EncodeToString(sum[:])
	if !strings.EqualFold(got, strings.TrimSpace(expectedHex)) {
		return fmt.Errorf("archive SHA-256 mismatch: got %s, expected %s", got, expectedHex)
	}
	return nil
}
