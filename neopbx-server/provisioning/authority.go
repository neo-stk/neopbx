package provisioning

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// A phone checks the server's certificate. The authority of a public one is
// in most phones' own lists. For any other, and for the phones that check
// with what they are given alone (checksGivenOnly), the phone gets the
// authority with its settings where its maker documents a way, so the check
// stays on. The authority of a certificate that waits for phones
// (certs.Trust.Next) comes with it, so the change cuts no phone off (#2986).

// AuthorityFile is the name of the server's authorities in a phone's own
// folder (FolderURL), for the makers whose phones load them from an address.
// Makers that name one address per certificate get them one by one, as
// neopbx-ca-1.pem and so on (authorityNumbered).
const AuthorityFile = "neopbx-ca.pem"

var authorityNumbered = regexp.MustCompile(`^neopbx-ca-([1-9])\.pem$`)

// isAuthorityFile reports whether a phone asks for the server's authorities.
func isAuthorityFile(name string) bool {
	name = strings.ToLower(name)
	return name == AuthorityFile || authorityNumbered.MatchString(name) || authorityZipped.MatchString(name)
}

// uncheckedMark stands in LastFetch.Authorities for a phone whose file
// turned the check of the server off: it takes any certificate.
const uncheckedMark = "unchecked"

// checkedMark stands there for a phone whose file turned its check on after it
// loaded the authority (checksOnceGiven).
const checkedMark = "checked"

// How a model gets the authority of the server's certificate.
const (
	// AuthorityInFile: its configuration file holds the certificate.
	AuthorityInFile = "file"
	// AuthorityByURL: its configuration file names AuthorityFile.
	AuthorityByURL = "url"
	// AuthorityCheckOff: the maker documents a switch for the check and no
	// way to hand over an authority, so the check is off while the server's
	// certificate is not from a public authority.
	AuthorityCheckOff = "off"
	// AuthorityInZip: its configuration file names a ZIP file with the
	// certificates (Algo). The unit loads it after a restart, so its check is
	// turned on once it did.
	AuthorityInZip = "zip"
	// AuthorityByHand: the maker documents neither for provisioning. The
	// authority is loaded on the phone itself.
	AuthorityByHand = "hand"
)

// AuthorityWay is how a model gets the authority of the server's
// certificate (docs/provisioning.md, "A server certificate no public
// authority signed").
func AuthorityWay(m *Model) string {
	switch m.VendorID {
	case "yealink", "audiocodes", "avaya", "cisco", "mitel", "panasonic":
		return AuthorityByURL
	case "algo":
		return AuthorityInZip
	case "auerswald":
		return AuthorityInFile
	case "snom":
		switch {
		case snomVtech(m):
			return AuthorityByURL
		case snomDECT(m):
			return AuthorityByHand
		}
		return AuthorityInFile
	case "grandstream":
		if len(grandstreamAuthorityOf(m).slots) == 0 {
			return AuthorityCheckOff
		}
		return AuthorityInFile
	}
	return AuthorityByHand
}

// checksGivenOnly reports whether a model checks the server with the
// authorities it is given and has no public ones of its own that the
// server's certificate could lead to, by its maker's document:
//
//   - Panasonic KX-HDV (2019-02): HTTP_SSL_VERIFY and SIP_TLS_VERIFY check "the
//     root certificate" at the address given; no list is named.
//   - Snom C520 (Rev. 2) and C620 (Rev. 3): "accepting only a trusted TLS
//     certificate", those uploaded or given.
//   - Mitel (6.4 SP3): sips trusted certificates is the phone's list, and for
//     HTTPS appendix F lists its own, without the roots of Let's Encrypt.
//   - Cisco ATA (2018-02-05): five preloaded authorities, Cisco's own among
//     them.
//   - Algo (Central Provisioning, updated 2026-12-23) checks "against common
//     certificate authorities" it does not list, so it is given the one it
//     needs before its check is turned on.
func checksGivenOnly(m *Model) bool {
	switch m.VendorID {
	case "panasonic", "mitel", "cisco", "algo":
		return true
	case "snom":
		return snomVtech(m)
	}
	return false
}

// checksOnceGiven reports whether a model's check of the server is off from
// the factory and turned on by its file. That is the file after the one that
// gave it the authority: Algo's units load it after a restart, and the
// documents of the others do not say whether they load it before they check.
// One that was never given any takes every certificate.
func checksOnceGiven(m *Model) bool {
	return m.VendorID == "panasonic" || m.VendorID == "algo" || snomVtech(m)
}

// authorityPlaces is how many authorities a model holds at once by its
// maker's document, 0 for no limit that matters here.
//
// Panasonic's settings and those of the Snom C520 take "the" certificate at
// an address. They are handed every authority in that one file, the one in use
// first, but only the first counts as held. The GAC2570 has one setting.
func authorityPlaces(m *Model) int {
	switch m.VendorID {
	case "grandstream":
		return len(grandstreamAuthorityOf(m).slots)
	case "panasonic":
		return 1
	case "snom":
		if m.Name == "C520" {
			return 1
		}
	}
	return 0
}

// PhoneTrust is what a phone's files say about the server's certificate.
// Nil is a certificate from a public authority the phone has by itself: the
// files then name no authority.
type PhoneTrust struct {
	// Authorities check the certificate, the one in use first, then those of
	// the certificate that waits and of successors; empty when the server
	// does not have its authority.
	Authorities []*x509.Certificate

	// URL is where the phone loads them (AuthorityFile), "" without an
	// address for phones.
	URL string
	// HTTPS and SIP say where the phone meets the certificate: when it
	// fetches its files, unless a reverse proxy answers there with its own, and
	// when it registers, if it does so over TLS.
	HTTPS, SIP bool
	// Held: the phone loaded the authority of the certificate in use before,
	// so a check that needs it first can be on (checksOnceGiven).
	Held bool
	// Unnamed is a host the phone reaches the server by that the
	// certificate does not name, "" when it names them all.
	Unnamed string
}

// Given reports whether the files hand the authority over.
func (t *PhoneTrust) Given() bool { return t != nil && len(t.Authorities) > 0 }

// givenURL is the address the files name, "" for none.
func (t *PhoneTrust) givenURL() string {
	if !t.Given() {
		return ""
	}
	return t.URL
}

// pems are the authorities one by one, as PEM.
func (t *PhoneTrust) pems() []string {
	if t == nil {
		return nil
	}
	out := make([]string, len(t.Authorities))
	for i, c := range t.Authorities {
		out[i] = strings.TrimSpace(string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})))
	}
	return out
}

// base64s are the authorities one by one, as base64 without PEM's first and
// last line.
func (t *PhoneTrust) base64s() []string {
	if t == nil {
		return nil
	}
	out := make([]string, len(t.Authorities))
	for i, c := range t.Authorities {
		out[i] = base64.StdEncoding.EncodeToString(c.Raw)
	}
	return out
}

// urls are the addresses of the authorities one by one, at most n.
func (t *PhoneTrust) urls(n int) (out []string) {
	if t.givenURL() == "" {
		return nil
	}
	for i := range t.Authorities[:min(n, len(t.Authorities))] {
		out = append(out, strings.TrimSuffix(t.URL, ".pem")+"-"+strconv.Itoa(i+1)+".pem")
	}
	return out
}

// file is AuthorityFile: every authority, the one in use first.
func (t *PhoneTrust) file() []byte { return pemFile(t.Authorities) }

// zipName is the name of the ZIP file without its ending. It changes with
// what is in it, so a unit sees a new file.
func (t *PhoneTrust) zipName() string {
	h := sha256.New()
	for _, c := range t.Authorities {
		h.Write(c.Raw)
	}
	return "neopbx-ca-" + hex.EncodeToString(h.Sum(nil)[:6])
}

var authorityZipped = regexp.MustCompile(`^neopbx-ca-[0-9a-f]{12}\.(zip|md5)$`)

// zipped is the ZIP file with every authority as a file of its own, and its
// MD5 sum in hex, which the unit compares.
func (t *PhoneTrust) zipped() (data []byte, sum string) {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for i, c := range t.Authorities {
		// No time in the entry: the same authorities are the same file
		f, err := w.CreateHeader(&zip.FileHeader{Name: "neopbx-ca-" + strconv.Itoa(i+1) + ".pem", Method: zip.Store})
		if err == nil {
			_, _ = f.Write(pemFile([]*x509.Certificate{c}))
		}
	}
	_ = w.Close()
	md := md5.Sum(b.Bytes())
	return b.Bytes(), hex.EncodeToString(md[:])
}

func pemFile(list []*x509.Certificate) []byte {
	var b bytes.Buffer
	for _, c := range list {
		_ = pem.Encode(&b, &pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})
	}
	return b.Bytes()
}

// checksFetch and checksSIP report whether a file of the model may turn the
// check of the server on, for its fetches and for SIP over TLS: not where the
// phone meets the certificate and the model has no way to get the authority.
func (t *PhoneTrust) checksFetch(m *Model) bool {
	return t == nil || !t.HTTPS || AuthorityWay(m) != AuthorityCheckOff
}

func (t *PhoneTrust) checksSIP(m *Model) bool {
	return t == nil || !t.SIP || AuthorityWay(m) != AuthorityCheckOff
}

// warn names what a person has to do about the certificate.
func (t *PhoneTrust) warn(m *Model, warn func(string, ...any)) {
	if t == nil {
		return
	}
	way := AuthorityWay(m)
	switch {
	case way == AuthorityCheckOff:
		warnCode(warn, WarnServerUnchecked, m.Name)
	case way == AuthorityByHand:
		warnCode(warn, WarnAuthorityByHand, m.Name)
	case len(t.Authorities) == 0:
		warnCode(warn, WarnAuthorityMissing, m.Name)
	case len(t.fingerprints(m)) < len(t.Authorities):
		warnCode(warn, WarnAuthorityOnePlace, m.Name)
	}
	if t.Unnamed != "" && way != AuthorityCheckOff && way != AuthorityByHand {
		warnCode(warn, WarnCertificateName, t.Unnamed)
	}
}

// overTLS reports whether a line of the profile registers over TLS.
func (p *Profile) overTLS() bool {
	return p.Server.Transport == TransportTLS ||
		slices.ContainsFunc(p.Lines, func(l Line) bool { return l.Media != nil && l.Media.Transport == TransportTLS })
}

// handed are the authorities a model gets for a certificate.
func handed(t certs.Trust, m *Model) []*x509.Certificate {
	if t.Public && !checksGivenOnly(m) {
		return nil
	}
	return t.Authorities
}

// phoneTrust is what the phone's files say about the certificate in use and
// the one that waits: nil when the phone needs nothing for either, and for a
// phone that never meets them, as one behind a reverse proxy that does not
// register over TLS (sip).
func (s *Service) phoneTrust(set Settings, ph Phone, sip bool) *PhoneTrust {
	if s.Trust == nil || !set.OwnHTTPS && !sip {
		return nil
	}
	have, m := s.Trust(), s.Catalog.Model(ph.Model)
	if m == nil {
		return nil
	}
	now, next := have, have.Next
	if have.StandIn {
		now = certs.Trust{Public: true, Leaf: have.Leaf}
	}
	t := &PhoneTrust{HTTPS: set.OwnHTTPS, SIP: sip, Held: ph.LastFetch != nil && now.Known(ph.LastFetch.Authorities)}
	add := func(list []*x509.Certificate) {
		for _, c := range list {
			if !slices.ContainsFunc(t.Authorities, c.Equal) {
				t.Authorities = append(t.Authorities, c)
			}
		}
	}
	// A model with two places holds the one in use and the one that waits,
	// before the server's own successor of years ahead
	own := handed(now, m)
	add(own[:min(1, len(own))])
	if next != nil {
		add(handed(*next, m))
	}
	add(own)
	if len(t.Authorities) == 0 && now.Public && (next == nil || next.Public) {
		return nil
	}
	set = s.hostsFor(set, ph)
	if folder, err := s.FolderURL(set, ph); err == nil {
		t.URL = strings.TrimSuffix(folder, "/") + "/" + AuthorityFile
	}
	for _, h := range set.tlsHosts(sip) {
		if !have.Names(h) {
			t.Unnamed = h
			break
		}
	}
	return t
}

// tlsHosts are the hosts a phone meets the server's certificate at: where it
// fetches, and where it registers when it does so over TLS (sip).
func (set Settings) tlsHosts(sip bool) []string {
	var out []string
	if sip {
		out = append(out, set.sipHost())
	}
	if u, err := url.Parse(set.Base()); err == nil && set.OwnHTTPS {
		out = append(out, u.Hostname())
	}
	slices.Sort(out)
	return slices.DeleteFunc(slices.Compact(out), func(h string) bool { return h == "" })
}

// hostsFor are the settings with the hosts the phone can use now: while the
// certificate in use does not name a new host, but the one the phone was given
// before, the phone keeps that one. It would refuse the server at the new
// one, and could then not fetch what brings it back.
func (s *Service) hostsFor(set Settings, ph Phone) Settings {
	if s.Trust == nil || ph.LastFetch == nil || len(ph.LastFetch.Hosts) == 0 {
		return set
	}
	have := s.Trust()
	before := func(host string) string {
		if host == "" || have.Names(host) {
			return ""
		}
		for _, h := range ph.LastFetch.Hosts {
			if have.Names(h) {
				return h
			}
		}
		return ""
	}
	sip := set.sipHost()
	if u, err := url.Parse(set.Base()); err == nil && set.OwnHTTPS {
		if h := before(u.Hostname()); h != "" {
			if strings.Contains(h, ":") {
				h = "[" + h + "]"
			}
			if u.Port() != "" {
				h += ":" + u.Port()
			}
			u.Host = h
			set.BaseURL = u.String()
		}
	}
	if h := before(sip); h != "" {
		set.SIPHost = h
	} else if set.SIPHost == "" && set.sipHost() != sip {
		set.SIPHost = sip
	}
	return set
}

// fingerprints are the authorities a phone of the model has once it took
// its files: it may hold fewer than there are.
func (t *PhoneTrust) fingerprints(m *Model) []string {
	if t == nil {
		return nil
	}
	if AuthorityWay(m) == AuthorityCheckOff {
		return []string{uncheckedMark}
	}
	list := t.Authorities
	if n := authorityPlaces(m); n > 0 && n < len(list) {
		list = list[:n]
	}
	out := make([]string, len(list))
	for i, c := range list {
		out[i] = certs.Fingerprint(c)
	}
	return out
}

// How a phone stands to a certificate of the server (Service.Authority).
const (
	// AuthorityFine: the phone takes the certificate.
	AuthorityFine = ""
	// AuthorityWaits: the phone gets the authority with its settings and has
	// not fetched them since.
	AuthorityWaits = "waits"
	// AuthorityNext: the phone checks the certificate in use and lacks the
	// authority that signs one of its successors.
	AuthorityNext = "next"
	// AuthorityNever: nothing hands its model the authority.
	AuthorityNever = "never"
	// AuthorityOnePlace: the phone holds as many authorities as its model
	// takes, and this one is not among them.
	AuthorityOnePlace = "one_place"
	// AuthorityHost: the certificate does not name the host the phone uses.
	AuthorityHost = "host"
)

// Authority says how a phone of Fetched stands to the certificate in use. One
// that never fetched its settings is fine: it is not set up yet.
func (s *Service) Authority(set Settings, ph FetchedPhone) string {
	if s.Trust == nil {
		return AuthorityFine
	}
	have := s.Trust()
	if have.StandIn {
		return AuthorityFine
	}
	m := s.Catalog.Model(ph.Model)
	stands := s.takes(set, ph, m, have, false)
	if stands != AuthorityFine || have.Public || m == nil || ph.LastFetch == nil || !ph.meets(set) {
		return stands
	}
	for _, f := range (&PhoneTrust{Authorities: have.Authorities}).fingerprints(m) {
		if !slices.Contains(ph.LastFetch.Authorities, f) {
			return AuthorityNext
		}
	}
	return AuthorityFine
}

// meets reports whether the phone meets the server's certificate at all.
func (ph FetchedPhone) meets(set Settings) bool { return set.OwnHTTPS || ph.OverTLS }

// takes says whether a phone takes a certificate: the one in use, or next, one
// that waits. A phone with a public certificate that the server never handed
// its authority (it fetched before NeoPBX did) counts as fine for the one in
// use: it works, and gets it at its next fetch.
func (s *Service) takes(set Settings, ph FetchedPhone, m *Model, t certs.Trust, next bool) string {
	if m == nil || ph.LastFetch == nil || !ph.meets(set) {
		return AuthorityFine
	}
	has := ph.LastFetch.Authorities
	if next && s.refusesNow(m, has) {
		return AuthorityFine
	}
	way := AuthorityWay(m)
	switch {
	case t.Public && !checksGivenOnly(m):
	case t.Public && !next && len(has) == 0:
	case next && len(has) == 0 && checksOnceGiven(m):
	case way == AuthorityCheckOff:
		if !next {
			return AuthorityNever
		}
		if !slices.Contains(has, uncheckedMark) {
			return AuthorityWaits
		}
	case way == AuthorityByHand || len(t.Authorities) == 0:
		return AuthorityNever
	case !t.Known(has):
		if next && authorityPlaces(m) == 1 && len(handed(s.Trust(), m)) > 0 {
			return AuthorityOnePlace
		}
		return AuthorityWaits
	}
	if next {
		have := s.Trust()
		for _, h := range ph.LastFetch.Hosts {
			// A name the certificate in use lacks too changes nothing
			if have.Names(h) && !t.Names(h) {
				return AuthorityHost
			}
		}
	}
	return AuthorityFine
}

// refusesNow reports whether a phone that holds has cannot check the
// certificate in use. It is cut off already and cannot fetch what it lacks,
// so waiting for it would only hold the others.
func (s *Service) refusesNow(m *Model, has []string) bool {
	have := s.Trust()
	return len(has) > 0 && !slices.Contains(has, uncheckedMark) && !(have.Public && !checksGivenOnly(m)) &&
		!(checksOnceGiven(m) && !slices.Contains(has, checkedMark)) && !have.Known(has)
}

// Lacking are the phones that would refuse a certificate, with why
// (Authority*), in the order of their ids.
func (s *Service) Lacking(ctx context.Context, next certs.Trust) (phones []FetchedPhone, why []string, err error) {
	set, err := s.Settings(ctx)
	if err != nil {
		return nil, nil, err
	}
	all, err := s.Store.Fetched(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, ph := range all {
		if w := s.takes(set, ph, s.Catalog.Model(ph.Model), next, true); w != AuthorityFine {
			phones, why = append(phones, ph), append(why, w)
		}
	}
	return phones, why, nil
}

// Behind reports whether a phone should fetch its files for the server's
// certificates: it lacks an authority it can be given, of the certificate in
// use, of a successor or of the one that waits, or its files name another
// host than they would now.
func (s *Service) Behind(set Settings, ph FetchedPhone) bool {
	switch s.Authority(set, ph) {
	case AuthorityWaits, AuthorityNext:
		return true
	}
	m := s.Catalog.Model(ph.Model)
	if s.Trust == nil || m == nil || ph.LastFetch == nil || !ph.meets(set) {
		return false
	}
	have := s.Trust()
	if have.Next != nil && s.takes(set, ph, m, *have.Next, true) == AuthorityWaits {
		return true
	}
	if have.Public && checksGivenOnly(m) && !have.Known(ph.LastFetch.Authorities) {
		return true
	}
	if checksOnceGiven(m) && have.Known(ph.LastFetch.Authorities) && !slices.Contains(ph.LastFetch.Authorities, checkedMark) {
		return true
	}
	// All hosts of now count, also the one for SIP over TLS while a phone
	// runs without it: the server may not offer it at the moment
	hosts := s.hostsFor(set, ph.Phone).tlsHosts(true)
	return slices.ContainsFunc(ph.LastFetch.Hosts, func(h string) bool { return !slices.Contains(hosts, h) })
}

// Hosts are the names phones reach the server by over TLS, by their files.
func (s *Service) Hosts(ctx context.Context) ([]string, error) {
	all, err := s.Store.Fetched(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, ph := range all {
		for _, h := range ph.LastFetch.Hosts {
			if !slices.Contains(out, h) {
				out = append(out, h)
			}
		}
	}
	slices.Sort(out)
	return out, nil
}

// NoteHosts notes the hosts of now for phones that fetched before the server
// remembered them, so a host name changed later finds them.
func (s *Service) NoteHosts(ctx context.Context) error {
	set, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	all, err := s.Store.Fetched(ctx)
	if err != nil {
		return err
	}
	for _, ph := range all {
		if len(ph.LastFetch.Hosts) > 0 || !ph.meets(set) {
			continue
		}
		if hosts := set.tlsHosts(ph.OverTLS); len(hosts) > 0 {
			if err := s.Store.NoteHosts(ctx, ph.ID, hosts); err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
		}
	}
	return nil
}

// decideAuthority answers a phone that loads the server's authority with the
// right token. The certificate is no secret, the server sends it with every
// TLS handshake, so the request needs neither the phone's own program nor
// its own certificate, which some phones leave out here. Whoever has the
// phone's token counts as the phone.
func (s *Service) decideAuthority(ctx context.Context, set Settings, req PhoneRequest, m *Model, ph *Phone) outcome {
	o := outcome{phone: ph, mac: ph.MAC, cert: CertNone}
	t := s.phoneTrust(set, *ph, true)
	if !t.Given() || !req.Secure {
		o.status, o.reason = http.StatusNotFound, ReasonUnknownFile
		if !req.Secure {
			o.reason = ReasonNeedsHTTPS
		}
		return o
	}
	list, body, ctype := t.fingerprints(m), t.file(), "application/x-pem-file"
	if name := strings.ToLower(req.File); authorityZipped.MatchString(name) {
		zipped, sum := t.zipped()
		if want := t.zipName(); name != want+".zip" && name != want+".md5" {
			o.status, o.reason = http.StatusNotFound, ReasonUnknownFile
			return o
		}
		if body, ctype = zipped, "application/zip"; strings.HasSuffix(name, ".md5") {
			// The sum comes first; the unit has the authorities with the file
			o.status, o.reason, o.body, o.ctype = http.StatusOK, ReasonAuthority, []byte(sum+"\n"), "text/plain; charset=utf-8"
			return o
		}
	}
	if n := authorityNumbered.FindStringSubmatch(strings.ToLower(req.File)); n != nil {
		i, _ := strconv.Atoi(n[1])
		if i > len(t.Authorities) {
			o.status, o.reason = http.StatusNotFound, ReasonUnknownFile
			return o
		}
		// It has the others it still is given, and this one now
		body = pemFile(t.Authorities[i-1 : i])
		this := certs.Fingerprint(t.Authorities[i-1])
		list = slices.DeleteFunc(list, func(f string) bool {
			return f != this && (ph.LastFetch == nil || !slices.Contains(ph.LastFetch.Authorities, f))
		})
	}
	if way := AuthorityWay(m); ph.LastFetch != nil && (way == AuthorityByURL || way == AuthorityInZip && ctype == "application/zip") {
		last := *ph.LastFetch
		if slices.Contains(last.Authorities, checkedMark) {
			list = append(slices.Clone(list), checkedMark)
		}
		if last.Authorities = list; !slices.Equal(last.Authorities, ph.LastFetch.Authorities) {
			if err := s.Store.RecordPhoneFetch(ctx, ph.ID, last, ""); err != nil {
				logging.Logf("provisioning", "ERROR: remember that %s has the server's authority: %v", ph, err)
			}
		}
	}
	o.status, o.reason, o.body, o.ctype = http.StatusOK, ReasonAuthority, body, ctype
	return o
}
