package provisioning

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/cleantext"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Service is the provisioning engine as the server runs it.
type Service struct {
	Store   Store
	Catalog *Catalog
	Drivers Drivers
	Tokens  Tokens
	// Settings reads the current settings.
	Settings func(ctx context.Context) (Settings, error)
	// Guard limits the requests per address; NewService makes one.
	Guard *Guard
	// books limits how often each phone loads its phonebook
	books *Guard
	// taken are the files of its configuration each DECT base took (took)
	takenMu sync.Mutex
	taken   map[string]map[string]string
	// bookLoads are the phones' last loads in the logs (logPhonebook)
	bookLoadsMu sync.Mutex
	bookLoads   map[string]bookLoad
	// Notifier sends SIP NOTIFY to a phone; nil without Asterisk.
	Notifier Notifier
	// Redirector returns the client of a redirect service, nil when its
	// account is not set up.
	Redirector func(ctx context.Context, service string) (Redirector, error)
	// PnP answers SIP PnP and lists the phones that asked.
	PnP *PnP
	// Trust is what checks the certificate the server uses now; nil counts
	// as one from a public authority.
	Trust func() certs.Trust
	// Audit writes an audit entry for a fetch; nil writes none.
	Audit func(ctx context.Context, e AuditEvent)
	// Contacts finds the addresses a device is registered from, for the
	// short window of a resync; nil without Asterisk.
	Contacts ContactLocator
	Now      func() time.Time
	// Text translates what a shared phone shows (console/i18n.Bundle.T);
	// nil keeps the numbers alone.
	Text func(lang, key string, vars map[string]any) string

	// names looks up the log servers of the phones' files
	names resolverCache

	// proxySeen is the last time, in Unix milliseconds, a phone's request
	// came through an untrusted proxy; 0 for never.
	proxySeen atomic.Int64
	// handshakes holds when each address last got a tls_refused line, so
	// a client that retries gets one line a minute
	handshakesMu sync.Mutex
	handshakes   map[string]time.Time
	// handshakeWindow is the start of the minute the counts below are of
	handshakeWindow                  time.Time
	handshakeLines, handshakeDropped int
}

// UntrustedProxySeen is the last time a phone's request came through a
// proxy the server does not trust, zero for never since the start. The
// settings route warns with it (#248).
func (s *Service) UntrustedProxySeen() time.Time {
	if ms := s.proxySeen.Load(); ms != 0 {
		return time.UnixMilli(ms).UTC()
	}
	return time.Time{}
}

// AuditEvent is a fetch as the audit log keeps it.
type AuditEvent struct {
	// Action is "phone.config_fetched", "phone.config_refused" or
	// "provisioning.address_locked".
	Action       string
	PhoneID      string
	DepartmentID int64
	Address      string
	Details      map[string]any
}

// NewService makes the service with the catalog and the drivers.
func NewService(store Store, tokens Tokens, settings func(ctx context.Context) (Settings, error)) (*Service, error) {
	c, err := LoadCatalog()
	if err != nil {
		return nil, err
	}
	d, err := NewDrivers(c)
	if err != nil {
		return nil, err
	}
	svc := &Service{Store: store, Catalog: c, Drivers: d, Tokens: tokens, Settings: settings, Guard: NewGuard(), books: &Guard{MaxRequests: phonebooksPerMinute}}
	svc.names.now = svc.now
	svc.PnP = &PnP{Inside: func(ctx context.Context, ip netip.Addr) bool {
		set, err := svc.Settings(ctx)
		return err == nil && set.insideNetwork(ip)
	}, URL: func(ctx context.Context) string {
		set, err := svc.Settings(ctx)
		if err != nil {
			return ""
		}
		u, _ := svc.MACURL(set)
		return u
	}}
	return svc, nil
}

// PhoneRequest is a phone's request as the route reads it.
type PhoneRequest struct {
	// PhoneID and Token are the two folders of a phone's own URL; both
	// are empty on the MAC path.
	PhoneID, Token string
	File           string
	// Address is the client's address under NEOPBX_TRUST_PROXY.
	Address string
	// Secure says the request came over HTTPS, directly or through a
	// trusted proxy.
	Secure    bool
	TLS       *tls.ConnectionState
	UserAgent string
	// Proxied says the request came through a proxy the server does not
	// trust (NEOPBX_TRUST_PROXY): Address is the proxy's, shared by every
	// phone behind it, so the address rules fail closed (#248).
	Proxied bool
}

// RequestOf reads a phone's request on the routes
// GET /provisioning/{id}/{token}/{file}, the same with POST for the phonebook,
// and GET /provisioning/mac/{file}.
// address and secure come from the server's view of the client, which
// counts a trusted proxy. On the phones' own listeners (PhoneOnly) they
// are the socket's address and the connection's TLS instead: phones reach
// those directly, so a forwarding header there is only the sender's claim
// and is not read. A loopback peer still counts as a proxy there (a TLS
// passthrough on the same machine).
func RequestOf(r *http.Request, address string, secure bool) PhoneRequest {
	proxied := false
	if direct(r) {
		address, secure = socketAddress(r), r.TLS != nil
		ip := net.ParseIP(address)
		proxied = ip != nil && ip.IsLoopback()
	} else {
		proxied = UntrustedProxy(r, address)
	}
	return PhoneRequest{
		PhoneID: r.PathValue("id"), Token: r.PathValue("token"), File: r.PathValue("file"),
		Address: address, Secure: secure, TLS: r.TLS, UserAgent: r.UserAgent(),
		Proxied: proxied,
	}
}

// UntrustedProxy reports whether a request came through a proxy whose
// word the server does not take: the client's address is the socket's,
// and the request carries a proxy's forwarding header or comes from the
// loopback address (a proxy on the same machine; phones never run there).
func UntrustedProxy(r *http.Request, clientAddress string) bool {
	socket := socketAddress(r)
	if clientAddress != socket {
		return false
	}
	for _, h := range forwardingHeaders {
		if r.Header.Get(h) != "" {
			return true
		}
	}
	ip := net.ParseIP(socket)
	return ip != nil && ip.IsLoopback()
}

// socketAddress is the address of the connection, without the port.
func socketAddress(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// Fetch reasons: why a request got what it got.
const (
	ReasonConfig       = "config"
	ReasonPhonebook    = "phonebook"
	ReasonAuthority    = "authority"
	ReasonBootstrap    = "bootstrap"
	ReasonPlaceholder  = "placeholder"
	ReasonLocked       = "address_locked"
	ReasonRateLimited  = "rate_limited"
	ReasonUnknownPhone = "unknown_phone"
	ReasonToken        = "wrong_token"
	ReasonUnknownFile  = "unknown_file"
	ReasonUserAgent    = "user_agent_mismatch"
	ReasonMAC          = "mac_mismatch"
	ReasonCertInvalid  = "certificate_invalid"
	ReasonCertRequired = "certificate_required"
	ReasonNeedsHTTPS   = "needs_https"
	ReasonFirstContact = "first_contact"
	ReasonNotReady     = "not_ready"
	// ReasonIdentity: outside an open window, the phone identified itself
	// differently from its last fetch (decision P98)
	ReasonIdentity = "identity_changed"
	// ReasonWindowClosed: on the MAC path, a phone at an address it is known
	// at whose window is closed: it waits until a person opens it
	ReasonWindowClosed = "window_closed"
	ReasonProxy        = "untrusted_proxy"
	ReasonError        = "error"
	// ReasonTLSRefused: the connection ended before its TLS handshake
	// did, a firmware without TLS 1.2 or the listener's cipher suites, or
	// a phone that does not trust the server's certificate
	ReasonTLSRefused = "tls_refused"
)

// refusal is the one answer every refused request gets, so an unknown
// phone, a wrong token, a wrong MAC and a refused address look alike.
const refusal = "404 page not found\n"

// outcome is what the handler decided.
type outcome struct {
	status int
	reason string
	body   []byte
	ctype  string
	phone  *Phone
	mac    string
	cert   string
	// certSubject and certSHA256 name a certificate that did not prove the
	// phone, for the audit log
	certSubject, certSHA256 string
	failure                 bool
	retry                   time.Duration
	firmware                string
	// identityChanged marks a request whose identification differs from
	// the phone's last fetch
	identityChanged bool
	// quiet leaves the request out of the fetch log: a blocked address
	// gets one line per lockout or minute, not one per request
	quiet bool
	// unaudited leaves a request out of the audit log that says nothing new
	unaudited bool
	// got notes that the phone has the file. A HEAD or a connection that
	// breaks calls it not.
	got func()
}

// ServePhone answers a phone. Every request, served or refused, goes into
// the fetch log; requests that name a known phone also into the audit log.
func (s *Service) ServePhone(w http.ResponseWriter, r *http.Request, req PhoneRequest) {
	ctx := r.Context()
	// Read, compared and stored as the same text
	req.UserAgent = userAgentText(req.UserAgent)
	o := s.decide(ctx, req)
	if req.Proxied {
		s.proxySeen.Store(s.now().UnixMilli())
	}
	// Behind an untrusted proxy every phone shares the proxy's address:
	// counting refusals there would lock every phone out
	if o.failure && !req.Proxied && s.Guard.Fail(req.Address) {
		logging.Logf("provisioning", "WARN: %s is locked out after too many refused requests", req.Address)
		s.audit(ctx, AuditEvent{Action: "provisioning.address_locked", Address: req.Address,
			Details: map[string]any{"minutes": int(s.Guard.Lockout / time.Minute)}})
	}
	f := Fetch{At: s.now().UTC(), MAC: o.mac, Address: req.Address, UserAgent: req.UserAgent,
		File: cleantext.Cut(req.File, 128), Status: o.status, Reason: o.reason, Secure: req.Secure, Certificate: o.cert, Result: "refused",
		IdentityChanged: o.identityChanged}
	if o.status == http.StatusOK {
		f.Result = "served"
	}
	if o.phone != nil {
		f.PhoneID, f.DepartmentID = o.phone.ID, o.phone.DepartmentID
	}
	if !o.quiet {
		if err := s.Store.RecordFetch(ctx, f); err != nil {
			logging.Logf("provisioning", "ERROR: record a fetch: %v", err)
		}
	}
	if o.phone != nil && o.reason != ReasonPlaceholder && !o.quiet && !o.unaudited {
		action := "phone.config_fetched"
		if f.Result != "served" {
			action = "phone.config_refused"
		}
		details := map[string]any{"file": f.File, "reason": o.reason, "certificate": o.cert, "user_agent": f.UserAgent}
		if o.certSHA256 != "" {
			details["certificate_subject"], details["certificate_sha256"] = o.certSubject, o.certSHA256
		}
		s.audit(ctx, AuditEvent{Action: action, PhoneID: o.phone.ID, DepartmentID: o.phone.DepartmentID, Address: req.Address, Details: details})
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	// A phone needs none of the console's cookies, and one it sent back would
	// have its POST taken for a browser's
	h.Del("Set-Cookie")
	switch o.status {
	case http.StatusOK:
		h.Set("Content-Type", o.ctype)
		h.Set("Content-Length", strconv.Itoa(len(o.body)))
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			deliver(w, o.body, o.got)
		}
	case http.StatusTooManyRequests:
		h.Set("Content-Type", "text/plain; charset=utf-8")
		h.Set("Retry-After", strconv.Itoa(max(1, int((o.retry+time.Second-1)/time.Second))))
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte("429 too many requests\n"))
	case http.StatusServiceUnavailable:
		h.Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("503 service unavailable\n"))
	default:
		h.Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(refusal))
	}
}

// deliver writes a file and calls got once all of it went out but the last
// byte: the phone's next request then finds what this one left, and a
// connection that broke before leaves nothing.
func deliver(w http.ResponseWriter, body []byte, got func()) {
	last := max(len(body)-1, 0)
	if _, err := w.Write(body[:last]); err != nil {
		return
	}
	if got != nil {
		got()
	}
	_, _ = w.Write(body[last:])
}

func (s *Service) audit(ctx context.Context, e AuditEvent) {
	if s.Audit != nil {
		s.Audit(ctx, e)
	}
}

// userAgentText is a User-Agent header as the server keeps it.
func userAgentText(header string) string { return cleantext.Cut(header, 256) }

func refuse(reason string, failure bool) outcome {
	return outcome{status: http.StatusNotFound, reason: reason, failure: failure, cert: CertNone}
}

func (s *Service) decide(ctx context.Context, req PhoneRequest) outcome {
	if locked, first := s.Guard.Locked(req.Address); locked {
		o := refuse(ReasonLocked, false)
		o.quiet = !first
		return o
	}
	if ok, retry, first := s.Guard.Allow(req.Address); !ok {
		return outcome{status: http.StatusTooManyRequests, reason: ReasonRateLimited, retry: retry, cert: CertNone, quiet: !first}
	}
	set, err := s.Settings(ctx)
	if err != nil {
		logging.Logf("provisioning", "ERROR: read the settings: %v", err)
		return outcome{status: http.StatusServiceUnavailable, reason: ReasonError, cert: CertNone}
	}
	if req.PhoneID == "" {
		return s.decideMAC(ctx, set, req)
	}
	return s.decideOwn(ctx, set, req)
}

// decideOwn answers a request on a phone's own URL.
func (s *Service) decideOwn(ctx context.Context, set Settings, req PhoneRequest) outcome {
	ph, err := s.Store.Phone(ctx, req.PhoneID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		logging.Logf("provisioning", "ERROR: read phone %s: %v", req.PhoneID, err)
		return outcome{status: http.StatusServiceUnavailable, reason: ReasonError, cert: CertNone}
	}
	if err != nil {
		// The same work as a known phone, so the time does not tell
		s.Tokens.Check(req.PhoneID, 0, req.Token)
		return refuse(ReasonUnknownPhone, true)
	}
	if !s.Tokens.Check(ph.ID, ph.TokenGeneration, req.Token) {
		o := refuse(ReasonToken, true)
		o.phone = &ph
		return o
	}
	m := s.Catalog.Model(ph.Model)
	d := s.Drivers[m.VendorID]
	var spec *FileSpec
	for _, f := range d.Files(m, ph.MAC) {
		if strings.EqualFold(f.Name, req.File) {
			spec = &f
			break
		}
	}
	if spec == nil && phonebookName.MatchString(req.File) {
		return s.logPhonebook(req, s.decidePhonebook(ctx, set, req, d, m, &ph))
	}
	if spec == nil && isAuthorityFile(req.File) {
		return s.decideAuthority(ctx, set, req, m, &ph)
	}
	if spec == nil {
		// The token is right: a name the phone probes on its way, such as
		// a Yealink boot file, is no attack
		o := refuse(ReasonUnknownFile, false)
		o.phone, o.mac = &ph, ph.MAC
		return o
	}
	o := s.checkPhone(set, req, d, m, &ph, *spec, false)
	if o.status != 0 {
		return o
	}
	notReady := func() outcome {
		n := refuse(ReasonNotReady, false)
		n.phone, n.mac, n.cert = &ph, ph.MAC, o.cert
		return n
	}
	// Before the file is written: a change in between leaves the base
	// waiting rather than fine
	mark := ""
	if m.DECTHandsets > 0 {
		if mark, err = s.configMark(ctx, set, ph); err != nil {
			mark = ""
		}
	}
	// The firmware rule goes by what the phone runs now, not at its last fetch
	asking := ph
	if o.firmware != "" {
		now := LastFetch{Firmware: o.firmware}
		if ph.LastFetch != nil {
			now = *ph.LastFetch
			now.Firmware = o.firmware
		}
		asking.LastFetch = &now
	}
	p, err := s.Profile(ctx, set, asking)
	if err != nil {
		logging.Logf("provisioning", "WARN: %s asked for %s, which cannot be written: %v", ph, spec.Name, err)
		return notReady()
	}
	trust := s.phoneTrust(set, ph, p.overTLS())
	r, err := d.Render(*spec, RenderInput{Profile: &p, Model: m, MAC: ph.MAC, Trust: trust})
	if err != nil {
		logging.Logf("provisioning", "ERROR: write %s for %s: %v", spec.Name, ph, err)
		return notReady()
	}
	config := func() string {
		if spec.Keeps && m.DECTHandsets == 0 {
			return keepsToItsFolder
		}
		return s.took(d, m, &ph, spec.Name, mark)
	}
	return s.served(ctx, set, req, &ph, o, ReasonConfig, r.Body, spec.ContentType, config, trust, s.hostsFor(set, ph).tlsHosts(p.overTLS()))
}

// decideMAC answers a request on the MAC path.
func (s *Service) decideMAC(ctx context.Context, set Settings, req PhoneRequest) outcome {
	for _, id := range sortedKeys(s.Drivers) {
		d := s.Drivers[id]
		spec, mac, ok := d.BootstrapFile(req.File)
		if !ok {
			continue
		}
		ua, uaOK := d.ParseUserAgent(req.UserAgent)
		if mac == "" {
			mac = ua.MAC
		}
		common := func() outcome {
			r, err := d.Render(spec, RenderInput{})
			if err != nil {
				return outcome{status: http.StatusServiceUnavailable, reason: ReasonError, cert: CertNone}
			}
			return outcome{status: http.StatusOK, reason: ReasonPlaceholder, body: r.Body, ctype: spec.ContentType, cert: CertNone}
		}
		if spec.Kind == FilePlaceholder {
			if !spec.Clears || mac == "" {
				return common()
			}
			// It goes out when the phone's own file would, over HTTPS too
			spec.Secret = true
		}
		if mac == "" {
			return refuse(ReasonUnknownPhone, true)
		}
		ph, err := s.Store.PhoneByMAC(ctx, mac)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return outcome{status: http.StatusServiceUnavailable, reason: ReasonError, cert: CertNone}
		}
		if err != nil {
			o := refuse(ReasonUnknownPhone, true)
			o.mac = mac
			return o
		}
		m := s.Catalog.Model(ph.Model)
		if m.VendorID != id && id < m.VendorID {
			// Two vendors spell this name alike (<mac>.cfg): the phone's own
			// vendor answers when it knows the name too; the loop reaches it
			if other, ok := s.Drivers[m.VendorID]; ok {
				if spec, _, ok := other.BootstrapFile(req.File); ok && spec.Kind == FileBootstrap {
					continue
				}
			}
		}
		if m.VendorID != id || !uaOK {
			o := refuse(ReasonUserAgent, true)
			o.phone, o.mac = &ph, mac
			return o
		}
		// Snom's and Panasonic's names carry the phone type: it must be the
		// phone's model
		t := snomTypeMACFile.FindStringSubmatch(req.File)
		if t == nil {
			t = panasonicModelFile.FindStringSubmatch(req.File)
		}
		if t != nil && !strings.EqualFold(t[1], m.UserAgentModel) {
			o := refuse(ReasonUserAgent, true)
			o.phone, o.mac = &ph, mac
			return o
		}
		o := s.checkPhone(set, req, d, m, &ph, spec, true)
		if o.status != 0 {
			return o
		}
		notReady := func() outcome {
			n := refuse(ReasonNotReady, false)
			n.phone, n.mac, n.cert = &ph, mac, o.cert
			return n
		}
		url, err := s.PhoneURL(set, ph)
		if err != nil {
			return notReady()
		}
		if spec.Kind == FilePlaceholder {
			return common()
		}
		r, err := d.Render(spec, RenderInput{Model: m, MAC: ph.MAC, PhoneURL: url, Trust: s.phoneTrust(set, ph, false)})
		if err != nil {
			logging.Logf("provisioning", "ERROR: write %s for %s: %v", spec.Name, ph, err)
			return notReady()
		}
		return s.served(ctx, set, req, &ph, o, ReasonBootstrap, r.Body, spec.ContentType, nil, nil, nil)
	}
	return refuse(ReasonUnknownFile, false)
}

// checkPhone applies the rules every served file passes: the user agent
// and the MAC, the device certificate, HTTPS for secret files and the
// first-contact rules. It returns the outcome so far, with status 0 when
// the request may have the file.
func (s *Service) checkPhone(set Settings, req PhoneRequest, d Driver, m *Model, ph *Phone, spec FileSpec, macPath bool) (base outcome) {
	base = outcome{phone: ph, mac: ph.MAC, cert: CertNone}
	ua, ok := d.ParseUserAgent(req.UserAgent)
	if !ok || !m.NamesItself(ua.Model) {
		base.status, base.reason, base.failure = http.StatusNotFound, ReasonUserAgent, true
		return base
	}
	base.firmware = ua.Firmware
	if ua.MAC != "" && ua.MAC != ph.MAC {
		base.status, base.reason, base.failure = http.StatusNotFound, ReasonMAC, true
		return base
	}
	v := d.Vendor()
	base.cert = CheckDeviceCertificate(req.TLS, v, ph.MAC, s.now())
	if base.cert != CertVerified && base.cert != CertNone {
		base.certSubject, base.certSHA256 = sentCertificate(req.TLS)
		logging.Logf("provisioning", "WARN: %s sent a device certificate that does not prove it: %s, subject %q, SHA-256 %s",
			ph, certificateFault(base.cert, v.Name), base.certSubject, base.certSHA256)
	}
	// The vendor's certificate for this phone, out of date: the handshake shows
	// that the phone has its key. It gives no settings by itself. Every phone of
	// the vendor gets here on the day its authority ends: their refusals must not
	// lock out the address they share
	ended := base.cert == CertAuthorityExpired || base.cert == CertExpired
	defer func() { base.failure = base.failure && !ended }()
	// The version the phone's settings tell it to install is an update the
	// server itself asked for: its new firmware line is no other phone
	pushed := ""
	if fw := ph.Settings.Firmware; fw != nil {
		pushed = fw.Version
	}
	base.identityChanged = ph.Replaced || identityChanged(d, ph.LastFetch, req.UserAgent, ua, pushed)
	switch {
	case base.cert == CertInvalid:
		base.status, base.reason, base.failure = http.StatusNotFound, ReasonCertInvalid, true
		return base
	case base.cert != CertVerified && v.HasClientCA() && set.ClientCertificates == CertificatesRequire:
		base.status, base.reason, base.failure = http.StatusNotFound, ReasonCertRequired, true
		return base
	case !ended && base.cert != CertVerified && ph.CertificateBound():
		// The phone proved itself with its factory certificate before: a
		// phone does not lose it, so a request without it is not the phone.
		// One whose certificate or vendor's authority ended still sends it,
		// and goes on by the rules below
		base.status, base.reason, base.failure = http.StatusNotFound, ReasonCertRequired, true
		return base
	}
	if spec.Secret && !req.Secure {
		// A misconfiguration, not an attack: not counted against the address
		base.status, base.reason = http.StatusNotFound, ReasonNeedsHTTPS
		return base
	}
	if base.cert == CertVerified {
		return base
	}
	open := s.windowOpen(ph, req.Address)
	known := slices.Contains(ph.KnownAddresses, addressKey(req.Address))
	if req.Proxied {
		// The address is the proxy's: neither the window nor a known
		// address says anything about the phone
		open, known = false, false
	}
	waits := false
	if macPath && !knownOnMACPath(m, ph) {
		// Only a window a person opened counts. After a power cut a whole
		// office may ask here at once: not counted against the address
		waits = open || known || !req.Proxied && ph.LastFetch != nil && addressKey(ph.LastFetch.Address) == addressKey(req.Address)
		open, known = open && ph.WindowAddress == "", false
	}
	if !open && !known && (macPath || set.FirstContact != FirstContactOpen) {
		base.status, base.reason, base.failure = http.StatusNotFound, ReasonFirstContact, true
		switch {
		case req.Proxied:
			base.reason = ReasonProxy
		case waits:
			base.reason, base.failure = ReasonWindowClosed, false
		}
		return base
	}
	// Outside a window a person opened, the request must identify itself as
	// the phone did last time: a known address is often a whole office's,
	// and a window a resync opens is bound to it. Not counted against the
	// address, so an office is not locked out by one phone. Behind a proxy no
	// window opens: with an open first contact, a phone that took another's
	// place comes in there as a new one does
	if base.identityChanged && !(open && ph.WindowAddress == "") && !(req.Proxied && ph.Replaced) {
		base.status, base.reason = http.StatusNotFound, ReasonIdentity
		return base
	}
	return base
}

// certificateFault says in the server's log why a certificate does not
// prove the phone.
func certificateFault(result, vendor string) string {
	switch result {
	case CertUnknown:
		return "it is not from " + vendor + "'s authority and counts as none"
	case CertAuthorityExpired:
		return vendor + "'s authority that signed it has expired, so it counts as none"
	case CertExpired:
		return "it has expired, so it counts as none"
	}
	return "it is " + vendor + "'s, but names another MAC address or is not valid yet"
}

// identityChanged reports whether a request identifies itself differently
// from the phone's last fetch: in the form of its user agent with the
// firmware and the MAC address taken out, in the model, in whether it names
// the MAC and which, or in the firmware line (the first two parts of the
// version, firmwareLine). A firmware update within its line keeps the
// identity, and so does one to pushed, the version the server tells the
// phone to install.
func identityChanged(d Driver, last *LastFetch, raw string, ua UserAgent, pushed string) bool {
	if last == nil || last.UserAgent == "" {
		return false
	}
	// An older version stored the header as it came
	stored := userAgentText(last.UserAgent)
	before, ok := d.ParseUserAgent(stored)
	if !ok {
		return true
	}
	return !strings.EqualFold(before.Model, ua.Model) || before.MAC != ua.MAC ||
		firmwareLine(before.Firmware) != firmwareLine(ua.Firmware) && (pushed == "" || ua.Firmware != pushed) ||
		userAgentForm(stored, before) != userAgentForm(raw, ua)
}

// firmwareLine is the line of a version: its parts but the last, two at
// most ("96.86" of 96.86.0.100, "11" of Panasonic's 11.190, "11-1" of
// Cisco's 11-1-0MPP-16). A version of one part is its own line.
func firmwareLine(v string) string {
	parts := versionParts.Split(v, -1)
	if len(parts) < 2 {
		return v
	}
	return strings.Join(parts[:min(2, len(parts)-1)], ".")
}

var versionParts = regexp.MustCompile(`[.-]`)

// macInText finds a MAC address written with or without separators.
var macInText = regexp.MustCompile(`(?i)[0-9a-f]{2}(?:[:.-]?[0-9a-f]{2}){5}`)

// userAgentForm is a user agent with its firmware version and MAC address
// taken out: what stays the same while a phone updates within its line.
func userAgentForm(raw string, ua UserAgent) string {
	if ua.Firmware != "" {
		raw = strings.ReplaceAll(raw, ua.Firmware, "")
	}
	return macInText.ReplaceAllString(raw, "")
}

// served answers the file and, once the phone has it, records what the phone
// showed. config marks the configuration the phone has whole with this file
// (took), "" or nil for none, and trust is what the file handed over and hosts
// those it named.
func (s *Service) served(ctx context.Context, set Settings, req PhoneRequest, ph *Phone, o outcome, reason string, body []byte, ctype string, config func() string, trust *PhoneTrust, hosts []string) outcome {
	now := s.now()
	remember := ""
	if s.windowOpen(ph, req.Address) && !req.Proxied {
		remember = addressKey(req.Address)
	}
	last := LastFetch{At: now.UTC(), Address: req.Address, UserAgent: req.UserAgent, Firmware: o.firmware,
		Certified: o.cert == CertVerified}
	if last.Certified {
		last.CertificateEnds = authorityEnds(req.TLS, s.Catalog.Vendor(s.Catalog.Model(ph.Model).VendorID), now)
	}
	switch {
	case reason == ReasonConfig:
		_, last.IPUIs = ph.goneHandsets()
	case ph.LastFetch != nil:
		// Another file told the manager nothing about its handsets
		last.IPUIs = ph.LastFetch.IPUIs
	}
	switch m := s.Catalog.Model(ph.Model); {
	case reason == ReasonConfig && (AuthorityWay(m) == AuthorityInFile || AuthorityWay(m) == AuthorityCheckOff):
		last.Authorities = trust.fingerprints(m)
	case reason == ReasonConfig && trust.givenURL() == "":
		// Its file names no authority any more; what it kept is not known
	case ph.LastFetch != nil:
		// It loads the authority with a request of its own
		last.Authorities = ph.LastFetch.Authorities
		if reason == ReasonConfig && checksOnceGiven(m) && trust.Held && !slices.Contains(last.Authorities, checkedMark) {
			last.Authorities = append(slices.Clone(last.Authorities), checkedMark)
		}
	}
	if last.Hosts = hosts; reason != ReasonConfig && ph.LastFetch != nil {
		last.Hosts = ph.LastFetch.Hosts
	}
	o.got = func() {
		if config != nil {
			last.Config = config()
		}
		if last.Settles = last.Config != ""; !last.Settles && ph.LastFetch != nil {
			last.Config = ph.LastFetch.Config
		}
		if err := s.Store.RecordPhoneFetch(ctx, ph.ID, last, remember); err != nil {
			logging.Logf("provisioning", "ERROR: remember the fetch of %s: %v", ph, err)
		}
	}
	o.status, o.reason, o.body, o.ctype = http.StatusOK, reason, body, ctype
	return o
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Limits of the tls_refused lines: one an address (an IPv6 address
// counts as its /64) a minute, and TLSRefusedPerMinute for the whole
// server, so a sender with many addresses cannot push the phones' lines out
// of the fetch log. The addresses the server remembers are only those that
// got a line, so the map holds at most a minute's worth of them, and
// tlsRefusedMaxAddresses on top of that.
const (
	TLSRefusedPerMinute    = 60
	tlsRefusedMaxAddresses = 1000
)

// HandshakeFailed writes a tls_refused line to the fetch log for a phone's
// TLS connection that ended before its handshake did. The client sent no
// request, so the line has its address and no phone. Past the limits a
// failure is only counted; the count goes into the server's log in one
// line with the first failure of the next minute.
func (s *Service) HandshakeFailed(f HandshakeFailure) {
	now := s.now()
	key := addressKey(f.Address)
	s.handshakesMu.Lock()
	if s.handshakes == nil {
		s.handshakes = map[string]time.Time{}
	}
	if now.Sub(s.handshakeWindow) >= time.Minute {
		if s.handshakeDropped > 0 {
			logging.Logf("provisioning", "WARN: %d more refused handshakes in the minute from %s, past %d lines a minute: not in the fetch log",
				s.handshakeDropped, s.handshakeWindow.UTC().Format(time.RFC3339), TLSRefusedPerMinute)
		}
		s.handshakeWindow, s.handshakeLines, s.handshakeDropped = now, 0, 0
		for a, t := range s.handshakes {
			if now.Sub(t) >= time.Minute {
				delete(s.handshakes, a)
			}
		}
	}
	if last, ok := s.handshakes[key]; ok && now.Sub(last) < time.Minute {
		s.handshakesMu.Unlock()
		return
	}
	if s.handshakeLines >= TLSRefusedPerMinute || len(s.handshakes) >= tlsRefusedMaxAddresses {
		s.handshakeDropped++
		s.handshakesMu.Unlock()
		return
	}
	s.handshakes[key] = now
	s.handshakeLines++
	s.handshakesMu.Unlock()
	line := Fetch{At: now.UTC(), Address: f.Address, Reason: ReasonTLSRefused,
		Result: "refused", Secure: true, Certificate: CertNone}
	if err := s.Store.RecordFetch(context.Background(), line); err != nil {
		logging.Logf("provisioning", "ERROR: record a refused handshake: %v", err)
	}
}
