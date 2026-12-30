package mobilepush

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"slices"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/relay/protocol"
)

// A phone app that was on an emergency call and whose device was taken away
// since is still woken for the emergency service's call back, for the hour it
// may come in (#2858). Its registration went with the device, so the server
// keeps what a wake needs beside the device it keeps in Asterisk
// (pbx.KeptDevice), and the wake's item in memory. It is a call wake as any
// other and carries no more than its random handle. No other notice uses it,
// and it ends with the sign-in on the phone.

// keptRegistration is the push registration of a kept device.
type keptRegistration struct {
	Account    int64       `json:"account"`
	Session    int64       `json:"session,omitempty"`
	AppSession string      `json:"app_session,omitempty"`
	Credential string      `json:"credential"`
	Tokens     []keptToken `json:"tokens"`
}

type keptToken struct {
	Platform protocol.Platform `json:"platform"`
	Sealed   string            `json:"sealed"`
	Hash     string            `json:"hash"`
}

// keptItem is what a wake of a kept device is about.
type keptItem struct {
	Item
	device int64
	reg    *keptRegistration
}

// KeptFor is the push registration of a device on an emergency call, for
// pbx.KeptDevice: nil when the device is gone or switched off, so what was
// kept before stays, and an empty one when its app registered none.
func (s *Service) KeptFor(ctx context.Context, deviceID string) json.RawMessage {
	id, err := strconv.ParseInt(deviceID, 10, 64)
	if s == nil || err != nil {
		return nil
	}
	var there int
	if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM devices d JOIN extensions e ON e.id = d.extension_id
		WHERE d.id = ? AND d.enabled = 1 AND e.enabled = 1`, id).Scan(&there); err != nil || there == 0 {
		return nil
	}
	now := store.TimeValue(s.now())
	rows, err := s.db.Query(ctx, `SELECT a.id, COALESCE(p.session_id, 0), COALESCE(p.app_session_id, ''), p.credential_hash, t.platform, t.sealed_token, t.token_hash`+
		deviceJoins+`JOIN mobile_push_tokens t ON t.device_id = p.device_id WHERE `+deviceActive+` AND p.device_id = ? ORDER BY t.platform`, now, now, id)
	if err != nil {
		logging.Logf("push", "WARN: could not read the push registration of a device on an emergency call: %v", err)
		return nil
	}
	defer rows.Close()
	var reg keptRegistration
	for rows.Next() {
		var t keptToken
		if err := rows.Scan(&reg.Account, &reg.Session, &reg.AppSession, &reg.Credential, &t.Platform, &t.Sealed, &t.Hash); err != nil {
			return nil
		}
		reg.Tokens = append(reg.Tokens, t)
	}
	if rows.Err() != nil {
		return nil
	}
	if len(reg.Tokens) == 0 {
		return json.RawMessage(`{}`)
	}
	text, err := json.Marshal(reg)
	if err != nil {
		return nil
	}
	return text
}

// SetKept tells the service where to find the registrations of the devices
// kept for an emergency call back, by device id (pbx.Service.KeptPush).
func (s *Service) SetKept(kept func() map[string]json.RawMessage) {
	if s == nil || kept == nil {
		return
	}
	s.kept.Store(&kept)
	s.TriggerRefresh()
}

// keptRegistrations are the registrations a wake may use now: of a device
// that is gone or switched off, while the sign-in on the phone goes on. on are
// the devices left out as they are there and on.
func (s *Service) keptRegistrations(ctx context.Context) (out map[int64]*keptRegistration, on []int64, err error) {
	f := s.kept.Load()
	if f == nil {
		return nil, nil, nil
	}
	out = map[int64]*keptRegistration{}
	for id, text := range (*f)() {
		var reg keptRegistration
		device, err := strconv.ParseInt(id, 10, 64)
		if err != nil || json.Unmarshal(text, &reg) != nil || len(reg.Tokens) == 0 {
			continue
		}
		var there int
		if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM devices d JOIN extensions e ON e.id = d.extension_id
			WHERE d.id = ? AND d.enabled = 1 AND e.enabled = 1`, device).Scan(&there); err != nil {
			return nil, nil, err
		}
		if there > 0 {
			on = append(on, device)
			continue
		}
		if ok, err := s.keptSignIn(ctx, &reg); err != nil {
			return nil, nil, err
		} else if ok {
			out[device] = &reg
		}
	}
	return out, on, nil
}

// keptSignIn reports whether the sign-in of the registration goes on.
func (s *Service) keptSignIn(ctx context.Context, reg *keptRegistration) (bool, error) {
	var n int
	now := store.TimeValue(s.now())
	err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM accounts a
		LEFT JOIN sessions s ON s.id = ? AND s.account_id = a.id
		LEFT JOIN app_sessions ap ON ap.id = ? AND ap.account_id = a.id
		WHERE a.id = ? AND`+installActive, reg.Session, reg.AppSession, reg.Account, now, now).Scan(&n)
	return n > 0, err
}

// keptTokens are the tokens a call's wakes use for the kept ones of ids, and on
// those of ids that are there and on, which have none here.
func (s *Service) keptTokens(ctx context.Context, ids []any, kind protocol.Kind) (out []token, on []int64, err error) {
	kept, there, err := s.keptRegistrations(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, id := range ids {
		device, ok := id.(int64)
		if ok && slices.Contains(there, device) {
			on = append(on, device)
		}
		reg := kept[device]
		if !ok || reg == nil {
			continue
		}
		for _, t := range reg.Tokens {
			if t.Platform == protocol.Android || t.Platform == protocol.IOSVoIP && kind == protocol.IncomingCall || t.Platform == protocol.IOSAlert && kind == protocol.EndedElsewhere {
				out = append(out, token{device: device, kept: reg, platform: t.Platform, sealed: t.Sealed, hash: t.Hash})
			}
		}
	}
	return out, on, nil
}

func (s *Service) addKeptItem(t token, handle string, kind protocol.Kind, item, state, name, number string, at time.Time) {
	s.keptMu.Lock()
	defer s.keptMu.Unlock()
	if s.keptItems == nil {
		s.keptItems = map[string]*keptItem{}
	}
	for h, i := range s.keptItems {
		if s.now().Sub(i.At.Time) > time.Hour {
			delete(s.keptItems, h)
		}
	}
	s.keptItems[handle] = &keptItem{device: t.device, reg: t.kept,
		Item: Item{Handle: handle, Kind: kind, ItemID: item, State: state, FromName: name, FromNumber: number, At: httpx.TimeOf(at)}}
}

// setItemState changes the state of a wake's item.
func (s *Service) setItemState(ctx context.Context, handle, state string) error {
	s.keptMu.Lock()
	i := s.keptItems[handle]
	if i != nil {
		i.State = state
	}
	s.keptMu.Unlock()
	if i != nil {
		return nil
	}
	_, err := s.db.Exec(ctx, `UPDATE mobile_push_pending SET state = ? WHERE handle = ?`, state, handle)
	return err
}

func (s *Service) keptItem(handle string) (keptItem, bool) {
	s.keptMu.Lock()
	defer s.keptMu.Unlock()
	if i := s.keptItems[handle]; i != nil {
		return *i, true
	}
	return keptItem{}, false
}

// keptPending is the item of a kept device's wake for the phone it woke: by
// the device and its credential, or by the sign-in, whose app may have a new
// device or none since.
func (s *Service) keptPending(ctx context.Context, handle string, mine func(i keptItem) bool) ([]Item, error) {
	i, ok := s.keptItem(handle)
	if !ok || !mine(i) || i.State != "ringing" && i.State != "missed" {
		return nil, nil
	}
	if ok, err := s.keptSignIn(ctx, i.reg); err != nil || !ok {
		return nil, err
	}
	return []Item{i.Item}, nil
}

func byCredential(device int64, credential string) func(keptItem) bool {
	return func(i keptItem) bool {
		return i.device == device && subtle.ConstantTimeCompare([]byte(i.reg.Credential), []byte(digest(credential))) == 1
	}
}

func bySignIn(session int64, appSession string) func(keptItem) bool {
	return func(i keptItem) bool {
		return session != 0 && i.reg.Session == session || appSession != "" && i.reg.AppSession == appSession
	}
}

// onKeptPhone reports whether a device is the app on the phone of a kept
// registration, which has another device since.
func (s *Service) onKeptPhone(ctx context.Context, reg *keptRegistration, deviceID string) bool {
	id, err := strconv.ParseInt(deviceID, 10, 64)
	if err != nil || reg.AppSession == "" {
		return false
	}
	var n int
	return s.db.QueryRow(ctx, `SELECT COUNT(*) FROM devices WHERE id = ? AND app_session_id = ?`, id, reg.AppSession).Scan(&n) == nil && n > 0
}
