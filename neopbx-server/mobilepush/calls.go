package mobilepush

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/relay/protocol"
)

// The pending states of a test call (TestCall): waiting for its time, sent
// to the relay, or refused on the way (the relay, Apple or Google).
const (
	TestWaiting = "test_waiting"
	TestSent    = "test_sent"
	TestFailed  = "test_failed"
)

const (
	// TestEvery is how often one device may ask for a test call.
	TestEvery = time.Minute
	// MaxTestDelay is the longest a test call may wait before it goes out.
	MaxTestDelay = 60 * time.Second
)

var (
	// ErrPushOff: push is off on this server or the relay is not registered.
	ErrPushOff = errors.New("mobile push is off")
	// ErrNoCallToken: the device has no registration that can ring a call.
	ErrNoCallToken = errors.New("no push registration for calls")
	// ErrTestTooSoon: the device asked for a test call less than TestEvery ago.
	ErrTestTooSoon = errors.New("mobile push test call too soon")
	// ErrNotRinging: the wake's call does not ring for this device any more.
	ErrNotRinging = errors.New("the call does not ring for this device")
)

// TestCall is a test call a device asked for: the wake goes out at SendAt
// with Handle.
type TestCall struct {
	Handle string    `json:"handle"`
	SendAt time.Time `json:"-"`
}

// TestCall wakes the person's own device for a call that is no call: the
// phone rings as a test, after delay, so the person can close the app or
// lock the phone first. The pending item (kind incoming_call, item_id
// "test") says whether the wake went out; the phone that rang knows it
// arrived. At most one per device and TestEvery.
func (s *Service) TestCall(ctx context.Context, calls *calling.Store, account int64, owner Owner, device int64, sipPassword string, delay time.Duration, audit func(*store.Tx) error) (TestCall, error) {
	if delay < 0 || delay > MaxTestDelay {
		return TestCall{}, ErrToken
	}
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		return verifyDevice(ctx, tx, calls, account, owner, device, sipPassword, s.now())
	})
	if err != nil {
		return TestCall{}, err
	}
	st, err := read(ctx, s.db)
	if err != nil {
		return TestCall{}, err
	}
	if st.Mode == Off || st.ServerID == "" {
		return TestCall{}, ErrPushOff
	}
	tokens, err := s.tokens(ctx, "p.device_id", []any{device}, protocol.IncomingCall)
	if err != nil {
		return TestCall{}, err
	}
	if len(tokens) == 0 {
		return TestCall{}, ErrNoCallToken
	}
	now := s.now()
	s.testMu.Lock()
	if last, ok := s.lastTest[device]; ok && now.Sub(last) < TestEvery {
		s.testMu.Unlock()
		return TestCall{}, ErrTestTooSoon
	}
	if s.lastTest == nil {
		s.lastTest = make(map[int64]time.Time)
	}
	for id, at := range s.lastTest {
		if now.Sub(at) >= TestEvery {
			delete(s.lastTest, id)
		}
	}
	s.lastTest[device] = now
	s.testMu.Unlock()
	t := tokens[0]
	handle := protocol.Handle()
	if added, err := s.addItem(ctx, t, handle, protocol.IncomingCall, "test", TestWaiting, "", "", now); err != nil {
		return TestCall{}, err
	} else if !added {
		return TestCall{}, ErrNoCallToken
	}
	if audit != nil {
		if err := s.db.InTx(ctx, audit); err != nil {
			return TestCall{}, err
		}
	}
	time.AfterFunc(delay, func() { s.sendTest(t, handle) })
	return TestCall{Handle: handle, SendAt: now.Add(delay)}, nil
}

func (s *Service) sendTest(t token, handle string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := s.db.Exec(ctx, `UPDATE mobile_push_pending SET state = ? WHERE handle = ?`, TestSent, handle); err != nil {
		s.failed("mark mobile test call", err)
		return
	}
	if result := s.sendOnce(ctx, delivery{token: t, kind: protocol.IncomingCall, handle: handle, queued: s.now()}, TestSent); result == protocol.Sent {
		return
	}
	if _, err := s.db.Exec(ctx, `UPDATE mobile_push_pending SET state = ? WHERE handle = ?`, TestFailed, handle); err != nil {
		s.failed("mark mobile test call", err)
	}
}

// DeclineWake reads the ringing call of a wake for a device that holds the
// device credential, and answers the call's id: the phone declined it on
// its call screen.
func (s *Service) DeclineWake(ctx context.Context, device int64, credential, handle string) (string, error) {
	if !validCredential(credential) {
		return "", ErrCredential
	}
	if !protocol.ValidHandle(handle) {
		return "", ErrToken
	}
	var callID string
	err := s.db.InSnapshot(ctx, func(q *store.Tx) error {
		var session sql.NullInt64
		var appSession sql.NullString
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
		err = q.QueryRow(ctx, `SELECT item_id FROM mobile_push_pending WHERE handle = ? AND device_id = ? AND kind = 'incoming_call' AND state = 'ringing'
			AND ((app_session_id IS NOT NULL AND app_session_id = ?) OR (session_id IS NOT NULL AND session_id = ?))`,
			handle, device, appSession.String, session.Int64).Scan(&callID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotRinging
		}
		return err
	})
	if errors.Is(err, ErrCredential) {
		items, kerr := s.keptPending(ctx, handle, byCredential(device, credential))
		if kerr != nil {
			return "", kerr
		}
		if len(items) > 0 && items[0].State == "ringing" {
			return items[0].ItemID, nil
		}
	}
	return callID, err
}

// DeviceIDText is a device id as the engine names it.
func DeviceIDText(device int64) string { return strconv.FormatInt(device, 10) }
