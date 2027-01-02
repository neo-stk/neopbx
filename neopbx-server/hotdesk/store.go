// Package hotdesk is hot desking: a person logs in at a shared desk phone
// with a dial code and their PIN, and until they log out (or the phone's
// logout time comes) the phone rings for their extension and calls as it.
// The phone's PJSIP endpoint stays dev-<id>: only the mapping from device
// to extension changes, in the engine's directory and in Asterisk's
// configuration (caller ID, message lamp, BLF scope, hints). Provisioning
// learns of a login from the bus event EventChanged. docs/hot-desking.md
// describes the feature.
package hotdesk

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/refresh"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/pinhash"
)

// Device is a shared desk phone as the API answers it.
type Device struct {
	DeviceID string `json:"device_id"`
	Name     string `json:"name"`
	// HomeExtensionID is the extension the device belongs to while nobody
	// is logged in.
	HomeExtensionID string `json:"home_extension_id"`
	HomeExtension   string `json:"home_extension"`
	DepartmentID    string `json:"department_id"`
	// LogoutTime logs the device out every day at this time ("HH:MM" in
	// the department's time zone, else the server's); "" for none.
	LogoutTime string `json:"logout_time"`
	// IdleCalls is what the phone may call while nobody is logged in:
	// IdleEmergency or IdleAll.
	IdleCalls string `json:"idle_calls"`
	// ExtensionID is who is logged in, nil for nobody.
	ExtensionID   *string     `json:"extension_id"`
	Extension     string      `json:"extension"`
	ExtensionName string      `json:"extension_name"`
	LoggedInAt    *httpx.Time `json:"logged_in_at"`
	CreatedAt     httpx.Time  `json:"created_at"`
	UpdatedAt     httpx.Time  `json:"updated_at"`
}

// User is an extension's hot desking: whether it may log in at shared
// phones, whether it has a PIN and until when wrong PINs lock it out. The
// PIN itself is never answered.
type User struct {
	ExtensionID string      `json:"extension_id"`
	Allowed     bool        `json:"allowed"`
	HasPIN      bool        `json:"has_pin"`
	LockedUntil *httpx.Time `json:"locked_until"`
}

// What a shared phone may call while nobody is logged in.
const (
	// IdleEmergency: emergency numbers and the hot desking code alone.
	IdleEmergency = "emergency"
	// IdleAll: whatever the home extension may call.
	IdleAll = "all"
)

// The lockout: this many wrong PINs in a row lock the extension out of
// hot desking for LockoutTime.
const (
	MaxFailures = 5
	LockoutTime = 15 * time.Minute
)

// EventChanged is the bus event after a login or logout. Data: device_id,
// extension_id ("" after a logout), department_id and by (phone, api,
// automatic or roaming). Provisioning pushes the logged-in person's keys
// when it gets it.
const EventChanged events.Type = "hotdesk_changed"

// Feature is hot desking's row in the feature code table (package
// forwarding), which keeps its dial code.
const Feature = "hotdesk"

// DefaultCode is 3CX's code: followed by an extension's number it logs in,
// alone it logs out (or asks for the extension when nobody is logged in).
const DefaultCode = "*77*"

func problem(status int, code string) error { return &calling.Problem{Status: status, Code: code} }

// The refusals of the package. Each code has the text api_errors.<code>.
var (
	ErrNotHotDesk        = problem(http.StatusNotFound, "hotdesk_device_not_found")
	ErrLogoutTimeInvalid = problem(http.StatusBadRequest, "logout_time_invalid")
	ErrIdleCallsInvalid  = problem(http.StatusBadRequest, "idle_calls_invalid")
	ErrNotAllowed        = problem(http.StatusConflict, "hotdesk_not_allowed")
	ErrOtherDepartment   = problem(http.StatusConflict, "hotdesk_other_department")
	ErrPINInvalid        = problem(http.StatusBadRequest, "pin_invalid")
	ErrPINSimple         = problem(http.StatusBadRequest, "pin_too_simple")
	ErrDeviceKindRefused = problem(http.StatusConflict, "hotdesk_device_kind")
	ErrCodeInvalid       = problem(http.StatusBadRequest, "dial_code_invalid")
	errSecretUnavailable = errors.New("hotdesk: no server secret to hash PINs with")
	reLogoutTime         = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	reCode               = regexp.MustCompile(`^[*#][0-9*#]{1,7}$`)
)

// Refusals lists the refusals above that the API answers.
var Refusals = []error{ErrNotHotDesk, ErrLogoutTimeInvalid, ErrIdleCallsInvalid, ErrNotAllowed, ErrOtherDepartment, ErrPINInvalid, ErrPINSimple,
	ErrDeviceKindRefused, ErrCodeInvalid}

// Store reads and writes hot desking, and keeps what the engine asks for
// in memory.
type Store struct {
	calls *calling.Store
	db    *store.DB
	now   func() time.Time
	bus   *events.Bus

	// cache is read again in the background after each change
	// (KeepCurrent), so the engine never waits for the database.
	cache *refresh.Cache[snapshot]

	mu     sync.Mutex
	hasher *pinhash.Hasher
	// pending are logins and logouts from phones by device, failed the wrong
	// PINs by extension. They win over a reading from before their write.
	pending map[string]pendingLogin
	failed  map[string]pendingFailures
	writes  uint64 // counts them
}

type pendingLogin struct {
	extensionID string
	// write tells one login from another, since is the change that has it,
	// 0 while it is not committed.
	write, since uint64
}

type pendingFailures struct {
	failures     int
	lockedUntil  time.Time
	write, since uint64
}

// snapshot is what the engine needs: the shared phones and the people who
// may log in.
type snapshot struct {
	devices map[string]deviceState // by device id
	users   map[string]userState   // by extension id
	code    string
	multi   bool
}

type deviceState struct {
	home, department, loggedIn, logoutTime, idleCalls string
	loggedInAt                                        time.Time
}

type userState struct {
	allowed     bool
	pinHash     string
	failures    int
	lockedUntil time.Time
}

// storeKey is the key of this part's store in calling.Store.Shared.
type storeKey struct{}

// For returns the hot desking store of a calling store: the same one for
// the routes and the engine.
func For(c *calling.Store) *Store {
	return c.Shared(storeKey{}, func() any {
		s := &Store{calls: c, db: c.DB(), now: time.Now, pending: map[string]pendingLogin{}, failed: map[string]pendingFailures{}}
		s.cache = refresh.New("hotdesk", s.read)
		c.OnChange(s.Invalidate)
		return s
	}).(*Store)
}

// UseSecret sets the server secret the PINs are hashed with.
func (s *Store) UseSecret(secret string) error {
	h, err := pinhash.New(secret)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.hasher = h
	s.mu.Unlock()
	return nil
}

// UseBus sets the bus the logins and logouts go to.
func (s *Store) UseBus(bus *events.Bus) {
	s.mu.Lock()
	s.bus = bus
	s.mu.Unlock()
}

// Invalidate says the tables changed: KeepCurrent reads them again in the
// background, or without it the next question does.
func (s *Store) Invalidate() { s.cache.Invalidate() }

// KeepCurrent keeps the engine's reading current until ctx ends; the server
// runs it as a job.
func (s *Store) KeepCurrent(ctx context.Context) { s.cache.Run(ctx) }

// Behind is since when the engine's reading lacks a change, and why.
func (s *Store) Behind() (since time.Time, err error) { return s.cache.Behind() }

// Changed says a write was committed: the engine's directory and
// Asterisk's configuration follow.
func (s *Store) Changed() { s.calls.Changed() }

// Publish sends EventChanged, and the live message the console's pages
// listen for.
func (s *Store) Publish(deviceID, extensionID, departmentID, by string) {
	s.mu.Lock()
	bus := s.bus
	s.mu.Unlock()
	PublishOn(bus, deviceID, extensionID, departmentID, by)
}

// ByCompanyMove is the by of a logout that an extension's move to another
// company made (companyMove).
const ByCompanyMove = "company_move"

// PublishOn is Publish on a bus, for a login or logout made outside the
// Store: a move to another company ends logins in its transaction, and
// the route tells the pages after the commit (#2536).
func PublishOn(bus *events.Bus, deviceID, extensionID, departmentID, by string) {
	if bus == nil {
		return
	}
	bus.Publish(events.Event{Type: EventChanged, Data: map[string]string{
		"device_id": deviceID, "extension_id": extensionID, "department_id": departmentID, "by": by,
	}})
	live.PublishHotDesk(bus, live.HotDesk{DeviceID: deviceID, DepartmentID: departmentID, ExtensionID: extensionID, By: by})
}

func idText(id int64) string { return strconv.FormatInt(id, 10) }

func parseID(v string) (int64, bool) {
	id, err := strconv.ParseInt(v, 10, 64)
	return id, err == nil && id > 0
}

func pinScope(extensionID string) string { return "hotdesk:" + extensionID }

const deviceColumns = `h.device_id, d.name, d.extension_id, home.number, home.department_id, h.logout_time,
	h.idle_calls, CASE WHEN a.status = 'disabled' THEN NULL ELSE h.extension_id END,
	CASE WHEN a.status = 'disabled' THEN '' ELSE COALESCE(x.number, '') END,
	CASE WHEN a.status = 'disabled' THEN '' ELSE COALESCE(x.name, '') END,
	CASE WHEN a.status = 'disabled' THEN NULL ELSE h.logged_in_at END, h.created_at, h.updated_at`

const deviceFrom = ` FROM hotdesk_devices h JOIN devices d ON d.id = h.device_id JOIN extensions home ON home.id = d.extension_id
	LEFT JOIN extensions x ON x.id = h.extension_id LEFT JOIN accounts a ON a.id = x.account_id`

func scanDevice(row interface{ Scan(...any) error }) (Device, error) {
	var x Device
	var dev, home, dept int64
	var ext *int64
	err := row.Scan(&dev, &x.Name, &home, &x.HomeExtension, &dept, &x.LogoutTime, &x.IdleCalls, &ext, &x.Extension, &x.ExtensionName,
		&x.LoggedInAt, &x.CreatedAt, &x.UpdatedAt)
	x.DeviceID, x.HomeExtensionID, x.DepartmentID = idText(dev), idText(home), idText(dept)
	if ext != nil {
		v := idText(*ext)
		x.ExtensionID = &v
	}
	return x, err
}

// ListDevices lists the shared phones whose home extension's department
// the scope reaches, by device id.
func ListDevices(ctx context.Context, q store.Querier, scope access.Scope, limit, offset int) ([]Device, int, error) {
	cond, args := scope.SQL("home.department_id")
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*)`+deviceFrom+` WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count hot desk devices: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+deviceColumns+deviceFrom+` WHERE `+cond+` ORDER BY h.device_id LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list hot desk devices: %w", err)
	}
	defer rows.Close()
	out := []Device{}
	for rows.Next() {
		x, err := scanDevice(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, x)
	}
	return out, total, rows.Err()
}

// GetDevice reads one shared phone.
func GetDevice(ctx context.Context, q store.Querier, deviceID int64) (Device, error) {
	x, err := scanDevice(q.QueryRow(ctx, `SELECT `+deviceColumns+deviceFrom+` WHERE h.device_id = ?`, deviceID))
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrNotHotDesk
	}
	return x, err
}

// Enable makes a device a shared phone, or changes its logout time and
// what it calls while nobody is logged in; idleCalls "" keeps that, and is
// IdleEmergency for a new shared phone. Only desk phones and analogue
// adapters can be shared; a web caller or an app belongs to its person.
func (s *Store) Enable(ctx context.Context, tx *store.Tx, deviceID int64, logoutTime, idleCalls string) (created bool, err error) {
	if logoutTime != "" && !reLogoutTime.MatchString(logoutTime) {
		return false, ErrLogoutTimeInvalid
	}
	if idleCalls != "" && idleCalls != IdleEmergency && idleCalls != IdleAll {
		return false, ErrIdleCallsInvalid
	}
	var kind string
	if err := tx.QueryRow(ctx, `SELECT kind FROM devices WHERE id = ?`, deviceID).Scan(&kind); errors.Is(err, sql.ErrNoRows) {
		return false, calling.ErrDeviceNotFound
	} else if err != nil {
		return false, err
	}
	if kind != "desk_phone" && kind != "adapter" && kind != "sip" {
		return false, ErrDeviceKindRefused
	}
	now := store.TimeValue(s.now())
	res, err := tx.Exec(ctx, `UPDATE hotdesk_devices SET logout_time = ?, idle_calls = COALESCE(NULLIF(?, ''), idle_calls), updated_at = ? WHERE device_id = ?`,
		logoutTime, idleCalls, now, deviceID)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return false, nil
	}
	if idleCalls == "" {
		idleCalls = IdleEmergency
	}
	_, err = tx.Exec(ctx, `INSERT INTO hotdesk_devices (device_id, logout_time, idle_calls, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		deviceID, logoutTime, idleCalls, now, now)
	return true, err
}

// Disable makes a shared phone an ordinary device of its home extension
// again, which also logs out whoever is logged in.
func (s *Store) Disable(ctx context.Context, tx *store.Tx, deviceID int64) error {
	res, err := tx.Exec(ctx, `DELETE FROM hotdesk_devices WHERE device_id = ?`, deviceID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotHotDesk
	}
	return nil
}

// Login logs an extension in at a shared phone. The extension must be
// allowed to, and in multi-company mode belong to the phone's department.
// A login at another phone ends there (roaming): moved names that phone.
func (s *Store) Login(ctx context.Context, tx *store.Tx, deviceID, extensionID int64) (moved int64, err error) {
	d, err := GetDevice(ctx, tx, deviceID)
	if err != nil {
		return 0, err
	}
	ext, err := calling.GetExtension(ctx, tx, extensionID)
	if err != nil {
		return 0, err
	}
	u, err := GetUser(ctx, tx, extensionID)
	if err != nil {
		return 0, err
	}
	if !u.Allowed {
		return 0, ErrNotAllowed
	}
	if ext.AccountID != nil {
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM accounts WHERE id = ?`, *ext.AccountID).Scan(&status); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
		if status == access.StatusDisabled {
			return 0, ErrNotAllowed
		}
	}
	multi, err := access.MultiCompany(ctx, tx)
	if err != nil {
		return 0, err
	}
	if multi && idText(ext.DepartmentID) != d.DepartmentID {
		return 0, ErrOtherDepartment
	}
	err = tx.QueryRow(ctx, `SELECT device_id FROM hotdesk_devices WHERE extension_id = ? AND device_id <> ?`, extensionID, deviceID).Scan(&moved)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	now := store.TimeValue(s.now())
	if moved != 0 {
		if _, err := tx.Exec(ctx, `UPDATE hotdesk_devices SET extension_id = NULL, logged_in_at = NULL, updated_at = ? WHERE device_id = ?`, now, moved); err != nil {
			return 0, err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE hotdesk_devices SET extension_id = ?, logged_in_at = ?, updated_at = ? WHERE device_id = ?`,
		extensionID, now, now, deviceID)
	return moved, err
}

// Logout logs whoever is logged in at a shared phone out. It reports the
// extension that was logged in, 0 for nobody.
func (s *Store) Logout(ctx context.Context, tx *store.Tx, deviceID int64) (int64, error) {
	var raw, ext *int64
	err := tx.QueryRow(ctx, `SELECT h.extension_id, CASE WHEN a.status = 'disabled' THEN NULL ELSE h.extension_id END
		FROM hotdesk_devices h LEFT JOIN extensions x ON x.id = h.extension_id LEFT JOIN accounts a ON a.id = x.account_id
		WHERE h.device_id = ?`, deviceID).Scan(&raw, &ext)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotHotDesk
	}
	if err != nil || raw == nil {
		return 0, err
	}
	_, err = tx.Exec(ctx, `UPDATE hotdesk_devices SET extension_id = NULL, logged_in_at = NULL, updated_at = ? WHERE device_id = ?`,
		store.TimeValue(s.now()), deviceID)
	if err != nil || ext == nil {
		return 0, err
	}
	return *ext, nil
}

// GetUser reads an extension's hot desking.
func GetUser(ctx context.Context, q store.Querier, extensionID int64) (User, error) {
	u := User{ExtensionID: idText(extensionID)}
	var allowed int
	var pin string
	var locked *httpx.Time
	err := q.QueryRow(ctx, `SELECT allowed, pin_hash, locked_until FROM hotdesk_users WHERE extension_id = ?`, extensionID).Scan(&allowed, &pin, &locked)
	if errors.Is(err, sql.ErrNoRows) {
		return u, nil
	}
	u.Allowed, u.HasPIN = allowed == 1, pin != ""
	if locked != nil && locked.Time.After(time.Now()) {
		u.LockedUntil = locked
	}
	return u, err
}

// SaveUser changes an extension's hot desking: allowed when not nil, the
// PIN when not nil ("" removes it). A new PIN ends a lockout.
func (s *Store) SaveUser(ctx context.Context, tx *store.Tx, extensionID int64, allowed *bool, pin *string) error {
	if pin != nil && *pin != "" {
		switch err := pinhash.Check(*pin); {
		case errors.Is(err, pinhash.ErrSimple):
			return ErrPINSimple
		case err != nil:
			return ErrPINInvalid
		}
	}
	now := store.TimeValue(s.now())
	if _, err := tx.Exec(ctx, `INSERT INTO hotdesk_users (extension_id, updated_at) SELECT ?, ? WHERE NOT EXISTS
		(SELECT 1 FROM hotdesk_users WHERE extension_id = ?)`, extensionID, now, extensionID); err != nil {
		return err
	}
	if allowed != nil {
		a := 0
		if *allowed {
			a = 1
		}
		if _, err := tx.Exec(ctx, `UPDATE hotdesk_users SET allowed = ?, updated_at = ? WHERE extension_id = ?`, a, now, extensionID); err != nil {
			return err
		}
	}
	if pin != nil {
		hash := ""
		if *pin != "" {
			s.mu.Lock()
			h := s.hasher
			s.mu.Unlock()
			if h == nil {
				return errSecretUnavailable
			}
			hash = h.Hash(pinScope(idText(extensionID)), *pin)
		}
		if _, err := tx.Exec(ctx, `UPDATE hotdesk_users SET pin_hash = ?, failures = 0, locked_until = NULL, updated_at = ? WHERE extension_id = ?`,
			hash, now, extensionID); err != nil {
			return err
		}
	}
	return nil
}

// GetCode reads the dial code.
func GetCode(ctx context.Context, q store.Querier) (string, error) {
	code, on, found, err := forwarding.FeatureCodeOf(ctx, q, Feature)
	switch {
	case err != nil || !found:
		return DefaultCode, err
	case !on:
		return "", nil
	}
	return code, nil
}

// SaveCode saves the dial code; "" turns hot desking by phone off. No
// other code of the feature code table may equal or start it.
func (s *Store) SaveCode(ctx context.Context, tx *store.Tx, code string) error {
	if code != "" && !reCode.MatchString(code) {
		return ErrCodeInvalid
	}
	return forwarding.SetFeatureCodeOf(ctx, tx, Feature, code, s.now())
}

// load is what the engine needs, from memory, with what phones changed
// meanwhile on top.
func (s *Store) load(ctx context.Context) (snapshot, error) {
	snap, has, err := s.cache.Read(ctx)
	return s.withPending(snap, has), err
}

// freshTimeout is how long a question outside the engine waits for the
// database to say the newest.
const freshTimeout = 5 * time.Second

// fresh is load for what runs outside the engine: it includes every change
// before it, unless the database does not answer.
func (s *Store) fresh(ctx context.Context) (snapshot, error) {
	if _, err := s.cache.FreshOrLast(ctx, freshTimeout); err != nil {
		return snapshot{}, err
	}
	return s.load(ctx)
}

// withPending puts what the reading does not have yet on top of it: has is
// the last change it includes.
func (s *Store) withPending(snap snapshot, has uint64) snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.pending, func(_ string, p pendingLogin) bool { return p.since != 0 && p.since <= has })
	maps.DeleteFunc(s.failed, func(_ string, p pendingFailures) bool { return p.since != 0 && p.since <= has })
	if len(s.pending) > 0 && snap.devices != nil {
		devices := maps.Clone(snap.devices)
		for id, p := range s.pending {
			d, ok := devices[id]
			if !ok {
				continue
			}
			for other, od := range devices {
				if p.extensionID != "" && other != id && od.loggedIn == p.extensionID {
					od.loggedIn = ""
					devices[other] = od
				}
			}
			d.loggedIn = p.extensionID
			devices[id] = d
		}
		snap.devices = devices
	}
	if len(s.failed) > 0 && snap.users != nil {
		users := maps.Clone(snap.users)
		for id, p := range s.failed {
			u := users[id]
			u.failures, u.lockedUntil = p.failures, p.lockedUntil
			users[id] = u
		}
		snap.users = users
	}
	return snap
}

func (s *Store) read(ctx context.Context) (snapshot, error) {
	snap := snapshot{devices: map[string]deviceState{}, users: map[string]userState{}}
	rows, err := s.db.Query(ctx, `SELECT h.device_id, d.extension_id, home.department_id, CASE WHEN a.status = 'disabled' THEN NULL ELSE h.extension_id END, h.logout_time, h.idle_calls, h.logged_in_at`+
		` FROM hotdesk_devices h JOIN devices d ON d.id = h.device_id JOIN extensions home ON home.id = d.extension_id`+
		// Nobody is logged in with a disabled account
		` LEFT JOIN extensions p ON p.id = h.extension_id LEFT JOIN accounts a ON a.id = p.account_id`)
	if err != nil {
		return snap, err
	}
	for rows.Next() {
		var dev, home, dept int64
		var ext *int64
		var at *httpx.Time
		var st deviceState
		if err := rows.Scan(&dev, &home, &dept, &ext, &st.logoutTime, &st.idleCalls, &at); err != nil {
			rows.Close()
			return snap, err
		}
		st.home, st.department = idText(home), idText(dept)
		if ext != nil {
			st.loggedIn = idText(*ext)
		}
		if at != nil {
			st.loggedInAt = at.Time
		}
		snap.devices[idText(dev)] = st
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return snap, err
	}
	rows, err = s.db.Query(ctx, `SELECT extension_id, allowed, pin_hash, failures, locked_until FROM hotdesk_users`)
	if err != nil {
		return snap, err
	}
	for rows.Next() {
		var ext int64
		var allowed int
		var u userState
		var locked *httpx.Time
		if err := rows.Scan(&ext, &allowed, &u.pinHash, &u.failures, &locked); err != nil {
			rows.Close()
			return snap, err
		}
		u.allowed = allowed == 1
		if locked != nil {
			u.lockedUntil = locked.Time
		}
		snap.users[idText(ext)] = u
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return snap, err
	}
	if snap.code, err = GetCode(ctx, s.db); err != nil {
		return snap, err
	}
	snap.multi, err = access.MultiCompany(ctx, s.db)
	return snap, err
}
