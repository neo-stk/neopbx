package fax

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"

	"golang.org/x/net/idna"
)

// SettingsKey is the row of server_config that holds the fax settings as
// JSON.
const SettingsKey = "fax.settings"

// Settings are the fax settings of the server.
type Settings struct {
	// ECM turns on error correction for faxes in and out.
	ECM bool `json:"ecm"`
	// MaxRateBPS is the top speed, one of rates.
	MaxRateBPS int `json:"max_rate_bps"`
	// T38 lets faxes use T.38 where the trunk and the other end offer it;
	// off sends every fax as audio (G.711).
	T38 bool `json:"t38"`
	// AdapterT38 turns on T.38 on the endpoints of analogue adapters, so a
	// fax machine behind one relays its faxes.
	AdapterT38 bool `json:"adapter_t38"`
	// Resolution of the pages sent: "fine" (196 rows per inch) or
	// "normal" (98).
	Resolution string `json:"resolution"`
	// RetentionDays deletes faxes older than this; 0 keeps them.
	RetentionDays int `json:"retention_days"`
	// MaxUploadBytes and MaxPages bound an upload to send.
	MaxUploadBytes int `json:"max_upload_bytes"`
	MaxPages       int `json:"max_pages"`
	// Attempts is how often a fax out is tried; RetryMinutes the pause
	// between tries.
	Attempts     int `json:"attempts"`
	RetryMinutes int `json:"retry_minutes"`
	// DetectSeconds is how long fax detection listens on a voice number.
	DetectSeconds int `json:"detect_seconds"`
	// MaxFaxesPer10Minutes is how many faxes a person sends from the
	// console or the API in SendWindow; more are refused with
	// ErrRateLimited (#490). Mail to fax has its own limit.
	MaxFaxesPer10Minutes int `json:"max_faxes_per_10_minutes"`
	// CoverTemplate is the text of the cover page, with the placeholders
	// of CoverFields; empty uses the built-in one in the sender's
	// language.
	CoverTemplate string `json:"cover_template"`
	// DetectNewNumbers says which newly entered numbers listen for fax
	// machines from the start: DetectAll, DetectDirect or DetectOff.
	// Numbers entered before are never changed by it.
	DetectNewNumbers string `json:"detect_new_numbers"`
	// Forward says where a fax may be forwarded by mail (decision P109):
	// ForwardAny, ForwardDomains (only to addresses of ForwardDomainList)
	// or ForwardOff.
	Forward string `json:"forward"`
	// ForwardDomainList are the domains a fax may be forwarded to with
	// ForwardDomains, in lower case; an address's domain must be one of
	// them exactly.
	ForwardDomainList []string `json:"forward_domains"`
	// ForwardAddresses is how many addresses one forward goes to.
	ForwardAddresses int `json:"forward_addresses"`
	// ForwardsPerHour is how many forwards a person makes in an hour.
	ForwardsPerHour int `json:"forwards_per_hour"`
	// ArchiveTargetID is the backup target faxes are copied to, "" for
	// none, once they are ArchiveAfterDays old (0 at the next run).
	// ArchiveKeep leaves the copies there when RetentionDays deletes the
	// faxes; else they go with them.
	ArchiveTargetID  string `json:"archive_target_id"`
	ArchiveAfterDays int    `json:"archive_after_days"`
	ArchiveKeep      bool   `json:"archive_keep"`
}

// The values of Forward: to any address, only to listed domains, never.
const (
	ForwardAny     = "any"
	ForwardDomains = "domains"
	ForwardOff     = "off"
)

// MaxForwardDomains is how many domains ForwardDomainList holds.
const MaxForwardDomains = 50

// The values of DetectNewNumbers: every new number, only a number that
// leads straight to a person, none.
const (
	DetectAll    = "all"
	DetectDirect = "direct"
	DetectOff    = "off"
)

// DefaultDetectNewNumbers is what a new server does with newly entered
// numbers (decision P104). A server updated from before keeps "off"
// (migration 0063).
const DefaultDetectNewNumbers = DetectAll

// DefaultSettings are the settings of a new server.
func DefaultSettings() Settings {
	return Settings{
		ECM: true, MaxRateBPS: 14400, T38: true, AdapterT38: true, Resolution: "fine",
		RetentionDays: 365, MaxUploadBytes: 20_000_000, MaxPages: 50, Attempts: 3, RetryMinutes: 5, DetectSeconds: 5, MaxFaxesPer10Minutes: 30,
		DetectNewNumbers: DefaultDetectNewNumbers,
		Forward:          ForwardAny, ForwardDomainList: []string{}, ForwardAddresses: 5, ForwardsPerHour: 20,
	}
}

// The bounds of the settings.
const (
	maxUploadBytesLimit = 50_000_000
	maxPagesLimit       = 200
	maxCoverTemplate    = 2000
)

// rates are the top speeds the modems hold a fax to (engine.faxModems).
var rates = map[int]bool{4800: true, 9600: true, 14400: true}

// heldRate is the top speed a fax ran at under an earlier version's setting.
func heldRate(bps int) int {
	switch bps {
	case 2400, 7200, 12000:
		return bps + 2400
	}
	return bps
}

// Check refuses settings out of range with ErrSettingsInvalid.
func (s Settings) Check() error {
	switch {
	case !rates[s.MaxRateBPS],
		s.Resolution != "fine" && s.Resolution != "normal",
		s.RetentionDays < 0, s.RetentionDays > 3650,
		s.MaxUploadBytes < 1_000_000, s.MaxUploadBytes > maxUploadBytesLimit,
		s.MaxPages < 1, s.MaxPages > maxPagesLimit,
		s.Attempts < 1, s.Attempts > 10,
		s.RetryMinutes < 1, s.RetryMinutes > 1440,
		s.DetectSeconds < 2, s.DetectSeconds > 15,
		s.MaxFaxesPer10Minutes < 1, s.MaxFaxesPer10Minutes > 1000,
		len(s.CoverTemplate) > maxCoverTemplate,
		s.DetectNewNumbers != DetectAll && s.DetectNewNumbers != DetectDirect && s.DetectNewNumbers != DetectOff,
		s.Forward != ForwardAny && s.Forward != ForwardDomains && s.Forward != ForwardOff,
		s.Forward == ForwardDomains && len(s.ForwardDomainList) == 0,
		len(s.ForwardDomainList) > MaxForwardDomains,
		s.ForwardAddresses < 1, s.ForwardAddresses > 20,
		s.ForwardsPerHour < 1, s.ForwardsPerHour > 1000,
		s.ArchiveAfterDays < 0, s.ArchiveAfterDays > 3650:
		return ErrSettingsInvalid
	}
	if s.ArchiveTargetID != "" {
		if _, ok := parseID(s.ArchiveTargetID); !ok {
			return ErrArchiveTarget
		}
	}
	if BadForwardDomain(s.ForwardDomainList) != "" {
		return ErrSettingsInvalid
	}
	if strings.ContainsRune(s.CoverTemplate, 0) {
		return ErrSettingsInvalid
	}
	return nil
}

// isDomain reports whether d is a domain name in lower case with at least
// two labels: letters, digits and hyphens, no label starting or ending
// with a hyphen.
func isDomain(d string) bool {
	if len(d) > 253 || !strings.Contains(d, ".") {
		return false
	}
	for _, label := range strings.Split(d, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

// ForwardDomainsOf reads a list of domains as typed: trimmed, in lower
// case, without a leading @ or a trailing dot, empty entries left out. A
// domain in either form of an internationalised name (bücher.example or
// xn--bcher-kva.example) is kept in its readable form; one that is no
// domain stays as typed, for BadForwardDomain to name.
func ForwardDomainsOf(in []string) []string {
	out := []string{}
	for _, d := range in {
		d = strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(d)), "@"), ".")
		if d == "" {
			continue
		}
		if ascii, ok := domainKey(d); ok {
			if u, err := idna.Lookup.ToUnicode(ascii); err == nil {
				d = u
			}
		}
		out = append(out, d)
	}
	return out
}

// domainKey is the form two domains are compared in: the ASCII form of
// IDNA (UTS 46 lookup, lower case, without a trailing dot), which must
// be a domain name of at least two labels. ok is false for anything else.
func domainKey(d string) (string, bool) {
	ascii, err := idna.Lookup.ToASCII(strings.TrimSuffix(strings.TrimSpace(d), "."))
	if err != nil || !isDomain(ascii) {
		return "", false
	}
	return ascii, true
}

// asciiAddress is an address with its domain in the form it was checked
// in (domainKey), so a forward goes to the domain the list allowed: a
// mail server that reads an internationalised name another way (ß as ss
// in IDNA 2003) would otherwise deliver it to another domain. An address
// whose domain has no such form stays as it is.
func asciiAddress(address string) string {
	at := strings.LastIndexByte(address, '@')
	if at < 0 {
		return address
	}
	if key, ok := domainKey(address[at+1:]); ok {
		return address[:at+1] + key
	}
	return address
}

// BadForwardDomain names the first entry of a list of forward domains
// that is no domain name or the same domain as an earlier one (in either
// form); "" when all are good.
func BadForwardDomain(list []string) string {
	seen := map[string]bool{}
	for _, d := range list {
		key, ok := domainKey(d)
		if !ok || seen[key] {
			return d
		}
		seen[key] = true
	}
	return ""
}

// ForwardAllowed reports whether a fax may be forwarded to address under
// the settings: always with ForwardAny, never with ForwardOff, and with
// ForwardDomains when the address's domain is one of the list exactly.
func (s Settings) ForwardAllowed(address string) bool {
	switch s.Forward {
	case ForwardAny:
		return true
	case ForwardDomains:
		at := strings.LastIndexByte(address, '@')
		if at < 0 {
			return false
		}
		// Both sides in the ASCII form, so a domain listed or typed in
		// either form of an internationalised name matches (#1541).
		domain, ok := domainKey(address[at+1:])
		if !ok {
			return false
		}
		for _, d := range s.ForwardDomainList {
			if key, ok := domainKey(d); ok && key == domain {
				return true
			}
		}
	}
	return false
}

// YRes is the vertical resolution of pages sent.
func (s Settings) YRes() float64 {
	if s.Resolution == "normal" {
		return document.NormalYRes
	}
	return document.FineYRes
}

// LoadSettings reads the settings; a server without saved ones has the
// defaults, and a saved value that does not read falls back field by
// field to them. Only the retention then keeps faxes for good and
// forwarding is off, since their defaults delete and allow more than was
// saved.
func LoadSettings(ctx context.Context, q store.Querier) (Settings, error) {
	s := DefaultSettings()
	var raw string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, SettingsKey).Scan(&raw)
	if isNoRows(err) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	// Settings saved by a server from before detect_new_numbers (also an
	// old server still running while the update migrates) leave new
	// numbers off: only a new server lets them listen (decision P104).
	s.DetectNewNumbers = DetectOff
	base := s
	if saved, ok := s.with([]byte(raw)); ok {
		return saved, nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &fields) != nil {
		return s, nil
	}
	// One field may need another (ForwardDomains its list): again until none
	// more fits
	good, names := map[string]json.RawMessage{}, slices.Sorted(maps.Keys(fields))
	for more := true; more; {
		more = false
		for _, name := range names {
			if _, ok := good[name]; ok {
				continue
			}
			good[name] = fields[name]
			b, err := json.Marshal(good)
			if err != nil {
				return s, err
			}
			if next, ok := base.with(b); ok {
				s, more = next, true
			} else {
				delete(good, name)
			}
		}
	}
	lost := func(name string) bool { return fields[name] != nil && good[name] == nil }
	if lost("retention_days") {
		s.RetentionDays = 0
	}
	if lost("forward") {
		s.Forward = ForwardOff
	}
	return s, nil
}

// with returns the settings with the saved fields of raw over them, and
// whether they are good.
func (s Settings) with(raw []byte) (Settings, bool) {
	err := json.Unmarshal(raw, &s)
	s.MaxRateBPS = heldRate(s.MaxRateBPS)
	if s.ForwardDomainList == nil {
		s.ForwardDomainList = []string{}
	}
	return s, err == nil && s.Check() == nil
}

// SaveSettings stores checked settings on q.
func SaveSettings(ctx context.Context, q store.Querier, s Settings, now time.Time) error {
	if err := s.Check(); err != nil {
		return err
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	err = store.PutConfig(ctx, q, SettingsKey, string(raw), now)
	return err
}
