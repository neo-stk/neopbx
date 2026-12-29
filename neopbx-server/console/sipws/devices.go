package sipws

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// CredentialTTL is how long a web device's credentials work after they
// were issued. The web caller asks for new ones before they run out.
const CredentialTTL = 12 * time.Hour

// ReuseAbove is how much time a credential must have left to be handed out
// again instead of a new one. A new password means a PJSIP reload, so a
// page that loads often does not cause one each time.
const ReuseAbove = CredentialTTL / 2

// The errors of Devices. A route answers each with its own code.
var (
	// ErrNoExtension: the account has no extension, so it has no web
	// device and cannot call.
	ErrNoExtension = errors.New("sipws: the account has no extension")
	// ErrNotYours: the device does not exist, is not a web device, or
	// belongs to another account. One error for all three, so ids
	// cannot be probed.
	ErrNotYours = errors.New("sipws: no such web device for this account")
	// ErrDisabled: the device or its extension is switched off.
	ErrDisabled = errors.New("sipws: the web device is disabled")
	// ErrExpired: the device's credentials ran out; the web caller asks
	// for new ones.
	ErrExpired = errors.New("sipws: the web device's credentials have expired")
	// ErrLimit: the person has as many devices as they may; they remove
	// one under Your devices first.
	ErrLimit = errors.New("sipws: the person has reached the limit of devices")
)

// Client is the program that asks for credentials (docs/own-devices.md):
// its own random id, which it keeps, its kind (web, desktop, mobile) and
// the name its device gets when it is made. A client without an id gets
// the person's one web device without one, as before clients had ids.
type Client struct {
	ID   string
	Kind string
	Name string
}

// Credential is what the web caller registers with: its device, the SIP
// user and password, and when the password stops working.
type Credential struct {
	DeviceID     string
	DepartmentID int64
	Username     string
	Password     string
	Extension    string
	DisplayName  string
	ExpiresAt    time.Time
	// DeviceName is the device's name, ClientKind its client's kind.
	DeviceName string
	ClientKind string
	// Issued is true when this call made a new password (a change of
	// state: the route writes an audit entry), false when it handed out
	// the current one again. Created is true when it made the device.
	Issued  bool
	Created bool
}

// Device is an account's web device as the socket checks it.
type Device struct {
	ID        string
	AccountID int64
	// Username is the device's SIP user, "dev-<ID>". Every request the
	// browser sends through the socket must name it.
	Username  string
	ExpiresAt time.Time
}

// Devices is where the web caller's devices and their credentials live.
// Core calling's store implements it over its devices table (kind "web",
// credential_expires_at); the console wires it in. MemoryDevices stands
// in for tests.
//
// What an implementation must do:
//
//   - Issue finds the device of the client on the account's extension, and
//     makes it (named as the client asks, transport ws) when there is none,
//     unless the person has as many as they may (ErrLimit). When the
//     current password has more than ReuseAbove left it returns it with
//     Issued false. Otherwise it stores a new random password (sealed)
//     with credential_expires_at = now + CredentialTTL, in one
//     transaction, and returns it with Issued true.
//   - Issue returns only once Asterisk has the new password: it applies
//     the configuration (pbx.Service) and waits for the reload, so the
//     browser's REGISTER right after the answer works.
//   - Device answers for the socket: the device must be a web device of
//     the account's own extension (ErrNotYours otherwise), switched on
//     with its extension (ErrDisabled), with credentials that have not
//     run out (ErrExpired).
//   - Expired credentials stop working in Asterisk: a job gives each web
//     device whose credential_expires_at has passed a new random password
//     nobody receives, and applies the configuration.
//   - Seen notes that a device's socket opened (its last seen time). It runs
//     beside the socket, which does not wait for it.
type Devices interface {
	Issue(ctx context.Context, accountID int64, client Client, audit func(*store.Tx, Credential) error) (Credential, error)
	Device(ctx context.Context, accountID int64, deviceID string) (Device, error)
	Seen(ctx context.Context, deviceID string)
}

// MemoryDevices is Devices in memory, for the browser call tests and a
// console without a store. Passwords are fixed by Add, because the tests write them into
// Asterisk's configuration themselves.
type MemoryDevices struct {
	mu       sync.Mutex
	now      func() time.Time
	accounts map[int64]*memoryDevice
	// clients are the devices of clients with an id, by account and id
	// (AddClient).
	clients map[int64]map[string]*memoryDevice
}

type memoryDevice struct {
	cred     Credential
	disabled bool
	issued   bool
}

// NewMemoryDevices returns MemoryDevices without devices. now is the
// clock, nil for time.Now.
func NewMemoryDevices(now func() time.Time) *MemoryDevices {
	if now == nil {
		now = time.Now
	}
	return &MemoryDevices{now: now, accounts: map[int64]*memoryDevice{}, clients: map[int64]map[string]*memoryDevice{}}
}

// AddClient gives an account a device for one client id with a fixed
// password, for a person with several web callers at once.
func (m *MemoryDevices) AddClient(accountID int64, clientID, deviceID, extension, displayName, password string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.clients[accountID] == nil {
		m.clients[accountID] = map[string]*memoryDevice{}
	}
	m.clients[accountID][clientID] = &memoryDevice{cred: Credential{
		DeviceID: deviceID, Username: astconf.DeviceEndpoint(deviceID), Password: password,
		Extension: extension, DisplayName: displayName, DeviceName: clientID, ClientKind: "web",
	}}
}

// find returns the account's device for a client: the client's own, else
// the account's one device. Callers hold m.mu.
func (m *MemoryDevices) find(accountID int64, clientID string) *memoryDevice {
	if d := m.clients[accountID][clientID]; d != nil && clientID != "" {
		return d
	}
	return m.accounts[accountID]
}

// byID returns the account's device with this id. Callers hold m.mu.
func (m *MemoryDevices) byID(accountID int64, deviceID string) *memoryDevice {
	if d := m.accounts[accountID]; d != nil && d.cred.DeviceID == deviceID {
		return d
	}
	for _, d := range m.clients[accountID] {
		if d.cred.DeviceID == deviceID {
			return d
		}
	}
	return nil
}

// Add gives an account a web device with a fixed password. An empty
// password gets a random one.
func (m *MemoryDevices) Add(accountID int64, deviceID, extension, displayName, password string) {
	if password == "" {
		var b [16]byte
		_, _ = rand.Read(b[:])
		password = hex.EncodeToString(b[:])
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.accounts[accountID] = &memoryDevice{cred: Credential{
		DeviceID: deviceID, Username: astconf.DeviceEndpoint(deviceID), Password: password,
		Extension: extension, DisplayName: displayName,
	}}
}

// SetDisabled switches an account's web device off or on.
func (m *MemoryDevices) SetDisabled(accountID int64, disabled bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d := m.accounts[accountID]; d != nil {
		d.disabled = disabled
	}
}

// Remove removes an account's web device, as when it was deleted or its
// extension went to somebody else. The function it returns puts it back.
func (m *MemoryDevices) Remove(accountID int64) (restore func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.accounts[accountID]
	delete(m.accounts, accountID)
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.accounts[accountID] = d
	}
}

// Expire lets an account's credentials run out now.
func (m *MemoryDevices) Expire(accountID int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d := m.accounts[accountID]; d != nil {
		d.cred.ExpiresAt = m.now()
	}
}

// Issue implements Devices. The password stays the one Add set; the
// expiry starts again when less than ReuseAbove is left.
func (m *MemoryDevices) Issue(_ context.Context, accountID int64, client Client, audit func(*store.Tx, Credential) error) (Credential, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.find(accountID, client.ID)
	if d == nil {
		return Credential{}, ErrNoExtension
	}
	if d.disabled {
		return Credential{}, ErrDisabled
	}
	now := m.now()
	c := d.cred
	if d.issued && c.ExpiresAt.Sub(now) > ReuseAbove {
		c.Issued = false
		return c, nil
	}
	c.ExpiresAt = now.Add(CredentialTTL)
	c.Issued = true
	if audit != nil {
		if err := audit(nil, c); err != nil {
			return Credential{}, err
		}
	}
	d.issued = true
	d.cred.ExpiresAt = c.ExpiresAt
	return c, nil
}

// Device implements Devices.
func (m *MemoryDevices) Device(_ context.Context, accountID int64, deviceID string) (Device, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.byID(accountID, deviceID)
	if d == nil || deviceID == "" {
		return Device{}, ErrNotYours
	}
	if d.disabled {
		return Device{}, ErrDisabled
	}
	if !d.issued || !m.now().Before(d.cred.ExpiresAt) {
		return Device{}, ErrExpired
	}
	return Device{ID: deviceID, AccountID: accountID, Username: d.cred.Username, ExpiresAt: d.cred.ExpiresAt}, nil
}

// Seen implements Devices; the memory has no last seen time.
func (m *MemoryDevices) Seen(context.Context, string) {}
