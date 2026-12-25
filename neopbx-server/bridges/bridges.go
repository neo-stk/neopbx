// Package bridges connects this phone system to another one, most often a
// second NeoPBX server, over a SIP trunk of its own kind (docs/bridges.md).
//
// A bridge has one of three modes:
//
//   - accept: the other server registers here, with the bridge's
//     endpoint name and a password this server made (3CX calls this side
//     the master);
//   - register: this server registers at the other one with what that
//     server's pairing code carries (the slave);
//   - address: both servers know each other by address, nothing registers.
//
// Two admins set a bridge up in two steps: the first makes a bridge in
// accept or address mode and copies its pairing code, which carries this
// server's address and the credentials; the second pastes the code and
// gets the matching bridge in register or address mode.
//
// People dial the other side's internal numbers with the bridge's prefix in
// front. Calls from the other side reach the internal numbers the bridge
// exposes; their caller's number gets the prefix, so it can be called
// back. Every call across carries the ids of the servers it passed, so a
// call that comes back is refused (engine.BridgeLink).
//
// In Asterisk a bridge is a trunk "trk-b<id>" (decision P8); the engine
// knows it as the trunk "b<id>" with a BridgeLink. Part writes the trunks
// and Routing adds them to the engine's routing data.
package bridges

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// The modes of a bridge.
const (
	ModeAccept   = "accept"
	ModeRegister = "register"
	ModeAddress  = "address"
)

// Modes lists the modes.
var Modes = []string{ModeAccept, ModeRegister, ModeAddress}

// The SRTP modes of a bridge.
const (
	SRTPOff      = "off"
	SRTPOptional = "optional"
	SRTPRequired = "required"
)

// KeyServerID is the server_config key of this server's id, which calls
// across bridges carry.
const KeyServerID = "bridges.server_id"

// DefaultCodecs are a bridge's codecs when it names none: both ends are
// NeoPBX's own Asterisk, so Opus and G.722 work, G.711 for anything else.
var DefaultCodecs = []string{"opus", "g722", "alaw", "ulaw"}

// Codecs lists the codecs a bridge may name, the ones the Asterisk build
// transcodes between.
var Codecs = []string{"opus", "g722", "alaw", "ulaw", "gsm"}

// Bridge is a row of bridges as the API answers it, without its password.
type Bridge struct {
	ID          int64  `json:"id,string"`
	Name        string `json:"name"`
	Mode        string `json:"mode"`
	Prefix      string `json:"prefix"`
	SendPrepend string `json:"send_prepend"`
	Exposed     string `json:"exposed"`
	// Host and Port are the other server's address (register and
	// address); empty in accept mode, where the other server registers.
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Transport string `json:"transport"`
	// Username is the user the other server registers with (accept,
	// "trk-b<id>"), or the user this server registers with (register).
	Username     string   `json:"username"`
	HasPassword  bool     `json:"has_password"`
	PeerServerID string   `json:"peer_server_id"`
	PeerName     string   `json:"peer_name"`
	Codecs       []string `json:"codecs"`
	SRTP         string   `json:"srtp"`
	CallLimit    int      `json:"call_limit"`
	MaxHops      int      `json:"max_hops"`
	DepartmentID *int64   `json:"department_id,string"`
	Enabled      bool     `json:"enabled"`
	Inbound      bool     `json:"inbound"`
	Outbound     bool     `json:"outbound"`
	// OutsideCalls lets the other side place outside calls over this
	// server's lines (#443); off by default.
	OutsideCalls bool `json:"outside_calls"`
	// OutsideDailyMinutes is how many minutes of those calls a day are
	// allowed, and OutsideCallLimit how many of them at once (#2641). Turning
	// OutsideCalls on takes both; a bridge that had it on before they
	// existed has 0, which is the department's or the server's limits.
	OutsideDailyMinutes int `json:"outside_daily_minutes"`
	OutsideCallLimit    int `json:"outside_call_limit"`
	// SharePresence lets the other side see on its phones' keys whether an
	// extension it reaches is free, ringing or busy (#445); off by default.
	SharePresence bool       `json:"share_presence"`
	CreatedAt     httpx.Time `json:"created_at"`
	UpdatedAt     httpx.Time `json:"updated_at"`

	sealed string
}

// TrunkID is the bridge's trunk id in the engine and its Asterisk objects
// ("trk-" + TrunkID).
func (b Bridge) TrunkID() string { return TrunkID(b.ID) }

// TrunkID is the trunk id of the bridge with the id.
func TrunkID(id int64) string { return "b" + strconv.FormatInt(id, 10) }

// Problem is a refusal with its HTTP status and code; each code has the
// text api_errors.<code> in every language file.
type Problem = calling.Problem

func invalid(code string) error  { return &Problem{Status: http.StatusBadRequest, Code: code} }
func conflict(code string) error { return &Problem{Status: http.StatusConflict, Code: code} }

// The refusals of the package.
var (
	ErrNotFound     = &Problem{Status: http.StatusNotFound, Code: "bridge_not_found"}
	ErrName         = invalid("bridge_name_invalid")
	ErrNameTaken    = conflict("bridge_name_taken")
	ErrMode         = invalid("bridge_mode_invalid")
	ErrPrefix       = invalid("bridge_prefix_invalid")
	ErrPrefixTaken  = conflict("bridge_prefix_taken")
	ErrPrefixNumber = conflict("bridge_prefix_number")
	ErrExposed      = invalid("bridge_exposed_invalid")
	ErrHost         = invalid("bridge_host_invalid")
	// ErrHostShort: the host is a short form of an IPv4 address, such as 10.1
	ErrHostShort         = invalid("bridge_host_short")
	ErrHostUnknown       = invalid("bridge_host_unknown")
	ErrTransport         = invalid("bridge_transport_invalid")
	ErrCodecs            = invalid("bridge_codecs_invalid")
	ErrSRTP              = invalid("bridge_srtp_needs_tls")
	ErrLimit             = invalid("bridge_limit_invalid")
	ErrOutsideMinutes    = invalid("bridge_outside_minutes")
	ErrOutsideLimit      = invalid("bridge_outside_limit")
	ErrCode              = invalid("bridge_code_invalid")
	ErrOwnCode           = invalid("bridge_code_own")
	ErrNoCode            = conflict("bridge_no_code")
	ErrNoPassword        = conflict("bridge_no_password")
	ErrDepartment        = invalid("bridge_department_invalid")
	ErrNumberIsPrefix    = conflict("number_bridge_prefix")
	ErrSendPrepend       = invalid("bridge_send_prepend_invalid")
	ErrPrefixOutsideLine = invalid("bridge_prefix_outside_line")
	// ErrCountryPrefixes refuses a new country for the server while a
	// bridge's prefix would no longer fit it (#1827); the refusal names
	// the bridges.
	ErrCountryPrefixes = conflict("country_bridge_prefixes")
)

// Refusals lists every refusal, for the test that each has its text.
var Refusals = []error{ErrNotFound, ErrName, ErrNameTaken, ErrMode, ErrPrefix, ErrPrefixTaken, ErrPrefixNumber, ErrExposed,
	ErrHost, ErrHostShort, ErrHostUnknown, ErrTransport, ErrCodecs, ErrSRTP, ErrLimit, ErrOutsideMinutes, ErrOutsideLimit, ErrCode, ErrOwnCode, ErrNoCode, ErrNoPassword, ErrDepartment,
	ErrNumberIsPrefix, ErrSendPrepend, ErrPrefixOutsideLine, ErrCountryPrefixes}

var (
	rePrefix   = regexp.MustCompile(`^[1-9][0-9]{0,3}$`)
	reDigits   = regexp.MustCompile(`^[0-9]{0,4}$`)
	reExposed  = regexp.MustCompile(`^[0-9]{1,8}(-[0-9]{1,8})?$`)
	reServerID = regexp.MustCompile(`^[a-z0-9]{1,32}$`)
	reUser     = regexp.MustCompile(`^[A-Za-z0-9._~+-]{1,64}$`)
)

// The limits of a bridge.
const (
	MaxCallLimit = 10000
	MaxHops      = 16
	// DefaultOutsideCallLimit is how many outside calls at once the other side
	// of a new bridge may have here.
	DefaultOutsideCallLimit = 3
	MaxOutsideCallLimit     = 1000
	MaxOutsideDailyMinutes  = 14400
	maxNameLen              = 80
)

func init() {
	// No internal number may start with a bridge's prefix: a person who
	// dials it would reach the other server instead.
	calling.RegisterNumberCheck(func(ctx context.Context, q store.Querier, number string) error {
		prefixes, err := prefixes(ctx, q, 0)
		if err != nil {
			return err
		}
		for _, p := range prefixes {
			if strings.HasPrefix(number, p) {
				return ErrNumberIsPrefix
			}
		}
		return nil
	})
	calling.RegisterCountryCheck(checkCountry)
}

// checkCountry refuses a change of the server's country from old to plan
// while the prefix of a bridge fits old and would not fit plan (#1827):
// in Italy a bridge at 3 would take every mobile number, in France it
// would start 3114 and 3919. The refusal names the bridges, at most ten
// and how many more; a prefix that did not fit before (saved before a
// check got stricter) does not block the change.
func checkCountry(ctx context.Context, q store.Querier, old, plan *numbering.Plan) error {
	sites, err := sitePlans(ctx, q)
	if err != nil {
		return err
	}
	rows, err := q.Query(ctx, `SELECT name, prefix FROM bridges WHERE prefix <> '' ORDER BY lower(name), id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name, prefix string
		if err := rows.Scan(&name, &prefix); err != nil {
			return err
		}
		if prefixFits(old, sites, prefix) == nil && prefixFits(plan, sites, prefix) != nil {
			names = append(names, name+" ("+prefix+")")
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(names) == 0 {
		return nil
	}
	shown := names
	if len(shown) > 10 {
		shown = append(slices.Clone(shown[:10]), "+"+strconv.Itoa(len(names)-10))
	}
	return &Problem{Status: http.StatusConflict, Code: ErrCountryPrefixes.(*Problem).Code,
		Vars: map[string]string{"bridges": strings.Join(shown, ", ")}}
}

// sitePlans are the plans of the sites' own countries.
func sitePlans(ctx context.Context, q store.Querier) ([]*numbering.Plan, error) {
	sites, err := calling.SiteCountries(ctx, q)
	if err != nil {
		return nil, err
	}
	var out []*numbering.Plan
	for _, c := range sites {
		if p, err := numbering.Get(c); err == nil {
			out = append(out, p)
		}
	}
	return out, nil
}

// ServerID returns this server's id, made on first use.
func ServerID(ctx context.Context, db *store.DB) (string, error) {
	v, ok, err := db.GetConfig(ctx, KeyServerID)
	if err != nil {
		return "", err
	}
	if ok && reServerID.MatchString(v) {
		return v, nil
	}
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	v = hex.EncodeToString(b[:])
	err = store.AddConfig(ctx, db, KeyServerID, v, time.Now())
	if err != nil {
		return "", err
	}
	got, _, err := db.GetConfig(ctx, KeyServerID)
	return got, err
}

// newPassword makes a bridge's password: 40 hex digits, like a device's.
func newPassword() string {
	var b [20]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

const bridgeColumns = `id, name, mode, prefix, send_prepend, exposed, host, port, transport, username, password, peer_server_id,
	peer_name, codecs, srtp, call_limit, max_hops, department_id, enabled, inbound, outbound, outside_calls, outside_daily_minutes,
	outside_call_limit, share_presence, created_at, updated_at`

func scan(s interface{ Scan(...any) error }) (Bridge, error) {
	var b Bridge
	var codecs string
	var dept sql.NullInt64
	var enabled, inbound, outbound, outside, share int
	err := s.Scan(&b.ID, &b.Name, &b.Mode, &b.Prefix, &b.SendPrepend, &b.Exposed, &b.Host, &b.Port, &b.Transport, &b.Username,
		&b.sealed, &b.PeerServerID, &b.PeerName, &codecs, &b.SRTP, &b.CallLimit, &b.MaxHops, &dept, &enabled, &inbound, &outbound, &outside,
		&b.OutsideDailyMinutes, &b.OutsideCallLimit, &share,
		&b.CreatedAt, &b.UpdatedAt)
	if err != nil {
		return b, err
	}
	b.Codecs = splitList(codecs)
	if dept.Valid {
		v := dept.Int64
		b.DepartmentID = &v
	}
	b.Enabled, b.Inbound, b.Outbound, b.OutsideCalls = enabled == 1, inbound == 1, outbound == 1, outside == 1
	b.SharePresence = share == 1
	b.HasPassword = b.sealed != ""
	if b.Mode == ModeAccept {
		b.Username = astconf.TrunkEndpoint(b.TrunkID())
	}
	return b, nil
}

func splitList(s string) []string {
	out := []string{}
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// List lists the bridges by name.
func List(ctx context.Context, q store.Querier, limit, offset int) ([]Bridge, int, error) {
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM bridges`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := q.Query(ctx, `SELECT `+bridgeColumns+` FROM bridges ORDER BY lower(name), id LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Bridge{}
	for rows.Next() {
		b, err := scan(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, b)
	}
	return out, total, rows.Err()
}

// Get reads one bridge.
func Get(ctx context.Context, q store.Querier, id int64) (Bridge, error) {
	b, err := scan(q.QueryRow(ctx, `SELECT `+bridgeColumns+` FROM bridges WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return b, ErrNotFound
	}
	return b, err
}

// prefixes are the prefixes of every bridge except the one with the id.
func prefixes(ctx context.Context, q store.Querier, except int64) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT prefix FROM bridges WHERE prefix <> '' AND id <> ?`, except)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Normalize trims a bridge's fields and fills the defaults.
func (b *Bridge) Normalize() {
	b.Name = strings.TrimSpace(b.Name)
	b.Prefix = strings.TrimSpace(b.Prefix)
	b.Exposed = strings.ReplaceAll(strings.TrimSpace(b.Exposed), " ", "")
	b.Host = strings.TrimSpace(b.Host)
	if b.Transport == "" {
		b.Transport = string(astconf.TransportUDP)
	}
	if b.SRTP == "" {
		b.SRTP = SRTPOff
	}
	if len(b.Codecs) == 0 {
		b.Codecs = slices.Clone(DefaultCodecs)
	}
	if b.Mode != ModeRegister {
		b.Username = ""
	}
	if b.Mode == ModeAccept {
		b.Host, b.Port = "", 0
	}
}

// check refuses a bridge whose fields do not read. It does not look at the
// store.
func (b Bridge) check() error {
	switch {
	case b.Name == "" || len(b.Name) > maxNameLen || strings.ContainsAny(b.Name, "\r\n\t"):
		return ErrName
	case !slices.Contains(Modes, b.Mode):
		return ErrMode
	case b.Prefix != "" && !rePrefix.MatchString(b.Prefix):
		return ErrPrefix
	case !reDigits.MatchString(b.SendPrepend):
		return ErrSendPrepend
	case b.Transport != "udp" && b.Transport != "tcp" && b.Transport != "tls":
		return ErrTransport
	case b.SRTP != SRTPOff && b.SRTP != SRTPOptional && b.SRTP != SRTPRequired:
		return ErrSRTP
	case b.SRTP != SRTPOff && b.Transport != "tls":
		// SDES keys travel in the SDP, so they need TLS.
		return ErrSRTP
	case b.CallLimit < 0 || b.CallLimit > MaxCallLimit || b.MaxHops < 0 || b.MaxHops > MaxHops:
		return ErrLimit
	case b.Port < 0 || b.Port > 65535:
		return ErrHost
	}
	if b.Exposed != "" {
		for _, part := range strings.Split(b.Exposed, ",") {
			lo, hi, isRange := strings.Cut(part, "-")
			if !reExposed.MatchString(part) || (isRange && (len(lo) != len(hi) || lo > hi)) {
				return ErrExposed
			}
		}
	}
	if len(b.Codecs) == 0 || len(b.Codecs) > len(Codecs) {
		return ErrCodecs
	}
	seen := map[string]bool{}
	for _, c := range b.Codecs {
		if !slices.Contains(Codecs, c) || seen[c] {
			return ErrCodecs
		}
		seen[c] = true
	}
	if b.Mode == ModeRegister || b.Mode == ModeAddress {
		if !validHost(b.Host) {
			return ErrHost
		}
	}
	if b.Mode == ModeRegister && !reUser.MatchString(b.Username) {
		return ErrCode
	}
	return nil
}

// checkOutside refuses outside calls from the other side without both of
// their limits.
func (b Bridge) checkOutside() error {
	switch {
	case b.OutsideDailyMinutes < 0 || b.OutsideDailyMinutes > MaxOutsideDailyMinutes || b.OutsideCalls && b.OutsideDailyMinutes == 0:
		return ErrOutsideMinutes
	case b.OutsideCallLimit < 0 || b.OutsideCallLimit > MaxOutsideCallLimit || b.OutsideCalls && b.OutsideCallLimit == 0:
		return ErrOutsideLimit
	}
	return nil
}

// WithoutOutsideLimit are the names of the bridges that are on and let the
// other side call out here without daily minutes of their own.
func WithoutOutsideLimit(ctx context.Context, q store.Querier) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT name FROM bridges WHERE enabled = 1 AND outside_calls = 1 AND outside_daily_minutes = 0 ORDER BY lower(name), id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// validHost reports an IP address or a DNS name that Asterisk may connect
// to as a trunk: no loopback, unspecified, link-local or multicast address.
func validHost(h string) bool {
	if ip, err := netip.ParseAddr(h); err == nil {
		return !(ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.Zone() != "" || ip.Is4In6())
	}
	if h == "" || len(h) > 253 || strings.EqualFold(h, "localhost") {
		return false
	}
	for _, label := range strings.Split(h, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

// checkStore refuses what clashes with the rest of the store: a name or a
// prefix another bridge has, a prefix that overlaps another's, a prefix an
// internal number starts with, a prefix that starts like a number of the
// outside world, a department that does not exist. The prefix is checked
// only when it is new (prefix true): a bridge saved before a check got
// stricter can still be renamed and switched off, and the engine never
// sends a help line across a bridge anyway.
func checkStore(ctx context.Context, q store.Querier, b Bridge, prefix bool) error {
	var n int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM bridges WHERE lower(name) = lower(?) AND id <> ?`, b.Name, b.ID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrNameTaken
	}
	if b.DepartmentID != nil {
		if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM departments WHERE id = ?`, *b.DepartmentID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return ErrDepartment
		}
	}
	if b.Prefix == "" || !prefix {
		return nil
	}
	plan, err := calling.Plan(ctx, q)
	if err != nil {
		return err
	}
	sites, err := sitePlans(ctx, q)
	if err != nil {
		return err
	}
	if err := prefixFits(plan, sites, b.Prefix); err != nil {
		return err
	}
	others, err := prefixes(ctx, q, b.ID)
	if err != nil {
		return err
	}
	for _, p := range others {
		if strings.HasPrefix(p, b.Prefix) || strings.HasPrefix(b.Prefix, p) {
			return ErrPrefixTaken
		}
	}
	like := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(b.Prefix) + "%"
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM numbers WHERE number LIKE ? ESCAPE '\'`, like).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrPrefixNumber
	}
	return nil
}

// prefixFits says why a bridge prefix does not fit a server of the
// country of plan with sites of the countries of sites, nil when it fits.
func prefixFits(plan *numbering.Plan, sites []*numbering.Plan, prefix string) error {
	// The national and international prefixes and the outside-line 0
	// start numbers of the outside world, and emergency numbers must never
	// reach another server. A country without a national prefix (Italy,
	// Luxembourg) has none to compare.
	for _, pre := range []string{plan.NationalPrefix, plan.InternationalPrefix} {
		if pre != "" && strings.HasPrefix(prefix, pre) {
			return ErrPrefixOutsideLine
		}
	}
	// Nor may a prefix take an emergency number or a help line of the
	// server's country or of a site's own (#1827): the engine routes a
	// bridge's prefix before it looks at help lines, so 116 would send
	// 116 117 to the other server.
	for _, p := range append([]*numbering.Plan{plan}, sites...) {
		if takesEmergencyOrHelpLine(p, prefix) {
			return ErrPrefixOutsideLine
		}
	}
	// Without a national prefix every national number is dialled as it
	// is, so a prefix must not start a range of the plan, nor lie inside
	// one (#1287): in Italy 3 would take every mobile number, 8 every
	// freephone number.
	if plan.NationalPrefix == "" {
		ranges := slices.Clone(plan.MobilePrefixes)
		for _, c := range plan.Classes {
			ranges = append(ranges, strings.TrimPrefix(c.Prefix, "+"+plan.CountryCode))
		}
		for _, r := range ranges {
			if r != "" && (strings.HasPrefix(r, prefix) || strings.HasPrefix(prefix, r)) {
				return ErrPrefixOutsideLine
			}
		}
	}
	return nil
}

// takesEmergencyOrHelpLine reports whether a bridge prefix would take an
// emergency number or a help line of the plan, in a form people dial, or
// starts with a prefix dialled before an emergency number.
func takesEmergencyOrHelpLine(p *numbering.Plan, prefix string) bool {
	for _, pre := range p.EmergencyPlan.DialledPrefixes {
		if pre != "" && strings.HasPrefix(prefix, pre) {
			return true
		}
	}
	for _, e := range p.EmergencyPlan.Numbers {
		if strings.HasPrefix(e, prefix) {
			return true
		}
	}
	for f := range p.HelpLineForms() {
		if strings.HasPrefix(f, prefix) {
			return true
		}
	}
	return false
}

// Create stores a new bridge. An accept bridge gets a password of its own,
// and an address bridge one that signs the lamps' states (Presence); a
// bridge made from a pairing code takes the code's.
func Create(ctx context.Context, tx *store.Tx, s Sealer, b Bridge, password string) (int64, error) {
	b.ID = 0
	b.Normalize()
	if err := b.check(); err != nil {
		return 0, err
	}
	if astconf.IsShortAddress(b.Host) {
		return 0, ErrHostShort
	}
	if err := checkStore(ctx, tx, b, true); err != nil {
		return 0, err
	}
	if password == "" && (b.Mode == ModeAccept || b.Mode == ModeAddress && b.PeerServerID == "") {
		password = newPassword()
	}
	if err := b.checkOutside(); err != nil {
		return 0, err
	}
	if b.Mode == ModeRegister && password == "" {
		return 0, ErrCode
	}
	sealed := ""
	if password != "" {
		var err error
		if sealed, err = s.Seal(password); err != nil {
			return 0, err
		}
	}
	now := store.TimeValue(time.Now())
	return tx.Insert(ctx, `INSERT INTO bridges (name, mode, prefix, send_prepend, exposed, host, port, transport, username, password,
		peer_server_id, peer_name, codecs, srtp, call_limit, max_hops, department_id, enabled, inbound, outbound, outside_calls,
		outside_daily_minutes, outside_call_limit, share_presence, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.Name, b.Mode, b.Prefix, b.SendPrepend, b.Exposed, b.Host, b.Port, b.Transport, b.Username, sealed,
		b.PeerServerID, b.PeerName, strings.Join(b.Codecs, ","), b.SRTP, b.CallLimit, b.MaxHops, deptValue(b.DepartmentID),
		boolInt(b.Enabled), boolInt(b.Inbound), boolInt(b.Outbound), boolInt(b.OutsideCalls),
		b.OutsideDailyMinutes, b.OutsideCallLimit, boolInt(b.SharePresence), now, now)
}

func deptValue(d *int64) any {
	if d == nil {
		return nil
	}
	return *d
}

// Update saves the fields of a bridge an admin may change; the mode, the
// address of an accept bridge and the credentials stay.
func Update(ctx context.Context, tx *store.Tx, b Bridge) error {
	b.Normalize()
	if err := b.check(); err != nil {
		return err
	}
	var saved, host string
	var outside, minutes, calls int
	if err := tx.QueryRow(ctx, `SELECT prefix, host, outside_calls, outside_daily_minutes, outside_call_limit FROM bridges WHERE id = ?`, b.ID).
		Scan(&saved, &host, &outside, &minutes, &calls); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if b.Host != host && astconf.IsShortAddress(b.Host) {
		return ErrHostShort
	}
	// One that had outside calls on without limits goes on until they are set
	if outside == 0 || b.OutsideDailyMinutes != minutes || b.OutsideCallLimit != calls {
		if err := b.checkOutside(); err != nil {
			return err
		}
	}
	if err := checkStore(ctx, tx, b, b.Prefix != saved); err != nil {
		return err
	}
	res, err := tx.Exec(ctx, `UPDATE bridges SET name = ?, prefix = ?, send_prepend = ?, exposed = ?, host = ?, port = ?, transport = ?,
		codecs = ?, srtp = ?, call_limit = ?, max_hops = ?, department_id = ?, enabled = ?, inbound = ?, outbound = ?, outside_calls = ?,
		outside_daily_minutes = ?, outside_call_limit = ?, share_presence = ?, updated_at = ?
		WHERE id = ?`,
		b.Name, b.Prefix, b.SendPrepend, b.Exposed, b.Host, b.Port, b.Transport, strings.Join(b.Codecs, ","), b.SRTP, b.CallLimit,
		b.MaxHops, deptValue(b.DepartmentID), boolInt(b.Enabled), boolInt(b.Inbound), boolInt(b.Outbound), boolInt(b.OutsideCalls),
		b.OutsideDailyMinutes, b.OutsideCallLimit, boolInt(b.SharePresence),
		store.TimeValue(time.Now()), b.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func init() {
	// A department that is deleted takes its bridges with it, and outbound
	// rules forget them too.
	access.RegisterDepartmentCleanup(func(ctx context.Context, tx *store.Tx, department int64) error {
		rows, err := tx.Query(ctx, `SELECT id FROM bridges WHERE department_id = ? ORDER BY id`, department)
		if err != nil {
			return err
		}
		defer rows.Close()
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
		for _, id := range ids {
			if err := Delete(ctx, tx, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// Delete removes a bridge. Outbound rules forget it, as they forget a
// deleted trunk.
func Delete(ctx context.Context, tx *store.Tx, id int64) error {
	if err := calling.ForgetRoute(ctx, tx, TrunkID(id)); err != nil {
		return err
	}
	res, err := tx.Exec(ctx, `DELETE FROM bridges WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// NewPassword gives an accept bridge a new password. The other server
// stops reaching this one until it is paired again with the new code.
func NewPassword(ctx context.Context, tx *store.Tx, s Sealer, b Bridge) error {
	if b.Mode != ModeAccept {
		return ErrNoPassword
	}
	sealed, err := s.Seal(newPassword())
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE bridges SET password = ?, updated_at = ? WHERE id = ?`, sealed, store.TimeValue(time.Now()), b.ID)
	return err
}

// Sealer seals and opens the passwords (calling.Store is one).
type Sealer interface {
	Seal(plain string) (string, error)
	Open(sealed string) (string, error)
}

// Password returns a bridge's password.
func Password(s Sealer, b Bridge) (string, error) {
	if b.sealed == "" {
		return "", nil
	}
	return s.Open(b.sealed)
}

// codePrefix starts every pairing code, with the version of its form.
const codePrefix = "npbx1-"

// Code is what a pairing code carries: this server's address and how the
// other one reaches it. Name is the bridge's name here, for the other
// admin to recognise.
type Code struct {
	Mode      string `json:"mode"`
	Name      string `json:"name"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Transport string `json:"transport"`
	Username  string `json:"username,omitempty"`
	Password  string `json:"password,omitempty"`
	ServerID  string `json:"server_id"`
}

// Encode writes the code as one line to copy.
func (c Code) Encode() string {
	b, _ := json.Marshal(c)
	return codePrefix + base64.RawURLEncoding.EncodeToString(b)
}

// DecodeCode reads a pairing code.
func DecodeCode(s string) (Code, error) {
	var c Code
	s = strings.TrimSpace(s)
	rest, ok := strings.CutPrefix(s, codePrefix)
	if !ok || len(rest) > 4096 {
		return c, ErrCode
	}
	raw, err := base64.RawURLEncoding.DecodeString(rest)
	if err != nil {
		return c, ErrCode
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return c, ErrCode
	}
	switch {
	case c.Mode != ModeRegister && c.Mode != ModeAddress,
		!validHost(c.Host), c.Port < 0 || c.Port > 65535,
		c.Transport != "udp" && c.Transport != "tcp" && c.Transport != "tls",
		!reServerID.MatchString(c.ServerID),
		len(c.Name) > maxNameLen || strings.ContainsAny(c.Name, "\r\n\t"),
		c.Mode == ModeRegister && !reUser.MatchString(c.Username),
		// The code of an address bridge from before has no password
		(c.Mode == ModeRegister || c.Password != "") && (len(c.Password) < 12 || len(c.Password) > 128 ||
			strings.ContainsAny(c.Password, "\r\n\t ;")):
		return c, ErrCode
	}
	return c, nil
}

// Address is where this server is reached: the host and the SIP ports.
type Address struct {
	Host    string
	SIPPort int
	TLSPort int
}

// MakeCode returns the pairing code of an accept or address bridge.
func MakeCode(s Sealer, b Bridge, at Address, serverID string) (string, error) {
	if b.Mode == ModeRegister {
		return "", ErrNoCode
	}
	if at.Host == "" || !validHost(at.Host) {
		return "", ErrHostUnknown
	}
	c := Code{Name: b.Name, Host: at.Host, Port: at.SIPPort, Transport: b.Transport, ServerID: serverID}
	if b.Transport == "tls" {
		c.Port = at.TLSPort
	}
	var err error
	if c.Password, err = Password(s, b); err != nil {
		return "", err
	}
	if b.Mode == ModeAccept {
		c.Mode, c.Username = ModeRegister, astconf.TrunkEndpoint(b.TrunkID())
	} else {
		c.Mode = ModeAddress
	}
	return c.Encode(), nil
}

// FromCode is the bridge a pairing code makes on the other server: register
// for a code of an accept bridge, address for one of an address bridge.
// The caller sets the prefix and what this side exposes.
func FromCode(c Code, ownServerID string) (Bridge, string, error) {
	if c.ServerID == ownServerID {
		return Bridge{}, "", ErrOwnCode
	}
	b := Bridge{
		Mode: c.Mode, Host: c.Host, Port: c.Port, Transport: c.Transport, Username: c.Username,
		PeerServerID: c.ServerID, PeerName: c.Name, Name: c.Name, Enabled: true, Inbound: true, Outbound: true,
	}
	return b, c.Password, nil
}

// String names a bridge in logs.
func (b Bridge) String() string { return fmt.Sprintf("bridge %d (%s)", b.ID, b.Name) }
