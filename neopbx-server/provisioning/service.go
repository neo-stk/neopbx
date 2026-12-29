package provisioning

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Settings are the server-wide provisioning settings.
type Settings struct {
	// BaseURL is the server's address as phones reach it, such as
	// https://pbx.example.com, without a path. Phone URLs start with it.
	BaseURL string
	// DefaultBaseURL is used while BaseURL is empty: the phones' own HTTPS
	// listener on the server's public host, when both are set. It is not
	// saved.
	DefaultBaseURL string
	// SIPHost is the name phones register to; "" takes BaseURL's host.
	SIPHost string
	// SIPPort and SIPTLSPort are the server's SIP ports.
	SIPPort, SIPTLSPort int
	// Transport is the transport of the device made for a new phone, TLS
	// by default. A phone's files take its device's transport, and SRTP
	// as the media settings set it for the device (#436).
	Transport string
	// TLSMinVersion is "1.2" or "1.3".
	TLSMinVersion string
	// RegisterSeconds is the registration's expiry.
	RegisterSeconds int
	// Language, TimeZone and Country are the defaults of every phone.
	Language, TimeZone, Country string
	NTPServers                  []string
	// FirstContact is FirstContactWindow or FirstContactOpen.
	FirstContact string
	// WindowSeconds is how long a phone's provisioning window stays open.
	WindowSeconds int
	// ClientCertificates is CertificatesVerify or CertificatesRequire.
	ClientCertificates string
	// ResyncMinutes makes every phone fetch its files at this interval,
	// 0 for never.
	ResyncMinutes int
	// PnP answers SIP PnP on the multicast group 224.0.1.75, on
	// PnPInterface ("" for the system's choice).
	PnP          bool
	PnPInterface string
	// KeyTransfer is what a BLF or speed dial key does during a call on
	// every phone without its own choice; "" leaves it to the phones.
	KeyTransfer string
	// SyslogOutside lets phones send their log to a server outside the
	// server's networks.
	SyslogOutside bool
	// FirmwareHosts are the hosts phones may load firmware from over https,
	// besides this server and their vendor's own (Vendor.FirmwareHosts).
	FirmwareHosts []string
	// Phonebook makes the phones that can load the server's phonebook
	// (phonebook.go). It is on for new servers; one from before keeps it off
	// until an admin turns it on (migration 0126).
	Phonebook bool
	// OwnHTTPS says that Base is this server's own HTTPS listener, so phones
	// meet its certificate when they fetch their files. Behind a reverse
	// proxy they meet the proxy's. It is not saved.
	OwnHTTPS bool
	// LocalNetworks are the networks the network settings name as local
	// (CIDR). They are not saved here.
	LocalNetworks []string
}

// The first-contact rules.
const (
	// FirstContactWindow serves a phone's files while its window is open,
	// and after that only to the addresses it used while it was open, or
	// to a phone that proves itself with its vendor's certificate.
	FirstContactWindow = "window"
	// FirstContactOpen serves a phone's files to whoever has its URL. The
	// MAC path keeps the window rule.
	FirstContactOpen = "open"
)

// The rules for device certificates.
const (
	// CertificatesVerify checks a certificate the phone sends, and lets a
	// phone without one through to the other rules.
	CertificatesVerify = "verify"
	// CertificatesRequire refuses a phone of a vendor with a known
	// authority unless it sends a valid certificate.
	CertificatesRequire = "require"
)

// DefaultSettings are the settings before an admin changes them.
func DefaultSettings() Settings {
	return Settings{
		SIPPort: 5060, SIPTLSPort: 5061, Transport: TransportTLS, TLSMinVersion: "1.2",
		RegisterSeconds: 600, Language: "en", Country: "DE",
		FirstContact: FirstContactWindow, WindowSeconds: 86400, ClientCertificates: CertificatesVerify,
		Phonebook: true,
	}
}

// Check names the first setting that does not read.
func (s Settings) Check() error {
	if s.BaseURL != "" {
		u, err := url.Parse(s.BaseURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
			return invalid("base_url", "is not an http or https address without a path")
		}
	}
	if s.SIPHost != "" {
		if err := checkHost("sip_host", s.SIPHost); err != nil {
			return err
		}
	}
	switch {
	case s.Transport != TransportUDP && s.Transport != TransportTCP && s.Transport != TransportTLS:
		return invalid("transport", "is not udp, tcp or tls")
	case s.TLSMinVersion != "1.2" && s.TLSMinVersion != "1.3":
		return invalid("tls_min_version", "is not 1.2 or 1.3")
	case s.FirstContact != FirstContactWindow && s.FirstContact != FirstContactOpen:
		return invalid("first_contact", "is not window or open")
	case s.ClientCertificates != CertificatesVerify && s.ClientCertificates != CertificatesRequire:
		return invalid("client_certificates", "is not verify or require")
	case s.WindowSeconds < 300 || s.WindowSeconds > 30*86400:
		return invalid("window_seconds", "is not between 300 and 2592000")
	case s.ResyncMinutes < 0 || s.ResyncMinutes > 43200:
		return invalid("resync_minutes", "is not between 0 and 43200")
	case !validKeyTransfer(s.KeyTransfer):
		return invalid("key_transfer", "is not blind or attended")
	}
	if err := checkFirmwareHosts(s.FirmwareHosts); err != nil {
		return err
	}
	if !pnpInterfacePattern.MatchString(s.PnPInterface) {
		return invalid("pnp_interface", "is not a network interface name")
	}
	return nil
}

// pnpInterfacePattern is a Linux interface name, or empty.
var pnpInterfacePattern = regexp.MustCompile(`^[A-Za-z0-9_.@-]{0,15}$`)

// Errors of the service.
var (
	ErrUnknownModel    = errors.New("provisioning: unknown model")
	ErrNoDevice        = errors.New("provisioning: the phone has no device")
	ErrDeviceDisabled  = errors.New("provisioning: the phone's device is disabled")
	ErrNoServerAddress = errors.New("provisioning: the server's address for phones is not set")
)

// Tokens makes the secret part of every phone's URL. A token is an HMAC
// of the phone's id and its token generation under a key derived from the
// server's secret, so the database holds no token: a copy of the database
// alone does not open any phone's files. A new generation, or a new
// server secret, makes every old URL useless.
type Tokens struct{ key []byte }

// NewTokens derives the token key from the server's secret.
func NewTokens(serverSecret string) Tokens {
	m := hmac.New(sha256.New, []byte(serverSecret))
	m.Write([]byte("neopbx provisioning tokens v1"))
	return Tokens{key: m.Sum(nil)}
}

// For is the token of a phone's generation: 43 characters of base64url,
// 256 bits.
func (t Tokens) For(phoneID string, generation int) string {
	m := hmac.New(sha256.New, t.key)
	m.Write([]byte(phoneID + "\x00" + strconv.Itoa(generation)))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Check compares a token in constant time.
func (t Tokens) Check(phoneID string, generation int, token string) bool {
	return hmac.Equal([]byte(t.For(phoneID, generation)), []byte(token))
}

// URLPrefix is the path every phone-facing URL starts with.
const URLPrefix = "/provisioning/"

// MACFolder is the folder of the MAC path, below URLPrefix.
const MACFolder = "mac"

// FolderURL is a phone's own folder: <base>/provisioning/<id>/<token>/.
func (s *Service) FolderURL(set Settings, ph Phone) (string, error) {
	set = s.hostsFor(set, ph)
	if set.Base() == "" {
		return "", ErrNoServerAddress
	}
	return strings.TrimSuffix(set.Base(), "/") + URLPrefix + url.PathEscape(ph.ID) + "/" + s.Tokens.For(ph.ID, ph.TokenGeneration) + "/", nil
}

// PhoneURL is the URL a phone is given: its folder in the form its vendor
// takes.
func (s *Service) PhoneURL(set Settings, ph Phone) (string, error) {
	folder, err := s.FolderURL(set, ph)
	if err != nil {
		return "", err
	}
	d, err := s.driverOf(ph.Model)
	if err != nil {
		return "", err
	}
	if f, ok := d.(phoneFileURL); ok {
		if url, ok := f.PhoneFileURL(folder, s.Catalog.Model(ph.Model), ph.MAC); ok {
			return url, nil
		}
	}
	return d.PhoneURL(folder), nil
}

// phoneFileURL is a driver whose phones, or some of its models, take the
// full URL of their own file and have no MAC macro NeoPBX can write in a
// URL: the URL names the phone's file itself. It says false for a model
// that takes the driver's PhoneURL.
type phoneFileURL interface {
	PhoneFileURL(folder string, m *Model, mac string) (string, bool)
}

// MACURL is the URL for DHCP option 66 and SIP PnP: phones append their
// file names and are known by their MAC address.
func (s *Service) MACURL(set Settings) (string, error) {
	if set.Base() == "" {
		return "", ErrNoServerAddress
	}
	return strings.TrimSuffix(set.Base(), "/") + URLPrefix + MACFolder + "/", nil
}

func (s *Service) driverOf(modelID string) (Driver, error) {
	m := s.Catalog.Model(modelID)
	if m == nil {
		return nil, ErrUnknownModel
	}
	d := s.Drivers[m.VendorID]
	if d == nil {
		return nil, ErrUnknownModel
	}
	return d, nil
}

// Base is the address phone URLs start with: BaseURL, else
// DefaultBaseURL.
func (set Settings) Base() string {
	if set.BaseURL != "" {
		return set.BaseURL
	}
	return set.DefaultBaseURL
}

// checkHandsets holds a phone's handsets to its model: a DECT base,
// handsets from 2 up to the number it pairs, each slot once, and no more
// lines than the base has accounts.
func checkHandsets(m *Model, ph Phone) error {
	if err := checkIPUI(m, ph); err != nil || len(ph.Handsets) == 0 {
		return err
	}
	if m.DECTHandsets == 0 {
		return invalid("handsets", "the %s is no DECT base", m.Name)
	}
	if 1+len(ph.Handsets) > m.Lines {
		return invalid("handsets", "the %s holds %d accounts", m.Name, m.Lines)
	}
	seen := map[int]bool{}
	for _, h := range ph.Handsets {
		if h.Slot < 2 || h.Slot > m.DECTHandsets || seen[h.Slot] {
			return invalid("handsets", "the %s has no handset %d, or it is listed twice", m.Name, h.Slot)
		}
		seen[h.Slot] = true
	}
	return nil
}

// checkIPUI holds the handsets' IPUIs to the model and to one handset each:
// of two with the same one the base registers the smaller number alone
// (Yealink, "Notes on Configuring IPUI").
func checkIPUI(m *Model, ph Phone) error {
	seen := map[string]bool{}
	for _, id := range append([]string{ph.IPUI}, ipuis(ph.Handsets)...) {
		switch {
		case id == "":
		case !m.HandsetIPUI:
			return invalid("handsets.ipui", "the %s does not take handsets in by their IPUI", m.Name)
		case !ipuiPattern.MatchString(id):
			return invalid("handsets.ipui", "is not 10 letters and digits")
		case seen[id]:
			return invalid("handsets.ipui_taken", "another handset has it")
		}
		seen[id] = true
	}
	return nil
}

// maxGone is how many handsets one file tells a manager to drop: their IPUIs
// have 512 characters (operation.handset.unregister_list).
const maxGone = 46

// goneHandsets are the handsets the last file told the phone to take in and
// that it does not have any more, the ones one file can name, and what the
// phone knows once it fetched this file: its handsets and the gone ones
// left for the next.
func (p *Phone) goneHandsets() (gone, known []string) {
	for _, id := range append([]string{p.IPUI}, ipuis(p.Handsets)...) {
		if id != "" {
			known = append(known, id)
		}
	}
	if p.LastFetch == nil {
		return nil, known
	}
	for _, id := range p.LastFetch.IPUIs {
		if !slices.Contains(known, id) {
			gone = append(gone, id)
		}
	}
	if len(gone) > maxGone {
		known = append(known, gone[maxGone:]...)
		gone = gone[:maxGone]
	}
	return gone, known
}

func ipuis(hs []Handset) []string {
	out := make([]string, len(hs))
	for i, h := range hs {
		out[i] = h.IPUI
	}
	return out
}

// handsetLines adds a line per DECT handset past the first, in slot
// order, with the SIP identity of the handset's device. A handset whose
// device is gone, turned off or now in another department than the
// base's (its extension moved) gets no line, so it rings for nobody and
// its password stays out of a file another department's admin manages.
// A handset registers and calls the way its own device's endpoint does,
// not the base's (#2574, #2602).
func (s *Service) handsetLines(ctx context.Context, set Settings, m *Model, ph Phone, department int64, p Profile) ([]Line, error) {
	lines := p.Lines
	hs := slices.Clone(ph.Handsets)
	slices.SortFunc(hs, func(a, b Handset) int { return a.Slot - b.Slot })
	for _, h := range hs {
		if h.Slot < 2 || h.Slot > m.DECTHandsets {
			return nil, invalid("handsets", "the %s has no handset %d", m.Name, h.Slot)
		}
		dev, err := s.Store.Device(ctx, h.DeviceID)
		if errors.Is(err, ErrNotFound) || err == nil && (!dev.Enabled || dev.DepartmentID != department) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if len(lines) == m.Lines {
			return nil, invalid("handsets", "the %s holds %d accounts", m.Name, m.Lines)
		}
		name, label := firstString(dev.Name, dev.Extension), s.idleLabel(dev, firstString(dev.Language, p.Language))
		lines = append(lines, Line{Label: label, DisplayName: name, User: dev.Username, Password: dev.Password,
			Extension: dev.Extension, VoicemailNumber: ph.Settings.VoicemailNumber, Handset: h.Slot, IPUI: h.IPUI,
			Media: set.handsetMedia(p, dev)})
	}
	return lines, nil
}

// handsetMedia is what a handset's device does where it differs from the
// base's profile, nil when it does the same.
func (set Settings) handsetMedia(p Profile, dev Device) *LineMedia {
	own := LineMedia{Transport: firstString(dev.Transport, p.Server.Transport), SRTP: firstString(dev.SRTP, p.Server.SRTP),
		Codecs: firstNonEmpty(dev.Codecs, p.Codecs)}
	own.Port = set.sipPort(own.Transport)
	if own.Transport == p.Server.Transport && own.SRTP == p.Server.SRTP && slices.Equal(own.Codecs, p.Codecs) {
		return nil
	}
	return &own
}

// sipPort is the server's port for a transport.
func (set Settings) sipPort(transport string) int {
	if transport == TransportTLS {
		return set.SIPTLSPort
	}
	return set.SIPPort
}

// Companies is what a Store that knows multi-company mode also does
// (#766): of the numbers, OtherCompany names those of extensions outside
// the company of the department.
type Companies interface {
	OtherCompany(ctx context.Context, department int64, numbers []string) (map[string]bool, error)
}

// companyKeys empties the blf and intercom keys to extensions of another
// company than the device's department, when the Store knows companies.
// The key keeps its place, so the others stay where they are.
func (s *Service) companyKeys(ctx context.Context, department int64, keys []Key) ([]Key, error) {
	c, ok := s.Store.(Companies)
	if !ok {
		return keys, nil
	}
	var numbers []string
	for _, k := range keys {
		if (k.Kind == KeyBLF || k.Kind == KeyIntercom) && k.Value != "" {
			numbers = append(numbers, k.Value)
		}
	}
	if len(numbers) == 0 {
		return keys, nil
	}
	other, err := c.OtherCompany(ctx, department, numbers)
	if err != nil || len(other) == 0 {
		return keys, err
	}
	out, _ := EmptyKeys(keys, func(number string) bool { return other[number] })
	return out, nil
}

// EmptyKeys empties the blf and intercom keys whose number gone reports,
// and names their positions. A key keeps its place, so the others stay
// where they are.
func EmptyKeys(keys []Key, gone func(number string) bool) ([]Key, []int) {
	out := slices.Clone(keys)
	positions := []int{}
	for i, k := range out {
		if (k.Kind == KeyBLF || k.Kind == KeyIntercom) && k.Value != "" && gone(k.Value) {
			out[i] = Key{Index: k.Index, Kind: KeyNone}
			positions = append(positions, k.Index)
		}
	}
	return out, positions
}

// EmptyCompanyKeys empties a phone's own keys to extensions of another
// company than its department, for a phone that changed its device, and
// names their positions (#2576). A phone without a department is in no
// company.
func (s *Service) EmptyCompanyKeys(ctx context.Context, ph *Phone) ([]int, error) {
	if ph.DepartmentID == 0 {
		return nil, nil
	}
	keys, err := s.companyKeys(ctx, ph.DepartmentID, ph.Keys)
	if err != nil {
		return nil, err
	}
	var positions []int
	for i, k := range keys {
		if k != ph.Keys[i] {
			positions = append(positions, k.Index)
		}
	}
	ph.Keys = keys
	return positions, nil
}

// sipHost is the host phones register to.
func (set Settings) sipHost() string {
	if set.SIPHost != "" {
		return set.SIPHost
	}
	if u, err := url.Parse(set.Base()); err == nil && u.Host != "" {
		return u.Hostname()
	}
	return ""
}

// Profile builds what a phone should do from the phone, its device and the
// settings.
func (s *Service) Profile(ctx context.Context, set Settings, ph Phone) (Profile, error) {
	m := s.Catalog.Model(ph.Model)
	if m == nil {
		return Profile{}, ErrUnknownModel
	}
	if ph.DeviceID == "" {
		return Profile{}, ErrNoDevice
	}
	dev, err := s.Store.Device(ctx, ph.DeviceID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Profile{}, ErrNoDevice
		}
		return Profile{}, err
	}
	if !dev.Enabled {
		return Profile{}, ErrDeviceDisabled
	}
	set = s.hostsFor(set, ph)
	host := set.sipHost()
	if host == "" {
		return Profile{}, ErrNoServerAddress
	}
	ps := ph.Settings
	// The phone does what its device's endpoint in Asterisk does (#436),
	// its codecs too (#2572)
	transport, srtp := dev.Transport, dev.SRTP
	if transport == "" {
		transport = set.Transport
	}
	if srtp == "" {
		srtp = SRTPOff
	}
	p := Profile{
		MAC: ph.MAC, Model: ph.Model,
		Lines: []Line{{
			Label: dev.Extension, DisplayName: dev.Name, User: dev.Username, Password: dev.Password,
			Extension: dev.Extension, VoicemailNumber: ps.VoicemailNumber, AutoAnswer: ps.AutoAnswer,
		}},
		Server: Server{Host: host, Port: set.sipPort(transport), Transport: transport, SRTP: srtp,
			TLSMinVersion: set.TLSMinVersion, RegisterSeconds: set.RegisterSeconds},
		Codecs:        firstNonEmpty(dev.Codecs, DefaultCodecs),
		TimeZone:      firstString(ps.TimeZone, set.TimeZone),
		NTPServers:    firstNonEmpty(ps.NTPServers, set.NTPServers),
		Language:      firstString(ps.Language, dev.Language, set.Language),
		Country:       firstString(ps.Country, dev.Country, set.Country),
		AdminPassword: ph.AdminPasswordOn(m),
		Keys:          ph.Keys,
		Network:       Network{VLANID: ps.VLANID, VLANPriority: ps.VLANPriority, LLDP: true},
		ResyncMinutes: set.ResyncMinutes,
		KeyTransfer:   firstString(ps.KeyTransfer, set.KeyTransfer),
		DoorCode:      dev.DoorCode,
		DNDOn:         dev.DNDOn,
		DNDOff:        dev.DNDOff,
	}
	if p.Lines[0].DisplayName == "" {
		p.Lines[0].DisplayName = dev.Extension
	}
	if m.DECTHandsets > 0 {
		p.Lines[0].Handset, p.Lines[0].IPUI = 1, ph.IPUI
		if m.HandsetIPUI {
			p.GoneIPUIs, _ = ph.goneHandsets()
		}
		if p.Lines, err = s.handsetLines(ctx, set, m, ph, dev.DepartmentID, p); err != nil {
			return Profile{}, err
		}
	}
	// The device's keys (presence's device_keys, which the device's own
	// person may change) win over the phone's own when it has any (#293).
	// The phone's own are not the person's who is logged in at it.
	if len(dev.Keys) > 0 || dev.Shared != nil && dev.Shared.Person {
		p.Keys = FitKeys(dev.Keys, m, len(p.Lines))
	}
	if sh := dev.Shared; sh != nil {
		p.Shared = true
		p.Lines[0].Label = s.idleLabel(dev, p.Language)
		key := Key{Kind: KeySpeedDial, Value: sh.Code}
		if s.Text != nil {
			key.Label = s.Text(p.Language, "server.provisioning.shared_login", nil)
			if sh.Person {
				key.Label = s.Text(p.Language, "server.provisioning.shared_logout", nil)
			}
		}
		p.Keys = FitKeys(withLoginKey(p.Keys, m, len(p.Lines), key), m, len(p.Lines))
	}
	if p.Keys, err = s.companyKeys(ctx, dev.DepartmentID, p.Keys); err != nil {
		return Profile{}, err
	}
	if ps.LLDP != nil {
		p.Network.LLDP = *ps.LLDP
	}
	if ps.ResyncMinutes != nil {
		p.ResyncMinutes = *ps.ResyncMinutes
	}
	if pb := ps.Phonebook; pb != nil {
		p.Phonebook = &Phonebook{Name: pb.Name, URL: pb.URL, RefreshSeconds: pb.RefreshSeconds}
	}
	// The firmware rule: a phone that already runs the version gets no
	// image to compare
	if fw := ps.Firmware; fw != nil && (ph.LastFetch == nil || fw.Version == "" || ph.LastFetch.Firmware != fw.Version) {
		p.Firmware = &Firmware{URL: fw.URL, Version: fw.Version}
	}
	if sl := ps.Syslog; sl != nil {
		p.Syslog = &Syslog{Host: sl.Host, Port: sl.Port, Transport: sl.Transport, Level: sl.Level}
		if p.Syslog.Port == 0 {
			p.Syslog.Port = 514
		}
		if p.Syslog.Transport == "" {
			p.Syslog.Transport = TransportUDP
		}
	}
	for _, g := range ps.Paging {
		p.Paging = append(p.Paging, PagingGroup{Address: g.Address, Label: g.Label})
	}
	s.targets(ctx, set, m, &p, ps)
	if p.Phonebook == nil {
		if p.Phonebook, err = s.phonebook(ctx, set, ph, m, dev, p.Language); err != nil {
			return Profile{}, err
		}
	}
	if set.Base() != "" {
		if p.ProvisioningURL, err = s.PhoneURL(set, ph); err != nil {
			return Profile{}, err
		}
	}
	if err := p.Validate(); err != nil {
		return Profile{}, err
	}
	return p, nil
}

// idleLabel is what a line shows: its extension, on a shared phone nobody
// is logged in at with the words that say so.
func (s *Service) idleLabel(dev Device, lang string) string {
	if dev.Shared == nil || dev.Shared.Person || s.Text == nil {
		return dev.Extension
	}
	return s.Text(lang, "server.provisioning.shared_idle", map[string]any{"number": dev.Extension})
}

// withLoginKey puts the key that logs a person in or out on a shared
// phone's first key that is no line key; the keys from there on move up by
// one. A phone whose only key is its line's has none, and is logged in with
// the dial code.
func withLoginKey(keys []Key, m *Model, lines int, login Key) []Key {
	kinds := map[int]KeyKind{}
	for _, k := range keys {
		kinds[k.Index] = k.Kind
	}
	at := 1
	for at <= lines {
		if kind, ok := kinds[at]; ok && kind != KeyLine {
			break
		}
		at++
	}
	if login.Value == "" || at > m.LineKeys {
		return keys
	}
	out := make([]Key, 0, len(keys)+1)
	for _, k := range keys {
		if k.Index >= at {
			k.Index++
		}
		out = append(out, k)
	}
	login.Index = at
	return append(out, login)
}

// RenderedFile is a file as the API previews it.
type RenderedFile struct {
	Name     string   `json:"name"`
	Content  string   `json:"content"`
	Warnings []string `json:"warnings"`
	// Coded are the warnings with a code, by their sentence in Warnings.
	Coded map[string]Warning `json:"-"`
}

// FitKeys keeps the keys a model can carry: keys past the model's
// capacity are left out, and a key the profile cannot write (a line the
// phone does not have, a value that is not a number) becomes an empty
// key, so one odd key does not stop the phone's whole file.
func FitKeys(keys []Key, m *Model, lines int) []Key {
	out := make([]Key, 0, len(keys))
	for _, k := range keys {
		if k.Index < 1 || k.Index > m.KeyCapacity() {
			continue
		}
		if len(k.Label) > 32 {
			k.Label = strings.TrimSpace(truncateUTF8(k.Label, 32))
		}
		probe := Profile{Lines: make([]Line, lines), Keys: []Key{k}}
		if probe.validateKeys() != nil {
			k = Key{Index: k.Index, Kind: KeyNone}
		}
		out = append(out, k)
	}
	return out
}

// truncateUTF8 cuts s to at most n bytes without splitting a character.
func truncateUTF8(s string, n int) string {
	for len(s) > n {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	return s
}

// Preview renders every file of a phone with its passwords and the token
// of its URL replaced.
func (s *Service) Preview(ctx context.Context, set Settings, ph Phone) ([]RenderedFile, error) {
	return s.PreviewFor(ctx, set, ph, nil)
}

// Reader is who reads a preview.
type Reader struct {
	// Hidden reports the numbers of extensions they may not see.
	Hidden func(number string) bool
	// Devices reports whether they may read the devices of a department,
	// and so the keys people there have.
	Devices func(department int64) bool
}

// PreviewFor is Preview for a reader who may not see every extension: a
// blf or intercom key to one is shown as an empty key, without its number
// and label (#1052), and so is every key of a person logged in at a shared
// phone whose own devices the reader may not see. A nil reader sees
// everything.
func (s *Service) PreviewFor(ctx context.Context, set Settings, ph Phone, reader *Reader) ([]RenderedFile, error) {
	p, err := s.Profile(ctx, set, ph)
	if err != nil {
		return nil, err
	}
	if reader != nil {
		p.Keys, p.Lines = slices.Clone(p.Keys), slices.Clone(p.Lines)
		for i, k := range p.Keys {
			if (k.Kind == KeyBLF || k.Kind == KeyIntercom) && k.Value != "" && reader.Hidden(k.Value) {
				p.Keys[i] = Key{Index: k.Index, Kind: KeyNone}
			}
		}
		for _, id := range ph.Devices() {
			dev, err := s.Store.Device(ctx, id)
			if errors.Is(err, ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			sh := dev.Shared
			if sh == nil || !sh.Person || reader.Devices(sh.PersonDepartment) {
				continue
			}
			for i, k := range p.Keys {
				if id == ph.DeviceID && k.Value != sh.Code {
					p.Keys[i] = Key{Index: k.Index, Kind: KeyNone}
				}
			}
			for i, l := range p.Lines {
				if l.User == dev.Username && reader.Hidden(dev.Extension) {
					p.Lines[i].Label, p.Lines[i].DisplayName, p.Lines[i].Extension = "", redactedPassword, ""
				}
			}
		}
	}
	d, err := s.driverOf(ph.Model)
	if err != nil {
		return nil, err
	}
	// The token opens the phone's files, so the preview hides it like the
	// passwords; the phone's URL is read through the audited route
	token := s.Tokens.For(ph.ID, ph.TokenGeneration)
	p.ProvisioningURL = strings.Replace(p.ProvisioningURL, "/"+token+"/", "/"+redactedPassword+"/", 1)
	if p.Phonebook != nil {
		pb := *p.Phonebook
		pb.URL = strings.Replace(pb.URL, "/"+token+"/", "/"+redactedPassword+"/", 1)
		p.Phonebook = &pb
	}
	m := s.Catalog.Model(ph.Model)
	trust := s.phoneTrust(set, ph, p.overTLS())
	if trust != nil {
		trust.URL = strings.Replace(trust.URL, "/"+token+"/", "/"+redactedPassword+"/", 1)
	}
	var out []RenderedFile
	for _, spec := range d.Files(m, ph.MAC) {
		r, err := d.Render(spec, RenderInput{Profile: &p, Model: m, MAC: ph.MAC, Redacted: true, Trust: trust})
		if err != nil {
			return nil, err
		}
		w := r.Warnings
		if w == nil {
			w = []string{}
		}
		out = append(out, RenderedFile{Name: spec.Name, Content: string(r.Body), Warnings: w, Coded: r.Coded})
	}
	if way := AuthorityWay(m); trust.Given() && (way == AuthorityByURL || way == AuthorityByHand) {
		// What the phone loads, or a person loads on it
		out = append(out, RenderedFile{Name: AuthorityFile, Content: string(trust.file()), Warnings: []string{}})
	}
	return out, nil
}

// ListWarnings are the warnings an admin acts on, for the list of phones:
// calls that sound wrong or fail (WarnNoTones, WarnNoCodec), and a server
// the phone does not check or refuses (PhoneTrust), each once. A
// phone whose files cannot be written yet (no device, a disabled one) has
// none.
func (s *Service) ListWarnings(ctx context.Context, set Settings, ph Phone) []Warning {
	// None of them is about the log server, whose name is not looked up here
	ph.Settings.Syslog = nil
	files, err := s.PreviewFor(ctx, set, ph, nil)
	if err != nil {
		return nil
	}
	found := map[string]Warning{}
	for _, f := range files {
		for _, w := range f.Coded {
			found[w.Code] = w
		}
	}
	var out []Warning
	for _, code := range []string{WarnNoCodec, WarnNoTones, WarnServerUnchecked, WarnAuthorityByHand, WarnAuthorityMissing, WarnAuthorityOnePlace, WarnCertificateName} {
		if w, ok := found[code]; ok {
			out = append(out, w)
		}
	}
	return out
}

// CheckPhone checks a phone against its model before it is stored: the
// keys must fit and be valid. It renders the files with a stand-in for
// what the device and the settings add, so a key that the model cannot
// carry fails here and not when the phone fetches its files.
func (s *Service) CheckPhone(ph Phone) error {
	m := s.Catalog.Model(ph.Model)
	if m == nil {
		return ErrUnknownModel
	}
	if _, ok := NormalizeMAC(ph.MAC); !ok {
		return invalid("mac", "is not a MAC address")
	}
	if err := checkHandsets(m, ph); err != nil {
		return err
	}
	ps := ph.Settings
	p := Profile{
		MAC: ph.MAC, Model: ph.Model,
		Lines:  []Line{{User: "dev-check", Password: "check", VoicemailNumber: ps.VoicemailNumber, AutoAnswer: ps.AutoAnswer}},
		Server: Server{Host: "pbx.invalid", Port: 5061, Transport: TransportTLS, SRTP: SRTPOff, TLSMinVersion: "1.2", RegisterSeconds: 600},
		Codecs: DefaultCodecs, TimeZone: ps.TimeZone, NTPServers: ps.NTPServers,
		Language: ps.Language, Country: ps.Country, Keys: ph.Keys,
		Network: Network{VLANID: ps.VLANID, VLANPriority: ps.VLANPriority}, KeyTransfer: ps.KeyTransfer,
	}
	if pb := ps.Phonebook; pb != nil {
		p.Phonebook = &Phonebook{Name: pb.Name, URL: pb.URL, RefreshSeconds: pb.RefreshSeconds}
	}
	if fw := ps.Firmware; fw != nil {
		p.Firmware = &Firmware{URL: fw.URL, Version: fw.Version}
	}
	if sl := ps.Syslog; sl != nil {
		p.Syslog = &Syslog{Host: sl.Host, Port: sl.Port, Transport: sl.Transport, Level: sl.Level}
		if p.Syslog.Port == 0 {
			p.Syslog.Port = 514
		}
		if p.Syslog.Transport == "" {
			p.Syslog.Transport = TransportUDP
		}
	}
	for _, g := range ps.Paging {
		p.Paging = append(p.Paging, PagingGroup{Address: g.Address, Label: g.Label})
	}
	if ps.ResyncMinutes != nil {
		p.ResyncMinutes = *ps.ResyncMinutes
	}
	if err := p.Validate(); err != nil {
		return err
	}
	d, err := s.driverOf(ph.Model)
	if err != nil {
		return err
	}
	for _, spec := range d.Files(m, ph.MAC) {
		if _, err := d.Render(spec, RenderInput{Profile: &p, Model: m, MAC: ph.MAC}); err != nil {
			return err
		}
	}
	return nil
}

// AdminPasswordOn is the phone's admin password as a phone of the model
// takes it: Mitel's phones and Snom's C520 and C620 take up to 15
// characters, so theirs is the start of the saved one.
func (p Phone) AdminPasswordOn(m *Model) string {
	const short = 15
	if m != nil && (m.VendorID == "mitel" || snomVtech(m)) && len(p.AdminPassword) > short {
		return p.AdminPassword[:short]
	}
	return p.AdminPassword
}

// NewAdminPassword makes a phone's admin password: 20 letters and digits.
// The file and the console show what the phone takes of it
// (Phone.AdminPasswordOn).
func NewAdminPassword() (string, error) {
	const alphabet = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	// Bytes at or above the last whole multiple of the alphabet are
	// drawn again, so every character is equally likely
	limit := 256 - 256%len(alphabet)
	out := make([]byte, 0, 20)
	buf := make([]byte, 32)
	for len(out) < 20 {
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		for _, c := range buf {
			if int(c) < limit && len(out) < 20 {
				out = append(out, alphabet[int(c)%len(alphabet)])
			}
		}
	}
	return string(out), nil
}

func firstString(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func firstNonEmpty(a, b []string) []string {
	if len(a) > 0 {
		return a
	}
	return b
}

// OpenWindow opens a phone's provisioning window for the settings'
// duration from now, for any address.
func (s *Service) OpenWindow(set Settings, ph *Phone) {
	ph.WindowUntil = s.now().Add(time.Duration(set.WindowSeconds) * time.Second)
	ph.WindowAddress = ""
}

// ShortWindow is how long a resync or reboot opens a phone's window: long
// enough for the fetch the NOTIFY starts, also after a reboot (#246).
const ShortWindow = 10 * time.Minute

// windowOpen reports whether the phone's window lets a request from addr
// in: it is open, and it is not bound to another address.
func (s *Service) windowOpen(ph *Phone, addr string) bool {
	if !s.now().Before(ph.WindowUntil) {
		return false
	}
	return ph.WindowAddress == "" || ph.WindowAddress == addressKey(addr)
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// String helps logs.
func (p Phone) String() string {
	return fmt.Sprintf("phone %s (%s, %s)", p.ID, FormatMAC(p.MAC), p.Model)
}

// FirmwareNeeded is the oldest firmware the phone needs when its newest
// request named an older one, "" otherwise. A phone whose firmware cannot
// speak TLS 1.2 with the listener's cipher suites never gets a file over
// HTTPS, so the newest line of the fetch log counts, refused or not (a
// request over plain HTTP still names the firmware).
func (s *Service) FirmwareNeeded(ctx context.Context, ph Phone) (string, error) {
	m := s.Catalog.Model(ph.Model)
	if m == nil || m.MinFirmware == "" {
		return "", nil
	}
	fw := ""
	if ph.LastFetch != nil {
		fw = ph.LastFetch.Firmware
	}
	lines, _, err := s.Store.Fetches(ctx, FetchFilter{PhoneID: ph.ID, AllDepartments: true}, 1, 0)
	if err != nil {
		return "", err
	}
	if len(lines) > 0 {
		if d := s.Drivers[m.VendorID]; d != nil {
			if ua, ok := d.ParseUserAgent(lines[0].UserAgent); ok && m.NamesItself(ua.Model) {
				fw = ua.Firmware
			}
		}
	}
	if m.FirmwareTooOld(fw) {
		return m.MinFirmware, nil
	}
	if fw == "" {
		// No request named a firmware: a firmware too old for the
		// listener fails in the handshake and leaves a tls_refused line
		// with nothing but its address (#1085)
		refused, err := s.refusedHandshake(ctx, ph)
		if err != nil {
			return "", err
		}
		if refused {
			return m.MinFirmware, nil
		}
	}
	return "", nil
}

// refusedHandshake reports whether a tls_refused line came, since the
// phone was added, from an address the server itself knows for the phone:
// one it fetched from, the address its short window is bound to, or a host
// its device is registered from. The client's own words (it sent none
// before the handshake failed) play no part, so a stranger's failed
// handshake names no phone unless it comes from the phone's address.
func (s *Service) refusedHandshake(ctx context.Context, ph Phone) (bool, error) {
	addrs := map[string]bool{}
	for _, a := range ph.KnownAddresses {
		addrs[addressKey(a)] = true
	}
	if ph.WindowAddress != "" {
		addrs[addressKey(ph.WindowAddress)] = true
	}
	if ph.LastFetch != nil && ph.LastFetch.Address != "" {
		addrs[addressKey(ph.LastFetch.Address)] = true
	}
	if s.Contacts != nil && ph.DeviceID != "" {
		if dev, err := s.Store.Device(ctx, ph.DeviceID); err == nil {
			if hosts, err := s.Contacts.ContactHosts(ctx, dev.Username); err == nil {
				for _, h := range hosts {
					if net.ParseIP(h) != nil {
						addrs[addressKey(h)] = true
					}
				}
			}
		}
	}
	if len(addrs) == 0 {
		return false, nil
	}
	lines, _, err := s.Store.Fetches(ctx, FetchFilter{AllDepartments: true, Since: ph.CreatedAt}, 200, 0)
	if err != nil {
		return false, err
	}
	for _, f := range lines {
		if f.Reason == ReasonTLSRefused && addrs[addressKey(f.Address)] {
			return true, nil
		}
	}
	return false, nil
}
