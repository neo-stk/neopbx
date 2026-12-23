// Package fakeldap is a small LDAP server for tests and the test stack. It
// answers simple binds, searches (filters of and, or, not, equality and
// present), StartTLS, and unbinds. Like a real directory it compares DNs
// and values without regard to case. It listens plain, and its
// certificate for StartTLS and LDAPS is made at start (CertificatePEM).
package fakeldap

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"strings"
	"sync"
	"time"

	ber "github.com/go-asn1-ber/asn1-ber"
	ldapv3 "github.com/go-ldap/ldap/v3"
)

// Entry is an entry of the directory.
type Entry struct {
	DN       string
	Password string
	Attrs    map[string][]string
	// Readers, when set, are the DNs a connection must be bound as to find
	// the entry, like a directory whose rules hide groups from people.
	Readers []string
}

// Server is a running directory.
type Server struct {
	// Port is the plain port (StartTLS on it); TLSPort is LDAPS.
	Port, TLSPort int
	// CertificatePEM is the server's self-signed certificate, the CA an
	// admin would add.
	CertificatePEM string

	ln, tlsLn net.Listener
	tlsConfig *tls.Config
	entries   []Entry
	// byDN finds an entry of entries by its normDN
	byDN  map[string]int
	mu    sync.Mutex
	binds []string
	// unauthenticated: a bind with a DN and an empty password passes as
	// an anonymous one (AllowUnauthenticatedBinds)
	unauthenticated bool
	// answer, when set, may answer a search itself (AnswerSearches)
	answer func(base string) int64
}

// AnswerSearches makes the directory misbehave: fn sees the base of every
// search before it runs and returns an LDAP result code to answer it with
// (a referral, a size or time limit, an error), or 0 to search as usual.
// nil takes it out.
func (s *Server) AnswerSearches(fn func(base string) int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answer = fn
}

const startTLSOID = "1.3.6.1.4.1.1466.20037"

// Start runs a directory on free ports of host ("127.0.0.1").
func Start(host string, entries ...Entry) (*Server, error) {
	return StartOn(host, 0, 0, entries...)
}

// StartOn runs a directory on the given ports of host (0 picks one).
func StartOn(host string, port, tlsPort int, entries ...Entry) (*Server, error) {
	certPEM, cert, err := selfSigned(host)
	if err != nil {
		return nil, err
	}
	s := &Server{entries: entries, CertificatePEM: certPEM,
		tlsConfig: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}}
	s.reindex()
	if s.ln, err = net.Listen("tcp", net.JoinHostPort(host, itoa(port))); err != nil {
		return nil, err
	}
	if s.tlsLn, err = net.Listen("tcp", net.JoinHostPort(host, itoa(tlsPort))); err != nil {
		_ = s.ln.Close()
		return nil, err
	}
	s.Port = s.ln.Addr().(*net.TCPAddr).Port
	s.TLSPort = s.tlsLn.Addr().(*net.TCPAddr).Port
	go s.serve(s.ln, false)
	go s.serve(s.tlsLn, true)
	return s, nil
}

func itoa(n int) string {
	return big.NewInt(int64(n)).String()
}

// Close stops the directory.
func (s *Server) Close() {
	_ = s.ln.Close()
	_ = s.tlsLn.Close()
}

// AllowUnauthenticatedBinds makes a bind with a DN and an empty password
// pass as an anonymous bind, as directories do that allow RFC 4513's
// unauthenticated binds.
func (s *Server) AllowUnauthenticatedBinds() {
	s.mu.Lock()
	s.unauthenticated = true
	s.mu.Unlock()
}

// Binds are the DNs of the binds so far, in order.
func (s *Server) Binds() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.binds...)
}

func selfSigned(host string) (string, tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", tls.Certificate{}, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: "fake directory"},
		NotBefore:    time.Now().Add(-time.Hour),
		// Longer than the certificate warning days, or every seeded server
		// warns about the directory's authority
		NotAfter:              time.Now().AddDate(1, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		DNSNames:              []string{"localhost"},
	}
	if ip := net.ParseIP(host); ip != nil {
		tmpl.IPAddresses = []net.IP{ip}
	} else {
		tmpl.DNSNames = append(tmpl.DNSNames, host)
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return "", tls.Certificate{}, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return "", tls.Certificate{}, err
	}
	cert, err := tls.X509KeyPair(certPEM, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
	return string(certPEM), cert, err
}

func (s *Server) serve(ln net.Listener, ldaps bool) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		if ldaps {
			conn = tls.Server(conn, s.tlsConfig)
		}
		go s.handle(conn)
	}
}

func (s *Server) handle(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	bound := ""
	for {
		packet, err := ber.ReadPacket(conn)
		if err != nil || len(packet.Children) < 2 {
			return
		}
		id, _ := packet.Children[0].Value.(int64)
		op := packet.Children[1]
		switch op.Tag {
		case ldapv3.ApplicationBindRequest:
			if len(op.Children) < 3 {
				return
			}
			dn, _ := op.Children[1].Value.(string)
			password := op.Children[2].Data.String()
			s.mu.Lock()
			s.binds = append(s.binds, dn)
			unauthenticated := s.unauthenticated
			s.mu.Unlock()
			code := int64(ldapv3.LDAPResultInvalidCredentials)
			bound = ""
			if e := s.find(dn); e != nil && e.Password != "" && e.Password == password {
				code, bound = ldapv3.LDAPResultSuccess, e.DN
			} else if password == "" && (dn == "" || unauthenticated) {
				code = ldapv3.LDAPResultSuccess
			}
			write(conn, id, result(ldapv3.ApplicationBindResponse, code))
		case ldapv3.ApplicationSearchRequest:
			if len(op.Children) < 7 {
				return
			}
			base, _ := op.Children[0].Value.(string)
			scope, _ := op.Children[1].Value.(int64)
			limit, _ := op.Children[3].Value.(int64)
			s.mu.Lock()
			answer := s.answer
			s.mu.Unlock()
			if answer != nil {
				if code := answer(base); code != 0 {
					write(conn, id, result(ldapv3.ApplicationSearchResultDone, code))
					continue
				}
			}
			found := 0
			// A base that is no entry and has none beneath it is no
			// object, as a directory answers (noSuchObject)
			entries, byDN := s.indexed()
			_, known := byDN[normDN(base)]
			known = known || base == ""
			for _, e := range entries {
				if known {
					break
				}
				known = inScope(e, base, ldapv3.ScopeWholeSubtree)
			}
			if scope == ldapv3.ScopeBaseObject {
				// The one entry of the DN
				if i, ok := byDN[normDN(base)]; ok {
					entries = entries[i : i+1]
				} else {
					entries = nil
				}
			}
			if !known {
				write(conn, id, result(ldapv3.ApplicationSearchResultDone, ldapv3.LDAPResultNoSuchObject))
				continue
			}
			for _, e := range entries {
				if !inScope(e, base, scope) || !readable(e, bound) || !matches(e, op.Children[6]) {
					continue
				}
				if limit > 0 && int64(found) >= limit {
					write(conn, id, result(ldapv3.ApplicationSearchResultDone, ldapv3.LDAPResultSizeLimitExceeded))
					found = -1
					break
				}
				write(conn, id, searchEntry(e))
				found++
			}
			if found >= 0 {
				write(conn, id, result(ldapv3.ApplicationSearchResultDone, ldapv3.LDAPResultSuccess))
			}
		case ldapv3.ApplicationExtendedRequest:
			name := ""
			if len(op.Children) > 0 {
				name = op.Children[0].Data.String()
			}
			if name != startTLSOID {
				write(conn, id, result(ldapv3.ApplicationExtendedResponse, ldapv3.LDAPResultProtocolError))
				continue
			}
			write(conn, id, result(ldapv3.ApplicationExtendedResponse, ldapv3.LDAPResultSuccess))
			tlsConn := tls.Server(conn, s.tlsConfig)
			if err := tlsConn.Handshake(); err != nil {
				return
			}
			conn = tlsConn
		case ldapv3.ApplicationUnbindRequest:
			return
		default:
			return
		}
	}
}

func readable(e Entry, bound string) bool {
	if len(e.Readers) == 0 {
		return true
	}
	for _, r := range e.Readers {
		if strings.EqualFold(r, bound) {
			return true
		}
	}
	return false
}

// sameDN compares two DNs as a directory does, letter case and spaces
// between the parts aside.
func sameDN(a, b string) bool {
	if strings.EqualFold(a, b) {
		return true
	}
	return normDN(a) == normDN(b)
}

// normDNs caches normDN: a directory of thousands of entries compares
// every DN at every search.
var normDNs sync.Map

// normDN is a DN in the form two spellings of one name share: its types
// and values in lower case, without the spaces between the parts.
func normDN(dn string) string {
	if v, ok := normDNs.Load(dn); ok {
		return v.(string)
	}
	n := "\x00" + strings.ToLower(dn)
	if parsed, err := ldapv3.ParseDN(dn); err == nil {
		parts := make([]string, 0, len(parsed.RDNs))
		for _, rdn := range parsed.RDNs {
			attrs := make([]string, 0, len(rdn.Attributes))
			for _, a := range rdn.Attributes {
				attrs = append(attrs, strings.ToLower(a.Type)+"="+strings.ToLower(a.Value))
			}
			parts = append(parts, strings.Join(attrs, "+"))
		}
		n = strings.Join(parts, ",")
	}
	normDNs.Store(dn, n)
	return n
}

func (s *Server) find(dn string) *Entry {
	entries, byDN := s.indexed()
	if i, ok := byDN[normDN(dn)]; ok {
		e := entries[i]
		return &e
	}
	return nil
}

// indexed is the entries now with their index by DN.
func (s *Server) indexed() ([]Entry, map[string]int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.entries, s.byDN
}

// reindex builds byDN anew, after the entries changed (s.mu held).
func (s *Server) reindex() {
	s.byDN = make(map[string]int, len(s.entries))
	for i, e := range s.entries {
		s.byDN[normDN(e.DN)] = i
	}
}

// Remove takes an entry out of the directory, as when a person leaves.
func (s *Server) Remove(dn string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.entries {
		if sameDN(s.entries[i].DN, dn) {
			s.entries = append(append([]Entry(nil), s.entries[:i]...), s.entries[i+1:]...)
			s.reindex()
			return
		}
	}
}

// Put adds an entry, or replaces the one of its DN.
func (s *Server) Put(e Entry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries = append([]Entry(nil), s.entries...)
	for i := range s.entries {
		if sameDN(s.entries[i].DN, e.DN) {
			s.entries[i] = e
			s.reindex()
			return
		}
	}
	s.entries = append(s.entries, e)
	s.reindex()
}

// Rename gives every entry at or below the DN from the DN to instead, as
// renaming or moving an entry or a container (an OU) does; the entries
// keep their attributes, entryUUID and objectGUID among them. It says how
// many entries it renamed.
func (s *Server) Rename(from, to string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries = append([]Entry(nil), s.entries...)
	n := 0
	lower := strings.ToLower(from)
	for i := range s.entries {
		dn := s.entries[i].DN
		switch {
		case sameDN(dn, from):
			s.entries[i].DN = to
		case strings.HasSuffix(strings.ToLower(dn), ","+lower):
			s.entries[i].DN = dn[:len(dn)-len(from)] + to
		default:
			continue
		}
		n++
	}
	s.reindex()
	return n
}

func inScope(e Entry, base string, scope int64) bool {
	if scope == ldapv3.ScopeBaseObject {
		return sameDN(e.DN, base)
	}
	return base == "" || strings.HasSuffix(strings.ToLower(e.DN), strings.ToLower(base))
}

// matches evaluates a filter: and, or, not, equality and present.
func matches(e Entry, f *ber.Packet) bool {
	switch f.Tag {
	case ldapv3.FilterAnd:
		for _, c := range f.Children {
			if !matches(e, c) {
				return false
			}
		}
		return true
	case ldapv3.FilterOr:
		for _, c := range f.Children {
			if matches(e, c) {
				return true
			}
		}
		return false
	case ldapv3.FilterNot:
		return len(f.Children) == 1 && !matches(e, f.Children[0])
	case ldapv3.FilterPresent:
		attr := f.Data.String()
		if strings.EqualFold(attr, "objectClass") {
			return true
		}
		return len(values(e, attr)) > 0
	case ldapv3.FilterEqualityMatch:
		if len(f.Children) != 2 {
			return false
		}
		attr, want := f.Children[0].Data.String(), f.Children[1].Data.String()
		if strings.EqualFold(attr, "distinguishedName") || strings.EqualFold(attr, "entryDN") {
			return strings.EqualFold(e.DN, want)
		}
		for _, v := range values(e, attr) {
			// A GUID is bytes, compared as they are (objectGUID)
			if strings.HasSuffix(strings.ToLower(attr), "guid") {
				if v == want {
					return true
				}
				continue
			}
			if strings.EqualFold(strings.TrimSpace(v), strings.TrimSpace(want)) {
				return true
			}
		}
	}
	return false
}

func values(e Entry, attr string) []string {
	for name, vs := range e.Attrs {
		if strings.EqualFold(name, attr) {
			return vs
		}
	}
	return nil
}

func write(conn net.Conn, id int64, op *ber.Packet) {
	msg := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "LDAP Response")
	msg.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagInteger, id, "MessageID"))
	msg.AppendChild(op)
	_, _ = conn.Write(msg.Bytes())
}

func result(tag ber.Tag, code int64) *ber.Packet {
	op := ber.Encode(ber.ClassApplication, ber.TypeConstructed, tag, nil, "Result")
	op.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagEnumerated, code, "resultCode"))
	op.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, "", "matchedDN"))
	op.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, "", "diagnosticMessage"))
	return op
}

func searchEntry(e Entry) *ber.Packet {
	op := ber.Encode(ber.ClassApplication, ber.TypeConstructed, ldapv3.ApplicationSearchResultEntry, nil, "Entry")
	op.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, e.DN, "objectName"))
	attrs := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "attributes")
	for name, vs := range e.Attrs {
		attr := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "attribute")
		attr.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, name, "type"))
		set := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSet, nil, "vals")
		for _, v := range vs {
			set.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, v, "val"))
		}
		attr.AppendChild(set)
		attrs.AppendChild(attr)
	}
	op.AppendChild(attrs)
	return op
}
