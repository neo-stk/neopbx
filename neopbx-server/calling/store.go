package calling

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/schedules"
)

// Store reads and writes the calling tables. Writes take the transaction
// of the route, so the audit entry goes in with the change. After a
// committed write the route calls Changed, which empties the directory's
// cache and tells the link to Asterisk.
type Store struct {
	db     *store.DB
	sealer *auth.Sealer
	now    func() time.Time

	// onChange runs after Changed: the directory's cache and the link to
	// Asterisk (pbx.Service.Changed) hang here.
	onChange []func()
	// onDevicesRemoved runs after a change of an extension's person
	// removed devices (OnDevicesRemoved).
	onDevicesRemoved []func(deviceID string)
	// unseenAfter is how long a client's device may go unseen before it
	// stops counting and is removed (SetUnseenAfter).
	unseenAfter func() time.Duration
	// onDIDsCreated runs in the transaction of the DIDs made (fax
	// detection on new numbers), once for a range.
	onDIDsCreated []func(ctx context.Context, tx *store.Tx, dids []DID, now time.Time) error
	// onDirectoryWritten runs in the transaction of a write that can
	// change whom an extension or a number leads to (fax detection that
	// follows the person).
	onDirectoryWritten []func(ctx context.Context, tx *store.Tx, now time.Time) error

	dirOnce sync.Once
	dir     *Directory

	featOnce sync.Once
	feat     *Features

	// guard holds the limits against toll fraud (SetGuard); every
	// reading of the directory carries it in Routing.Guard.
	guard atomic.Pointer[guardBox]

	// offer is which SIP transports the server offers devices (SetOffer,
	// OnOffer).
	offer transports

	// apply brings a change into Asterisk and waits for it (SetApply).
	apply func(ctx context.Context) error

	// lookup resolves trunk host names before a save (SetLookup); nil
	// leaves names unresolved.
	lookup astconf.Lookup

	// schedules are the office hours DIDs and rules follow; their cache
	// empties with every Changed.
	schedules *schedules.Store

	// shared are the stores other parts keep per calling store (Shared).
	sharedMu sync.Mutex
	shared   map[any]any
}

// Shared returns the value a part keeps for this calling store under key,
// made by build on the first call. It lives as long as the calling store,
// so the parts' stores (ring groups, parking, conferences, hot desking)
// go with it instead of staying in a map of their own.
func (s *Store) Shared(key any, build func() any) any {
	s.sharedMu.Lock()
	defer s.sharedMu.Unlock()
	if v, ok := s.shared[key]; ok {
		return v
	}
	if s.shared == nil {
		s.shared = map[any]any{}
	}
	v := build()
	s.shared[key] = v
	return v
}

// SealPurpose is the purpose of the key SIP passwords are sealed with.
const SealPurpose = "neopbx sip passwords"

// New returns the store of the calling tables. serverSecret seals the SIP
// passwords of devices and trunks.
func New(db *store.DB, serverSecret string) (*Store, error) {
	sealer, err := auth.NewSealerFor(serverSecret, SealPurpose)
	if err != nil {
		return nil, err
	}
	st := &Store{db: db, sealer: sealer, now: time.Now, schedules: schedules.New(db)}
	st.OnChange(st.schedules.Invalidate)
	return st, nil
}

// Schedules is the store of office hours, which the engine asks through
// the routing data.
func (s *Store) Schedules() *schedules.Store { return s.schedules }

// DB is the database.
func (s *Store) DB() *store.DB { return s.db }

// Seal seals a secret with the key of the SIP passwords, for the parts
// that keep SIP credentials of their own: bridges, the TURN server's
// password.
func (s *Store) Seal(plain string) (string, error) { return s.sealer.Seal(plain) }

// Open opens a value Seal sealed.
func (s *Store) Open(sealed string) (string, error) { return s.sealer.Open(sealed) }

// OnChange adds a function Changed runs.
func (s *Store) OnChange(fn func()) { s.onChange = append(s.onChange, fn) }

// OnDIDsCreated adds a function that runs in the transaction of the DIDs
// CreateDID and CreateDIDs make, with the DIDs and their ids: once for
// one DID, and once for all of a range, so it can do in a few statements
// what a range needs (#1495). An error refuses the DIDs. Register it
// before the store is used.
func (s *Store) OnDIDsCreated(fn func(ctx context.Context, tx *store.Tx, dids []DID, now time.Time) error) {
	s.onDIDsCreated = append(s.onDIDsCreated, fn)
}

// didsCreated runs the OnDIDsCreated functions.
func (s *Store) didsCreated(ctx context.Context, tx *store.Tx, dids []DID) error {
	for _, fn := range s.onDIDsCreated {
		if err := fn(ctx, tx, dids, s.now()); err != nil {
			return err
		}
	}
	return nil
}

// OnDirectoryWritten adds a function that runs at the end of the
// transaction of every UpdateExtension, DeleteExtension and UpdateDID: an
// extension that changes hands or goes, or a number that leads elsewhere.
// An error refuses the write. Register it before the store is used.
func (s *Store) OnDirectoryWritten(fn func(ctx context.Context, tx *store.Tx, now time.Time) error) {
	s.onDirectoryWritten = append(s.onDirectoryWritten, fn)
}

// directoryWritten runs the OnDirectoryWritten functions.
func (s *Store) directoryWritten(ctx context.Context, tx *store.Tx) error {
	for _, fn := range s.onDirectoryWritten {
		if err := fn(ctx, tx, s.now()); err != nil {
			return err
		}
	}
	return nil
}

type guardBox struct{ g engine.CallGuard }

// SetGuard sets the limits against toll fraud the engine and the dry runs
// ask (engine.CallGuard, package security). Set it before the directory
// first reads the tables.
func (s *Store) SetGuard(g engine.CallGuard) { s.guard.Store(&guardBox{g}) }

// Guard returns the guard SetGuard set, or nil.
func (s *Store) Guard() engine.CallGuard {
	if b := s.guard.Load(); b != nil {
		return b.g
	}
	return nil
}

// Changed says a write that changes what the engine or Asterisk must know
// has been committed.
func (s *Store) Changed() {
	for _, fn := range s.onChange {
		fn()
	}
}

// Settings keys of core calling in server_config.
const (
	KeyCountry           = "calling.country"
	KeyAreaCode          = "calling.area_code"
	KeyEmergencyTrunk    = "calling.emergency_trunk_id"
	KeyEmergencyCallerID = "calling.emergency_caller_id"
	// KeyEmergencyRing is NEOPBX_EMERGENCY_RING_SECONDS saved.
	KeyEmergencyRing     = "calling.emergency_ring_seconds"
	KeyRangesSeeded      = "calling.refused_ranges_seeded"
	KeyRetentionDays     = "calling.journal_retention_days"
	KeyFallbackExtension = "calling.inbound_fallback_extension_id"
	// KeyForwardedCaller is ForwardedOwn ("" reads as it) or ForwardedCaller.
	KeyForwardedCaller = "calling.forwarded_caller"
)

// DefaultCountry is the country of a server that has not chosen one.
const DefaultCountry = "DE"

// DefaultRetentionDays is how long the call journal keeps a call.
const DefaultRetentionDays = 365

func config(ctx context.Context, q store.Querier, key string) (string, error) {
	var v string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func setConfig(ctx context.Context, q store.Querier, key, value string, now time.Time) error {
	err := store.PutConfig(ctx, q, key, value, now)
	return err
}

// Plan returns the number plan of the server's country.
func Plan(ctx context.Context, q store.Querier) (*numbering.Plan, error) {
	c, err := config(ctx, q, KeyCountry)
	if err != nil {
		return nil, err
	}
	if c == "" {
		c = DefaultCountry
	}
	return numbering.Get(c)
}

var (
	reInternal = regexp.MustCompile(`^[1-9][0-9]{1,7}$`)
	reAreaCode = regexp.MustCompile(`^[1-9][0-9]{0,5}$`)
)

// checkName checks a name people give a record: 1 to 80 characters, no
// control characters, none of the characters a caller ID name cannot
// carry.
func checkName(name string) error {
	if name != strings.TrimSpace(name) || name == "" || utf8.RuneCountInString(name) > 80 || !utf8.ValidString(name) ||
		strings.ContainsAny(name, "\"<>\\;") || strings.ContainsFunc(name, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return ErrNameInvalid
	}
	return nil
}

// checkE164 checks an optional number of the outside world.
func checkE164(n string) error {
	if n != "" && !numbering.ValidE164(n) {
		return ErrPhoneNumberInvalid
	}
	return nil
}

// checkDepartment checks that a department exists.
func checkDepartment(ctx context.Context, q store.Querier, id int64) error {
	_, found, err := access.GetDepartment(ctx, q, id)
	if err != nil {
		return err
	}
	if !found {
		return ErrDepartmentInvalid
	}
	return nil
}

func idText(id int64) string { return strconv.FormatInt(id, 10) }

func parseID(s string) (int64, bool) {
	id, err := strconv.ParseInt(s, 10, 64)
	return id, err == nil && id > 0
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// newPassword makes a SIP password: 40 hex digits, 160 random bits.
func newPassword() string {
	var b [20]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("calling: no randomness: %v", err))
	}
	return hex.EncodeToString(b[:])
}

func count(ctx context.Context, q store.Querier, query string, args ...any) (int, error) {
	var n int
	err := q.QueryRow(ctx, query, args...).Scan(&n)
	return n, err
}

// timeNow is a clock.
type timeNow = func() time.Time

func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// SetConfig saves a calling setting in the route's transaction.
func (s *Store) SetConfig(ctx context.Context, tx *store.Tx, key, value string) error {
	return setConfig(ctx, tx, key, value, s.now())
}
