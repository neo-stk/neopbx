// Package siplogins counts the working SIP logins a person gets from the
// console (decisions P91 and P98). A login leaves the server through Show
// password, New password, a phone's provisioning URL (and its QR code), and
// the opening of a phone's fetch window; all of these count against one
// limit of the account that acts, a phone's URL and window once per device
// its file can hold. Adding a device answers a new login too and has its own,
// higher limit. A phone's own fetch of its file is no such login.
//
// The account that acts is the request's account, a token's owner for an
// API token, and the admin during "sign in as". Counts live in memory, per
// process, in windows of an hour that start with an account's first login.
package siplogins

import (
	"math"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/limits"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// The limits, per account and hour.
const (
	// LoginsPerHour is how many SIP passwords an account gets an hour:
	// enough to set up a room of phones by hand, few enough that a leaked
	// API token cannot collect every login of its departments at once.
	LoginsPerHour = 30
	// DevicesPerHour is how many devices an account adds an hour. A new
	// device brings a new login but no one else's, so the limit is set for
	// rolling out a floor of phones in one go: 100 covers the desk phones
	// of a large office, and a token that leaks still makes at most 100
	// new identities an hour, each in the audit log.
	DevicesPerHour = 100
	// Window is the length of a window.
	Window = time.Hour
)

// Action is what a person did to get a login; it picks the sentence of a
// refusal and is written into the audit log.
type Action string

// The actions.
const (
	ShowPassword Action = "show_password"
	NewPassword  Action = "new_password"
	PhoneURL     Action = "phone_url"
	PhoneWindow  Action = "phone_window"
	// PhoneLine puts another login into a phone's file: a handset on a
	// base, or another device on a phone
	PhoneLine Action = "phone_line"
	AddDevice Action = "add_device"
)

// Codes of the 429 answers.
const (
	CodeLogins  = "password_reveal_limited"
	CodeDevices = "device_add_limited"
)

// Limits counts the logins and devices of every account.
type Limits struct {
	// Now is the clock; nil is time.Now.
	Now func() time.Time

	mu      sync.Mutex
	logins  map[string]*bucket
	devices map[string]*bucket
	// seen are the devices whose logins an account got through a phone in
	// its current window, by account and device, with the window's end:
	// those are not counted twice, a device the phone gained since is
	seen map[string]time.Time
}

type bucket struct {
	start   time.Time
	n       int
	warned  bool
	created map[string]bool
}

func (window *bucket) includes(device string, now time.Time) bool {
	return window != nil && now.Before(window.start.Add(Window)) && window.created[device]
}

func (l *Limits) Created(r *http.Request, device string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.devices[Actor(r)].includes(device, l.now())
}

// New returns empty limits.
func New() *Limits {
	return &Limits{logins: map[string]*bucket{}, devices: map[string]*bucket{}, seen: map[string]time.Time{}}
}

func (l *Limits) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

// Actor is the key of the account that acts: the admin during "sign in
// as", the token's owner for an API token, the address without an account.
func Actor(r *http.Request) string {
	if p := authn.From(r); p != nil {
		if p.Impersonator != nil {
			return strconv.FormatInt(p.Impersonator.ID, 10)
		}
		return strconv.FormatInt(p.Account.ID, 10)
	}
	return "address " + limits.AddressKey(kit.ClientIP(r))
}

// take adds n to key's bucket unless that goes past max; wait is the time
// until the window ends when it does. A refusal adds nothing, so a smaller
// request may still pass.
func take(m map[string]*bucket, key string, n, max int, now time.Time) (ok bool, wait time.Duration, warn bool) {
	b := m[key]
	if b == nil || now.Sub(b.start) >= Window {
		b = &bucket{start: now}
		m[key] = b
	}
	if b.n+n > max {
		warn = !b.warned
		b.warned = true
		return false, b.start.Add(Window).Sub(now), warn
	}
	b.n += n
	return true, 0, false
}

// prune drops the buckets and phones of past windows once the maps grow.
func (l *Limits) prune(now time.Time) {
	if len(l.logins)+len(l.devices)+len(l.seen) < 10000 {
		return
	}
	for k, b := range l.logins {
		if now.Sub(b.start) >= Window {
			delete(l.logins, k)
		}
	}
	for k, b := range l.devices {
		if now.Sub(b.start) >= Window {
			delete(l.devices, k)
		}
	}
	for k, until := range l.seen {
		if !now.Before(until) {
			delete(l.seen, k)
		}
	}
}

// Logins counts n logins of an action for the account that acts. Past the
// limit it answers 429 with the action's sentence and returns false.
func (l *Limits) Logins(w http.ResponseWriter, r *http.Request, a Action, n int) bool {
	l.mu.Lock()
	now := l.now()
	l.prune(now)
	key := Actor(r)
	ok, wait, warn := take(l.logins, key, n, LoginsPerHour, now)
	l.mu.Unlock()
	if !ok {
		refuse(w, r, a, CodeLogins, LoginsPerHour, n, wait, warn, key)
	}
	return ok
}

// Phone counts the logins of a phone's file for the account that acts,
// one per device the file can hold (its own and a DECT base's handsets,
// whether the file writes it now or not: a device that is switched off
// can be switched on again), once an hour: a device the account got in its
// current window does not count again. counted is how many it counted.
// Past the limit it answers 429 and returns false.
func (l *Limits) Phone(w http.ResponseWriter, r *http.Request, a Action, devices []string) (ok bool, counted int) {
	return l.Change(w, r, a, "", devices)
}

// Change is Phone for a change that also puts the device added on the phone
// ("" for none): that one counts once, whatever the account got before, and
// all of it counts or none. The caller notes it with Added once the change
// stands.
func (l *Limits) Change(w http.ResponseWriter, r *http.Request, a Action, added string, devices []string) (ok bool, counted int) {
	l.mu.Lock()
	now := l.now()
	l.prune(now)
	key := Actor(r)
	var fresh []string
	for _, d := range devices {
		if d == added || l.devices[key].includes(d, now) {
			continue
		}
		if until, ok := l.seen[key+"|"+d]; (!ok || !now.Before(until)) && !slices.Contains(fresh, d) {
			fresh = append(fresh, d)
		}
	}
	counted = len(fresh)
	if added != "" {
		counted++
	}
	if counted == 0 {
		l.mu.Unlock()
		return true, 0
	}
	ok, wait, warn := take(l.logins, key, counted, LoginsPerHour, now)
	if ok {
		until := l.logins[key].start.Add(Window)
		for _, d := range fresh {
			l.seen[key+"|"+d] = until
		}
	}
	l.mu.Unlock()
	if !ok {
		refuse(w, r, a, CodeLogins, LoginsPerHour, counted, wait, warn, key)
		return false, 0
	}
	return true, counted
}

func (l *Limits) Device(w http.ResponseWriter, r *http.Request) (record func(string), ok bool) {
	l.mu.Lock()
	now := l.now()
	l.prune(now)
	key := Actor(r)
	ok, wait, warn := take(l.devices, key, 1, DevicesPerHour, now)
	window := l.devices[key]
	l.mu.Unlock()
	if !ok {
		refuse(w, r, AddDevice, CodeDevices, DevicesPerHour, 1, wait, warn, key)
		return nil, false
	}
	return func(device string) {
		l.mu.Lock()
		defer l.mu.Unlock()
		if window.created == nil {
			window.created = make(map[string]bool)
		}
		window.created[device] = true
	}, true
}

// messageKeys are the sentences of the refusals, each saying what the
// person can do and when.
var messageKeys = map[Action]string{
	ShowPassword: "api_errors.sip_limit_show_password",
	NewPassword:  "api_errors.sip_limit_new_password",
	PhoneURL:     "api_errors.sip_limit_phone_url",
	PhoneWindow:  "api_errors.sip_limit_phone_window",
	PhoneLine:    "api_errors.sip_limit_phone_line",
	AddDevice:    "api_errors.sip_limit_add_device",
}

func refuse(w http.ResponseWriter, r *http.Request, a Action, code string, limit, n int, wait time.Duration, warn bool, key string) {
	seconds := int(math.Ceil(wait.Seconds()))
	minutes := max(1, int(math.Ceil(wait.Minutes())))
	if warn {
		logging.Logf("limits", "WARN: the %s limit (%d an hour) refuses account %s: %s", code, limit, key, a)
	}
	w.Header().Set("Retry-After", strconv.Itoa(max(1, seconds)))
	kit.FailCode(w, r, http.StatusTooManyRequests, kit.T(r, messageKeys[a], kit.Vars{
		"max": strconv.Itoa(limit), "lines": strconv.Itoa(n), "minutes": strconv.Itoa(minutes)}), code)
}

// shared holds the limits of each server: the routes of one server count
// against the same limits whichever group they belong to.
var shared sync.Map

// For returns the limits of the server d belongs to, made at first use.
func For(d *kit.Deps) *Limits {
	l, _ := shared.LoadOrStore(d, New())
	return l.(*Limits)
}

// Added notes a device the account put into a phone's file and that
// Logins counted already, so a later look at the phone's URL or window in
// the same hour does not count it again.
func (l *Limits) Added(r *http.Request, device string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	key := Actor(r)
	b := l.logins[key]
	if b == nil || now.Sub(b.start) >= Window {
		return
	}
	l.seen[key+"|"+device] = b.start.Add(Window)
}
