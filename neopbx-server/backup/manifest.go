package backup

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Format is the manifest's "format", FormatVersion the archive layout a
// reader of this package understands.
const (
	Format        = "neopbx-backup"
	FormatVersion = 1
)

// The kinds of backup.
const (
	KindManual    = "manual"
	KindScheduled = "scheduled"
	// KindSafety is the backup a restore makes of the install it replaces.
	KindSafety = "safety"
)

// Content groups a manifest lists in Contents and LeftOut.
const (
	ContentDatabase = "database"
	ContentKeys     = "keys"
	ContentSettings = "settings_file"
)

// Manifest says what a backup is. It is the archive's first entry and is
// never encrypted, so a list of backups reads it without a passphrase.
type Manifest struct {
	Format        string `json:"format"`
	FormatVersion int    `json:"format_version"`
	ID            string `json:"id"`
	// Name is what the admin called it, "" for none.
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	CreatedAt time.Time `json:"created_at"`
	// ProductVersion is the server's version; SchemaVersion the number of
	// the database's last migration.
	ProductVersion string   `json:"product_version"`
	SchemaVersion  int      `json:"schema_version"`
	Database       Database `json:"database"`
	Encrypted      bool     `json:"encrypted"`
	// SecretFingerprint identifies the server secret the database's
	// sealed values need (Fingerprint), so a restore can tell whether the
	// install has it.
	SecretFingerprint string `json:"secret_fingerprint"`
	// ServerID is the server that made it (ServerIDFile), "" in a backup
	// from before it.
	ServerID string `json:"server_id,omitempty"`
	// OverdueAt is when the schedule is overdue with its next backup, for a
	// standby server that waits for it; zero when the schedule makes none, or
	// none for the target this one went to.
	OverdueAt time.Time `json:"overdue_at,omitzero"`
	// Contents are the groups in the backup: database, keys,
	// settings_file and the items' groups. LeftOut are groups the admin
	// left out or that the backup could not hold, with the reason.
	Contents []string  `json:"contents"`
	LeftOut  []LeftOut `json:"left_out"`
	// FilesCount and FilesBytes count the payload's files before
	// compression.
	FilesCount int   `json:"files_count"`
	FilesBytes int64 `json:"files_bytes"`
	Payload    Blob  `json:"payload"`
	// Signature is made with the server secret (signature.go), "" in a
	// backup from before it.
	Signature string `json:"signature,omitempty"`
}

// Database says how the database is in the backup.
type Database struct {
	// Dialect is "sqlite" or "postgres".
	Dialect string `json:"dialect"`
	// File is its path in the payload.
	File string `json:"file"`
	// Tool is what made it: "vacuum into", or pg_dump's version line.
	Tool string `json:"tool"`
}

// known reports whether File is where a backup of the dialect has its
// database: every version since 1.0.0 writes the same two names.
func (d Database) known() bool {
	return d.Dialect == "sqlite" && d.File == sqliteFile || d.Dialect == "postgres" && d.File == postgresFile
}

// LeftOut is a group that is not in the backup, and why: "passphrase"
// (keys and the settings file need one), "not_found" (no such file on
// this server), "unreadable" (the settings file a server names only for
// its backups does not read), "asked" (left out on request).
type LeftOut struct {
	Group  string `json:"group"`
	Reason string `json:"reason"`
}

// Blob is a file of the archive: its name, size and SHA-256 as stored.
type Blob struct {
	File      string `json:"file"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
}

// FileEntry is a file of the payload, as files.json lists it.
type FileEntry struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
	// Mode is the file's permission bits.
	Mode uint32 `json:"mode"`
	// Dir marks a folder (no size, no checksum).
	Dir bool `json:"dir,omitempty"`
}

// Has reports whether the backup holds a group.
func (m *Manifest) Has(group string) bool {
	for _, c := range m.Contents {
		if c == group {
			return true
		}
	}
	return false
}

// idPattern is the form of a backup's id, which is also its file name
// without ".tar".
var idPattern = regexp.MustCompile(`^neopbx-[0-9]{8}-[0-9]{6}-(manual|scheduled|safety)-[0-9a-f]{6}$`)

// ValidID reports whether id has the form of a backup's id.
func ValidID(id string) bool { return idPattern.MatchString(id) }

// FileName is the backup's file name.
func FileName(id string) string { return id + ".tar" }

// newID is a backup id for a kind at a time.
func newID(kind string, at time.Time, random string) string {
	return "neopbx-" + at.UTC().Format("20060102-150405") + "-" + kind + "-" + random
}

// Errors of a manifest that does not read.
var (
	ErrNotBackup = errors.New("the file is not a NeoPBX backup")
	ErrFormat    = errors.New("the backup was made by a newer NeoPBX with an archive layout this one does not know")
)

// check reads the fields a restore and the list rely on.
func (m *Manifest) check() error {
	if m.Format != Format {
		return ErrNotBackup
	}
	if m.FormatVersion > FormatVersion {
		return ErrFormat
	}
	if m.FormatVersion < 1 || !ValidID(m.ID) || m.CreatedAt.IsZero() || m.SchemaVersion < 1 ||
		!m.Database.known() ||
		m.Payload.SizeBytes < 0 || len(m.Payload.SHA256) != 64 ||
		(m.Payload.File != payloadPlain && m.Payload.File != payloadEncrypted) ||
		m.Encrypted != (m.Payload.File == payloadEncrypted) ||
		!strings.HasPrefix(m.ID, "neopbx-"+m.CreatedAt.UTC().Format("20060102-150405")+"-") {
		return fmt.Errorf("%w: the manifest is incomplete", ErrNotBackup)
	}
	return nil
}

// marshalManifest writes the manifest as indented JSON with times in the
// API's form.
func marshalManifest(m *Manifest) ([]byte, error) {
	type alias Manifest
	return json.MarshalIndent(struct {
		*alias
		CreatedAt string `json:"created_at"`
	}{(*alias)(m), m.CreatedAt.UTC().Format("2006-01-02T15:04:05.000Z")}, "", "  ")
}

// Fingerprint identifies a server secret without giving it away: the
// first 16 bytes of an HMAC-SHA-256 keyed with the secret, in hex.
func Fingerprint(secret string) string {
	if secret == "" {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("neopbx backup secret fingerprint"))
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

// compareVersions compares two product versions "1.2.3" (anything after
// the third number is ignored). ok is false when either does not read.
func compareVersions(a, b string) (cmp int, ok bool) {
	pa, oka := versionParts(a)
	pb, okb := versionParts(b)
	if !oka || !okb {
		return 0, false
	}
	for i := range 3 {
		switch {
		case pa[i] < pb[i]:
			return -1, true
		case pa[i] > pb[i]:
			return 1, true
		}
	}
	return 0, true
}

var versionPattern = regexp.MustCompile(`^v?([0-9]+)\.([0-9]+)\.([0-9]+)`)

func versionParts(v string) ([3]int, bool) {
	m := versionPattern.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return [3]int{}, false
	}
	var out [3]int
	for i := range 3 {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return [3]int{}, false
		}
		out[i] = n
	}
	return out, true
}
