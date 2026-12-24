package provisioning

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// A phone checks the server's certificate. One from a public authority is
// in the phones' own lists. For any other, the phone gets the authority
// with its settings where its maker documents a way, so the check stays on.

// AuthorityFile is the name of the server's authority in a phone's own
// folder (FolderURL), for the makers whose phones load it from an address.
const AuthorityFile = "neopbx-ca.pem"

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

// PhoneTrust is what a phone's files say about the server's certificate.
// Nil is a certificate from a public authority: the files then name no
// authority.
type PhoneTrust struct {
	// Authorities check the certificate, the one in use first; empty when
	// the server does not have its authority.
	Authorities []*x509.Certificate
	// URL is where the phone loads them (AuthorityFile), "" without an
	// address for phones.
	URL string
	// HTTPS and SIP say where the phone meets the certificate: when it
	// fetches its files, unless a reverse proxy answers there with its own, and
	// when it registers, if it does so over TLS.
	HTTPS, SIP bool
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

// file is AuthorityFile: every authority, the one in use first.
func (t *PhoneTrust) file() []byte {
	var b bytes.Buffer
	for _, c := range t.Authorities {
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

// phoneTrust is what the phone's files say about the certificate in use:
// nil for one from a public authority, and for a phone that never meets it,
// as one behind a reverse proxy that does not register over TLS (sip).
func (s *Service) phoneTrust(set Settings, ph Phone, sip bool) *PhoneTrust {
	if s.Trust == nil || !set.OwnHTTPS && !sip {
		return nil
	}
	have := s.Trust()
	if !have.HandedOver() {
		return nil
	}
	t := &PhoneTrust{Authorities: have.Authorities, HTTPS: set.OwnHTTPS, SIP: sip}
	if folder, err := s.FolderURL(set, ph); err == nil {
		t.URL = strings.TrimSuffix(folder, "/") + "/" + AuthorityFile
	}
	var hosts []string
	if sip {
		hosts = append(hosts, set.sipHost())
	}
	if u, err := url.Parse(set.Base()); err == nil && set.OwnHTTPS {
		hosts = append(hosts, u.Hostname())
	}
	for _, h := range hosts {
		if h != "" && !have.Names(h) {
			t.Unnamed = h
			break
		}
	}
	return t
}

// fingerprints are the authorities a phone of the model has once it took
// its files: a Grandstream model may hold fewer than there are.
func (t *PhoneTrust) fingerprints(m *Model) []string {
	if t == nil {
		return nil
	}
	n := len(t.Authorities)
	if m.VendorID == "grandstream" {
		n = min(n, len(grandstreamAuthorityOf(m).slots))
	}
	out := make([]string, n)
	for i, c := range t.Authorities[:n] {
		out[i] = certs.Fingerprint(c)
	}
	return out
}

// How a phone stands to the server's certificate (Service.Authority).
const (
	// AuthorityFine: the certificate is from a public authority, or the
	// phone has the authority that checks it.
	AuthorityFine = ""
	// AuthorityWaits: the phone gets the authority with its settings and has
	// not fetched them since.
	AuthorityWaits = "waits"
	// AuthorityNext: the phone checks the certificate in use and lacks the
	// authority that signs one of its successors.
	AuthorityNext = "next"
	// AuthorityNever: nothing hands its model the authority.
	AuthorityNever = "never"
)

// Authority says how a phone of Fetched stands to the certificate in use. One
// that never fetched its settings is fine: it is not set up yet.
func (s *Service) Authority(set Settings, ph FetchedPhone) string {
	m := s.Catalog.Model(ph.Model)
	if s.Trust == nil || m == nil || ph.LastFetch == nil || !set.OwnHTTPS && !ph.OverTLS {
		return AuthorityFine
	}
	have := s.Trust()
	switch way := AuthorityWay(m); {
	case !have.HandedOver():
		return AuthorityFine
	case way == AuthorityCheckOff || way == AuthorityByHand || len(have.Authorities) == 0:
		return AuthorityNever
	case !have.Known(ph.LastFetch.Authorities):
		return AuthorityWaits
	}
	for _, f := range (&PhoneTrust{Authorities: have.Authorities}).fingerprints(m) {
		if !slices.Contains(ph.LastFetch.Authorities, f) {
			return AuthorityNext
		}
	}
	return AuthorityFine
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
	if ph.LastFetch != nil && AuthorityWay(m) == AuthorityByURL {
		last := *ph.LastFetch
		if last.Authorities = t.fingerprints(m); !slices.Equal(last.Authorities, ph.LastFetch.Authorities) {
			if err := s.Store.RecordPhoneFetch(ctx, ph.ID, last, ""); err != nil {
				logging.Logf("provisioning", "ERROR: remember that %s has the server's authority: %v", ph, err)
			}
		}
	}
	o.status, o.reason, o.body, o.ctype = http.StatusOK, ReasonAuthority, t.file(), "application/x-pem-file"
	return o
}
