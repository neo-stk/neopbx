package security

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Settings are the thresholds of the automatic protection and its
// notices. They are rows of server_config (keys security.*). A threshold
// of 0 turns its counter off; a block time of 0 blocks until someone
// deletes the entry.
type Settings struct {
	// SIPPasswordFailures wrong passwords from one address within
	// SIPWindowSeconds block it.
	SIPPasswordFailures int `json:"sip_password_failures"`
	// SIPUnknownUsers requests for SIP users that do not exist (scanners
	// trying names) within the window block the address.
	SIPUnknownUsers int `json:"sip_unknown_users"`
	// SIPBadRequests malformed or refused requests within the window
	// block the address.
	SIPBadRequests   int `json:"sip_bad_requests"`
	SIPWindowSeconds int `json:"sip_window_seconds"`
	SIPBlockSeconds  int `json:"sip_block_seconds"`
	// SIPAddressRequests and SIPPhoneRequests are how many SIP requests a
	// second one address and one phone may send before anything is checked
	// (limits.go); ten seconds' worth may come at once. What is over is
	// left out and blocks nobody.
	SIPAddressRequests int `json:"sip_address_requests_per_second"`
	SIPPhoneRequests   int `json:"sip_phone_requests_per_second"`
	// WebFailures failed or refused sign-ins within WebWindowSeconds
	// block the address for the console, the API and the web caller.
	WebFailures      int `json:"web_failures"`
	WebWindowSeconds int `json:"web_window_seconds"`
	WebBlockSeconds  int `json:"web_block_seconds"`
	// TrustKnownAddresses spares an address from automatic blocks while a
	// device registered from it or an account signed in from it within
	// KnownAddressHours. Wrong attempts from it are still logged.
	TrustKnownAddresses bool `json:"trust_known_addresses"`
	// NotifyMail mails the admins when an address was blocked, at most
	// once per NotifyIntervalSeconds with every block since the last mail.
	NotifyMail            bool `json:"notify_mail"`
	NotifyIntervalSeconds int  `json:"notify_interval_seconds"`
	// NotifyTo are the addresses the notices go to; empty sends them to
	// every owner and system admin with a mail address.
	NotifyTo []string `json:"notify_to"`
}

// KnownAddressHours is how long a successful registration or sign-in
// makes an address known (Settings.TrustKnownAddresses).
const KnownAddressHours = 24

// DefaultSettings are the values of a new server. 3CX blocks after 10
// wrong passwords and 5 failed registrations; the block lasts a day.
func DefaultSettings() Settings {
	return Settings{
		SIPPasswordFailures: 10, SIPUnknownUsers: 5, SIPBadRequests: 20,
		SIPWindowSeconds: 600, SIPBlockSeconds: 86400,
		SIPAddressRequests: 100, SIPPhoneRequests: 30,
		WebFailures: 20, WebWindowSeconds: 900, WebBlockSeconds: 3600,
		TrustKnownAddresses: true, NotifyMail: true, NotifyIntervalSeconds: 3600,
		NotifyTo: []string{},
	}
}

// The server_config keys of Settings.
const (
	keySIPPassword     = "security.sip_password_failures"
	keySIPUnknown      = "security.sip_unknown_users"
	keySIPBad          = "security.sip_bad_requests"
	keySIPWindow       = "security.sip_window_seconds"
	keySIPBlock        = "security.sip_block_seconds"
	keySIPAddressRate  = "security.sip_address_requests_per_second"
	keySIPPhoneRate    = "security.sip_phone_requests_per_second"
	keyWebFailures     = "security.web_failures"
	keyWebWindow       = "security.web_window_seconds"
	keyWebBlock        = "security.web_block_seconds"
	keyTrustKnown      = "security.trust_known_addresses"
	keyNotifyMail      = "security.notify_mail"
	keyNotifyInterval  = "security.notify_interval_seconds"
	keyNotifyTo        = "security.notify_to"
	keyNotifyLastAt    = "security.notify_last_at"
	maxNotifyTo        = 20
	maxThreshold       = 100000
	maxWindowSeconds   = 7 * 86400
	maxBlockSeconds    = 366 * 86400
	minIntervalSeconds = 60
)

// intSetting is one number of Settings with its key and range.
type intSetting struct {
	key      string
	min, max int
	field    func(*Settings) *int
	// floor is the least value that is not 0 (off); 0 for none.
	floor int
}

// The least limits of SIP requests a second. With less, the phones of an
// office take very long to register again after an outage.
const (
	MinPhoneRequests   = 10
	MinAddressRequests = 20
)

var intSettings = []intSetting{
	{keySIPPassword, 0, maxThreshold, func(s *Settings) *int { return &s.SIPPasswordFailures }, 0},
	{keySIPUnknown, 0, maxThreshold, func(s *Settings) *int { return &s.SIPUnknownUsers }, 0},
	{keySIPBad, 0, maxThreshold, func(s *Settings) *int { return &s.SIPBadRequests }, 0},
	{keySIPWindow, 10, maxWindowSeconds, func(s *Settings) *int { return &s.SIPWindowSeconds }, 0},
	{keySIPBlock, 0, maxBlockSeconds, func(s *Settings) *int { return &s.SIPBlockSeconds }, 0},
	{keySIPAddressRate, 0, astconf.MaxRequestsPerSecond, func(s *Settings) *int { return &s.SIPAddressRequests }, MinAddressRequests},
	{keySIPPhoneRate, 0, astconf.MaxRequestsPerSecond, func(s *Settings) *int { return &s.SIPPhoneRequests }, MinPhoneRequests},
	{keyWebFailures, 0, maxThreshold, func(s *Settings) *int { return &s.WebFailures }, 0},
	{keyWebWindow, 10, maxWindowSeconds, func(s *Settings) *int { return &s.WebWindowSeconds }, 0},
	{keyWebBlock, 0, maxBlockSeconds, func(s *Settings) *int { return &s.WebBlockSeconds }, 0},
	{keyNotifyInterval, minIntervalSeconds, maxBlockSeconds, func(s *Settings) *int { return &s.NotifyIntervalSeconds }, 0},
}

// settingsFrom reads Settings from server_config rows; a missing or broken
// value keeps its default.
func settingsFrom(saved map[string]string) Settings {
	s := DefaultSettings()
	for _, is := range intSettings {
		if v, ok := saved[is.key]; ok {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= is.min && n <= is.max && (n == 0 || n >= is.floor) {
				*is.field(&s) = n
			}
		}
	}
	if v, ok := saved[keyTrustKnown]; ok {
		s.TrustKnownAddresses = v == "1"
	}
	if v, ok := saved[keyNotifyMail]; ok {
		s.NotifyMail = v == "1"
	}
	if v := strings.TrimSpace(saved[keyNotifyTo]); v != "" {
		s.NotifyTo = strings.Split(v, ",")
	}
	return s
}

// ErrSetting is a value of Settings out of its range.
type ErrSetting struct{ Name string }

func (e *ErrSetting) Error() string { return "security: setting out of range: " + e.Name }

// ErrRequestLimitLow is a limit of SIP requests below MinPhoneRequests or
// MinAddressRequests that is not 0.
var ErrRequestLimitLow = errors.New("security: the limit of SIP requests is too low")

// Check refuses values out of range and mail addresses that do not read.
func (s Settings) Check() error {
	for _, is := range intSettings {
		n := *is.field(&s)
		if n < is.min || n > is.max {
			return &ErrSetting{Name: strings.TrimPrefix(is.key, "security.")}
		}
		if n != 0 && n < is.floor {
			return ErrRequestLimitLow
		}
	}
	if len(s.NotifyTo) > maxNotifyTo {
		return &ErrSetting{Name: "notify_to"}
	}
	for _, to := range s.NotifyTo {
		a, err := mail.ParseAddress(to)
		if err != nil || a.Address != to {
			return &ErrSetting{Name: "notify_to"}
		}
	}
	return nil
}

// rows writes Settings as server_config rows.
func (s Settings) rows() map[string]string {
	out := map[string]string{}
	for _, is := range intSettings {
		out[is.key] = strconv.Itoa(*is.field(&s))
	}
	b := map[bool]string{true: "1", false: "0"}
	out[keyTrustKnown] = b[s.TrustKnownAddresses]
	out[keyNotifyMail] = b[s.NotifyMail]
	out[keyNotifyTo] = strings.Join(s.NotifyTo, ",")
	return out
}

// Changed names the settings that differ between s and o, by their JSON
// names, for the audit entry.
func (s Settings) Changed(o Settings) []string {
	var out []string
	a, b := s.rows(), o.rows()
	for _, is := range intSettings {
		if a[is.key] != b[is.key] {
			out = append(out, strings.TrimPrefix(is.key, "security."))
		}
	}
	for _, k := range []string{keyTrustKnown, keyNotifyMail, keyNotifyTo} {
		if a[k] != b[k] {
			out = append(out, strings.TrimPrefix(k, "security."))
		}
	}
	return out
}

// saveSettings writes the rows in a transaction.
func saveSettings(ctx context.Context, tx *store.Tx, s Settings, now time.Time) error {
	for k, v := range s.rows() {
		if err := store.PutConfig(ctx, tx, k, v, now); err != nil {
			return fmt.Errorf("security: save %s: %w", k, err)
		}
	}
	return nil
}
