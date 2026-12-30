// Package cdr is the call record output (docs/call-records.md, #536): it
// writes each ended call as one record to a file, to a file of its own or
// to a TCP socket, for billing and other programs. It is off until an
// administrator of the server switches it on.
//
// The journal puts each ended call into the table cdr_queue in the call's
// own write (calling.queueForOutput). Service.Run takes them from there,
// reads them back as the call log shows them and writes them out. A slow
// or dead target makes the queue grow and nothing else; calls and the
// journal never wait for it. The queue holds MaxWaiting calls, the oldest
// beyond that are dropped, counted, shown on Admin home, and can be sent
// again from the journal.
package cdr

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Where the records go.
const (
	// ModeFile appends every record to one file, which is rotated.
	ModeFile = "file"
	// ModeFilePerCall writes a file for each call.
	ModeFilePerCall = "file_per_call"
	// ModeSocket sends every record as a line to a TCP address.
	ModeSocket = "socket"
)

// The formats of a record.
const (
	// FormatCSV is a line of comma separated values in the order of Fields,
	// for billing programs and spreadsheets.
	FormatCSV = "csv"
	// FormatJSON is a JSON object on a line of its own, for programs.
	FormatJSON = "json"
)

// Modes and Formats list the choices.
var (
	Modes   = []string{ModeFile, ModeFilePerCall, ModeSocket}
	Formats = []string{FormatCSV, FormatJSON}
)

// Settings are the call record output's settings.
type Settings struct {
	Enabled bool   `json:"enabled"`
	Mode    string `json:"mode"`
	Format  string `json:"format"`
	// Fields are the fields of a record, in order.
	Fields []string `json:"fields"`
	// DepartmentID keeps the output to one department's (company's) calls;
	// "" writes every department's.
	DepartmentID string `json:"department_id"`
	// FileName is the file's name without its ending, in the server's own
	// folder for call records. It names no folder.
	FileName string `json:"file_name"`
	// MaxFileMB rotates the file at this size; MaxTotalMB is what all files
	// of the folder may take, the oldest go first.
	MaxFileMB  int `json:"max_file_mb"`
	MaxTotalMB int `json:"max_total_mb"`
	// KeepDays is how long a record stays in the files, for programs that
	// need them longer than the journal; 0 keeps it as long as the journal
	// keeps the call.
	KeepDays int `json:"keep_days"`
	// Host and Port are the socket's address.
	Host string `json:"host"`
	Port int    `json:"port"`
	// TLS encrypts the connection and checks the other side's certificate,
	// against CACertificate (PEM) when it is set, else against the
	// authorities the server trusts.
	TLS           bool   `json:"tls"`
	CACertificate string `json:"ca_certificate"`
	// AllowPlain lets records go unencrypted to another machine. Without
	// it a connection without TLS reaches the server's own host only.
	AllowPlain bool `json:"allow_plain"`
}

// Defaults are the settings of a server that never changed them.
func Defaults() Settings {
	return Settings{Mode: ModeFile, Format: FormatCSV, Fields: slices.Clone(DefaultFields), FileName: "calls", MaxFileMB: 10, MaxTotalMB: 1000, TLS: true}
}

// settingsKey holds the settings as JSON, calling.OutputKey "1" while the
// output is on.
const settingsKey = "cdr.settings"

// FieldError is a setting that does not check out.
type FieldError struct{ Field string }

// ErrAddress is a host no records go to (ErrRefused).
var ErrAddress = errors.New("cdr: no call records go to this address")

func (e *FieldError) Error() string { return "cdr: setting " + e.Field + " is not valid" }

var (
	reFileName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	// reStamp is a time as the finished files carry it (youngest): a name
	// with one of its own would hide it.
	reStamp = regexp.MustCompile(`[0-9]{8}-[0-9]{6}`)
	reHost  = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)
)

// Check checks the settings and tidies them.
func (s *Settings) Check() error {
	s.Host, s.CACertificate = strings.TrimSpace(s.Host), strings.TrimSpace(s.CACertificate)
	switch {
	case !slices.Contains(Modes, s.Mode):
		return &FieldError{"mode"}
	case !slices.Contains(Formats, s.Format):
		return &FieldError{"format"}
	case len(s.Fields) == 0:
		return &FieldError{"fields"}
	case !reFileName.MatchString(s.FileName) || reStamp.MatchString(s.FileName):
		return &FieldError{"file_name"}
	case s.MaxFileMB < 1 || s.MaxFileMB > 1024:
		return &FieldError{"max_file_mb"}
	case s.MaxTotalMB < 10 || s.MaxTotalMB > 100*1024 || s.MaxTotalMB < 2*s.MaxFileMB:
		return &FieldError{"max_total_mb"}
	case s.KeepDays < 0 || s.KeepDays > 36500:
		return &FieldError{"keep_days"}
	}
	seen := map[string]bool{}
	for _, f := range s.Fields {
		if fieldByName[f] == nil || seen[f] {
			return &FieldError{"fields"}
		}
		seen[f] = true
	}
	if s.Host != "" && net.ParseIP(s.Host) == nil && !reHost.MatchString(s.Host) {
		return &FieldError{"host"}
	}
	if s.Port < 0 || s.Port > 65535 {
		return &FieldError{"port"}
	}
	if s.CACertificate != "" && !x509.NewCertPool().AppendCertsFromPEM([]byte(s.CACertificate)) {
		return &FieldError{"ca_certificate"}
	}
	if s.Mode == ModeSocket && (s.Enabled || s.Host != "" || s.Port != 0) {
		if s.Host == "" {
			return &FieldError{"host"}
		}
		if s.Port == 0 {
			return &FieldError{"port"}
		}
		// A saved one can still be switched off
		if a, err := netip.ParseAddr(s.Host); err == nil && s.Enabled && reach.Check(a) != nil {
			return ErrAddress
		}
		if !s.TLS && !s.AllowPlain && !localHost(s.Host) {
			return &FieldError{"allow_plain"}
		}
	}
	return nil
}

// SameTarget reports whether two settings send the records to the same
// address in the same way. A file on the server counts as the same target
// whatever its name.
func (s Settings) SameTarget(o Settings) bool {
	return (s.Mode == ModeSocket) == (o.Mode == ModeSocket) && s.Host == o.Host && s.Port == o.Port && s.TLS == o.TLS &&
		s.CACertificate == o.CACertificate && s.AllowPlain == o.AllowPlain
}

// localHost reports whether a host names the server itself. The
// connection's own address is checked again once it is up (dial).
func localHost(host string) bool {
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return strings.EqualFold(host, "localhost")
}

// Load reads the settings, the defaults for what was never set.
func Load(ctx context.Context, q store.Querier) (Settings, error) {
	s := Defaults()
	rows, err := q.Query(ctx, `SELECT key, value FROM server_config WHERE key IN (?, ?)`, settingsKey, calling.OutputKey)
	if err != nil {
		return s, err
	}
	defer rows.Close()
	enabled := false
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return s, err
		}
		if k == calling.OutputKey {
			enabled = v == "1"
		} else if err := json.Unmarshal([]byte(v), &s); err != nil {
			return s, err
		}
	}
	s.Enabled = enabled
	return s, rows.Err()
}

// Save writes checked settings in tx. Switching the output off forgets the
// calls that still wait: only calls that end while it is on go out.
func Save(ctx context.Context, tx *store.Tx, s Settings, now time.Time) error {
	body, err := json.Marshal(s)
	if err != nil {
		return err
	}
	on := "0"
	if s.Enabled {
		on = "1"
	} else if _, err := tx.Exec(ctx, `DELETE FROM cdr_queue WHERE state <> ?`, stateWritten); err != nil {
		return err
	}
	if err := store.PutConfig(ctx, tx, settingsKey, string(body), now); err != nil {
		return err
	}
	return store.PutConfig(ctx, tx, calling.OutputKey, on, now)
}
