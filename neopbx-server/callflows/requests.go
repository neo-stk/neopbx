package callflows

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Settings are the server's rules for the HTTP requests of every flow.
// Only system roles change them: they decide what the server may reach.
type Settings struct {
	// AllowedNetworks are private networks requests may reach besides the
	// public internet (addresses or CIDR networks). Loopback, link-local
	// and cloud metadata stay closed unless listed; metadata always.
	AllowedNetworks []string `json:"allowed_networks"`
	// AllowHTTP allows plain http:// besides https://.
	AllowHTTP bool `json:"allow_http"`
	// The caps on what flows send across calls (P99): texts per flow and
	// hour and per recipient and day in a department, mails the same,
	// and team chat posts and webhook events together per flow and hour.
	// What goes over a cap is not sent; the call's record says so and
	// the home page lists the flow under Needs attention.
	SMSPerFlowHour       int `json:"sms_per_flow_hour"`
	SMSPerRecipientDay   int `json:"sms_per_recipient_day"`
	MailsPerFlowHour     int `json:"mails_per_flow_hour"`
	MailsPerRecipientDay int `json:"mails_per_recipient_day"`
	PostsPerFlowHour     int `json:"posts_per_flow_hour"`
}

// The caps of a new server. A text costs money and reaches a stranger's
// phone, so a flow texts at most 20 numbers an hour and a number gets at
// most 3 texts a day from a department's flows: enough to send each
// caller a link or a confirmation, too few to run up a bill or to pester
// someone. Mails often go to the company's own team address after each
// call, so their caps are higher; posts and events go only to the
// company's own chat and systems.
const (
	DefaultSMSPerFlowHour       = 20
	DefaultSMSPerRecipientDay   = 3
	DefaultMailsPerFlowHour     = 60
	DefaultMailsPerRecipientDay = 100
	DefaultPostsPerFlowHour     = 120
	// MaxCap bounds each cap.
	MaxCap = 10000
)

// caps lists the caps with their keys in server_config.
func (s *Settings) caps() []struct {
	key string
	val *int
	def int
} {
	return []struct {
		key string
		val *int
		def int
	}{
		{KeySMSPerFlowHour, &s.SMSPerFlowHour, DefaultSMSPerFlowHour},
		{KeySMSPerRecipientDay, &s.SMSPerRecipientDay, DefaultSMSPerRecipientDay},
		{KeyMailsPerFlowHour, &s.MailsPerFlowHour, DefaultMailsPerFlowHour},
		{KeyMailsPerRecipientDay, &s.MailsPerRecipientDay, DefaultMailsPerRecipientDay},
		{KeyPostsPerFlowHour, &s.PostsPerFlowHour, DefaultPostsPerFlowHour},
	}
}

// The keys of the settings in server_config.
const (
	KeyAllowedNetworks = "callflow.allowed_networks"
	KeyAllowHTTP       = "callflow.allow_http"

	KeySMSPerFlowHour       = "callflow.sms_per_flow_hour"
	KeySMSPerRecipientDay   = "callflow.sms_per_recipient_day"
	KeyMailsPerFlowHour     = "callflow.mails_per_flow_hour"
	KeyMailsPerRecipientDay = "callflow.mails_per_recipient_day"
	KeyPostsPerFlowHour     = "callflow.posts_per_flow_hour"
)

// DefaultSettings are the settings of a new server.
func DefaultSettings() Settings {
	s := Settings{AllowedNetworks: []string{}}
	for _, c := range s.caps() {
		*c.val = c.def
	}
	return s
}

// LoadSettings reads the settings; what was never saved has its default.
func LoadSettings(ctx context.Context, q store.Querier) (Settings, error) {
	s := DefaultSettings()
	var raw string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, KeyAllowedNetworks).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return s, err
	}
	if err == nil && raw != "" {
		if err := json.Unmarshal([]byte(raw), &s.AllowedNetworks); err != nil {
			return s, err
		}
	}
	if err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, KeyAllowHTTP).Scan(&raw); err == nil {
		s.AllowHTTP = raw == "true"
	} else if !errors.Is(err, sql.ErrNoRows) {
		return s, err
	}
	if s.AllowedNetworks == nil {
		s.AllowedNetworks = []string{}
	}
	for _, c := range s.caps() {
		err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, c.key).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return s, err
		}
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > MaxCap {
			return s, ErrSettingsInvalid
		}
		*c.val = limit
	}
	return s, nil
}

// SaveSettings writes checked settings.
func SaveSettings(ctx context.Context, q store.Querier, s Settings, now time.Time) error {
	nets, err := json.Marshal(s.AllowedNetworks)
	if err != nil {
		return err
	}
	pairs := [][2]string{{KeyAllowedNetworks, string(nets)}, {KeyAllowHTTP, strconv.FormatBool(s.AllowHTTP)}}
	for _, c := range s.caps() {
		pairs = append(pairs, [2]string{c.key, strconv.Itoa(*c.val)})
	}
	for _, kv := range pairs {
		if _, err := q.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES (?, ?, ?)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
			kv[0], kv[1], store.TimeValue(now)); err != nil {
			return err
		}
	}
	return nil
}

// CheckSettings checks settings before they are saved.
func CheckSettings(s Settings) (Settings, error) {
	if len(s.AllowedNetworks) > 50 {
		return s, ErrSettingsInvalid
	}
	for _, c := range s.caps() {
		if *c.val < 1 || *c.val > MaxCap {
			return s, ErrSettingsInvalid
		}
	}
	nets, err := ssrfguard.ParseNetworks(s.AllowedNetworks)
	if err != nil {
		return s, ErrSettingsInvalid
	}
	s.AllowedNetworks = ssrfguard.FormatNetworks(nets)
	return s, nil
}

// ErrBlocked is a request to an address the settings do not allow.
var ErrBlocked = errors.New("the address is not allowed")

// ErrSecretHostRefused is a request with a secret to, or redirected to,
// a host the secret is not bound to.
var ErrSecretHostRefused = errors.New("a secret may not go to this host")

// HTTPRequester sends requests through the SSRF guard (package
// ssrfguard): only http(s), no proxy, private and local addresses only
// when the settings allow their network, the address checked again at
// every connect so a name that resolves elsewhere later cannot get past.
// The answer is read up to the request's limit.
type HTTPRequester struct {
	Settings func(ctx context.Context) (Settings, error)
}

// UserAgent is what the server says it is in a flow's requests.
const UserAgent = "NeoPBX call flow"

// Do sends one request.
func (h HTTPRequester) Do(ctx context.Context, req Request) Response {
	set, err := h.Settings(ctx)
	if err != nil {
		return Response{Err: err}
	}
	u, err := ssrfguard.CheckURL(req.URL, set.AllowHTTP)
	if err != nil {
		return Response{Err: ErrBlocked}
	}
	nets, err := ssrfguard.ParseNetworks(set.AllowedNetworks)
	if err != nil {
		return Response{Err: err}
	}
	client := ssrfguard.Policy{Allowed: nets}.HTTPClient(req.Timeout)
	defer client.CloseIdleConnections()
	if req.Host != "" {
		// A secret bound to one host never follows a redirect elsewhere,
		// and never goes to another host in the first place (#587).
		if HostOf(u.String()) != req.Host {
			return Response{Err: ErrSecretHostRefused}
		}
		check := client.CheckRedirect
		client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
			if HostOf(next.URL.String()) != req.Host {
				return ErrSecretHostRefused
			}
			return check(next, via)
		}
	}
	r, err := http.NewRequestWithContext(ctx, req.Method, u.String(), bytes.NewReader(req.Body))
	if err != nil {
		return Response{Err: err}
	}
	for k, v := range req.Header {
		r.Header[k] = v
	}
	r.Header.Set("User-Agent", UserAgent)
	resp, err := client.Do(r)
	if err != nil {
		if errors.Is(err, ssrfguard.ErrBlocked) {
			return Response{Err: ErrBlocked}
		}
		if errors.Is(err, ErrSecretHostRefused) {
			return Response{Err: ErrSecretHostRefused}
		}
		return Response{Err: errors.New(strings.TrimPrefix(cleanErr(err), "ssrfguard: "))}
	}
	defer resp.Body.Close()
	limit := req.MaxBytes
	if limit <= 0 {
		limit = 65536
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil {
		return Response{Err: err}
	}
	out := Response{Status: resp.StatusCode, Body: body}
	if len(body) > limit {
		out.Body, out.Truncated = body[:limit], true
	}
	return out
}

// cleanErr drops the URL from an error of net/http, which quotes it; the
// URL may hold a secret.
func cleanErr(err error) string {
	var ue interface{ Unwrap() error }
	if errors.As(err, &ue) {
		if inner := ue.Unwrap(); inner != nil {
			return inner.Error()
		}
	}
	return err.Error()
}
