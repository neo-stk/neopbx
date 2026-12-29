// Package sites is the server's side of remote sites (docs/sbc.md): the
// sites and their devices in the store, the pairing of a gateway, the end
// of the tunnel the gateways dial, the relay between a gateway's phones
// and Asterisk with the rule that a gateway brings only its own site's
// devices, and the pbx.Part that keeps those devices reachable through
// the relay.
package sites

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/cleantext"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

// Site is a row of sites as the API answers it. The gateway's live state
// (State, Transport, ConnectedSince) comes from the tunnel, not the store.
type Site struct {
	ID           int64  `json:"id,string"`
	Name         string `json:"name"`
	DepartmentID *int64 `json:"department_id,string"`
	// Country is the site's own country for emergency numbers and its
	// phones' tones (ISO 3166-1 alpha-2), "" for the server's (P156).
	Country string `json:"country"`
	// EmergencyCallerID is the number (E.164) an emergency call from a
	// device at the site shows, after the device's and the extension's
	// and before the department's and the server's (#1859); "" for none.
	EmergencyCallerID string `json:"emergency_caller_id"`
	// EmergencyLine is the line on the site's own network its gateway places
	// emergency calls over while the server is away (#2868), nil for none.
	EmergencyLine  *Line        `json:"emergency_line"`
	Enabled        bool         `json:"enabled"`
	Settings       sbc.Settings `json:"settings"`
	Paired         bool         `json:"paired"`
	GatewayHost    string       `json:"gateway_host"`
	GatewayVersion string       `json:"gateway_version"`
	GatewayArch    string       `json:"gateway_arch"`
	// GatewayLANAddress is the gateway's address in the office, where the
	// phones there connect to; "" until it connected.
	GatewayLANAddress string      `json:"gateway_lan_address"`
	PairedAt          *httpx.Time `json:"paired_at"`
	LastSeenAt        *httpx.Time `json:"last_seen_at"`
	LastAddress       string      `json:"last_address"`
	CodeExpiresAt     *httpx.Time `json:"code_expires_at"`
	DeviceCount       int         `json:"device_count"`
	PhoneCount        int         `json:"phone_count"`
	// State is "connected", "disconnected", "not_paired" or "off".
	State          string      `json:"state"`
	Transport      string      `json:"transport"`
	ConnectedSince *httpx.Time `json:"connected_since"`
	CreatedAt      httpx.Time  `json:"created_at"`
	UpdatedAt      httpx.Time  `json:"updated_at"`

	secretHash string
}

// The states of a site's gateway.
const (
	StateConnected    = "connected"
	StateDisconnected = "disconnected"
	StateNotPaired    = "not_paired"
	StateOff          = "off"
)

// Problem is a refusal with its HTTP status and code; each code has the
// text api_errors.<code> in every language file.
type Problem = calling.Problem

func invalid(code string) error  { return &Problem{Status: http.StatusBadRequest, Code: code} }
func conflict(code string) error { return &Problem{Status: http.StatusConflict, Code: code} }

// The refusals of the package.
var (
	ErrNotFound           = &Problem{Status: http.StatusNotFound, Code: "site_not_found"}
	ErrName               = invalid("site_name_invalid")
	ErrNameTaken          = conflict("site_name_taken")
	ErrDepartment         = invalid("site_department_invalid")
	ErrDepartmentRequired = invalid("site_department_required")
	ErrSettings           = invalid("site_settings_invalid")
	ErrCode               = invalid("site_code_invalid")
	ErrDevice             = invalid("site_device_invalid")
	ErrDeviceKind         = invalid("site_device_kind")
	ErrDeviceTaken        = conflict("site_device_taken")
	ErrDeviceDepartment   = invalid("site_device_department")
)

// Refusals lists every refusal, for the test that each has its text.
var Refusals = []error{ErrNotFound, ErrName, ErrNameTaken, ErrDepartment, ErrDepartmentRequired, ErrSettings, ErrCode,
	ErrDevice, ErrDeviceKind, ErrDeviceTaken, ErrDeviceDepartment, ErrLineAddress, ErrLineInvalid, ErrLineNone, ErrLineGateway,
	ErrLineTestNumber, ErrLineTestRunning, ErrLineTestLimit}

// CodeTTL is how long a pairing code works.
const CodeTTL = 24 * time.Hour

const maxNameLen = 80

const siteColumns = `s.id, s.name, s.department_id, s.country, s.emergency_caller_id, s.emergency_line, s.enabled, s.settings, s.secret_hash, s.code_expires_at, s.gateway_host,
	s.gateway_version, s.gateway_arch, COALESCE(s.gateway_lan_address, ''), s.paired_at, s.last_seen_at, s.last_address, s.created_at, s.updated_at,
	(SELECT COUNT(*) FROM site_devices d WHERE d.site_id = s.id),
	(SELECT COUNT(*) FROM site_phones p WHERE p.site_id = s.id)`

func scan(row interface{ Scan(...any) error }) (Site, error) {
	var s Site
	var dept sql.NullInt64
	var enabled int
	var settings, line string
	var codeExp, paired, seen httpx.Time
	err := row.Scan(&s.ID, &s.Name, &dept, &s.Country, &s.EmergencyCallerID, &line, &enabled, &settings, &s.secretHash, &codeExp, &s.GatewayHost, &s.GatewayVersion,
		&s.GatewayArch, &s.GatewayLANAddress, &paired, &seen, &s.LastAddress, &s.CreatedAt, &s.UpdatedAt, &s.DeviceCount, &s.PhoneCount)
	if err != nil {
		return s, err
	}
	if dept.Valid {
		v := dept.Int64
		s.DepartmentID = &v
	}
	s.Enabled = enabled == 1
	_ = json.Unmarshal([]byte(settings), &s.Settings)
	s.Settings = s.Settings.WithDefaults()
	s.EmergencyLine = readLine(line)
	s.Paired = s.secretHash != ""
	s.PairedAt, s.LastSeenAt = ptr(paired), ptr(seen)
	if !codeExp.IsZero() && codeExp.After(time.Now()) {
		s.CodeExpiresAt = ptr(codeExp)
	}
	s.State = StateNotPaired
	if s.Paired {
		s.State = StateDisconnected
	}
	if !s.Enabled {
		s.State = StateOff
	}
	return s, nil
}

func ptr(t httpx.Time) *httpx.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// List lists the sites the scope reaches by name: a site without a
// department is reached by every scope that reaches anything.
func List(ctx context.Context, q store.Querier, scope access.Scope) ([]Site, error) {
	cond, args := scope.SQL("s.department_id")
	rows, err := q.Query(ctx, `SELECT `+siteColumns+` FROM sites s WHERE s.department_id IS NULL OR `+cond+
		` ORDER BY lower(s.name), s.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Site{}
	for rows.Next() {
		s, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// Get reads one site.
func Get(ctx context.Context, q store.Querier, id int64) (Site, error) {
	s, err := scan(q.QueryRow(ctx, `SELECT `+siteColumns+` FROM sites s WHERE s.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return s, ErrNotFound
	}
	return s, err
}

// Normalize trims the name and writes the country in capitals.
func (s *Site) Normalize() {
	s.Name = strings.TrimSpace(s.Name)
	s.Country = strings.ToUpper(strings.TrimSpace(s.Country))
	s.EmergencyCallerID = strings.TrimSpace(s.EmergencyCallerID)
}

func (s Site) check() error {
	if s.Name == "" || utf8.RuneCountInString(s.Name) > maxNameLen || strings.ContainsAny(s.Name, "\r\n\t") {
		return ErrName
	}
	if s.Settings.Validate() != nil {
		return ErrSettings
	}
	// Checked as a department's emergency caller ID is: an E.164 number
	if s.EmergencyCallerID != "" && !numbering.ValidE164(s.EmergencyCallerID) {
		return calling.ErrPhoneNumberInvalid
	}
	return nil
}

func checkStore(ctx context.Context, q store.Querier, s Site) error {
	var n int
	taken, err := store.NameTaken(ctx, q, "sites", s.Name, s.ID, "")
	if err != nil {
		return err
	}
	if taken {
		return ErrNameTaken
	}
	if s.DepartmentID != nil {
		if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM departments WHERE id = ?`, *s.DepartmentID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return ErrDepartment
		}
	} else {
		// In multi-company mode every site belongs to a company, so no
		// gateway carries phones of two companies.
		multi, err := access.MultiCompany(ctx, q)
		if err != nil {
			return err
		}
		if multi {
			return ErrDepartmentRequired
		}
	}
	return nil
}

func settingsJSON(s sbc.Settings) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func deptValue(d *int64) any {
	if d == nil {
		return nil
	}
	return *d
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Create stores a new site. In a department with sites it takes their
// country, as a moved site does (P156b): another one named is refused.
func Create(ctx context.Context, tx *store.Tx, s Site) (id int64, err error) {
	s.ID = 0
	s.Normalize()
	if err := s.check(); err != nil {
		return 0, err
	}
	if !s.Settings.RoomForTwoCalls() {
		return 0, ErrSettings
	}
	if err := checkStore(ctx, tx, s); err != nil {
		return 0, err
	}
	if err := calling.LockNumbering(ctx, tx); err != nil {
		return 0, err
	}
	if s.Country, err = movedCountry(ctx, tx, s, ""); err != nil {
		return 0, err
	}
	if s.Country, err = calling.CheckSiteCountry(ctx, tx, s.DepartmentID, s.Country); err != nil {
		return 0, err
	}
	now := store.TimeValue(time.Now())
	id, err = tx.Insert(ctx, `INSERT INTO sites (name, department_id, country, emergency_caller_id, enabled, settings, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		s.Name, deptValue(s.DepartmentID), s.Country, s.EmergencyCallerID, boolInt(s.Enabled), settingsJSON(s.Settings), now, now)
	if err != nil {
		return 0, err
	}
	if id > MaxSiteID {
		return 0, fmt.Errorf("sites: site id %d has no addresses of its own (at most %d)", id, MaxSiteID)
	}
	_, err = setDepartmentCountry(ctx, tx, s.DepartmentID, s.Country)
	return id, err
}

// CountryChange is another site of the department whose country changed
// with a save, for the audit log (P156b).
type CountryChange struct {
	SiteID       int64
	Name         string
	DepartmentID *int64
	From, To     string
}

// Update saves the name, department, country, switch and settings, under
// the numbering lock. A new department must still hold every device of
// the site. A site moved into a department with other sites takes their
// country; a move that names another one is refused (P156b), and a site
// moved into a department without sites keeps its own. A country set
// without a move goes to every site of the department; those whose
// country changed with it are returned.
func Update(ctx context.Context, tx *store.Tx, s Site) ([]CountryChange, error) {
	s.Normalize()
	if err := s.check(); err != nil {
		return nil, err
	}
	if err := checkStore(ctx, tx, s); err != nil {
		return nil, err
	}
	if s.DepartmentID != nil {
		var n int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM site_devices sd JOIN devices d ON d.id = sd.device_id
			JOIN extensions e ON e.id = d.extension_id WHERE sd.site_id = ? AND e.department_id <> ?`, s.ID, *s.DepartmentID).Scan(&n); err != nil {
			return nil, err
		}
		if n > 0 {
			return nil, ErrDeviceDepartment
		}
	}
	// Everything about the department's country is read under the lock,
	// so two saves at once cannot lose one of them (P156b).
	if err := calling.LockNumbering(ctx, tx); err != nil {
		return nil, err
	}
	before, err := Get(ctx, tx, s.ID)
	if err != nil {
		return nil, err
	}
	if s.Settings.MediaPorts != before.Settings.MediaPorts && !s.Settings.RoomForTwoCalls() {
		return nil, ErrSettings
	}
	if deptValue(s.DepartmentID) != deptValue(before.DepartmentID) {
		if s.Country, err = movedCountry(ctx, tx, s, before.Country); err != nil {
			return nil, err
		}
	}
	// A site whose department lost its emergency line can still be
	// renamed, switched off or set up (P156a): the country is checked
	// when it or the department changes.
	if s.Country != before.Country || deptValue(s.DepartmentID) != deptValue(before.DepartmentID) {
		if s.Country, err = calling.CheckSiteCountry(ctx, tx, s.DepartmentID, s.Country); err != nil {
			return nil, err
		}
	}
	res, err := tx.Exec(ctx, `UPDATE sites SET name = ?, department_id = ?, country = ?, emergency_caller_id = ?, enabled = ?, settings = ?,
		updated_at = ? WHERE id = ?`,
		s.Name, deptValue(s.DepartmentID), s.Country, s.EmergencyCallerID, boolInt(s.Enabled), settingsJSON(s.Settings),
		store.TimeValue(time.Now()), s.ID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return setDepartmentCountry(ctx, tx, s.DepartmentID, s.Country)
}

// movedCountry is the country of a site moved into another department, or
// of a new site (own ""):
// the one that department's other sites have, the server's at no
// department, the site's own in a department without sites. A request
// that names another country than that is refused; one that sends the
// site's own country back, as a form does, is not.
func movedCountry(ctx context.Context, tx *store.Tx, s Site, own string) (string, error) {
	target := ""
	if s.DepartmentID != nil {
		var n int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*), COALESCE(MAX(country), '') FROM sites WHERE department_id = ? AND id <> ?`,
			*s.DepartmentID, s.ID).Scan(&n, &target); err != nil {
			return "", err
		}
		if n == 0 {
			return s.Country, nil
		}
	}
	if s.Country != own {
		named, err := calling.SiteCountryOf(ctx, tx, s.Country)
		if err != nil {
			return "", err
		}
		if named != target {
			return "", calling.ErrSiteCountryMove
		}
	}
	return target, nil
}

// setDepartmentCountry gives every site of a department the country one
// of them was saved with: they share the department's emergency line
// (P156a). It returns the sites whose country changed.
func setDepartmentCountry(ctx context.Context, tx *store.Tx, department *int64, country string) ([]CountryChange, error) {
	if department == nil {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `SELECT id, name, country FROM sites WHERE department_id = ? AND country <> ? ORDER BY name, id`, *department, country)
	if err != nil {
		return nil, err
	}
	var out []CountryChange
	for rows.Next() {
		c := CountryChange{DepartmentID: department, To: country}
		if err := rows.Scan(&c.SiteID, &c.Name, &c.From); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	_, err = tx.Exec(ctx, `UPDATE sites SET country = ?, updated_at = ? WHERE department_id = ? AND country <> ?`,
		country, store.TimeValue(time.Now()), *department, country)
	return out, err
}

// Delete deletes a site; its devices and phones go with it.
func Delete(ctx context.Context, tx *store.Tx, id int64) error {
	res, err := tx.Exec(ctx, `DELETE FROM sites WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// NewCode makes a pairing code for the site and stores its hash; an older
// code of the site stops working.
func NewCode(ctx context.Context, tx *store.Tx, id int64, now time.Time) (code string, expires time.Time, err error) {
	code = sbc.NewCode()
	plain, _ := sbc.NormalizeCode(code)
	expires = now.Add(CodeTTL)
	res, err := tx.Exec(ctx, `UPDATE sites SET code_hash = ?, code_expires_at = ?, updated_at = ? WHERE id = ?`,
		sbc.HashSecret(plain), store.TimeValue(expires), store.TimeValue(now), id)
	if err != nil {
		return "", time.Time{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", time.Time{}, ErrNotFound
	}
	return code, expires, nil
}

// Gateway is what a gateway tells about itself when it pairs.
type Gateway struct {
	Host, Version, Arch, Address string
	// LANAddress is what the gateway says in its hello; a pairing has none.
	LANAddress string
}

// Redeem takes a pairing code once: the site gets a new gateway secret
// (the old gateway is cut off) and the code is gone. A code that is
// unknown, used or expired is ErrCode.
func Redeem(ctx context.Context, tx *store.Tx, code string, g Gateway, now time.Time) (Site, string, error) {
	plain, ok := sbc.NormalizeCode(code)
	if !ok {
		return Site{}, "", ErrCode
	}
	var id int64
	var exp httpx.Time
	err := tx.QueryRow(ctx, `SELECT id, code_expires_at FROM sites WHERE code_hash = ?`, sbc.HashSecret(plain)).Scan(&id, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return Site{}, "", ErrCode
	}
	if err != nil {
		return Site{}, "", err
	}
	if exp.IsZero() || !now.Before(exp.Time) {
		return Site{}, "", ErrCode
	}
	secret := sbc.NewSecret()
	t := store.TimeValue(now)
	if _, err := tx.Exec(ctx, `UPDATE sites SET code_hash = '', code_expires_at = NULL, secret_hash = ?, gateway_host = ?,
		gateway_version = ?, gateway_arch = ?, gateway_lan_address = NULL, paired_at = ?, last_address = ?, updated_at = ? WHERE id = ?`,
		sbc.HashSecret(secret), clip(g.Host), clip(g.Version), clip(g.Arch), t, clip(g.Address), t, id); err != nil {
		return Site{}, "", err
	}
	s, err := Get(ctx, tx, id)
	return s, secret, err
}

func clip(s string) string {
	return cleantext.Cut(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s), 120)
}

// Unpair forgets a site's gateway: its secret and any open code stop
// working.
func Unpair(ctx context.Context, tx *store.Tx, id int64) error {
	res, err := tx.Exec(ctx, `UPDATE sites SET secret_hash = '', code_hash = '', code_expires_at = NULL, paired_at = NULL, updated_at = ?
		WHERE id = ?`, store.TimeValue(time.Now()), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// BySecret is the site whose gateway has the secret, ErrNotFound for none.
func BySecret(ctx context.Context, q store.Querier, secret string) (Site, error) {
	if secret == "" {
		return Site{}, ErrNotFound
	}
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM sites WHERE secret_hash = ?`, sbc.HashSecret(secret)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return Site{}, ErrNotFound
	}
	if err != nil {
		return Site{}, err
	}
	return Get(ctx, q, id)
}

// Seen notes a gateway's connection: when, from where, its version.
func Seen(ctx context.Context, q store.Querier, id int64, g Gateway, now time.Time) error {
	_, err := q.Exec(ctx, `UPDATE sites SET last_seen_at = ?, last_address = ?, gateway_version = ?, gateway_host = ?, gateway_arch = ?,
		gateway_lan_address = ? WHERE id = ?`, store.TimeValue(now), clip(g.Address), clip(g.Version), clip(g.Host), clip(g.Arch), clip(g.LANAddress), id)
	return err
}

// GatewayAddresses are the addresses the gateways of the sites that are on
// connected from last.
func GatewayAddresses(ctx context.Context, q store.Querier) ([]netip.Addr, error) {
	rows, err := q.Query(ctx, `SELECT last_address FROM sites WHERE enabled = 1 AND secret_hash <> '' AND last_address <> ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []netip.Addr
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			return nil, err
		}
		host, _, err := net.SplitHostPort(text)
		if err != nil {
			host = text
		}
		if a, err := netip.ParseAddr(host); err == nil {
			out = append(out, a.Unmap().WithZone(""))
		}
	}
	return out, rows.Err()
}

// SiteDevice is a device of a site, as the API answers it.
type SiteDevice struct {
	DeviceID        string `json:"device_id"`
	Name            string `json:"name"`
	Kind            string `json:"kind"`
	ExtensionID     string `json:"extension_id"`
	ExtensionNumber string `json:"extension_number"`
	ExtensionName   string `json:"extension_name"`
	DepartmentID    string `json:"department_id"`
	Enabled         bool   `json:"enabled"`
}

// Devices lists a site's devices by extension number.
func Devices(ctx context.Context, q store.Querier, siteID int64) ([]SiteDevice, error) {
	rows, err := q.Query(ctx, `SELECT d.id, d.name, d.kind, e.id, e.number, e.name, e.department_id, d.enabled, e.enabled
		FROM site_devices sd JOIN devices d ON d.id = sd.device_id JOIN extensions e ON e.id = d.extension_id
		WHERE sd.site_id = ? ORDER BY e.number, d.id`, siteID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SiteDevice{}
	for rows.Next() {
		var d SiteDevice
		var id, ext, dept int64
		var de, ee int
		if err := rows.Scan(&id, &d.Name, &d.Kind, &ext, &d.ExtensionNumber, &d.ExtensionName, &dept, &de, &ee); err != nil {
			return nil, err
		}
		d.DeviceID, d.ExtensionID, d.DepartmentID = itoa(id), itoa(ext), itoa(dept)
		d.Enabled = de == 1 && ee == 1
		out = append(out, d)
	}
	return out, rows.Err()
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

// SetDevices replaces a site's devices. Every device must exist, be a
// desk phone, adapter or SIP device (web callers and apps have their own
// way in), lie in the site's department when it has one, and belong to no
// other site. It returns the ids added and removed.
func SetDevices(ctx context.Context, tx *store.Tx, s Site, ids []int64) (added, removed []int64, err error) {
	want := map[int64]bool{}
	for _, id := range ids {
		d, err := calling.GetDevice(ctx, tx, id)
		if err != nil {
			if _, ok := calling.AsProblem(err); ok {
				return nil, nil, ErrDevice
			}
			return nil, nil, err
		}
		if d.Kind == calling.DeviceWeb || d.Kind == calling.DeviceApp {
			return nil, nil, ErrDeviceKind
		}
		if s.DepartmentID != nil && d.DepartmentID != *s.DepartmentID {
			return nil, nil, ErrDeviceDepartment
		}
		var other int64
		err = tx.QueryRow(ctx, `SELECT site_id FROM site_devices WHERE device_id = ?`, id).Scan(&other)
		if err == nil && other != s.ID {
			return nil, nil, ErrDeviceTaken
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, nil, err
		}
		want[id] = true
	}
	rows, err := tx.Query(ctx, `SELECT device_id FROM site_devices WHERE site_id = ?`, s.ID)
	if err != nil {
		return nil, nil, err
	}
	have := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, nil, err
		}
		have[id] = true
	}
	rows.Close()
	for id := range have {
		if !want[id] {
			if _, err := tx.Exec(ctx, `DELETE FROM site_devices WHERE device_id = ?`, id); err != nil {
				return nil, nil, err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM site_phones WHERE site_id = ? AND device_id = ?`, s.ID, id); err != nil {
				return nil, nil, err
			}
			removed = append(removed, id)
		}
	}
	for _, id := range ids {
		if want[id] && !have[id] {
			if _, err := tx.Exec(ctx, `INSERT INTO site_devices (device_id, site_id) VALUES (?, ?)`, id, s.ID); err != nil {
				return nil, nil, err
			}
			have[id] = true
			added = append(added, id)
		}
	}
	return added, removed, nil
}

// Phone is a device that registered through a site's gateway.
type Phone struct {
	DeviceID        string     `json:"device_id"`
	Name            string     `json:"name"`
	ExtensionNumber string     `json:"extension_number"`
	LANAddress      string     `json:"lan_address"`
	UserAgent       string     `json:"user_agent"`
	LastSeenAt      httpx.Time `json:"last_seen_at"`
}

// Discovered is a phone that asked over SIP plug and play on the site's
// LAN.
type Discovered struct {
	MAC        string     `json:"mac"`
	Vendor     string     `json:"vendor"`
	Model      string     `json:"model"`
	Firmware   string     `json:"firmware"`
	LANAddress string     `json:"lan_address"`
	LastSeenAt httpx.Time `json:"last_seen_at"`
}

// Phones lists the phones seen at a site, newest first, and the phones
// found by plug and play.
func Phones(ctx context.Context, q store.Querier, siteID int64) ([]Phone, []Discovered, error) {
	rows, err := q.Query(ctx, `SELECT d.id, d.name, e.number, p.lan_address, p.user_agent, p.last_seen_at FROM site_phones p
		JOIN devices d ON d.id = p.device_id JOIN extensions e ON e.id = d.extension_id WHERE p.site_id = ?
		ORDER BY p.last_seen_at DESC, d.id`, siteID)
	if err != nil {
		return nil, nil, err
	}
	phones := []Phone{}
	for rows.Next() {
		var p Phone
		var id int64
		if err := rows.Scan(&id, &p.Name, &p.ExtensionNumber, &p.LANAddress, &p.UserAgent, &p.LastSeenAt); err != nil {
			rows.Close()
			return nil, nil, err
		}
		p.DeviceID = itoa(id)
		phones = append(phones, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	rows, err = q.Query(ctx, `SELECT mac, vendor, model, firmware, lan_address, last_seen_at FROM site_discovered WHERE site_id = ?
		ORDER BY last_seen_at DESC, mac`, siteID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	found := []Discovered{}
	for rows.Next() {
		var d Discovered
		if err := rows.Scan(&d.MAC, &d.Vendor, &d.Model, &d.Firmware, &d.LANAddress, &d.LastSeenAt); err != nil {
			return nil, nil, err
		}
		found = append(found, d)
	}
	return phones, found, rows.Err()
}

// SawPhone notes that a device registered through the site's gateway.
func SawPhone(ctx context.Context, q store.Querier, siteID, deviceID int64, lan, userAgent string, now time.Time) error {
	t := store.TimeValue(now)
	_, err := q.Exec(ctx, `INSERT INTO site_phones (site_id, device_id, lan_address, user_agent, last_seen_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (site_id, device_id) DO UPDATE SET lan_address = excluded.lan_address, user_agent = excluded.user_agent,
		last_seen_at = excluded.last_seen_at`, siteID, deviceID, clip(lan), clip(userAgent), t)
	return err
}

// SawDiscovered notes a phone that asked over plug and play.
func SawDiscovered(ctx context.Context, q store.Querier, siteID int64, d sbc.Discovered, now time.Time) error {
	mac := strings.ToLower(strings.NewReplacer(":", "", "-", "", ".", "").Replace(d.MAC))
	if len(mac) != 12 || strings.Trim(mac, "0123456789abcdef") != "" {
		return nil
	}
	// Kept as the phones' API writes a MAC address: aa:bb:cc:dd:ee:ff
	parts := make([]string, 0, 6)
	for i := 0; i < 12; i += 2 {
		parts = append(parts, mac[i:i+2])
	}
	mac = strings.Join(parts, ":")
	_, err := q.Exec(ctx, `INSERT INTO site_discovered (site_id, mac, vendor, model, firmware, lan_address, last_seen_at)
		VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (site_id, mac) DO UPDATE SET vendor = excluded.vendor, model = excluded.model,
		firmware = excluded.firmware, lan_address = excluded.lan_address, last_seen_at = excluded.last_seen_at`,
		siteID, mac, clip(d.Vendor), clip(d.Model), clip(d.Firmware), clip(d.LANAddress), store.TimeValue(now))
	return err
}

// Assignment says which site each device belongs to; the relay and the
// part read it.
type Assignment struct {
	// Site of each device id.
	Site map[int64]int64
	// Enabled devices: device and extension on.
	Enabled map[int64]bool
}

// Assignments reads every site's devices.
func Assignments(ctx context.Context, q store.Querier) (Assignment, error) {
	rows, err := q.Query(ctx, `SELECT sd.device_id, sd.site_id, d.enabled, e.enabled FROM site_devices sd
		JOIN devices d ON d.id = sd.device_id JOIN extensions e ON e.id = d.extension_id`)
	if err != nil {
		return Assignment{}, err
	}
	defer rows.Close()
	a := Assignment{Site: map[int64]int64{}, Enabled: map[int64]bool{}}
	for rows.Next() {
		var dev, site int64
		var de, ee int
		if err := rows.Scan(&dev, &site, &de, &ee); err != nil {
			return a, err
		}
		a.Site[dev] = site
		a.Enabled[dev] = de == 1 && ee == 1
	}
	return a, rows.Err()
}
