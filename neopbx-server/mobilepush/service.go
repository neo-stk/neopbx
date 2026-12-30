// Package mobilepush owns phone push registrations and pending items.
package mobilepush

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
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
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/relay/protocol"
)

var (
	ErrDevice      = errors.New("mobile device not found")
	ErrCredential  = errors.New("mobile device credential invalid")
	ErrToken       = errors.New("mobile push registration invalid")
	appIDPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,254}$`)
	versionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+_-]{0,63}$`)
)

const retention = 7 * 24 * time.Hour

type Options struct {
	DB         *store.DB
	Secret     string
	HTTP       *http.Client
	Now        func() time.Time
	Registered func(string) bool
	// RelayNetworks are the private networks an own relay may be in
	// (NEOPBX_PUSH_RELAY_NETWORKS); other private addresses stay refused.
	RelayNetworks []netip.Prefix
}

type Service struct {
	db               *store.DB
	sealer           *auth.Sealer
	now              func() time.Time
	registered       func(string) bool
	http             *http.Client
	bootID           string
	settingsMu       sync.Mutex
	nextRegistration time.Time
	clientMu         sync.Mutex
	relayClient      *protocol.Client
	refreshMu        sync.Mutex
	wakeable         atomic.Pointer[map[string]bool]
	// wakeFailures holds the hashes of push tokens whose last wake the relay
	// did not send (#903); a wake that goes out clears it. Kept in memory:
	// after a restart the next wake tells again.
	wakeFailures sync.Map
	silent       atomic.Pointer[func(string) bool]
	// kept are the registrations of devices kept for an emergency call back
	// and keptItems the items of their wakes, by handle (kept.go)
	kept      atomic.Pointer[func() map[string]json.RawMessage]
	keptMu    sync.Mutex
	keptItems map[string]*keptItem
	// callBacks are the wakes for the emergency service calling back, by
	// handle (callback.go)
	callBackMu sync.Mutex
	callBacks  map[string]callBackWake
	events     chan notification
	refresh    chan struct{}
	deliveries [16]chan delivery
	active     map[string]map[int64]waitingCall
	statusMu   sync.Mutex
	testMu     sync.Mutex
	lastTest   map[int64]time.Time
	status     Status
}

func New(o Options) (*Service, error) {
	seal, err := newSealer(o.Secret)
	if err != nil {
		return nil, err
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Registered == nil {
		o.Registered = func(string) bool { return false }
	}
	s := &Service{db: o.DB, sealer: seal, now: o.Now, http: clientWithNoRedirect(o.HTTP, o.RelayNetworks), registered: o.Registered, bootID: protocol.Handle(),
		events: make(chan notification, 1024), refresh: make(chan struct{}, 1), active: make(map[string]map[int64]waitingCall)}
	for i := range s.deliveries {
		s.deliveries[i] = make(chan delivery, 64)
	}
	return s, nil
}

type Registration struct {
	Platform         protocol.Platform `json:"platform"`
	Kind             string            `json:"kind"`
	Token            string            `json:"token"`
	AppVersion       string            `json:"app_version"`
	AppID            string            `json:"app_id"`
	DeviceCredential string            `json:"device_credential"`
	// AlertsOff names the alert wakes the app's notification settings
	// turned off: "message", "voicemail", "fax". The server sends no wake
	// for them to this device. Left out, every alert is on.
	AlertsOff []protocol.Kind `json:"alerts_off,omitempty"`
}

// alertColumns are the columns of mobile_push_devices that say whether a
// device takes an alert wake of a kind.
var alertColumns = map[protocol.Kind]string{
	protocol.Message:   "alert_message",
	protocol.Voicemail: "alert_voicemail",
	protocol.Fax:       "alert_fax",
}

func (r Registration) alertOn(kind protocol.Kind) int {
	if slices.Contains(r.AlertsOff, kind) {
		return 0
	}
	return 1
}

func (r Registration) valid() bool {
	if !protocol.ValidToken(r.Platform, r.Token) || !appIDPattern.MatchString(r.AppID) || !versionPattern.MatchString(r.AppVersion) || !validCredential(r.DeviceCredential) {
		return false
	}
	if len(r.AlertsOff) > len(alertColumns) {
		return false
	}
	for i, kind := range r.AlertsOff {
		if _, ok := alertColumns[kind]; !ok || slices.Contains(r.AlertsOff[:i], kind) {
			return false
		}
	}
	if r.Platform == protocol.IOSVoIP {
		return r.Kind == "voip"
	}
	return r.Kind == "alert"
}

func validCredential(value string) bool {
	return len(value) == 44 && protocol.ValidHandle(value[:22]) && protocol.ValidHandle(value[22:])
}

func digest(value string) string {
	hash := sha256.Sum256([]byte(value))
	return hex.EncodeToString(hash[:])
}

// Owner names the browser session or native app session that installed a
// mobile push registration. Exactly one of the two fields is set.
type Owner struct {
	SessionID    int64
	AppSessionID string
}

func (o Owner) valid() bool {
	return (o.SessionID != 0) != (o.AppSessionID != "")
}

func verifyDevice(ctx context.Context, q store.Querier, calls *calling.Store, account int64, owner Owner, device int64, password string, now time.Time) error {
	if !owner.valid() {
		return ErrCredential
	}
	d, err := calling.GetDevice(ctx, q, device)
	if errors.Is(err, calling.ErrDeviceNotFound) {
		return ErrDevice
	}
	if err != nil {
		return err
	}
	x, found, err := calling.ExtensionOfAccount(ctx, q, account)
	if err != nil {
		return err
	}
	if !found || x.ID != d.ExtensionID || !x.Enabled || !d.Enabled || d.Kind != calling.DeviceApp {
		return ErrDevice
	}
	// An app install manages push only for its own calling device, and a
	// browser session cannot take over an app install's device.
	if owner.AppSessionID != "" {
		if d.AppSessionID() != owner.AppSessionID {
			return ErrDevice
		}
	} else if d.AppSessionID() != "" {
		return ErrDevice
	}
	if d.CredentialExpiresAt != nil && !d.CredentialExpiresAt.Time.After(now) {
		return ErrCredential
	}
	clear, err := calls.RevealPassword(d)
	if err != nil {
		return err
	}
	if password == "" || subtle.ConstantTimeCompare([]byte(clear), []byte(password)) != 1 {
		return ErrCredential
	}
	return nil
}

// Register checks the existing device's SIP credential and ties the new
// push credential to the sign-in that installed it. The app supplies the
// same random push credential for both iOS registrations.
func (s *Service) Register(ctx context.Context, calls *calling.Store, account int64, owner Owner, device int64, sipPassword string, in Registration, audit func(*store.Tx) error) error {
	if !in.valid() {
		return ErrToken
	}
	if !owner.valid() {
		return ErrCredential
	}
	if in.Platform != protocol.Android {
		in.Token = strings.ToLower(in.Token)
	}
	tokenHash := digest(in.Token)
	sealed, err := s.sealer.Seal(in.Token)
	if err != nil {
		return err
	}
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		if err := lockToken(ctx, tx, in.Platform, tokenHash); err != nil {
			return err
		}
		if err := verifyDevice(ctx, tx, calls, account, owner, device, sipPassword, s.now()); err != nil {
			return err
		}
		// A new sign-in must never inherit the previous sign-in's pending items.
		if owner.AppSessionID != "" {
			if _, err := tx.Exec(ctx, `DELETE FROM mobile_push_devices WHERE device_id = ? AND (app_session_id IS NULL OR app_session_id <> ?)`, device, owner.AppSessionID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO mobile_push_devices (device_id, session_id, app_session_id, credential_hash, alert_message, alert_voicemail, alert_fax) VALUES (?, NULL, ?, ?, ?, ?, ?)
				ON CONFLICT (device_id) DO UPDATE SET session_id = NULL, app_session_id = excluded.app_session_id, credential_hash = excluded.credential_hash,
				alert_message = excluded.alert_message, alert_voicemail = excluded.alert_voicemail, alert_fax = excluded.alert_fax`,
				device, owner.AppSessionID, digest(in.DeviceCredential), in.alertOn(protocol.Message), in.alertOn(protocol.Voicemail), in.alertOn(protocol.Fax)); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(ctx, `DELETE FROM mobile_push_devices WHERE device_id = ? AND (session_id IS NULL OR session_id <> ?)`, device, owner.SessionID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO mobile_push_devices (device_id, session_id, app_session_id, credential_hash, alert_message, alert_voicemail, alert_fax) VALUES (?, ?, NULL, ?, ?, ?, ?)
				ON CONFLICT (device_id) DO UPDATE SET session_id = excluded.session_id, app_session_id = NULL, credential_hash = excluded.credential_hash,
				alert_message = excluded.alert_message, alert_voicemail = excluded.alert_voicemail, alert_fax = excluded.alert_fax`,
				device, owner.SessionID, digest(in.DeviceCredential), in.alertOn(protocol.Message), in.alertOn(protocol.Voicemail), in.alertOn(protocol.Fax)); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM mobile_push_tokens WHERE platform = ? AND token_hash = ? AND device_id <> ?`, in.Platform, tokenHash, device); err != nil {
			return err
		}
		// The phone's account registration gives the token up: each wake
		// reaches the phone once (installs.go)
		if _, err := tx.Exec(ctx, `DELETE FROM mobile_push_install_tokens WHERE platform = ? AND token_hash = ?`, in.Platform, tokenHash); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO mobile_push_tokens (device_id, platform, kind, app_version, app_id, sealed_token, token_hash)
			VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (device_id, platform) DO UPDATE SET kind = excluded.kind,
			app_version = excluded.app_version, app_id = excluded.app_id, sealed_token = excluded.sealed_token, token_hash = excluded.token_hash`,
			device, in.Platform, in.Kind, in.AppVersion, in.AppID, sealed, tokenHash); err != nil {
			return err
		}
		if audit != nil {
			return audit(tx)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.Refresh(ctx)
}

func (s *Service) Remove(ctx context.Context, calls *calling.Store, account int64, owner Owner, device int64, sipPassword string, audit func(*store.Tx) error) error {
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		if err := verifyDevice(ctx, tx, calls, account, owner, device, sipPassword, s.now()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM mobile_push_devices WHERE device_id = ?`, device); err != nil {
			return err
		}
		if audit != nil {
			return audit(tx)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.Refresh(ctx)
}

const deviceJoins = ` FROM mobile_push_devices p
	JOIN devices d ON d.id = p.device_id
	JOIN extensions e ON e.id = d.extension_id
	JOIN accounts a ON a.id = e.account_id
	LEFT JOIN sessions s ON s.id = p.session_id AND s.account_id = a.id
	LEFT JOIN app_sessions ap ON ap.id = p.app_session_id AND ap.account_id = a.id `
const deviceActive = ` d.kind = 'app' AND d.enabled = 1 AND e.enabled = 1 AND a.status = 'active'
	AND ((s.id IS NOT NULL AND s.must_enrol = 0 AND s.impersonating_id IS NULL AND s.expires_at > ?)
	OR (ap.id IS NOT NULL AND ap.expires_at > ?)) `

// Refresh synchronizes the engine's eligibility snapshot without letting the
// engine wait for the store or the network.
func (s *Service) Refresh(ctx context.Context) error {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	st, err := read(ctx, s.db)
	if err != nil {
		return err
	}
	devices := make(map[string]bool)
	if st.Mode != Off && st.ServerID != "" {
		// A device that is switched on between the two reads is in neither: it is
		// off for the first one and on for the second. It would be woken by no call
		// until the next reload, so both are read again.
		for range 3 {
			if err := s.readWakeable(ctx, devices); err != nil {
				return err
			}
			kept, on, err := s.keptRegistrations(ctx)
			if err != nil {
				return err
			}
			for id := range kept {
				devices[strconv.FormatInt(id, 10)] = true
			}
			if !slices.ContainsFunc(on, func(id int64) bool { return !devices[strconv.FormatInt(id, 10)] }) {
				break
			}
		}
	}
	s.wakeable.Store(&devices)
	return nil
}

// readWakeable adds the devices that are on and have a call token to devices.
func (s *Service) readWakeable(ctx context.Context, devices map[string]bool) error {
	now := store.TimeValue(s.now())
	rows, err := s.db.Query(ctx, `SELECT p.device_id`+deviceJoins+`JOIN mobile_push_tokens t ON t.device_id = p.device_id
		WHERE `+deviceActive+` AND t.platform IN ('ios_voip', 'android')`, now, now)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		devices[strconv.FormatInt(id, 10)] = true
	}
	return rows.Err()
}

// TriggerRefresh requests an immediate reload of the wakeable device snapshot
// without blocking the caller (for example when a device is removed or disabled).
func (s *Service) TriggerRefresh() {
	if s == nil {
		return
	}
	select {
	case s.refresh <- struct{}{}:
	default:
	}
}

// Wakeable reports whether a device may get a wake: it has a call token and
// is not registered, or it is registered and Silent.
func (s *Service) Wakeable(id string) bool {
	return s != nil && s.hasWake(id) && (!s.registered(id) || s.Silent(id))
}

// SetSilent tells the service which registered devices have not been heard
// from lately (sipws.Proxy.Silent): a phone may have frozen the app while
// its socket and registration stay, so the call rings there and a wake goes
// out as well (#868).
func (s *Service) SetSilent(silent func(deviceID string) bool) {
	if s != nil && silent != nil {
		s.silent.Store(&silent)
	}
}

// Silent reports whether a device is registered but not heard from lately.
func (s *Service) Silent(id string) bool {
	if s == nil {
		return false
	}
	f := s.silent.Load()
	return f != nil && (*f)(id)
}

func (s *Service) hasWake(id string) bool {
	v := s.wakeable.Load()
	return v != nil && (*v)[id]
}

type Item struct {
	Handle     string        `json:"handle"`
	Kind       protocol.Kind `json:"kind"`
	ItemID     string        `json:"item_id"`
	State      string        `json:"state"`
	FromName   string        `json:"from_name"`
	FromNumber string        `json:"from_number"`
	At         httpx.Time    `json:"at"`
}

// SignedInApp reports whether the credential is that of the push registration of
// a device, or with device 0 of an account registration, whose sign-in goes on. A
// store that does not answer counts as no.
func (s *Service) SignedInApp(ctx context.Context, device int64, credential string) bool {
	if s == nil || !validCredential(credential) {
		return false
	}
	now := store.TimeValue(s.now())
	query, args := `SELECT COUNT(*)`+deviceJoins+`WHERE `+deviceActive+` AND p.device_id = ? AND p.credential_hash = ?`, []any{now, now, device, digest(credential)}
	if device == 0 {
		query, args = `SELECT COUNT(*)`+installJoins+`WHERE `+installActive+` AND p.credential_hash = ?`, []any{now, now, digest(credential)}
	}
	var n int
	return s.db.QueryRow(ctx, query, args...).Scan(&n) == nil && n > 0
}

func (s *Service) Pending(ctx context.Context, device int64, credential, handle string, limit, offset int) (out []Item, total int, err error) {
	if !validCredential(credential) {
		return nil, 0, ErrCredential
	}
	if handle != "" && !protocol.ValidHandle(handle) {
		return nil, 0, ErrToken
	}
	var session sql.NullInt64
	var appSession sql.NullString
	err = s.db.InSnapshot(ctx, func(q *store.Tx) error {
		var storedHash string
		now := store.TimeValue(s.now())
		err := q.QueryRow(ctx, `SELECT p.session_id, p.app_session_id, p.credential_hash`+deviceJoins+`WHERE `+deviceActive+` AND p.device_id = ?`,
			now, now, device).Scan(&session, &appSession, &storedHash)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrCredential
		}
		if err != nil {
			return err
		}
		if subtle.ConstantTimeCompare([]byte(storedHash), []byte(digest(credential))) != 1 {
			return ErrCredential
		}
		var cond string
		var args []any
		if appSession.Valid {
			cond = ` FROM mobile_push_pending WHERE device_id = ? AND app_session_id = ? AND created_at >= ? AND (state IN ('new', 'missed', 'test_waiting', 'test_sent', 'test_failed') OR (state = 'ringing' AND boot_id = ?))`
			args = []any{device, appSession.String, store.TimeValue(s.now().Add(-retention)), s.bootID}
		} else {
			cond = ` FROM mobile_push_pending WHERE device_id = ? AND session_id = ? AND created_at >= ? AND (state IN ('new', 'missed', 'test_waiting', 'test_sent', 'test_failed') OR (state = 'ringing' AND boot_id = ?))`
			args = []any{device, session.Int64, store.TimeValue(s.now().Add(-retention)), s.bootID}
		}
		if handle != "" {
			cond += ` AND handle = ?`
			args = append(args, handle)
		}
		if err := q.QueryRow(ctx, `SELECT COUNT(*)`+cond, args...).Scan(&total); err != nil {
			return err
		}
		rows, err := q.Query(ctx, `SELECT handle, kind, item_id, state, from_name, from_number, created_at`+cond+` ORDER BY created_at DESC, handle LIMIT ? OFFSET ?`, append(args, limit, offset)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		out = []Item{}
		for rows.Next() {
			var i Item
			if err := rows.Scan(&i.Handle, &i.Kind, &i.ItemID, &i.State, &i.FromName, &i.FromNumber, &i.At); err != nil {
				return err
			}
			out = append(out, i)
		}
		return rows.Err()
	})
	if handle != "" && (errors.Is(err, ErrCredential) || err == nil && total == 0) {
		mine := byCredential(device, credential)
		if err == nil {
			mine = bySignIn(session.Int64, appSession.String)
		}
		if kept, kerr := s.keptPending(ctx, handle, mine); kerr != nil || len(kept) > 0 {
			return kept, len(kept), kerr
		}
	}
	return out, total, err
}

type token struct {
	device int64
	// install is set instead of device for an account registration
	// (installs.go).
	install int64
	// kept is set for a device that was taken away after its emergency call
	// (kept.go)
	kept       *keptRegistration
	session    sql.NullInt64
	appSession sql.NullString
	platform   protocol.Platform
	sealed     string
	hash       string
}

func (s *Service) tokens(ctx context.Context, column string, ids []any, kind protocol.Kind) ([]token, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	cond := ` t.platform IN ('ios_alert', 'android')`
	if kind == protocol.IncomingCall {
		cond = ` t.platform IN ('ios_voip', 'android')`
	}
	// A device whose app turned this alert off gets no wake and no item.
	if column, ok := alertColumns[kind]; ok {
		cond += ` AND p.` + column + ` = 1`
	}
	now := store.TimeValue(s.now())
	query := `SELECT p.device_id, p.session_id, p.app_session_id, t.platform, t.sealed_token, t.token_hash` + deviceJoins + `JOIN mobile_push_tokens t ON t.device_id = p.device_id WHERE ` + deviceActive +
		` AND ` + cond + ` AND ` + column + ` IN (` + strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",") + `) ORDER BY p.device_id, t.platform`
	read := func() ([]token, error) {
		rows, err := s.db.Query(ctx, query, append([]any{now, now}, ids...)...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []token
		for rows.Next() {
			var t token
			if err := rows.Scan(&t.device, &t.session, &t.appSession, &t.platform, &t.sealed, &t.hash); err != nil {
				return nil, err
			}
			out = append(out, t)
		}
		return out, rows.Err()
	}
	out, err := read()
	if err != nil || kind != protocol.IncomingCall && kind != protocol.EndedElsewhere || column != "p.device_id" {
		return out, err
	}
	for again := 0; ; again++ {
		kept, on, err := s.keptTokens(ctx, ids, kind)
		if err != nil {
			return out, err
		}
		// One that was switched on between the two reads is in neither (Refresh)
		missed := slices.ContainsFunc(on, func(id int64) bool {
			return !slices.ContainsFunc(out, func(t token) bool { return t.device == id })
		})
		if !missed || again == 2 {
			return append(out, kept...), nil
		}
		if out, err = read(); err != nil {
			return out, err
		}
	}
}

func (s *Service) discardToken(ctx context.Context, t token) error {
	if t.kept != nil {
		return nil // it goes with the hour of the call back
	}
	if t.install != 0 {
		if _, err := s.db.Exec(ctx, `DELETE FROM mobile_push_install_tokens WHERE install_id = ? AND platform = ? AND token_hash = ? AND sealed_token = ?`,
			t.install, t.platform, t.hash, t.sealed); err != nil {
			return fmt.Errorf("remove expired push registration: %w", err)
		}
		return nil
	}
	if _, err := s.db.Exec(ctx, `DELETE FROM mobile_push_tokens WHERE device_id = ? AND platform = ? AND token_hash = ? AND sealed_token = ?`, t.device, t.platform, t.hash, t.sealed); err != nil {
		return fmt.Errorf("remove expired push registration: %w", err)
	}
	return s.Refresh(ctx)
}
