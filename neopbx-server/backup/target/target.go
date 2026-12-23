// Package target copies backup files to places off the server: a folder
// (a mounted network drive), an SFTP server and S3-compatible storage. All
// three are one interface, so the schedule and the console treat them
// alike.
//
// A target holds only finished files: an upload goes to a temporary name
// first and is renamed (SFTP, folder) or appears at once when complete
// (S3). Names are the backups' file names; List returns only those, so a
// target folder may hold other files.
//
// The SFTP and S3 targets connect only where package ssrfguard lets them:
// public addresses, and private ones inside the networks the admin allowed
// for that target. SFTP checks the server's host key against the one the
// admin trusted.
package target

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The kinds of target.
const (
	KindFolder = "folder"
	KindSFTP   = "sftp"
	KindS3     = "s3"
)

// Object is a backup file on a target.
type Object struct {
	Name       string
	SizeBytes  int64
	ModifiedAt time.Time
}

// Target is a place backup files go to.
type Target interface {
	// Put copies the local file at path to the target under name.
	Put(ctx context.Context, name, path string) error
	// List returns the backup files on the target.
	List(ctx context.Context) ([]Object, error)
	// Get writes a backup file from the target to w.
	Get(ctx context.Context, name string, w io.Writer) error
	// Delete removes a backup file from the target.
	Delete(ctx context.Context, name string) error
	// Close ends the target's connection, if it has one.
	Close() error
}

// Settings configure a target. Secret fields (Password, PrivateKey,
// SecretAccessKey) are stored sealed and never answered by the API.
type Settings struct {
	Kind string `json:"kind"`

	// Folder: an absolute path on the server.
	Path string `json:"path,omitempty"`

	// SFTP: the server, the account and the folder. HostKey is the
	// server's public key in authorized_keys form, which the admin trusts,
	// or several, one a line.
	Host     string `json:"host,omitempty"`
	Port     int    `json:"port,omitempty"`
	User     string `json:"user,omitempty"`
	HostKey  string `json:"host_key,omitempty"`
	Folder   string `json:"folder,omitempty"`
	Password string `json:"-"`
	// PrivateKey is a PEM private key (OpenSSH or PKCS#8), unencrypted.
	PrivateKey string `json:"-"`

	// S3: the endpoint (https://s3.eu-central-1.amazonaws.com), region,
	// bucket and a prefix for the names; PathStyle puts the bucket into
	// the path instead of the host name (MinIO and most other servers).
	Endpoint        string `json:"endpoint,omitempty"`
	Region          string `json:"region,omitempty"`
	Bucket          string `json:"bucket,omitempty"`
	Prefix          string `json:"prefix,omitempty"`
	PathStyle       bool   `json:"path_style,omitempty"`
	AccessKeyID     string `json:"access_key_id,omitempty"`
	SecretAccessKey string `json:"-"`

	// AllowedNetworks are private networks the target may reach
	// (ssrfguard).
	AllowedNetworks []string `json:"allowed_networks,omitempty"`
}

// Secrets are the sealed part of Settings.
type Secrets struct {
	Password        string `json:"password,omitempty"`
	PrivateKey      string `json:"private_key,omitempty"`
	SecretAccessKey string `json:"secret_access_key,omitempty"`
}

// SecretsOf takes the secret fields out of s.
func SecretsOf(s Settings) Secrets {
	return Secrets{Password: s.Password, PrivateKey: s.PrivateKey, SecretAccessKey: s.SecretAccessKey}
}

// WithSecrets puts secrets back into s.
func (s Settings) WithSecrets(sec Secrets) Settings {
	s.Password, s.PrivateKey, s.SecretAccessKey = sec.Password, sec.PrivateKey, sec.SecretAccessKey
	return s
}

// SettingsError is a setting that does not check, with the field's name.
type SettingsError struct {
	Field  string
	Reason string
}

func (e *SettingsError) Error() string { return "target: " + e.Field + ": " + e.Reason }

func bad(field, reason string) error { return &SettingsError{Field: field, Reason: reason} }

var (
	bucketPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	regionPattern = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)
	hostPattern   = regexp.MustCompile(`^[A-Za-z0-9.:\[\]-]{1,253}$`)
	userPattern   = regexp.MustCompile(`^[A-Za-z0-9._@-]{1,64}$`)
)

// Check reads the settings of a kind and fills defaults (the SFTP port).
// It does not connect. ownBackupDir is the server's backup folder, which a
// folder target must not be.
func (s *Settings) Check(ownBackupDir string) error {
	if _, err := parseNetworks(s.AllowedNetworks); err != nil {
		return bad("allowed_networks", err.Error())
	}
	switch s.Kind {
	case KindFolder:
		if !strings.HasPrefix(s.Path, "/") || strings.Contains(s.Path, "\x00") {
			return bad("path", "an absolute path is needed")
		}
		if cleanPath(s.Path) == cleanPath(ownBackupDir) {
			return bad("path", "the server's own backup folder")
		}
	case KindSFTP:
		if !hostPattern.MatchString(s.Host) {
			return bad("host", "a host name or address is needed")
		}
		if s.Port == 0 {
			s.Port = 22
		}
		if s.Port < 1 || s.Port > 65535 {
			return bad("port", "a port from 1 to 65535 is needed")
		}
		if !userPattern.MatchString(s.User) {
			return bad("user", "a user name is needed")
		}
		if s.Password == "" && s.PrivateKey == "" {
			return bad("password", "a password or a private key is needed")
		}
		if s.PrivateKey != "" {
			if _, err := parsePrivateKey(s.PrivateKey); err != nil {
				return bad("private_key", "not an unencrypted private key")
			}
		}
		if s.HostKey != "" {
			if err := checkHostKeys(s.HostKey); err != nil {
				return bad("host_key", "not a public key")
			}
		}
		if strings.Contains(s.Folder, "\x00") {
			return bad("folder", "not a path")
		}
	case KindS3:
		u, err := checkEndpoint(s.Endpoint, len(s.AllowedNetworks) > 0)
		if err != nil {
			return bad("endpoint", err.Error())
		}
		s.Endpoint = strings.TrimSuffix(u.String(), "/")
		if s.Region == "" {
			s.Region = "us-east-1"
		}
		if !regionPattern.MatchString(s.Region) {
			return bad("region", "not a region name")
		}
		if !bucketPattern.MatchString(s.Bucket) {
			return bad("bucket", "not a bucket name")
		}
		s.Prefix = strings.Trim(s.Prefix, "/")
		if strings.Contains(s.Prefix, "..") || len(s.Prefix) > 200 {
			return bad("prefix", "not a prefix")
		}
		if s.AccessKeyID == "" || len(s.AccessKeyID) > 128 {
			return bad("access_key_id", "an access key is needed")
		}
		if s.SecretAccessKey == "" {
			return bad("secret_access_key", "a secret key is needed")
		}
	default:
		return bad("kind", "folder, sftp or s3")
	}
	return nil
}

func cleanPath(p string) string { return strings.TrimRight(p, "/") }

func parseNetworks(list []string) ([]netip.Prefix, error) {
	out := make([]netip.Prefix, 0, len(list))
	for _, raw := range list {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(s)
		if err != nil {
			return nil, fmt.Errorf("%q is no address or network", s)
		}
		out = append(out, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
	}
	return out, nil
}

// ErrHostKey is the error of an SFTP server whose host key is not the
// trusted one; HostKeyError carries the key it presented.
var ErrHostKey = errors.New("the SFTP server's host key is not the trusted one")

// HostKeyError is ErrHostKey with the key the server presented, so the
// admin can compare its fingerprint and trust it.
type HostKeyError struct {
	// Presented is the key in authorized_keys form; Fingerprint its
	// SHA256 fingerprint as ssh-keygen -l prints it.
	Presented   string
	Fingerprint string
}

func (e *HostKeyError) Error() string { return ErrHostKey.Error() + " (" + e.Fingerprint + ")" }

// Is makes errors.Is(err, ErrHostKey) true.
func (e *HostKeyError) Is(t error) bool { return t == ErrHostKey }

// Dialer options of the network targets.
type Options struct {
	// Timeout is how long a connection may take to open and a request to
	// answer; an upload itself may take longer.
	Timeout time.Duration
	// AllowLoopback lets tests reach their fakes on 127.0.0.1.
	AllowLoopback bool
}

// Place names where the target's files are, for people and to tell one place
// from another: another server, account, folder, bucket or prefix is another
// place. No secret is in it.
func (s Settings) Place() string {
	switch s.Kind {
	case KindSFTP:
		port := s.Port
		if port == 0 {
			port = 22
		}
		folder := strings.TrimRight(s.Folder, "/")
		if !strings.HasPrefix(s.Folder, "/") {
			// Below the folder the account starts in
			folder = strings.TrimRight("/~/"+strings.TrimPrefix(folder, "./"), "/")
		}
		return "sftp://" + s.User + "@" + net.JoinHostPort(strings.ToLower(strings.Trim(s.Host, "[]")), strconv.Itoa(port)) + folder
	case KindS3:
		return strings.TrimRight(strings.TrimSuffix(strings.ToLower(s.Endpoint), "/")+"/"+s.Bucket+"/"+strings.Trim(s.Prefix, "/"), "/")
	}
	return path.Clean(s.Path)
}

// SamePlace reports whether two targets keep their files at the same place, as
// far as their settings say. One place under two names, such as a share that
// is mounted and reached over SFTP, does not show here, and two accounts of
// an SFTP server count as two places, as each may see folders of its own.
func SamePlace(a, b Settings) bool { return a.Kind == b.Kind && a.plain() == b.plain() }

// plain is Place with one spelling for each place. Place itself is stored
// with the copies (package copies), so its form stays as it is.
func (s Settings) plain() string {
	host := func(h string) string {
		h = strings.TrimSuffix(strings.ToLower(strings.Trim(h, "[]")), ".")
		if a, err := netip.ParseAddr(h); err == nil {
			return a.Unmap().String()
		}
		return h
	}
	switch s.Kind {
	case KindSFTP:
		s.Host = host(s.Host)
		s.Folder = path.Clean(s.Folder)
		if s.Folder == "." {
			s.Folder = ""
		}
	case KindS3:
		if u, err := url.Parse(s.Endpoint); err == nil {
			port := u.Port()
			if port == "" {
				port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
			}
			s.Endpoint = u.Scheme + "://" + net.JoinHostPort(host(u.Hostname()), port)
		}
	}
	return s.Place()
}

// Marker is the file that says a folder is the one the server's files are in.
// Without it a folder may be the empty mount point of a drive that is away,
// where a new file made the folder again. An admin whose files are lost or
// stay elsewhere for good puts an empty one there.
const Marker = ".neopbx-files"

// markerText is what the server's own marker says.
const markerText = "NeoPBX keeps files here. Leave this one: without it the server takes the drive for missing.\n"

// Files is a target with what tells whether it is the place that holds its
// files (OpenFiles, OpenBackups).
type Files interface {
	Target
	// Has reports whether the file, a copy or Marker, is there and how
	// large it is. An error is a target that does not say.
	Has(ctx context.Context, name string) (size int64, there bool, err error)
	// Mark writes the marker, also over an empty one, into a folder that is
	// there.
	Mark(ctx context.Context) error
	// Holds reports whether anything is in the folder or below the prefix.
	Holds(ctx context.Context) (bool, error)
}

// Open makes the target of checked settings.
func Open(ctx context.Context, s Settings, o Options) (Target, error) {
	if o.Timeout == 0 {
		o.Timeout = 30 * time.Second
	}
	switch s.Kind {
	case KindFolder:
		return &folder{dir: s.Path}, nil
	case KindSFTP:
		return openSFTP(ctx, s, o)
	case KindS3:
		return openS3(s, o)
	}
	return nil, bad("kind", "folder, sftp or s3")
}

// OpenBackups is Open for the backups on a target, with what tells whether it
// is the place that holds them.
func OpenBackups(ctx context.Context, s Settings, o Options) (Files, error) {
	t, err := Open(ctx, s, o)
	if err != nil {
		return nil, err
	}
	return t.(Files), nil
}

// backupName is the form of a backup's file name.
var backupName = regexp.MustCompile(`^neopbx-[0-9]{8}-[0-9]{6}-(manual|scheduled|safety)-[0-9a-f]{6}\.tar$`)

// IsBackupName reports whether name is a backup's file name.
func IsBackupName(name string) bool { return backupName.MatchString(name) }

// validName reports whether a target takes a file name: a backup's name,
// or for a target of other files (OpenFiles) a name of its pattern.
func validName(names *regexp.Regexp, name string) bool {
	if names == nil {
		return IsBackupName(name)
	}
	return !strings.ContainsAny(name, "/\\") && names.MatchString(name)
}

// OpenFiles opens a target for files other than backups, such as archived
// call recordings: they go into the folder (or under the prefix) sub of
// the target's own, and only names that match names are taken and
// listed. The backups on the same target are not touched.
func OpenFiles(ctx context.Context, s Settings, o Options, sub string, names *regexp.Regexp) (Files, error) {
	if names == nil || sub == "" || strings.ContainsAny(sub, "\\") || strings.Contains(sub, "..") {
		return nil, bad("folder", "a sub-folder and a name pattern are needed")
	}
	switch s.Kind {
	case KindFolder:
		s.Path = strings.TrimRight(s.Path, "/") + "/" + sub
	case KindSFTP:
		if s.Folder == "" {
			s.Folder = sub
		} else {
			s.Folder = strings.TrimRight(s.Folder, "/") + "/" + sub
		}
	case KindS3:
		if s.Prefix == "" {
			s.Prefix = sub
		} else {
			s.Prefix = s.Prefix + "/" + sub
		}
	}
	t, err := Open(ctx, s, o)
	if err != nil {
		return nil, err
	}
	switch t := t.(type) {
	case *folder:
		t.names = names
		return t, nil
	case *sftpTarget:
		t.names = names
		return t, nil
	case *s3Target:
		t.names = names
		return t, nil
	}
	return nil, bad("kind", "folder, sftp or s3")
}
