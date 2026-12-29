package provisioning

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Store is what provisioning needs from the database. The phone tables
// come with the device model of phase 1; until the store implements this,
// the server uses MemoryStore, which forgets everything at a restart.
// docs/provisioning.md lists the tables and columns a store needs.
type Store interface {
	// Phone returns a phone by id, ErrNotFound for none.
	Phone(ctx context.Context, id string) (Phone, error)
	// PhoneByMAC returns the phone with the MAC address, ErrNotFound for
	// none.
	PhoneByMAC(ctx context.Context, mac string) (Phone, error)
	// Phones lists phones in the filter's order, and their total.
	Phones(ctx context.Context, f PhoneFilter, limit, offset int) ([]Phone, int, error)
	// CreatePhone stores a new phone with its handsets and returns it
	// with its id. ErrMACTaken when another phone has the MAC address;
	// ErrDeviceTaken when another phone or handset, or two of its own,
	// have a device.
	CreatePhone(ctx context.Context, p Phone) (Phone, error)
	// UpdatePhone replaces a phone, with the same errors as CreatePhone
	// and ErrNotFound. One with another MAC address has no last fetch.
	UpdatePhone(ctx context.Context, p Phone) error
	// DeletePhone removes a phone, ErrNotFound for none.
	DeletePhone(ctx context.Context, id string) error
	// RecordPhoneFetch sets the phone's last fetch and, when remember is
	// not "", adds it to the known addresses (the last eight are kept).
	// LastFetch.Config is set only by a fetch that took it (Settles).
	// It changes nothing else, so a fetch answered while an admin rotates
	// the URL or moves the phone cannot put the old values back.
	// ErrNotFound for none.
	RecordPhoneFetch(ctx context.Context, id string, last LastFetch, remember string) error
	// SetWindow sets the phone's provisioning window and the address it is
	// bound to ("" for any) and nothing else. ErrNotFound for none.
	SetWindow(ctx context.Context, id string, until time.Time, address string) error

	// SetWaiting notes since when the phone has not fetched its
	// configuration of now, zero for not waiting, as long as its last fetch
	// is still the one of config (LastFetch.Config): a fetch in between
	// counts.
	SetWaiting(ctx context.Context, id, config string, since time.Time) error
	// Fetched lists the phones that fetched a file, by id, with their model
	// and the authorities they got.
	Fetched(ctx context.Context) ([]FetchedPhone, error)
	// NoteHosts notes the hosts of the phone's last fetch (LastFetch.Hosts)
	// where none are noted yet.
	NoteHosts(ctx context.Context, id string, hosts []string) error

	// Device returns a device's SIP identity, ErrNotFound for none.
	Device(ctx context.Context, id string) (Device, error)

	// RecordFetch adds a line to the fetch log.
	RecordFetch(ctx context.Context, f Fetch) error
	// Fetches lists the fetch log, newest first, and its total.
	Fetches(ctx context.Context, f FetchFilter, limit, offset int) ([]Fetch, int, error)
}

// Errors of a Store.
var (
	ErrNotFound    = errors.New("provisioning: not found")
	ErrMACTaken    = errors.New("provisioning: another phone has this MAC address")
	ErrDeviceTaken = errors.New("provisioning: another phone or handset has this device")
	// ErrPhoneChanged: the phone changed after the copy the write was made
	// on was read (Phone.Version)
	ErrPhoneChanged = errors.New("provisioning: the phone changed since it was read")
)

// Phone is a desk phone NeoPBX provisions.
type Phone struct {
	ID string
	// MAC is 12 lowercase hex digits.
	MAC string
	// Model is a catalog model id.
	Model string
	// DeviceID is the device whose SIP identity the phone uses, "" while
	// the phone has none.
	DeviceID string
	// DepartmentID is the device's department, which the store fills in
	// from the device; 0 for a phone without a device.
	DepartmentID int64
	// DeviceName, ExtensionNumber and ExtensionName describe the device
	// for lists; the store fills them in like DepartmentID.
	DeviceName, ExtensionNumber, ExtensionName string
	// Handsets are the DECT handsets past the first, by slot from 2, each
	// with its own device; the base's DeviceID is handset 1. Empty on a
	// phone that is no DECT base. The store fills in the names like it
	// does for the phone's device.
	Handsets []Handset
	// IPUI is the DECT hardware ID of handset 1 (Handset.IPUI).
	IPUI string
	// Keys are the phone's programmable keys.
	Keys []Key
	// Settings change the server's defaults for this phone.
	Settings PhoneSettings
	// TokenGeneration counts the phone's URLs; a new generation makes
	// the old URL useless.
	TokenGeneration int
	// WindowUntil is the end of the provisioning window: until then the
	// phone gets its files from any address, or only from WindowAddress
	// when that is set.
	WindowUntil time.Time
	// WindowAddress binds the window to one address (an IPv6 address as
	// its /64): a resync or reboot opens a short window for the address
	// the phone is registered from, not for everyone (#246).
	WindowAddress string
	// KnownAddresses are the addresses the phone fetched from while its
	// window was open (an IPv6 address as its /64).
	KnownAddresses []string
	// AdminPassword is the phone's own admin password, made by the
	// server; the store keeps it sealed.
	AdminPassword string
	// Redirect is the redirect service that points the phone here, ""
	// for none.
	Redirect string
	// LastFetch is the last file the phone got, nil before the first.
	LastFetch *LastFetch
	// Replaced says that the phone took the place of one that had fetched
	// (UpdatePhone with another MAC address) and has not fetched yet itself:
	// what is known of the other says nothing about it.
	Replaced bool
	// WaitingSince is since when a DECT base's configuration is another one
	// than the one it fetched last, zero while it is not (Waiting).
	WaitingSince time.Time
	// CertifiedMAC is the MAC address the phone once proved with its
	// maker's factory certificate, "" before. While it is the phone's MAC,
	// every fetch of the phone needs the certificate (decision P98), also
	// one whose authority has ended since (CertAuthorityExpired).
	CertifiedMAC string
	CreatedAt    time.Time
	UpdatedAt    time.Time
	// Version is the UpdatedAt the phone had when the store read it.
	// UpdatePhone refuses the write with ErrPhoneChanged when the stored
	// phone has another one by then, so a change made on an older copy
	// cannot write back a removed handset or an old token generation
	// (#1119). Zero skips the check.
	Version time.Time
}

func (phone Phone) CertificateBound() bool {
	return phone.CertifiedMAC != "" && phone.CertifiedMAC == phone.MAC
}

func NextPhoneVersion(previous, now time.Time) time.Time {
	if !now.Truncate(time.Millisecond).After(previous) {
		return previous.Add(time.Millisecond)
	}
	return now
}

// FetchedPhone is a phone that fetched a file. OverTLS says one of its
// devices is set to TLS.
type FetchedPhone struct {
	Phone
	OverTLS bool
}

// Handset is a DECT handset of a base and the device whose SIP identity
// it uses.
type Handset struct {
	// Slot is the handset's number on the base, from 2.
	Slot     int
	DeviceID string
	// IPUI is the handset's DECT hardware ID, "" for none: a base with
	// Model.HandsetIPUI registers the handset by it.
	IPUI string
	// DepartmentID, DeviceName, ExtensionNumber and ExtensionName describe
	// the device; the store fills them in.
	DepartmentID                               int64
	DeviceName, ExtensionNumber, ExtensionName string
}

// Devices are the phone's device and its handsets' devices.
func (p Phone) Devices() []string {
	var out []string
	if p.DeviceID != "" {
		out = append(out, p.DeviceID)
	}
	for _, h := range p.Handsets {
		out = append(out, h.DeviceID)
	}
	return out
}

// LastFetch is what the phone said when it last got a file.
type LastFetch struct {
	At        time.Time
	Address   string
	UserAgent string
	// Firmware is the version the user agent named.
	Firmware string
	// Certified says the fetch carried a verified factory certificate, and
	// CertificateEnds when the maker's authority it is from ends; zero without.
	Certified       bool
	CertificateEnds time.Time
	// Authorities are the authorities of the server's certificate the phone
	// got, by their SHA-256 (certs.Fingerprint).
	Authorities []string
	// Hosts are the hosts its files name that it reaches over TLS, sorted;
	// empty for none, and before the server remembered them.
	Hosts []string
	// Config marks the configuration a DECT base took as a whole at its last
	// fetch of all its files (configMark), "" before. On other phones it is
	// keepsToItsFolder or "". The store keeps the one it has unless this fetch
	// settles.
	Config string
	// Settles: this fetch took it, so the phone no longer waits.
	Settles bool
	// IPUIs are the handsets the file told a multi-cell manager to take in,
	// so the next one can tell it to drop those that are gone.
	IPUIs []string
}

// PhoneSettings are a phone's own settings; zero values keep the server's.
type PhoneSettings struct {
	Language        string        `json:"language"`
	TimeZone        string        `json:"time_zone"`
	Country         string        `json:"country"`
	NTPServers      []string      `json:"ntp_servers"`
	Phonebook       *PhonebookSet `json:"phonebook"`
	Firmware        *FirmwareSet  `json:"firmware"`
	Syslog          *SyslogSet    `json:"syslog"`
	VLANID          int           `json:"vlan_id"`
	VLANPriority    int           `json:"vlan_priority"`
	LLDP            *bool         `json:"lldp"`
	Paging          []PagingSet   `json:"paging"`
	ResyncMinutes   *int          `json:"resync_minutes"`
	AutoAnswer      bool          `json:"auto_answer"`
	VoicemailNumber string        `json:"voicemail_number"`
	// KeyTransfer changes Settings.KeyTransfer for this phone
	KeyTransfer string `json:"key_transfer"`
}

// PhonebookSet is the API form of Phonebook.
type PhonebookSet struct {
	Name           string `json:"name"`
	URL            string `json:"url"`
	RefreshSeconds int    `json:"refresh_seconds"`
}

// FirmwareSet is the API form of Firmware.
type FirmwareSet struct {
	URL     string `json:"url"`
	Version string `json:"version"`
}

// SyslogSet is the API form of Syslog.
type SyslogSet struct {
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Transport string `json:"transport"`
	Level     int    `json:"level"`
}

// PagingSet is the API form of PagingGroup.
type PagingSet struct {
	Address string `json:"address"`
	Label   string `json:"label"`
}

// Device is the SIP identity of a device, as provisioning needs it.
type Device struct {
	ID           string
	DepartmentID int64
	// Username is the PJSIP endpoint and SIP user name, dev-<id>.
	Username string
	// Password is the device's SIP password, in clear.
	Password string
	// Name is the user's name, the caller name the phone sends.
	Name string
	// Extension is the user's number.
	Extension string
	// Language is the user's language, "" for the server's.
	Language string
	// Country is the own country of the device's site (P156), "" for the
	// server's: the phone plays its tones.
	Country string
	Enabled bool
	// Kind is the device's kind in core calling (desk_phone, adapter,
	// sip, web, app); "" when the store does not know it.
	Kind string
	// Transport and SRTP are what the device's endpoint in Asterisk
	// does (mediaconf.DeviceEndpoint): udp, tcp or tls, and SRTPOff,
	// SRTPOptional or SRTPRequired. "" when the store does not know them:
	// the settings' transport and no SRTP.
	Transport, SRTP string
	// Codecs are the codecs of that endpoint in order, by their generic
	// names; none takes DefaultCodecs.
	Codecs []string
	// Keys are the device's programmable keys (the presence part's
	// device_keys). When there are any they replace the phone's own. On a
	// shared phone with a person logged in they are that person's.
	Keys []Key
	// Shared is set on a phone people take turns at (hot desking). Name,
	// Extension, Language and Keys are those of the person logged in, or
	// of the device's own extension while nobody is.
	Shared *Shared
	// DoorCode is the code the station opens on when the extension is a
	// door station with one (package doors), "" else.
	DoorCode string
	// DNDOn and DNDOff are the dial codes that turn the person's do not disturb
	// on and off, "" for none (forwarding.DNDCodes).
	DNDOn, DNDOff string
}

// Shared is what a shared phone's file needs besides the person's.
type Shared struct {
	// Person says somebody is logged in; PersonDepartment is the
	// department of their extension.
	Person           bool
	PersonDepartment int64
	// Code logs in and out, "" while hot desking has no dial code.
	Code string
}

// PhoneFilter narrows a list of phones.
type PhoneFilter struct {
	// Departments limits the list to these departments; nil is every
	// phone, an empty list none.
	Departments []int64
	// AllDepartments lets phones without a device through too.
	AllDepartments bool
	Vendor         string
	Model          string
	// Search matches the MAC address.
	Search string
}

// FetchFilter narrows the fetch log.
type FetchFilter struct {
	PhoneID string
	// Departments limits the log to the phones of these departments;
	// AllDepartments takes every line, also the ones of no phone.
	Departments    []int64
	AllDepartments bool
	Since          time.Time
}

// Fetch is one request of a phone.
type Fetch struct {
	ID string
	At time.Time
	// PhoneID is the phone the request named or matched, "" for none.
	PhoneID      string
	DepartmentID int64
	MAC          string
	Address      string
	UserAgent    string
	File         string
	// Status is the HTTP status of the answer.
	Status int
	// Result is "served" or "refused".
	Result string
	// Reason says why, a FetchReason.
	Reason string
	// Secure says the request came over HTTPS.
	Secure bool
	// Certificate is what CheckDeviceCertificate found, CertNone without one.
	Certificate string
	// IdentityChanged says the phone identified itself differently from
	// its last fetch: another form of user agent, firmware line or MAC
	// (decision P98).
	IdentityChanged bool
}

// MemoryStore keeps everything in memory. Tests use it, and the server
// until the database has the phone tables.
type MemoryStore struct {
	mu      sync.Mutex
	next    int
	phones  map[string]Phone
	devices map[string]Device
	fetches []Fetch
	// MaxFetches is how many log lines it keeps; 0 means 10000.
	MaxFetches int
}

// NewMemoryStore returns an empty store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{phones: map[string]Phone{}, devices: map[string]Device{}}
}

var _ Store = (*MemoryStore)(nil)

// AddDevice adds or replaces a device.
func (s *MemoryStore) AddDevice(d Device) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.devices[d.ID] = d
}

func clonePhone(p Phone) Phone {
	p.Keys = slices.Clone(p.Keys)
	p.Handsets = slices.Clone(p.Handsets)
	p.KnownAddresses = slices.Clone(p.KnownAddresses)
	p.Settings.NTPServers = slices.Clone(p.Settings.NTPServers)
	p.Settings.Paging = slices.Clone(p.Settings.Paging)
	if p.LastFetch != nil {
		lf := *p.LastFetch
		lf.IPUIs, lf.Authorities, lf.Hosts = slices.Clone(lf.IPUIs), slices.Clone(lf.Authorities), slices.Clone(lf.Hosts)
		p.LastFetch = &lf
	}
	return p
}

func (s *MemoryStore) Phone(_ context.Context, id string) (Phone, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.phones[id]
	if !ok {
		return Phone{}, ErrNotFound
	}
	return s.withDepartment(clonePhone(p)), nil
}

func (s *MemoryStore) PhoneByMAC(_ context.Context, mac string) (Phone, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.phones {
		if p.MAC == mac {
			return s.withDepartment(clonePhone(p)), nil
		}
	}
	return Phone{}, ErrNotFound
}

// withDepartment fills the department from the device, as a store does
// with a join.
func (s *MemoryStore) withDepartment(p Phone) Phone {
	p.Version = p.UpdatedAt
	p.DepartmentID, p.DeviceName, p.ExtensionNumber, p.ExtensionName = 0, "", "", ""
	if d, ok := s.devices[p.DeviceID]; ok {
		p.DepartmentID, p.ExtensionNumber, p.ExtensionName = d.DepartmentID, d.Extension, d.Name
	}
	for i, h := range p.Handsets {
		h.DepartmentID, h.DeviceName, h.ExtensionNumber, h.ExtensionName = 0, "", "", ""
		if d, ok := s.devices[h.DeviceID]; ok {
			h.DepartmentID, h.ExtensionNumber, h.ExtensionName = d.DepartmentID, d.Extension, d.Name
		}
		p.Handsets[i] = h
	}
	return p
}

func (s *MemoryStore) Phones(_ context.Context, f PhoneFilter, limit, offset int) ([]Phone, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var all []Phone
	for _, p := range s.phones {
		p = s.withDepartment(p)
		if p.DepartmentID == 0 && !f.AllDepartments {
			continue
		}
		if f.Departments != nil && p.DepartmentID != 0 && !slices.Contains(f.Departments, p.DepartmentID) {
			continue
		}
		if f.Vendor != "" && !strings.HasPrefix(p.Model, f.Vendor+"-") {
			continue
		}
		if f.Model != "" && p.Model != f.Model {
			continue
		}
		if f.Search != "" && !strings.Contains(p.MAC, f.Search) {
			continue
		}
		all = append(all, clonePhone(p))
	}
	sort.Slice(all, func(i, j int) bool { return all[i].MAC < all[j].MAC })
	return page(all, limit, offset), len(all), nil
}

func page[T any](all []T, limit, offset int) []T {
	if offset >= len(all) {
		return nil
	}
	end := min(offset+limit, len(all))
	return all[offset:end]
}

func (s *MemoryStore) taken(p Phone) error {
	mine := p.Devices()
	for i, d := range mine {
		if _, ok := s.devices[d]; !ok {
			return ErrNotFound
		}
		if slices.Contains(mine[:i], d) {
			return ErrDeviceTaken
		}
	}
	for _, o := range s.phones {
		if o.ID == p.ID {
			continue
		}
		if o.MAC == p.MAC {
			return ErrMACTaken
		}
		for _, d := range o.Devices() {
			if slices.Contains(mine, d) {
				return ErrDeviceTaken
			}
		}
	}
	return nil
}

func (s *MemoryStore) CreatePhone(_ context.Context, p Phone) (Phone, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	p.ID = strconv.Itoa(s.next)
	if err := s.taken(p); err != nil {
		s.next--
		return Phone{}, err
	}
	s.phones[p.ID] = clonePhone(p)
	return s.withDepartment(clonePhone(p)), nil
}

func (s *MemoryStore) UpdatePhone(_ context.Context, p Phone) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.phones[p.ID]
	if !ok {
		if !p.Version.IsZero() {
			return ErrPhoneChanged
		}
		return ErrNotFound
	}
	if !p.Version.IsZero() && !cur.UpdatedAt.Equal(p.Version) {
		return ErrPhoneChanged
	}
	if err := s.taken(p); err != nil {
		return err
	}
	if !p.UpdatedAt.After(cur.UpdatedAt) {
		p.UpdatedAt = cur.UpdatedAt.Add(time.Millisecond)
	}
	if p.MAC != cur.MAC {
		// Another phone, which has fetched nothing yet
		p.Replaced = cur.Replaced || cur.LastFetch != nil
		p.LastFetch, p.WaitingSince = nil, time.Time{}
	}
	s.phones[p.ID] = clonePhone(p)
	return nil
}

func (s *MemoryStore) DeletePhone(ctx context.Context, id string) error {
	return s.DeletePhoneVersion(ctx, Phone{ID: id})
}

func (s *MemoryStore) DeletePhoneVersion(_ context.Context, phone Phone) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.phones[phone.ID]
	if !ok {
		if !phone.Version.IsZero() {
			return ErrPhoneChanged
		}
		return ErrNotFound
	}
	if !phone.Version.IsZero() && !current.UpdatedAt.Equal(phone.Version) {
		return ErrPhoneChanged
	}
	delete(s.phones, phone.ID)
	return nil
}

func (s *MemoryStore) RecordPhoneFetch(_ context.Context, id string, last LastFetch, remember string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.phones[id]
	if !ok {
		return ErrNotFound
	}
	if remember != "" && !slices.Contains(p.KnownAddresses, remember) {
		p.KnownAddresses = append(slices.Clone(p.KnownAddresses), remember)
		if len(p.KnownAddresses) > maxKnownAddresses {
			p.KnownAddresses = p.KnownAddresses[len(p.KnownAddresses)-maxKnownAddresses:]
		}
	}
	switch {
	case last.Settles:
		p.WaitingSince, last.Settles = time.Time{}, false
	case p.LastFetch != nil:
		// The request may have read the phone before the fetch that took it
		last.Config = p.LastFetch.Config
	default:
		last.Config = ""
	}
	p.LastFetch, p.Replaced = &last, false
	if last.Certified {
		p.CertifiedMAC = p.MAC
	}
	s.phones[id] = p
	return nil
}

func (s *MemoryStore) SetWindow(_ context.Context, id string, until time.Time, address string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.phones[id]
	if !ok {
		return ErrNotFound
	}
	p.WindowUntil, p.WindowAddress = until, address
	s.phones[id] = p
	return nil
}

func (s *MemoryStore) SetWaiting(_ context.Context, id, config string, since time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.phones[id]
	if !ok {
		return ErrNotFound
	}
	if p.LastFetch != nil && p.LastFetch.Config == config {
		p.WaitingSince = since
		s.phones[id] = p
	}
	return nil
}

func (s *MemoryStore) NoteHosts(_ context.Context, id string, hosts []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.phones[id]
	if !ok {
		return ErrNotFound
	}
	if p.LastFetch != nil && len(p.LastFetch.Hosts) == 0 {
		last := *p.LastFetch
		last.Hosts = slices.Clone(hosts)
		p.LastFetch = &last
		s.phones[id] = p
	}
	return nil
}

func (s *MemoryStore) Fetched(context.Context) ([]FetchedPhone, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []FetchedPhone
	for _, p := range s.phones {
		if p.LastFetch == nil {
			continue
		}
		f := FetchedPhone{Phone: clonePhone(p)}
		for _, id := range p.Devices() {
			f.OverTLS = f.OverTLS || s.devices[id].Transport == TransportTLS
		}
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// maxKnownAddresses is how many addresses a phone keeps: a phone that
// moves often needs its window.
const maxKnownAddresses = 8

func (s *MemoryStore) Device(_ context.Context, id string) (Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.devices[id]
	if !ok {
		return Device{}, ErrNotFound
	}
	return d, nil
}

func (s *MemoryStore) RecordFetch(_ context.Context, f Fetch) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	f.ID = strconv.Itoa(s.next)
	s.fetches = append(s.fetches, f)
	max := s.MaxFetches
	if max <= 0 {
		max = 10000
	}
	if over := len(s.fetches) - max; over > 0 {
		s.fetches = slices.Delete(s.fetches, 0, over)
	}
	return nil
}

func (s *MemoryStore) Fetches(_ context.Context, f FetchFilter, limit, offset int) ([]Fetch, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var all []Fetch
	for i := len(s.fetches) - 1; i >= 0; i-- {
		x := s.fetches[i]
		if f.PhoneID != "" && x.PhoneID != f.PhoneID {
			continue
		}
		if !f.Since.IsZero() && x.At.Before(f.Since) {
			continue
		}
		if !f.AllDepartments && (x.DepartmentID == 0 || !slices.Contains(f.Departments, x.DepartmentID)) {
			continue
		}
		all = append(all, x)
	}
	return page(all, limit, offset), len(all), nil
}
